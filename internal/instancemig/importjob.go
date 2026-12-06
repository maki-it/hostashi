// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpimport"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/statefile"
	"github.com/maki-it/hostashi/internal/store"
)

// The new server's side: hostashi-instance-import.service connects to the
// old server with the locked key, reads its secret key into memory, fetches
// the export and seals every secret in it again with this server's key.
// The panel then imports the prepared snapshot (store.ImportInstance).

// Paths on the old server, a standard installation.
const (
	RemoteExportDir = "/var/lib/hostashi/instance-export"
	RemoteSecretKey = secrets.DefaultKeyPath
)

// MaxSnapshotSize bounds the panel database copied from the old server.
const MaxSnapshotSize = 8 << 30

// MaxImportDuration bounds one run of the job.
const MaxImportDuration = 3 * time.Hour

// Files of the job: its record and lock in the agent's directory.
const (
	recordName  = "import.json"
	lockName    = "import.lock"
	maxRecord   = 16 << 10
	staleQueued = time.Minute
	keyLen      = 32
)

// Errors of the import job.
var (
	ErrNotReady = errors.New("instancemig: the old server is not set up")
	ErrBusy     = errors.New("instancemig: an import is in progress")
	ErrNotFound = errors.New("instancemig: no import has run")
	// ErrFailed is returned after a failed run was recorded.
	ErrFailed = errors.New("instancemig: the import failed, see its record")
)

// Units starts the job's unit; resticctl.Units implements it.
type Units interface {
	StartInstanceImport(ctx context.Context) error
}

// ImportAgent serves instance.import.* in the agent.
type ImportAgent struct {
	Dir    string // record and lock, root-owned 0700 (StateDir/instance-import)
	Source *cpsource.Source
	Units  Units

	mu sync.Mutex
}

func owner() uint32 { return uint32(os.Geteuid()) } //nolint:gosec // uids fit in uint32

// Start records a queued run and starts the job.
func (a *ImportAgent) Start(ctx context.Context) (agentapi.InstanceImport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	info, err := a.Source.Get()
	if err != nil {
		return agentapi.InstanceImport{}, err
	}

	if !info.Ready {
		return agentapi.InstanceImport{}, ErrNotReady
	}

	if err := ensureDir(a.Dir); err != nil {
		return agentapi.InstanceImport{}, err
	}

	if held(filepath.Join(a.Dir, lockName)) {
		return agentapi.InstanceImport{}, ErrBusy
	}

	if r, err := readRecord(a.Dir); err == nil && r.State == agentapi.ImportQueued && time.Since(r.Created) < staleQueued {
		return agentapi.InstanceImport{}, ErrBusy
	}

	r := agentapi.InstanceImport{State: agentapi.ImportQueued, Created: time.Now().UTC()}
	if err := writeRecord(a.Dir, r); err != nil {
		return agentapi.InstanceImport{}, err
	}

	if err := a.Units.StartInstanceImport(ctx); err != nil {
		return agentapi.InstanceImport{}, err
	}

	return r, nil
}

// Get returns the record of the last run. A run whose job is gone without
// a result shows as failed.
func (a *ImportAgent) Get() (agentapi.InstanceImport, error) {
	r, err := readRecord(a.Dir)
	if err != nil {
		return agentapi.InstanceImport{}, err
	}

	stale := (r.State == agentapi.ImportRunning && !held(filepath.Join(a.Dir, lockName))) ||
		(r.State == agentapi.ImportQueued && time.Since(r.Created) >= staleQueued)
	if stale {
		r.State, r.Error = agentapi.ImportFailed, "the import job ended without a result, see journalctl -u hostashi-instance-import"
	}

	return r, nil
}

// ImportConfig is what the job needs. The paths are fixed in the unit;
// tests replace Connect, Drop and the remote paths.
type ImportConfig struct {
	Dir     string // the agent's record directory
	Out     string // the panel's import directory (agentapi.InstanceImportDir)
	KeyPath string // this server's secret.key; its owner is the panel user
	Source  *cpsource.Source
	Version string // this server's release
	Schema  int    // this binary's schema version
	Log     *slog.Logger

	// Connect opens the SFTP session; nil dials Source.
	Connect func(ctx context.Context) (*sftp.Client, io.Closer, error)
	// Drop gives up root after connecting; nil drops to the owner of
	// KeyPath, the panel user.
	Drop func(uid, gid int) error
	// RemoteExportDir, RemoteKey, RemoteCerts and RemoteBackup replace the
	// old server's paths (tests).
	RemoteExportDir, RemoteKey, RemoteCerts, RemoteBackup string
}

