// SPDX-License-Identifier: AGPL-3.0-or-later

// Package cpscan lets the panel scan the old CloudPanel server itself
// (ADR-0026 Addendum 1). The agent records a scan and starts
// hostashi-cpscan@<id>.service; that job reads the SSH key as root, opens
// the read-only SFTP session to the old server, drops to an unprivileged
// user and only then reads and parses the old server's files. The full
// report stays root-only in the agent's state directory until the panel
// has read it in chunks and removed it.
package cpscan

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/statefile"
)

// Scan is one scan as the agent and the job see it.
type Scan = agentapi.CloudPanelScan

// Units starts the scan job. resticctl.Units implements it.
type Units interface {
	StartScan(ctx context.Context, id string) error
}

// Errors.
var (
	ErrInvalid  = errors.New("cpscan: invalid request")
	ErrNotReady = errors.New("cpscan: the old server is not set up")
	ErrBusy     = errors.New("cpscan: a scan is in progress")
	ErrNotFound = errors.New("cpscan: no such scan")
	ErrNoReport = errors.New("cpscan: the scan has no report (not done, failed or already collected)")
)

const (
	lockFile  = "scan.lock"
	keepScans = 10
	maxRecord = 16 << 10
	// staleQueued: a queued scan whose job never took the lock no longer
	// counts as starting after this.
	staleQueued = time.Minute
)

var scanFileRe = regexp.MustCompile(`^scan-([0-9a-f]{16})\.json$`)

func recordFile(id string) string { return "scan-" + id + ".json" }

func progressFile(id string) string { return "scan-" + id + ".progress" }

// maxProgressItem bounds the site user shown with the progress.
const maxProgressItem = 64

// ReportFile is the name of a scan's full report in the scans directory.
func ReportFile(id string) string { return "scan-" + id + ".report" }

func owner() uint32 { return uint32(os.Geteuid()) } //nolint:gosec // uids fit in uint32

// Agent is the agent's side: it records a scan, starts the job, and hands
// the report to the panel.
type Agent struct {
	Dir    string // scan records and reports, root-owned 0700 (StateDir/cloudpanel/scans)
	Source *cpsource.Source
	Units  Units

	mu sync.Mutex
}

