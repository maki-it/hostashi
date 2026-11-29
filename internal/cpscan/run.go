// SPDX-License-Identifier: AGPL-3.0-or-later

package cpscan

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cloudpanel/plan"
	"github.com/maki-it/hostashi/internal/cloudpanel/scan"
	"github.com/maki-it/hostashi/internal/cpimport"
	"github.com/maki-it/hostashi/internal/cpsource"
)

// MaxDuration bounds one scan; closing the connection ends every pending
// SFTP request, also one that a FIFO swapped in on the old server holds.
const MaxDuration = 2 * time.Hour

// RunConfig is what the job needs. The agent's paths are fixed in the
// unit; tests replace Connect and Drop.
type RunConfig struct {
	Dir    string // scan records and reports
	Source *cpsource.Source
	Log    *slog.Logger
	// Connect opens the SFTP session to the old server; nil dials Source.
	Connect func(ctx context.Context) (*sftp.Client, io.Closer, error)
	// Drop gives up root after connecting; nil drops to "nobody".
	Drop func() error
	// Root is the remote directory that stands for "/" (tests only).
	Root string
}

// ErrFailed is returned after a failed scan was recorded.
var ErrFailed = errors.New("cpscan: the scan failed, see its record")

// RunOnce is hostashi cloudpanel scan-run ID, started by the agent in
// hostashi-cpscan@ID.service. It writes the outcome to the scan's record
// whatever happens after the lock.
func RunOnce(ctx context.Context, cfg RunConfig, id string) error {
	if os.Geteuid() != 0 {
		return errors.New("cpscan: must run as root")
	}

	if !agentapi.ValidImportID(id) {
		return fmt.Errorf("%w: scan id", ErrInvalid)
	}

	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}

	if err := ensureDir(cfg.Dir); err != nil {
		return err
	}

	unlock, err := lock(filepath.Join(cfg.Dir, lockFile))
	if err != nil {
		return err
	}
	defer unlock()

	r, err := readRecord(cfg.Dir, id, 0)
	if err != nil {
		return err
	}

	if r.State != agentapi.ImportQueued {
		return fmt.Errorf("cpscan: scan %s is %s, not queued", id, r.State)
	}

	r.State, r.Started = agentapi.ImportRunning, time.Now().UTC()
	if err := writeRecord(cfg.Dir, r); err != nil {
		return err
	}

	// Record and report are written through these fds from now on: after
	// the drop the job can no longer create files in the root-owned
	// directory.
	rec, err := openFile(filepath.Join(cfg.Dir, recordFile(id)), unix.O_RDWR)
	if err != nil {
		return err
	}
	defer rec.Close()

	out, err := openFile(filepath.Join(cfg.Dir, ReportFile(id)), unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return err
	}
	defer out.Close()

	pf, err := openFile(filepath.Join(cfg.Dir, progressFile(id)), unix.O_WRONLY|unix.O_CREAT|unix.O_TRUNC)
	if err != nil {
		return err
	}
	defer pf.Close()

	prog := &progressWriter{f: pf}

	ctx, cancel := context.WithTimeout(ctx, MaxDuration)
	defer cancel()

	size, err := run(ctx, cfg, r, out, prog)

	r.Finished, r.State, r.Size = time.Now().UTC(), agentapi.ImportDone, size

	if err != nil {
		// Nothing of a half-written report stays readable.
		_ = out.Truncate(0)
		r.State, r.Error, r.Size = agentapi.ImportFailed, err.Error(), 0
		cfg.Log.ErrorContext(ctx, "scan failed", "id", id, "err", err)
	}

	if werr := rewrite(rec, r); werr != nil {
		return fmt.Errorf("write scan record: %w", werr)
	}

	if err != nil {
		return ErrFailed
	}

	return nil
}

