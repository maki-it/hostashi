// SPDX-License-Identifier: AGPL-3.0-or-later

package cpscan_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cloudpanel/fixture"
	"github.com/maki-it/hostashi/internal/cloudpanel/plan"
	"github.com/maki-it/hostashi/internal/cpscan"
	"github.com/maki-it/hostashi/internal/cpsource"
)

type fakeUnits struct{ started []string }

func (u *fakeUnits) StartScan(_ context.Context, id string) error {
	u.started = append(u.started, id)

	return nil
}

func readySource(t *testing.T) *cpsource.Source {
	t.Helper()

	s := &cpsource.Source{Dir: filepath.Join(t.TempDir(), "cloudpanel")}
	if _, err := s.Set(agentapi.CloudPanelSource{Host: "203.0.113.7", Port: 22}); err != nil {
		t.Fatal(err)
	}

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetHostKey(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))); err != nil {
		t.Fatal(err)
	}

	return s
}

func newAgent(t *testing.T) (*cpscan.Agent, *fakeUnits) {
	t.Helper()

	src := readySource(t)
	u := &fakeUnits{}

	return &cpscan.Agent{Dir: filepath.Join(filepath.Dir(src.Dir), "scans"), Source: src, Units: u}, u
}

// pipeSFTP serves the local file system read-only over an in-process
// SFTP session, like sftp-server -R on the old server.
func pipeSFTP(_ context.Context) (*sftp.Client, io.Closer, error) {
	srvConn, cliConn := net.Pipe()

	srv, err := sftp.NewServer(srvConn, sftp.ReadOnly())
	if err != nil {
		return nil, nil, err
	}

	go func() { _ = srv.Serve() }()

	c, err := sftp.NewClientPipe(cliConn, cliConn)
	if err != nil {
		return nil, nil, err
	}

	return c, closeAll{c, srv}, nil
}

type closeAll []io.Closer

func (cs closeAll) Close() error {
	for _, c := range cs {
		_ = c.Close()
	}

	return nil
}

func needRoot(t *testing.T) {
	t.Helper()

	if os.Geteuid() != 0 {
		t.Skip("the scan job runs as root")
	}
}

func fixtureTree(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "srv")
	if _, err := fixture.Build(dir, time.Now()); err != nil {
		t.Fatal(err)
	}

	return dir
}

func readAll(t *testing.T, a *cpscan.Agent, id string) []byte {
	t.Helper()

	var out []byte

	for i := 0; ; i++ {
		c, err := a.Read(id, int64(len(out)))
		if err != nil {
			t.Fatal(err)
		}

		if len(c.Data) > agentapi.MaxScanChunk {
			t.Fatalf("chunk of %d bytes", len(c.Data))
		}

		out = append(out, c.Data...)

		if c.EOF {
			return out
		}

		if len(c.Data) == 0 || i > 1000 {
			t.Fatal("no progress reading the report")
		}
	}
}

func TestScanLifecycle(t *testing.T) {
	needRoot(t)

	a, units := newAgent(t)

	s, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{})
	if err != nil || s.State != agentapi.ImportQueued || len(units.started) != 1 || units.started[0] != s.ID {
		t.Fatalf("start: %+v %v %v", s, err, units.started)
	}

	if _, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{}); !errors.Is(err, cpscan.ErrBusy) {
		t.Fatalf("second start while queued: %v", err)
	}

	if _, err := a.Read(s.ID, 0); !errors.Is(err, cpscan.ErrNoReport) {
		t.Fatalf("read before done: %v", err)
	}

	dropped := false
	cfg := cpscan.RunConfig{
		Dir: a.Dir, Source: a.Source, Connect: pipeSFTP, Root: fixtureTree(t),
		Drop: func() error { dropped = true; return nil },
	}

	if err := cpscan.RunOnce(t.Context(), cfg, s.ID); err != nil {
		t.Fatal(err)
	}

	if !dropped {
		t.Fatal("the job must drop root before scanning")
	}

	got, err := a.Get(s.ID)
	if err != nil || got.State != agentapi.ImportDone || got.Size <= 0 || got.Started.IsZero() || got.Finished.IsZero() {
		t.Fatalf("after run: %+v %v", got, err)
	}

	if got.Progress != nil {
		t.Fatalf("a finished scan has no progress: %+v", got.Progress)
	}

	if _, err := os.Stat(filepath.Join(a.Dir, "scan-"+s.ID+".progress")); err != nil {
		t.Fatalf("the job must have written its progress: %v", err)
	}

	st, err := os.Stat(filepath.Join(a.Dir, cpscan.ReportFile(s.ID)))
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("report file: %v %v", st, err)
	}

	raw := readAll(t, a, s.ID)
	if int64(len(raw)) != got.Size {
		t.Fatalf("read %d bytes, record says %d", len(raw), got.Size)
	}

	rep, err := plan.Parse(bytes.NewReader(raw))
	if err != nil || len(rep.Sites) == 0 {
		t.Fatalf("the report must be a valid upload: %v", err)
	}

	if c, err := a.Read(s.ID, got.Size+10); err != nil || len(c.Data) != 0 || !c.EOF {
		t.Fatalf("read past the end: %+v %v", c, err)
	}

	// Running it again is refused: the scan is no longer queued.
	if err := cpscan.RunOnce(t.Context(), cfg, s.ID); err == nil {
		t.Fatal("a finished scan ran again")
	}

	removed, err := a.Remove(s.ID)
	if err != nil || !removed.Collected {
		t.Fatalf("remove: %+v %v", removed, err)
	}

	if _, err := os.Lstat(filepath.Join(a.Dir, cpscan.ReportFile(s.ID))); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("report still there: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(a.Dir, "scan-"+s.ID+".progress")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("progress still there: %v", err)
	}

	if _, err := a.Read(s.ID, 0); !errors.Is(err, cpscan.ErrNoReport) {
		t.Fatalf("read after remove: %v", err)
	}

	if _, err := a.Remove(s.ID); err != nil {
		t.Fatalf("second remove: %v", err)
	}

	// A new scan can start now.
	if _, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{SkipUsage: true}); err != nil {
		t.Fatalf("next scan: %v", err)
	}
}