// RunImport is hostashi instance import-run, started by the agent in
// hostashi-instance-import.service. Whatever happens after the lock, the
// outcome is written to the record.
func RunImport(ctx context.Context, cfg ImportConfig) error {
	if os.Geteuid() != 0 {
		return errors.New("instancemig: must run as root")
	}

	if cfg.Log == nil {
		cfg.Log = slog.New(slog.DiscardHandler)
	}

	if err := ensureDir(cfg.Dir); err != nil {
		return err
	}

	unlock, err := lock(filepath.Join(cfg.Dir, lockName))
	if err != nil {
		return err
	}
	defer unlock()

	r, err := readRecord(cfg.Dir)
	if err != nil {
		return err
	}

	if r.State != agentapi.ImportQueued {
		return fmt.Errorf("instancemig: the import is %s, not queued", r.State)
	}

	r.State, r.Started = agentapi.ImportRunning, time.Now().UTC()
	if err := writeRecord(cfg.Dir, r); err != nil {
		return err
	}

	// The record is written through this fd from now on: after the drop
	// the job cannot open files in the root-owned directory.
	rec, err := openFile(filepath.Join(cfg.Dir, recordName), unix.O_RDWR)
	if err != nil {
		return err
	}
	defer rec.Close()

	ctx, cancel := context.WithTimeout(ctx, MaxImportDuration)
	defer cancel()

	j := &job{cfg: cfg, rec: rec, r: r}
	err = j.run(ctx)

	j.mu.Lock()
	defer j.mu.Unlock()

	j.r.Finished, j.r.State = time.Now().UTC(), agentapi.ImportDone

	if err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("the import took longer than %s: %w", MaxImportDuration, err)
		}

		j.r.State, j.r.Error = agentapi.ImportFailed, err.Error()
		cfg.Log.ErrorContext(ctx, "instance import failed", "step", j.r.Step, "err", err)
	}

	if werr := rewrite(rec, j.r); werr != nil {
		return fmt.Errorf("write import record: %w", werr)
	}

	if err != nil {
		return ErrFailed
	}

	return nil
}

type job struct {
	cfg ImportConfig
	rec *os.File

	mu   sync.Mutex
	r    agentapi.InstanceImport
	last time.Time
}

func (j *job) step(s string) {
	j.mu.Lock()
	defer j.mu.Unlock()

	j.r.Step = s
	_ = rewrite(j.rec, j.r)
}

// progress records the bytes received, at most once a second.
func (j *job) progress(n int64) {
	j.mu.Lock()
	defer j.mu.Unlock()

	j.r.Bytes = n
	if time.Since(j.last) >= time.Second {
		j.last = time.Now()
		_ = rewrite(j.rec, j.r)
	}
}