func run(ctx context.Context, cfg RunConfig, r Scan, out *os.File, prog *progressWriter) (int64, error) {
	prog.set(scan.Progress{Step: scan.StepConnect})

	connect := cfg.Connect
	if connect == nil {
		connect = func(ctx context.Context) (*sftp.Client, io.Closer, error) { return dial(ctx, cfg.Source) }
	}

	c, closer, err := connect(ctx)
	if err != nil {
		return 0, err
	}
	defer closer.Close()

	// The old server's files are parsed only after root is gone: a hostile
	// file there meets the parser in an unprivileged process.
	drop := cfg.Drop
	if drop == nil {
		drop = dropToNobody
	}

	if err := drop(); err != nil {
		return 0, err
	}

	rep, err := scan.RunSFTP(c, scan.Options{Root: cfg.Root, RequireRootOwned: true, SkipUsage: r.SkipUsage, Progress: prog.set})
	if err != nil {
		if ctx.Err() != nil {
			return 0, fmt.Errorf("the scan took longer than %s", MaxDuration)
		}

		return 0, err
	}

	b, err := json.Marshal(rep)
	if err != nil {
		return 0, err
	}

	if len(b) > plan.MaxReportBytes {
		return 0, fmt.Errorf("the report has %d bytes, more than the %d the panel accepts", len(b), plan.MaxReportBytes)
	}

	if _, err := out.Write(b); err != nil {
		return 0, fmt.Errorf("write report: %w", err)
	}

	if err := out.Sync(); err != nil {
		return 0, fmt.Errorf("write report: %w", err)
	}

	return int64(len(b)), nil
}

// dial opens the SSH connection and the SFTP session on it.
func dial(ctx context.Context, src *cpsource.Source) (*sftp.Client, io.Closer, error) {
	conn, err := src.Dial(ctx)
	if err != nil {
		return nil, nil, err
	}

	c, err := sftp.NewClient(conn)
	if err != nil {
		_ = conn.Close()

		return nil, nil, fmt.Errorf("sftp: %w", err)
	}

	return c, closers{c, conn}, nil
}

type closers []io.Closer

func (cs closers) Close() error {
	var errs []error
	for _, c := range cs {
		errs = append(errs, c.Close())
	}

	return errors.Join(errs...)
}

// dropToNobody makes the process "nobody" with no groups and no
// capabilities.
func dropToNobody() error {
	u, err := user.Lookup("nobody")
	if err != nil {
		return fmt.Errorf("cpscan: user nobody: %w", err)
	}

	uid, err1 := strconv.Atoi(u.Uid)
	gid, err2 := strconv.Atoi(u.Gid)

	if err1 != nil || err2 != nil {
		return fmt.Errorf("cpscan: user nobody: uid %q gid %q", u.Uid, u.Gid)
	}

	return cpimport.Drop(uid, gid)
}

// openFile opens a file in the root-owned directory without following a
// symlink, 0600.
func openFile(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("cpscan: %s: %w", filepath.Base(path), err)
	}

	return os.NewFile(uintptr(fd), path), nil
}

// rewrite replaces the record through its open fd.
func rewrite(f *os.File, r Scan) error {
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

// progressSize is the fixed size of a progress file: every write replaces
// all of it in one pwrite, padded with spaces, so the agent never reads a
// shorter, truncated file.
const progressSize = 512

// progressWriter keeps the scan's progress file current. It writes when
// the step or the count changes, and the running byte count of a home at
// most every progressEvery. Errors are ignored: progress is only shown.
type progressWriter struct {
	f    *os.File
	last agentapi.CloudPanelScanProgress
	at   time.Time
	now  func() time.Time
}

const progressEvery = time.Second

func (w *progressWriter) set(p scan.Progress) {
	now := time.Now
	if w.now != nil {
		now = w.now
	}

	next := agentapi.CloudPanelScanProgress{
		Step: p.Step, Done: p.Done, Total: p.Total, Item: clip(p.Item, maxProgressItem),
		Bytes: p.Bytes, Files: p.Files,
	}

	t := now()
	moved := next.Step != w.last.Step || next.Done != w.last.Done || next.Total != w.last.Total || next.Item != w.last.Item

	if !moved && t.Sub(w.at) < progressEvery {
		return
	}

	b, err := json.Marshal(next)
	if err != nil || len(b) > progressSize {
		return
	}

	buf := make([]byte, progressSize)
	copy(buf, b)

	for i := len(b); i < progressSize; i++ {
		buf[i] = ' '
	}

	if _, err := w.f.WriteAt(buf, 0); err != nil {
		return
	}

	w.last, w.at = next, t
}
