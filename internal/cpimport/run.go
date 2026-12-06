// SPDX-License-Identifier: AGPL-3.0-or-later

package cpimport

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cloudpanel/transfer"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/mariadbctl"
	"github.com/maki-it/hostashi/internal/sites"
)

// RunConfig is what the job needs. The agent's paths are fixed in the
// unit; tests point them elsewhere.
type RunConfig struct {
	Dir      string // import records
	StateDir string // the site registry
	Source   *cpsource.Source
	Log      *slog.Logger
	// Limits bound the copy; zero takes the transfer defaults.
	Limits transfer.Limits
	// Export runs mariadb-dump; nil is mariadbctl.Export.
	Export ExportFunc
	// WaitPoll and MaxWait bound the wait for a free slot; zero takes
	// DefaultWaitPoll and MaxWait.
	WaitPoll, MaxWait time.Duration
	// RemoteDBPassword replaces RemoteDBPassword for a whole-home copy
	// (tests).
	RemoteDBPassword string
}

// parallel is the source's number of imports at the same time, the
// default if it cannot be read.
func parallel(src *cpsource.Source) int {
	if src == nil {
		return agentapi.DefaultParallelImports
	}

	info, err := src.Get()
	if err != nil || info.Source == nil {
		return agentapi.DefaultParallelImports
	}

	return info.Source.ParallelImports()
}

func (c RunConfig) export() ExportFunc {
	if c.Export == nil {
		return mariadbctl.Export
	}

	return c.Export
}

// ErrFailed is returned after a failed import was recorded.
var ErrFailed = errors.New("cpimport: the import failed, see its record")

// RunOnce is hostashi cloudpanel import-run ID, one import as root,
// started by the agent in hostashi-import@ID.service. It writes the
// outcome to the import's record whatever happens after the lock.
func RunOnce(ctx context.Context, cfg RunConfig, id string) error {
	if os.Geteuid() != 0 {
		return errors.New("cpimport: must run as root")
	}

	if !agentapi.ValidImportID(id) {
		return fmt.Errorf("%w: import id", ErrInvalid)
	}

	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}

	if err := ensureDir(cfg.Dir); err != nil {
		return err
	}

	r, err := readRecord(cfg.Dir, id, 0)
	if err != nil {
		return err
	}

	if agentapi.ValidateSiteUser(r.Site) != nil {
		return fmt.Errorf("%w: import %s names no valid site", ErrInvalid, id)
	}

	if r.Home && checkRemoteHome(r.Site, r.DocRoot) != nil {
		return fmt.Errorf("%w: import %s names no valid home on the old server", ErrInvalid, id)
	}

	// The site's lock first: it shows that this job waits, and keeps the
	// site's web root swap and clean-up away until it is done.
	unlockSite, err := lock(siteLockPath(cfg.Dir, r.Site))
	if err != nil {
		return err
	}
	defer unlockSite()

	if r, err = readRecord(cfg.Dir, id, 0); err != nil {
		return err
	}

	if r.State != agentapi.ImportQueued {
		return fmt.Errorf("cpimport: import %s is %s, not queued", id, r.State)
	}

	release, err := waitSlot(ctx, slotWait{
		Dir:   cfg.Dir,
		Limit: func() int { return parallel(cfg.Source) },
		Report: func(n int) {
			w := r
			w.Phase, w.Ahead = agentapi.ImportPhaseWaiting, n

			if err := writeRecord(cfg.Dir, w); err != nil {
				cfg.Log.WarnContext(ctx, "import waiting", "id", id, "err", err)
			}
		},
		Poll: cfg.WaitPoll, MaxWait: cfg.MaxWait,
		Read: func() ([]Import, error) { return readImports(cfg.Dir) },
	}, r)
	if err != nil {
		// Waiting ends only here; the record says why, not "queued".
		r.Finished, r.State, r.Error = time.Now().UTC(), agentapi.ImportFailed, err.Error()
		cfg.Log.ErrorContext(ctx, "import failed", "id", id, "site", r.Site, "err", err)

		if werr := writeRecord(cfg.Dir, r); werr != nil {
			return fmt.Errorf("write import record: %w", werr)
		}

		return ErrFailed
	}
	defer release()

	r.State, r.Started = agentapi.ImportRunning, time.Now().UTC()
	if err := writeRecord(cfg.Dir, r); err != nil {
		return err
	}

	// The record is written through this fd from now on: after the drop
	// the job can no longer replace files in the root-owned directory.
	rec, err := openRecord(cfg.Dir, id)
	if err != nil {
		return err
	}
	defer rec.Close()

	// While it runs, the record shows the phase and the counts so far; a
	// failed write only costs the progress, not the import.
	progress := func(phase string, st transfer.Stats) {
		p := r
		p.Phase = phase
		p.Files, p.Bytes, p.Unchanged, p.Deleted, p.Skipped = st.Files, st.Bytes, st.Unchanged, st.Deleted, st.Skipped

		if err := rewritePadded(rec, p); err != nil {
			cfg.Log.WarnContext(ctx, "import progress", "id", id, "err", err)
		}
	}

	st, dumps, err := run(ctx, cfg, r, progress)

	r.Phase = ""
	r.Dumps = dumps

	if err == nil {
		r.Accounts = len(r.Users)
	}

	r.Files, r.Bytes, r.Unchanged, r.Deleted, r.Skipped = st.Files, st.Bytes, st.Unchanged, st.Deleted, st.Skipped
	r.SkippedPaths = st.SkippedPaths
	r.Finished, r.State = time.Now().UTC(), agentapi.ImportDone

	if err != nil {
		r.State, r.Error = agentapi.ImportFailed, err.Error()
		cfg.Log.ErrorContext(ctx, "import failed", "id", id, "site", r.Site, "err", err)
	}

	if werr := rewrite(rec, r); werr != nil {
		return fmt.Errorf("write import record: %w", werr)
	}

	if err != nil {
		return ErrFailed
	}

	return nil
}