func (j *job) run(ctx context.Context) error {
	cfg := j.cfg

	// The panel user owns this server's key; the job becomes that user
	// before it reads anything from the old server but the certificate
	// pairs, which it only copies (fetchCerts).
	uid, gid, err := keyOwner(cfg.KeyPath)
	if err != nil {
		return err
	}

	j.step(agentapi.InstanceStepConnect)

	connect := cfg.Connect
	if connect == nil {
		connect = func(ctx context.Context) (*sftp.Client, io.Closer, error) { return dial(ctx, cfg.Source) }
	}

	c, closer, err := connect(ctx)
	if err != nil {
		return err
	}
	defer closer.Close()

	// Closing the connection ends a pending read that hangs on the old
	// server.
	stop := context.AfterFunc(ctx, func() { _ = closer.Close() })
	defer stop()

	j.step(agentapi.InstanceStepCerts)

	remoteCerts := RemoteCertsDir
	if cfg.RemoteCerts != "" {
		remoteCerts = cfg.RemoteCerts
	}

	certs, err := fetchCerts(ctx, c, remoteCerts, filepath.Join(cfg.Dir, certsDir))
	if err != nil {
		return err
	}

	j.step(agentapi.InstanceStepBackup)

	remoteBackup := RemoteBackupDir
	if cfg.RemoteBackup != "" {
		remoteBackup = cfg.RemoteBackup
	}

	fetched, err := fetchBackup(ctx, c, remoteBackup, filepath.Join(cfg.Dir, backupDir))
	if err != nil {
		return err
	}

	j.mu.Lock()
	j.r.Certs, j.r.Backup = certs, fetched
	j.mu.Unlock()

	drop := cfg.Drop
	if drop == nil {
		drop = cpimport.Drop
	}

	if err := drop(uid, gid); err != nil {
		return err
	}

	if err := statefile.CheckDir(cfg.Out, uint32(uid)); err != nil { //nolint:gosec // uids fit in uint32
		return fmt.Errorf("the panel's import directory: %w", err)
	}

	exportDir, keyFile := RemoteExportDir, RemoteSecretKey
	if cfg.RemoteExportDir != "" {
		exportDir, keyFile = cfg.RemoteExportDir, cfg.RemoteKey
	}

	j.step(agentapi.InstanceStepKey)

	old, err := remoteKey(c, keyFile)
	if err != nil {
		return err
	}

	j.step(agentapi.InstanceStepManifest)

	raw, err := readRemote(c, filepath.Join(exportDir, ManifestFile), MaxManifestSize)
	if err != nil {
		return fmt.Errorf("the old server's export (is the migration code still valid?): %w", err)
	}

	m, err := ParseManifest(raw)
	if err != nil {
		return err
	}

	if m.Version != cfg.Version || m.Schema != cfg.Schema {
		return fmt.Errorf("the old server runs Hostashi %s (schema %d), this server %s (schema %d): update both to the same release first",
			m.Version, m.Schema, cfg.Version, cfg.Schema)
	}

	j.step(agentapi.InstanceStepSnapshot)

	tmp := filepath.Join(cfg.Out, SnapshotFile+".tmp")
	if err := j.fetchSnapshot(ctx, c, filepath.Join(exportDir, SnapshotFile), tmp); err != nil {
		_ = os.Remove(tmp)

		return err
	}

	j.step(agentapi.InstanceStepSeal)

	n, err := seal(ctx, tmp, cfg, old)
	if err != nil {
		_ = os.Remove(tmp)

		return err
	}

	if err := statefile.Write(cfg.Out, ManifestFile, raw); err != nil {
		_ = os.Remove(tmp)

		return err
	}

	if err := os.Rename(tmp, filepath.Join(cfg.Out, SnapshotFile)); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("instancemig: %w", err)
	}

	j.mu.Lock()
	j.r.Sealed = n
	j.mu.Unlock()

	return nil
}

// seal opens this server's key as the panel user and seals the snapshot's
// secrets again.
func seal(ctx context.Context, path string, cfg ImportConfig, old *secrets.Box) (int, error) {
	box, err := secrets.Load(cfg.KeyPath)
	if err != nil {
		return 0, fmt.Errorf("this server's key: %w", err)
	}

	n, err := store.PrepareInstanceSnapshot(ctx, path, cfg.Schema, old, box)
	if err != nil {
		return 0, fmt.Errorf("seal the old server's secrets again: %w", err)
	}

	return n, nil
}

// keyOwner returns the owner of this server's key, which must not be root.
func keyOwner(path string) (int, int, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return 0, 0, fmt.Errorf("this server's key: %w", err)
	}

	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok || !fi.Mode().IsRegular() || st.Uid == 0 || st.Gid == 0 {
		return 0, 0, fmt.Errorf("this server's key %s must be a file of the panel user", path)
	}

	return int(st.Uid), int(st.Gid), nil
}

// remoteKey reads the old server's key into memory and builds a box from
// it. The bytes are cleared once the box holds the cipher.
func remoteKey(c *sftp.Client, path string) (*secrets.Box, error) {
	key, err := readRemote(c, path, keyLen)
	if err != nil {
		return nil, fmt.Errorf("the old server's key: %w", err)
	}

	defer clear(key)

	if len(key) != keyLen {
		return nil, fmt.Errorf("the old server's key has %d bytes, not %d", len(key), keyLen)
	}

	return secrets.New(key)
}