func TestScanFailureLeavesNoReport(t *testing.T) {
	needRoot(t)

	a, _ := newAgent(t)

	s, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{})
	if err != nil {
		t.Fatal(err)
	}

	cfg := cpscan.RunConfig{
		Dir: a.Dir, Source: a.Source, Drop: func() error { return nil },
		Connect: func(context.Context) (*sftp.Client, io.Closer, error) {
			return nil, nil, errors.New("connect to 203.0.113.7:22: refused")
		},
	}

	if err := cpscan.RunOnce(t.Context(), cfg, s.ID); !errors.Is(err, cpscan.ErrFailed) {
		t.Fatalf("run: %v", err)
	}

	got, err := a.Get(s.ID)
	if err != nil || got.State != agentapi.ImportFailed || !strings.Contains(got.Error, "refused") || got.Size != 0 {
		t.Fatalf("record: %+v %v", got, err)
	}

	if _, err := a.Read(s.ID, 0); !errors.Is(err, cpscan.ErrNoReport) {
		t.Fatalf("read of a failed scan: %v", err)
	}

	// A failed drop is a failed scan, and nothing is read.
	s2, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{})
	if err != nil {
		t.Fatal(err)
	}

	connected := false
	cfg.Connect = func(ctx context.Context) (*sftp.Client, io.Closer, error) {
		connected = true

		return pipeSFTP(ctx)
	}
	cfg.Drop = func() error { return errors.New("setresuid: not permitted") }

	if err := cpscan.RunOnce(t.Context(), cfg, s2.ID); !errors.Is(err, cpscan.ErrFailed) || !connected {
		t.Fatalf("run with failed drop: %v", err)
	}

	if got, _ := a.Get(s2.ID); got.State != agentapi.ImportFailed || !strings.Contains(got.Error, "setresuid") {
		t.Fatalf("record: %+v", got)
	}
}

func TestList(t *testing.T) {
	needRoot(t)

	a, _ := newAgent(t)

	// Before the first scan the directory may not exist yet.
	all, err := a.List()
	if err != nil || all == nil || len(all) != 0 {
		t.Fatalf("no scans: %#v %v", all, err)
	}

	first, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{})
	if err != nil {
		t.Fatal(err)
	}

	all, err = a.List()
	if err != nil || len(all) != 1 || all[0].ID != first.ID || all[0].State != agentapi.ImportQueued {
		t.Fatalf("one queued scan: %+v %v", all, err)
	}

	// A record that is not the agent's own is left out, as in Get.
	if err := os.WriteFile(filepath.Join(a.Dir, "scan-ffffffffffffffff.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if all, err := a.List(); err != nil || len(all) != 1 {
		t.Fatalf("broken record: %+v %v", all, err)
	}
}