// Start records a scan and starts its job. Only one scan runs at a time.
func (a *Agent) Start(ctx context.Context, req agentapi.CloudPanelScanRequest) (Scan, error) {
	if err := req.Validate(); err != nil {
		return Scan{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	info, err := a.Source.Get()
	if err != nil {
		return Scan{}, err
	}

	if !info.Ready {
		return Scan{}, ErrNotReady
	}

	if err := ensureDir(a.Dir); err != nil {
		return Scan{}, err
	}

	all, err := a.scans()
	if err != nil {
		return Scan{}, err
	}

	if held(filepath.Join(a.Dir, lockFile)) {
		return Scan{}, ErrBusy
	}

	// A running scan holds the lock (checked above); a record that still
	// says running belongs to a job that was killed.
	for _, r := range all {
		if r.State == agentapi.ImportQueued && time.Since(r.Created) < staleQueued {
			return Scan{}, ErrBusy
		}
	}

	a.prune(all)

	id := make([]byte, 8)
	_, _ = rand.Read(id)

	r := Scan{ID: hex.EncodeToString(id), State: agentapi.ImportQueued, Created: time.Now().UTC(), SkipUsage: req.SkipUsage}

	if err := writeRecord(a.Dir, r); err != nil {
		return Scan{}, err
	}

	if err := a.Units.StartScan(ctx, r.ID); err != nil {
		return Scan{}, err
	}

	return r, nil
}

// Get returns one scan.
func (a *Agent) Get(id string) (Scan, error) {
	if err := (agentapi.CloudPanelScanGetRequest{ID: id}).Validate(); err != nil {
		return Scan{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	r, err := readRecord(a.Dir, id, owner())
	if err != nil {
		return Scan{}, err
	}

	return a.settle(r), nil
}

// List returns the recorded scans, newest first, so that the panel finds
// a scan that is still running after the page was reloaded.
func (a *Agent) List() ([]Scan, error) {
	all, err := a.scans()
	if errors.Is(err, os.ErrNotExist) {
		return []Scan{}, nil
	}

	if err != nil {
		return nil, err
	}

	out := make([]Scan, 0, len(all))
	for _, r := range all {
		out = append(out, a.settle(r))
	}

	return out, nil
}

// settle shows a scan whose job is gone without a result as failed: a
// running record without the lock, or a queued one the job never took.
func (a *Agent) settle(r Scan) Scan {
	if r.State == agentapi.ImportRunning {
		r.Progress = readProgress(a.Dir, r.ID)
	}

	stale := (r.State == agentapi.ImportRunning && !held(filepath.Join(a.Dir, lockFile))) ||
		(r.State == agentapi.ImportQueued && time.Since(r.Created) >= staleQueued)
	if stale {
		r.Progress = nil
		r.State, r.Error = agentapi.ImportFailed, "the scan job ended without a result, see journalctl -u hostashi-cpscan@"+r.ID
	}

	return r
}

// Read returns up to agentapi.MaxScanChunk bytes of a finished scan's
// report from off.
func (a *Agent) Read(id string, off int64) (agentapi.CloudPanelScanChunk, error) {
	if err := (agentapi.CloudPanelScanReadRequest{ID: id, Offset: off}).Validate(); err != nil {
		return agentapi.CloudPanelScanChunk{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	r, err := readRecord(a.Dir, id, owner())
	if err != nil {
		return agentapi.CloudPanelScanChunk{}, err
	}

	if r.State != agentapi.ImportDone || r.Collected {
		return agentapi.CloudPanelScanChunk{}, ErrNoReport
	}

	f, err := openReport(a.Dir, id)
	if err != nil {
		return agentapi.CloudPanelScanChunk{}, err
	}
	defer f.Close()

	buf := make([]byte, agentapi.MaxScanChunk)

	n, err := f.ReadAt(buf, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return agentapi.CloudPanelScanChunk{}, fmt.Errorf("cpscan: report: %w", err)
	}

	st, err := f.Stat()
	if err != nil {
		return agentapi.CloudPanelScanChunk{}, fmt.Errorf("cpscan: report: %w", err)
	}

	return agentapi.CloudPanelScanChunk{Data: buf[:n], EOF: off+int64(n) >= st.Size()}, nil
}

// Remove deletes the report of a scan once the panel has stored it; the
// record stays, marked collected. Removing twice is not an error.
func (a *Agent) Remove(id string) (Scan, error) {
	if err := (agentapi.CloudPanelScanGetRequest{ID: id}).Validate(); err != nil {
		return Scan{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	r, err := readRecord(a.Dir, id, owner())
	if err != nil {
		return Scan{}, err
	}

	if r = a.settle(r); r.State == agentapi.ImportQueued || r.State == agentapi.ImportRunning {
		return Scan{}, ErrBusy
	}

	_ = os.Remove(filepath.Join(a.Dir, progressFile(id)))

	if err := os.Remove(filepath.Join(a.Dir, ReportFile(id))); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Scan{}, fmt.Errorf("cpscan: %w", err)
	}

	if r.State == agentapi.ImportDone && !r.Collected {
		r.Collected = true
		if err := writeRecord(a.Dir, r); err != nil {
			return Scan{}, err
		}
	}

	return r, nil
}

// openReport opens the root-only report without following a symlink.
func openReport(dir, id string) (*os.File, error) {
	fd, err := unix.Open(filepath.Join(dir, ReportFile(id)), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil, ErrNoReport
		}

		return nil, fmt.Errorf("cpscan: report: %w", err)
	}

	f := os.NewFile(uintptr(fd), ReportFile(id))

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != owner() || st.Mode&0o077 != 0 {
		_ = f.Close()

		return nil, errors.New("cpscan: the report file is not a private regular file")
	}

	return f, nil
}

func ensureDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("cpscan: %w", err)
	}

	return statefile.CheckDir(dir, owner())
}

// scans reads every record, newest first.
func (a *Agent) scans() ([]Scan, error) {
	entries, err := os.ReadDir(a.Dir)
	if err != nil {
		return nil, fmt.Errorf("cpscan: %w", err)
	}

	var out []Scan

	for _, e := range entries {
		m := scanFileRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}

		r, err := readRecord(a.Dir, m[1], owner())
		if err != nil {
			continue
		}

		out = append(out, r)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })

	return out, nil
}

// prune removes the records and reports beyond keepScans, and every
// report older than a day that the panel never collected: it can hold
// passwords. Errors only leave files behind.
func (a *Agent) prune(all []Scan) {
	for i, r := range all {
		if r.State != agentapi.ImportQueued && r.State != agentapi.ImportRunning {
			_ = os.Remove(filepath.Join(a.Dir, progressFile(r.ID)))
		}

		if i >= keepScans-1 {
			_ = os.Remove(filepath.Join(a.Dir, recordFile(r.ID)))
			_ = os.Remove(filepath.Join(a.Dir, ReportFile(r.ID)))

			continue
		}

		if time.Since(r.Created) > 24*time.Hour {
			_ = os.Remove(filepath.Join(a.Dir, ReportFile(r.ID)))
		}
	}
}

// readProgress reads what the job last wrote about a running scan. It is
// only shown, so a missing, half-written or odd file gives no progress
// rather than an error.
func readProgress(dir, id string) *agentapi.CloudPanelScanProgress {
	raw, err := statefile.Read(dir, progressFile(id), owner(), progressSize)
	if err != nil {
		return nil
	}

	var p agentapi.CloudPanelScanProgress

	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&p); err != nil {
		return nil
	}

	switch p.Step {
	case agentapi.ScanStepConnect, agentapi.ScanStepConfig, agentapi.ScanStepUsage:
	default:
		return nil
	}

	if p.Done < 0 || p.Total < 0 || p.Done > p.Total || p.Bytes < 0 || p.Files < 0 {
		return nil
	}

	p.Item = clip(p.Item, maxProgressItem)

	return &p
}

// clip keeps at most n bytes of printable ASCII: the item is a user name
// from the old server.
func clip(s string, n int) string {
	b := make([]byte, 0, min(len(s), n))

	for i := 0; i < len(s) && len(b) < n; i++ {
		if c := s[i]; c > ' ' && c < 0x7f {
			b = append(b, c)
		}
	}

	return string(b)
}

func readRecord(dir, id string, ownerUID uint32) (Scan, error) {
	raw, err := statefile.Read(dir, recordFile(id), ownerUID, maxRecord)

	switch {
	case errors.Is(err, os.ErrNotExist):
		return Scan{}, ErrNotFound
	case err != nil:
		return Scan{}, err
	}

	var r Scan

	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&r); err != nil || r.ID != id {
		return Scan{}, fmt.Errorf("cpscan: scan record %s is damaged", id)
	}

	return r, nil
}

func writeRecord(dir string, r Scan) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}

	return statefile.Write(dir, recordFile(r.ID), append(b, '\n'))
}

func lock(path string) (func(), error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("cpscan: lock file: %w", err)
	}

	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)

		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}

		return nil, fmt.Errorf("cpscan: lock: %w", err)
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