func run(ctx context.Context, cfg RunConfig, r Import, progress func(string, transfer.Stats)) (st transfer.Stats, dumps []string, err error) {
	home, err := siteHome(cfg.StateDir, r.Site, 0)
	if err != nil {
		return st, dumps, err
	}

	conn, err := cfg.Source.Dial(ctx)
	if err != nil {
		return st, dumps, err
	}
	defer conn.Close()

	// UseFstat: a file's size for the concurrent read comes from the open
	// handle, not from its name, which the old side could swap meanwhile.
	client, err := sftp.NewClient(conn, sftp.UseFstat(true))
	if err != nil {
		return st, dumps, fmt.Errorf("sftp: %w", err)
	}
	defer client.Close()

	// The databases first: mariadb-dump runs as the site user, which
	// takes root to start, and the dump files are made the same way as an
	// export's (mariadb.CreateDumpFile).
	if len(r.Databases) > 0 || len(r.Users) > 0 {
		progress(agentapi.ImportPhaseDatabases, st)

		pw, err := dumpPassword(cfg, r, client)
		if err != nil {
			return st, dumps, err
		}

		// A copy from another Hostashi server also reads the password
		// hashes of the site's database users there.
		if len(r.Users) > 0 {
			accounts, err := readAccounts(ctx, conn.Dial, pw, r.Users)
			if err != nil {
				return st, dumps, err
			}

			if err := writeAccounts(cfg.Dir, r.ID, accounts); err != nil {
				return st, dumps, err
			}
		}

		if len(r.Databases) > 0 {
			dumps, err = dumpDatabases(ctx, dumpConfig{
				Home: home, Databases: r.Databases, Password: pw, Dial: conn.Dial, Export: cfg.export(),
			})
			if err != nil {
				return st, dumps, err
			}
		}
	}

	// Everything that needs root is done: the key is read, the session is
	// open and the dumps are written. From here on the job is the site user.
	if err := Drop(int(home.UID), int(home.GID)); err != nil {
		return st, dumps, err
	}

	open := openTarget
	if r.Home {
		open = openHome
	}

	dst, err := open(home)
	if err != nil {
		return st, dumps, err
	}
	defer unix.Close(dst)

	progress(agentapi.ImportPhaseFiles, st)

	lim := cfg.Limits
	lim.Progress = func(st transfer.Stats) { progress(agentapi.ImportPhaseFiles, st) }

	// The SSH keys here come from the panel (ADR-0032); the old server's
	// are the same keys. The dumps just written stay.
	if r.Home {
		lim.Keep = append(lim.Keep, homeKeep...)
	}

	st, err = transfer.Copy(ctx, transfer.SFTP(client), r.DocRoot, dst, lim)

	return st, dumps, err
}