func TestRunningScanProgress(t *testing.T) {
	needRoot(t)

	a, _ := newAgent(t)

	s, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{})
	if err != nil {
		t.Fatal(err)
	}

	// The job holds the lock and has marked the scan running.
	rec := filepath.Join(a.Dir, "scan-"+s.ID+".json")

	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(rec, bytes.Replace(b, []byte(`"queued"`), []byte(`"running"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}

	lk, err := os.OpenFile(filepath.Join(a.Dir, "scan.lock"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Close()

	if err := unix.Flock(int(lk.Fd()), unix.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	prog := filepath.Join(a.Dir, "scan-"+s.ID+".progress")

	// No progress file yet: running, without progress.
	if got, err := a.Get(s.ID); err != nil || got.State != agentapi.ImportRunning || got.Progress != nil {
		t.Fatalf("before the first progress: %+v %v", got, err)
	}

	for _, c := range []struct {
		name, body string
		want       bool
	}{
		{"usage", `{"step":"usage","done":2,"total":5,"item":"shop","bytes":4096,"files":12}` + strings.Repeat(" ", 100), true},
		{"half written", `{"step":"usage","do`, false},
		{"unknown step", `{"step":"rm","done":0,"total":0}`, false},
		{"done beyond total", `{"step":"config","done":9,"total":5}`, false},
		{"unknown field", `{"step":"config","done":1,"total":5,"x":1}`, false},
	} {
		if err := os.WriteFile(prog, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}

		got, err := a.Get(s.ID)
		if err != nil || got.State != agentapi.ImportRunning || (got.Progress != nil) != c.want {
			t.Fatalf("%s: %+v %v", c.name, got, err)
		}

		if c.want && (got.Progress.Item != "shop" || got.Progress.Done != 2 || got.Progress.Files != 12) {
			t.Fatalf("%s: progress %+v", c.name, got.Progress)
		}
	}

	// Others than root must not be able to plant progress.
	if err := os.WriteFile(prog, []byte(`{"step":"config","done":1,"total":5}`), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.Chown(prog, 65534, 65534); err != nil {
		t.Fatal(err)
	}

	if got, _ := a.Get(s.ID); got.Progress != nil {
		t.Fatalf("progress file of another owner was read: %+v", got.Progress)
	}
}

func TestStaleRunningScan(t *testing.T) {
	needRoot(t)

	a, _ := newAgent(t)

	s, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{})
	if err != nil {
		t.Fatal(err)
	}

	// A job that was killed after it marked the scan running: the record
	// says running, but nobody holds the lock.
	rec := filepath.Join(a.Dir, "scan-"+s.ID+".json")

	b, err := os.ReadFile(rec)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(rec, bytes.Replace(b, []byte(`"queued"`), []byte(`"running"`), 1), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := a.Get(s.ID)
	if err != nil || got.State != agentapi.ImportFailed || !strings.Contains(got.Error, "hostashi-cpscan@"+s.ID) {
		t.Fatalf("stale scan: %+v %v", got, err)
	}

	// The list settles a killed scan the same way, so that the import
	// page does not wait for it after a reload.
	all, err := a.List()
	if err != nil || len(all) != 1 || all[0].State != agentapi.ImportFailed {
		t.Fatalf("list of a stale scan: %+v %v", all, err)
	}

	if _, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{}); err != nil {
		t.Fatalf("a killed scan must not block the next: %v", err)
	}
}

func TestRefuses(t *testing.T) {
	needRoot(t)

	src := &cpsource.Source{Dir: filepath.Join(t.TempDir(), "cloudpanel")}
	a := &cpscan.Agent{Dir: filepath.Join(t.TempDir(), "scans"), Source: src, Units: &fakeUnits{}}

	if _, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{}); !errors.Is(err, cpscan.ErrNotReady) {
		t.Fatalf("start without a source: %v", err)
	}

	a, _ = newAgent(t)

	for _, id := range []string{"", "x", "../../etc/passwd", "0123456789ABCDEF"} {
		if _, err := a.Get(id); !errors.Is(err, cpscan.ErrInvalid) {
			t.Errorf("get %q: %v", id, err)
		}

		if _, err := a.Read(id, 0); !errors.Is(err, cpscan.ErrInvalid) {
			t.Errorf("read %q: %v", id, err)
		}

		if err := cpscan.RunOnce(t.Context(), cpscan.RunConfig{Dir: a.Dir}, id); !errors.Is(err, cpscan.ErrInvalid) {
			t.Errorf("run %q: %v", id, err)
		}
	}

	if _, err := a.Get("0123456789abcdef"); !errors.Is(err, cpscan.ErrNotFound) {
		t.Fatalf("unknown id: %v", err)
	}

	if _, err := a.Read("0123456789abcdef", -1); !errors.Is(err, cpscan.ErrInvalid) {
		t.Fatalf("negative offset: %v", err)
	}
}

func TestReportMustBePrivate(t *testing.T) {
	needRoot(t)

	a, _ := newAgent(t)

	s, err := a.Start(t.Context(), agentapi.CloudPanelScanRequest{SkipUsage: true})
	if err != nil {
		t.Fatal(err)
	}

	cfg := cpscan.RunConfig{Dir: a.Dir, Source: a.Source, Connect: pipeSFTP, Root: fixtureTree(t), Drop: func() error { return nil }}
	if err := cpscan.RunOnce(t.Context(), cfg, s.ID); err != nil {
		t.Fatal(err)
	}

	report := filepath.Join(a.Dir, cpscan.ReportFile(s.ID))

	if err := os.Chmod(report, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Read(s.ID, 0); err == nil {
		t.Fatal("a world-readable report must not be served")
	}

	if err := os.Remove(report); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("/etc/passwd", report); err != nil {
		t.Fatal(err)
	}

	if _, err := a.Read(s.ID, 0); err == nil {
		t.Fatal("a symlinked report must not be served")
	}
}