// readRemote reads a whole regular file of at most max bytes.
func readRemote(c *sftp.Client, path string, limit int64) ([]byte, error) {
	f, err := c.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}

	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}

	if fi.Size() > limit {
		return nil, fmt.Errorf("%s has %d bytes, more than %d", path, fi.Size(), limit)
	}

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, io.LimitReader(f, limit+1)); err != nil {
		return nil, err
	}

	if int64(buf.Len()) > limit {
		return nil, fmt.Errorf("%s grew past %d bytes", path, limit)
	}

	return buf.Bytes(), nil
}

// fetchSnapshot copies the old panel's snapshot to path, a new file.
func (j *job) fetchSnapshot(ctx context.Context, c *sftp.Client, remote, path string) error {
	f, err := c.Open(remote)
	if err != nil {
		return fmt.Errorf("the old server's export: %w", err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("the old server's export: %w", err)
	}

	if !fi.Mode().IsRegular() || fi.Size() > MaxSnapshotSize {
		return fmt.Errorf("the old server's snapshot is not a regular file of at most %d bytes", int64(MaxSnapshotSize))
	}

	j.mu.Lock()
	j.r.Size = fi.Size()
	j.mu.Unlock()

	_ = os.Remove(path)

	out, err := openFile(path, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return err
	}
	defer out.Close()

	w := &countingWriter{w: out, report: j.progress}

	n, err := f.WriteTo(w)
	if err != nil {
		return fmt.Errorf("copy the snapshot: %w", err)
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}

	if n > MaxSnapshotSize {
		return fmt.Errorf("the snapshot grew past %d bytes", int64(MaxSnapshotSize))
	}

	j.progress(n)

	return out.Sync()
}

type countingWriter struct {
	w      io.Writer
	n      int64
	report func(int64)
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if c.n+int64(len(p)) > MaxSnapshotSize {
		return 0, fmt.Errorf("the snapshot grew past %d bytes", int64(MaxSnapshotSize))
	}

	n, err := c.w.Write(p)
	c.n += int64(n)
	c.report(c.n)

	return n, err
}

// dial opens the SSH connection and the SFTP session on it.
func dial(ctx context.Context, src *cpsource.Source) (*sftp.Client, io.Closer, error) {
	conn, err := src.Dial(ctx)
	if err != nil {
		return nil, nil, err
	}

	c, err := sftp.NewClient(conn, sftp.UseFstat(true))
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

func ensureDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("instancemig: %w", err)
	}

	return statefile.CheckDir(dir, owner())
}

func readRecord(dir string) (agentapi.InstanceImport, error) {
	raw, err := statefile.Read(dir, recordName, owner(), maxRecord)

	switch {
	case errors.Is(err, os.ErrNotExist):
		return agentapi.InstanceImport{}, ErrNotFound
	case err != nil:
		return agentapi.InstanceImport{}, err
	}

	var r agentapi.InstanceImport

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&r); err != nil {
		return agentapi.InstanceImport{}, errors.New("instancemig: the import record is damaged")
	}

	return r, nil
}

func writeRecord(dir string, r agentapi.InstanceImport) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}

	return statefile.Write(dir, recordName, append(b, '\n'))
}

// rewrite replaces the record through its open fd.
func rewrite(f *os.File, r agentapi.InstanceImport) error {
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

// openFile opens a file without following a symlink, 0600.
func openFile(path string, flags int) (*os.File, error) {
	fd, err := unix.Open(path, flags|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("instancemig: %s: %w", filepath.Base(path), err)
	}

	return os.NewFile(uintptr(fd), path), nil
}

func lock(path string) (func(), error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("instancemig: lock file: %w", err)
	}

	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)

		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}

		return nil, fmt.Errorf("instancemig: lock: %w", err)
	}

	return func() { _ = unix.Close(fd) }, nil
}

func held(path string) bool {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)

	if err := unix.Flock(fd, unix.LOCK_SH|unix.LOCK_NB); err != nil {
		return errors.Is(err, unix.EWOULDBLOCK)
	}

	_ = unix.Flock(fd, unix.LOCK_UN)

	return false
}
