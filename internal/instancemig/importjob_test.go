// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/store"
)

const panelUID = 65534 // stands for the panel user in tests

type fakeUnits struct{ started int }

func (u *fakeUnits) StartInstanceImport(context.Context) error {
	u.started++

	return nil
}

func needRoot(t *testing.T) {
	t.Helper()

	if os.Geteuid() != 0 {
		t.Skip("the import job runs as root")
	}
}

func readySource(t *testing.T) *cpsource.Source {
	t.Helper()

	s := &cpsource.Source{Dir: filepath.Join(t.TempDir(), "instance-source"), Comment: "hostashi-migrate"}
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

// pipeSFTP serves the local file system read-only, like sftp-server -R.
func pipeSFTP(context.Context) (*sftp.Client, io.Closer, error) {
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

	return c, closers{c, srv}, nil
}

// keyFile writes a 32-byte key, 0400, owned by uid.
func keyFile(t *testing.T, path string, uid int) []byte {
	t.Helper()

	key := make([]byte, 32)
	_, _ = rand.Read(key)

	if err := os.WriteFile(path, key, 0o400); err != nil {
		t.Fatal(err)
	}

	if err := os.Chown(path, uid, uid); err != nil {
		t.Fatal(err)
	}

	return key
}

type importEnv struct {
	agent   *ImportAgent
	units   *fakeUnits
	cfg     ImportConfig
	oldKey  *secrets.Box
	newKey  *secrets.Box
	userID  int64
	dropped []int
}

// newImportEnv builds an old panel with a TOTP seed, exports it as the
// old server would, and a new server whose import directory belongs to
// the panel user.
func newImportEnv(t *testing.T) *importEnv {
	t.Helper()

	ctx := t.Context()
	root := t.TempDir()

	// The old server.
	oldDir := filepath.Join(root, "old")
	exp := filepath.Join(oldDir, "export")

	if err := os.MkdirAll(exp, 0o700); err != nil {
		t.Fatal(err)
	}

	oldRaw := keyFile(t, filepath.Join(oldDir, "secret.key"), 0)

	oldBox, err := secrets.New(oldRaw)
	if err != nil {
		t.Fatal(err)
	}

	st, err := store.Open(ctx, filepath.Join(oldDir, "hostashi.db"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = st.Close() }()

	u, err := st.CreateFirstUser(ctx, "kim", "hash")
	if err != nil {
		t.Fatal(err)
	}

	seed, _ := oldBox.Seal([]byte("seed"), secrets.TOTPContext(u.ID))
	if err := st.SetPendingTOTP(ctx, u.ID, seed); err != nil {
		t.Fatal(err)
	}

	if _, err := Prepare(ctx, st, exp, "1.0.0", map[string]string{"default": "/home"}, now); err != nil {
		t.Fatal(err)
	}

	schema, _ := st.SchemaVersion(ctx)

	// The new server.
	newDir := filepath.Join(root, "new")
	out := filepath.Join(newDir, "instance-import")

	if err := os.MkdirAll(out, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Chown(out, panelUID, panelUID); err != nil {
		t.Fatal(err)
	}

	newRaw := keyFile(t, filepath.Join(newDir, "secret.key"), panelUID)

	newBox, err := secrets.New(newRaw)
	if err != nil {
		t.Fatal(err)
	}

	src := readySource(t)
	units := &fakeUnits{}
	e := &importEnv{
		agent: &ImportAgent{Dir: filepath.Join(newDir, "agent"), Source: src, Units: units},
		units: units, oldKey: oldBox, newKey: newBox, userID: u.ID,
	}

	e.cfg = ImportConfig{
		Dir: e.agent.Dir, Out: out, KeyPath: filepath.Join(newDir, "secret.key"), Source: src,
		Version: "1.0.0", Schema: schema, Connect: pipeSFTP,
		Drop: func(uid, gid int) error {
			e.dropped = []int{uid, gid}

			return nil
		},
		RemoteExportDir: exp, RemoteKey: filepath.Join(oldDir, "secret.key"), RemoteCerts: filepath.Join(oldDir, "tls"),
		RemoteBackup: filepath.Join(oldDir, "backup"),
	}

	return e
}

func (e *importEnv) start(t *testing.T) {
	t.Helper()

	r, err := e.agent.Start(t.Context())
	if err != nil || r.State != agentapi.ImportQueued {
		t.Fatalf("start: %+v %v", r, err)
	}
}

func TestRunImport(t *testing.T) {
	needRoot(t)

	ctx := t.Context()
	e := newImportEnv(t)

	if _, err := e.agent.Get(); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get before start: %v", err)
	}

	e.start(t)

	if _, err := e.agent.Start(ctx); !errors.Is(err, ErrBusy) {
		t.Fatalf("second start while queued: %v", err)
	}

	k, c := pair(t, "shop.example.com", time.Now().Add(time.Hour))
	writeOld(t, e.cfg.RemoteCerts, "shop", map[string][]byte{pairKey: k, pairCert: c})
	writeOld(t, filepath.Dir(e.cfg.RemoteBackup), "backup", map[string][]byte{"settings.json": []byte("{}"), "password": []byte("pw\n")})

	if err := RunImport(ctx, e.cfg); err != nil {
		t.Fatal(err)
	}

	fi, err := os.Stat(filepath.Join(e.cfg.Dir, certsDir, "shop", pairKey))
	if err != nil {
		t.Fatal(err)
	}

	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || st.Uid != 0 {
		t.Fatalf("certificate key not root's: %v", fi.Sys())
	}

	if len(e.dropped) != 2 || e.dropped[0] != panelUID || e.dropped[1] != panelUID {
		t.Fatalf("dropped to %v", e.dropped)
	}

	r, err := e.agent.Get()
	if err != nil {
		t.Fatal(err)
	}

	if r.State != agentapi.ImportDone || r.Step != agentapi.InstanceStepSeal || r.Sealed != 1 || r.Bytes == 0 || r.Bytes != r.Size || r.Error != "" || r.Certs != 1 || !r.Backup {
		t.Fatalf("record %+v", r)
	}

	if _, err := os.Stat(filepath.Join(e.cfg.Out, SnapshotFile+".tmp")); !os.IsNotExist(err) {
		t.Fatalf("tmp left: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(e.cfg.Out, ManifestFile))
	if err != nil {
		t.Fatal(err)
	}

	if m, err := ParseManifest(raw); err != nil || m.Version != "1.0.0" {
		t.Fatalf("manifest %+v %v", m, err)
	}

	// The panel imports the prepared snapshot; the seed opens with this
	// server's key only.
	target, err := store.Open(ctx, filepath.Join(t.TempDir(), "hostashi.db"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = target.Close() }()

	if err := target.ImportInstance(ctx, filepath.Join(e.cfg.Out, SnapshotFile)); err != nil {
		t.Fatal(err)
	}

	u, err := target.UserByID(ctx, e.userID)
	if err != nil {
		t.Fatal(err)
	}

	if got, err := e.newKey.Open(u.TOTPSecret, secrets.TOTPContext(e.userID)); err != nil || string(got) != "seed" {
		t.Fatalf("seed %q %v", got, err)
	}

	// A finished run can be followed by a new one.
	e.start(t)

	if e.units.started != 2 {
		t.Fatalf("started %d", e.units.started)
	}
}

func TestRunImportFailures(t *testing.T) {
	needRoot(t)

	for name, tc := range map[string]struct {
		change func(*testing.T, *importEnv)
		step   string
		want   string
	}{
		"connect refused": {
			change: func(_ *testing.T, e *importEnv) {
				e.cfg.Connect = func(context.Context) (*sftp.Client, io.Closer, error) {
					return nil, nil, errors.New("connect to 203.0.113.7:22: refused")
				}
			},
			step: agentapi.InstanceStepConnect, want: "refused",
		},
		"other release": {
			change: func(_ *testing.T, e *importEnv) { e.cfg.Version = "1.1.0" },
			step:   agentapi.InstanceStepManifest, want: "update both to the same release",
		},
		"short key": {
			change: func(t *testing.T, e *importEnv) {
				if err := os.WriteFile(e.cfg.RemoteKey, []byte("short"), 0o400); err != nil {
					t.Fatal(err)
				}
			},
			step: agentapi.InstanceStepKey, want: "5 bytes",
		},
		"no export": {
			change: func(t *testing.T, e *importEnv) {
				if err := os.Remove(filepath.Join(e.cfg.RemoteExportDir, ManifestFile)); err != nil {
					t.Fatal(err)
				}
			},
			step: agentapi.InstanceStepManifest, want: "migration code",
		},
		"wrong old key": {
			change: func(t *testing.T, e *importEnv) { keyFile(t, e.cfg.RemoteKey, 0) },
			step:   agentapi.InstanceStepSeal, want: "seal the old server's secrets again",
		},
		"import directory of another user": {
			change: func(t *testing.T, e *importEnv) {
				if err := os.Chown(e.cfg.Out, 0, 0); err != nil {
					t.Fatal(err)
				}
			},
			step: agentapi.InstanceStepBackup, want: "import directory",
		},
		"key of root": {
			change: func(t *testing.T, e *importEnv) {
				if err := os.Chown(e.cfg.KeyPath, 0, 0); err != nil {
					t.Fatal(err)
				}
			},
			want: "panel user",
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newImportEnv(t)
			tc.change(t, e)
			e.start(t)

			if err := RunImport(t.Context(), e.cfg); !errors.Is(err, ErrFailed) {
				t.Fatalf("run: %v", err)
			}

			r, err := e.agent.Get()
			if err != nil {
				t.Fatal(err)
			}

			if r.State != agentapi.ImportFailed || r.Step != tc.step || !strings.Contains(r.Error, tc.want) || r.Finished.IsZero() {
				t.Fatalf("record %+v", r)
			}

			for _, f := range []string{SnapshotFile, SnapshotFile + ".tmp", ManifestFile} {
				if _, err := os.Stat(filepath.Join(e.cfg.Out, f)); !os.IsNotExist(err) {
					t.Errorf("%s left after a failure: %v", f, err)
				}
			}
		})
	}
}

func TestImportAgentStartAndStale(t *testing.T) {
	needRoot(t)

	e := newImportEnv(t)

	notReady := &ImportAgent{Dir: e.agent.Dir, Source: &cpsource.Source{Dir: filepath.Join(t.TempDir(), "none")}, Units: e.units}
	if _, err := notReady.Start(t.Context()); !errors.Is(err, ErrNotReady) {
		t.Fatalf("not ready: %v", err)
	}

	// A queued run that no job took for a minute is shown as failed, and a
	// new run may start.
	if err := ensureDir(e.agent.Dir); err != nil {
		t.Fatal(err)
	}

	if err := writeRecord(e.agent.Dir, agentapi.InstanceImport{State: agentapi.ImportQueued, Created: time.Now().Add(-2 * time.Minute)}); err != nil {
		t.Fatal(err)
	}

	if r, err := e.agent.Get(); err != nil || r.State != agentapi.ImportFailed || !strings.Contains(r.Error, "journalctl") {
		t.Fatalf("stale queued: %+v %v", r, err)
	}

	e.start(t)

	// A running record without the job's lock is a job that died.
	if err := writeRecord(e.agent.Dir, agentapi.InstanceImport{State: agentapi.ImportRunning, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}

	if r, err := e.agent.Get(); err != nil || r.State != agentapi.ImportFailed {
		t.Fatalf("stale running: %+v %v", r, err)
	}

	// The job refuses a run that is not queued.
	if err := RunImport(t.Context(), e.cfg); err == nil || errors.Is(err, ErrFailed) {
		t.Fatalf("run without a queued record: %v", err)
	}
}