// Drop makes the whole process uid:gid with no supplementary groups. Go
// applies these calls to every thread on Linux. A process that started as
// root keeps no capabilities after setresuid to another user (no
// SECBIT_KEEP_CAPS, and the unit gives no ambient capabilities).
func Drop(uid, gid int) error {
	if uid <= 0 || gid <= 0 {
		return errors.New("cpimport: refusing to run as root")
	}

	if err := syscall.Setgroups([]int{}); err != nil {
		return fmt.Errorf("cpimport: setgroups: %w", err)
	}

	if err := syscall.Setresgid(gid, gid, gid); err != nil {
		return fmt.Errorf("cpimport: setresgid: %w", err)
	}

	if err := syscall.Setresuid(uid, uid, uid); err != nil {
		return fmt.Errorf("cpimport: setresuid: %w", err)
	}

	ru, eu, su := unix.Getresuid()
	rg, eg, sg := unix.Getresgid()

	groups, err := unix.Getgroups()
	if err != nil || ru != uid || eu != uid || su != uid || rg != gid || eg != gid || sg != gid || len(groups) != 0 {
		return errors.New("cpimport: the process did not drop to the site user")
	}

	// Going back must fail.
	if err := syscall.Setresuid(0, 0, 0); err == nil {
		return errors.New("cpimport: could become root again")
	}

	return nil
}

// homeKeep are the entries of a home a whole-home copy leaves alone.
var homeKeep = []string{".ssh", agentapi.CloudPanelImportDBDir}

// dumpPassword is the dump user's password: kept here for a CloudPanel
// server, read on the old server, as root, for another Hostashi server.
func dumpPassword(cfg RunConfig, r Import, c *sftp.Client) (string, error) {
	if !r.Home {
		return cfg.Source.DBPassword()
	}

	return remotePassword(c, cmp.Or(cfg.RemoteDBPassword, RemoteDBPassword))
}

// openTarget opens <home>/cloudpanel-import as the site user, creating it,
// without following any symlink. The home must be the site user's.
func openTarget(home sites.Home) (int, error) {
	how := &unix.OpenHow{
		Flags:   unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	}

	hfd, err := unix.Openat2(unix.AT_FDCWD, home.Path, how)
	if err != nil {
		return -1, fmt.Errorf("open home %s: %w", home.Path, err)
	}
	defer unix.Close(hfd)

	var st unix.Stat_t
	if err := unix.Fstat(hfd, &st); err != nil || st.Uid != home.UID {
		return -1, fmt.Errorf("home %s is not the site user's", home.Path)
	}

	if err := unix.Mkdirat(hfd, agentapi.CloudPanelImportDir, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
		return -1, fmt.Errorf("create %s: %w", agentapi.CloudPanelImportDir, err)
	}

	how.Resolve |= unix.RESOLVE_BENEATH

	fd, err := unix.Openat2(hfd, agentapi.CloudPanelImportDir, how)
	if err != nil {
		return -1, fmt.Errorf("open %s: %w", agentapi.CloudPanelImportDir, err)
	}

	if err := unix.Fstat(fd, &st); err != nil || st.Uid != home.UID {
		_ = unix.Close(fd)

		return -1, fmt.Errorf("%s is not the site user's", agentapi.CloudPanelImportDir)
	}

	return fd, nil
}

func openRecord(dir, id string) (*os.File, error) {
	fd, err := unix.Openat2(unix.AT_FDCWD, filepath.Join(dir, importFile(id)), &unix.OpenHow{
		Flags:   unix.O_WRONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC,
		Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return nil, fmt.Errorf("cpimport: open record: %w", err)
	}

	return os.NewFile(uintptr(fd), importFile(id)), nil
}

// rewritePadded writes a progress record over the old one without first
// emptying the file, padded with spaces to at least the old length, so a
// reader never sees an empty file (JSON ignores the trailing spaces).
func rewritePadded(f *os.File, r Import) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}

	b = append(b, '\n')

	if fi, err := f.Stat(); err == nil && fi.Size() > int64(len(b)) {
		b = append(b, bytes.Repeat([]byte{' '}, int(fi.Size())-len(b))...)
	}

	_, err = f.WriteAt(b, 0)

	return err
}

// rewrite replaces the record's content in place. A crash in between
// leaves a damaged record, which Get reports and Start no longer counts as
// running.
func rewrite(f *os.File, r Import) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}

	if err := f.Truncate(0); err != nil {
		return err
	}

	if _, err := f.WriteAt(append(b, '\n'), 0); err != nil {
		return err
	}

	return f.Sync()
}
