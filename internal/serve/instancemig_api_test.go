// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/migratekey"
	"github.com/maki-it/hostashi/internal/store"
)

// localInstanceMigration runs both sides in the test process: the agent's
// packages directly instead of over the socket.
type localInstanceMigration struct {
	keys *migratekey.Keys
	src  *cpsource.Source
	db   instancemig.Source
	dir  string
}

func newLocalInstanceMigration(t *testing.T, db *store.Store) *localInstanceMigration {
	t.Helper()

	base := t.TempDir()

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	hostKey := filepath.Join(base, "ssh_host_ed25519_key.pub")
	if err := os.WriteFile(hostKey, ssh.MarshalAuthorizedKey(pk), 0o644); err != nil {
		t.Fatal(err)
	}

	return &localInstanceMigration{
		keys: &migratekey.Keys{Dir: filepath.Join(base, "migrate"), HostKey: hostKey},
		src:  &cpsource.Source{Dir: filepath.Join(base, "instance-source"), Comment: "hostashi-migrate"},
		db:   db,
		dir:  filepath.Join(base, "instance-export"),
	}
}

func (l *localInstanceMigration) Grant(context.Context) (agentapi.InstanceMigrationGrant, error) {
	return l.keys.Get()
}

func (l *localInstanceMigration) Allow(_ context.Context, req agentapi.InstanceMigrationAllowRequest) (agentapi.InstanceMigrationGrant, error) {
	return l.keys.Allow(req)
}

func (l *localInstanceMigration) Revoke(context.Context) (agentapi.InstanceMigrationGrant, error) {
	return l.keys.Revoke()
}

func (l *localInstanceMigration) rpc() RPCInstanceMigration {
	return RPCInstanceMigration{DB: l.db, Dir: l.dir, Version: "1.0.0-test"}
}

func (l *localInstanceMigration) Export(ctx context.Context) (instancemig.Manifest, error) {
	return l.rpc().Export(ctx)
}

func (l *localInstanceMigration) RemoveExport() error { return l.rpc().RemoveExport() }

func sourceInfo(in agentapi.CloudPanelSourceInfo, err error) (agentapi.InstanceSourceInfo, error) {
	if err != nil {
		return agentapi.InstanceSourceInfo{}, agentErr(err)
	}

	if in.Source == nil {
		return agentapi.InstanceSourceInfo{}, nil
	}

	code, err := agentapi.EncodeMigrationCode(in.PublicKey)

	return agentapi.InstanceSourceInfo{Host: in.Source.Host, Port: in.Source.Port, Code: code, HostKey: in.HostKey, Ready: in.Ready}, err
}

func (l *localInstanceMigration) Source(context.Context) (agentapi.InstanceSourceInfo, error) {
	return sourceInfo(l.src.Get())
}

func (l *localInstanceMigration) SetSource(_ context.Context, req agentapi.InstanceSourceSetRequest) (agentapi.InstanceSourceInfo, error) {
	return sourceInfo(l.src.Set(agentapi.CloudPanelSource{Host: req.Host, Port: req.Port}))
}

func (l *localInstanceMigration) SetSourceHostKey(_ context.Context, key string) (agentapi.InstanceSourceInfo, error) {
	return sourceInfo(l.src.SetHostKey(key))
}

func (l *localInstanceMigration) DeleteSource(context.Context) (agentapi.InstanceSourceInfo, error) {
	return sourceInfo(l.src.Delete())
}

func TestInstanceMigrationOverHTTP(t *testing.T) {
	e, _ := newFullAPIMux(t)
	c := e.adminCookie(t)

	const (
		grant  = "/api/v1/migrations/instance/grant"
		source = "/api/v1/migrations/instance/source"
	)

	// New server: no source yet; a host key needs an address first.
	if rec := e.do(t, reqOpts{method: "GET", path: source, cookie: c}); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"ready":false}` {
		t.Fatalf("empty source: %d %s", rec.Code, rec.Body)
	}

	for _, body := range []string{`{"host":"bad host","port":22}`, `{"host":"203.0.113.7"}`} {
		if rec := e.do(t, reqOpts{method: "PUT", path: source, cookie: c, body: body}); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	rec := e.do(t, reqOpts{method: "PUT", path: source, cookie: c, body: `{"host":"203.0.113.7","port":22}`})

	var src agentapi.InstanceSourceInfo
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &src) != nil || src.Ready || !strings.HasPrefix(src.Code, agentapi.MigrationCodePrefix) {
		t.Fatalf("set source: %d %s", rec.Code, rec.Body)
	}

	if strings.Contains(rec.Body.String(), "PRIVATE") {
		t.Fatalf("private key in response: %s", rec.Body)
	}

	// Old server: refused codes and addresses write nothing.
	for _, body := range []string{
		`{"code":"ssh-ed25519 AAAA","from":"198.51.100.4"}`,
		`{"code":"` + src.Code + `","from":"198.51.100.0/24"}`,
		`{"code":"` + src.Code + `","from":"198.51.100.4","days":60}`,
	} {
		if rec := e.do(t, reqOpts{method: "PUT", path: grant, cookie: c, body: body}); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "GET", path: grant, cookie: c}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"active":true`) {
		t.Fatalf("grant after refusals: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: grant, cookie: c, body: `{"code":"  ` + src.Code + `\n","from":"198.51.100.4","days":3}`})

	var g instanceGrantJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &g) != nil {
		t.Fatalf("allow: %d %s", rec.Code, rec.Body)
	}

	if !g.Active || g.From != "198.51.100.4" || g.HostKey == "" || g.Export == nil || g.Export.Version != "1.0.0-test" ||
		g.Expires.Sub(time.Now()) < 71*time.Hour {
		t.Fatalf("grant %+v", g)
	}

	// New server: paste the host key from the grant.
	if rec := e.do(t, reqOpts{method: "PUT", path: source + "/hostkey", cookie: c, body: `{"key":"nonsense"}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad host key: %d %s", rec.Code, rec.Body)
	}

	body, err := json.Marshal(hostKeyRequest{Key: g.HostKey})
	if err != nil {
		t.Fatal(err)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: source + "/hostkey", cookie: c, body: string(body)})
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &src) != nil || !src.Ready || !strings.HasPrefix(src.HostKey, "SHA256:") {
		t.Fatalf("host key: %d %s", rec.Code, rec.Body)
	}

	// Revoke removes the key and the export; delete forgets the source.
	if rec := e.do(t, reqOpts{method: "DELETE", path: grant, cookie: c}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"active":true`) {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: source, cookie: c}); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"ready":false}` {
		t.Fatalf("delete source: %d %s", rec.Code, rec.Body)
	}

	entries, _, err := e.st.AuditEntries(context.Background(), store.AuditFilter{Action: "instance"}, 0, 50)
	if err != nil {
		t.Fatal(err)
	}

	want := map[string]bool{
		"instance.source.set": false, "instance.migration.allow": false, "instance.source.hostkey": false,
		"instance.migration.revoke": false, "instance.source.delete": false,
	}

	for _, en := range entries {
		if _, ok := want[en.Action]; ok {
			want[en.Action] = true
		}
	}

	for a, seen := range want {
		if !seen {
			t.Errorf("no audit entry %s", a)
		}
	}
}

func TestRPCInstanceMigrationExportFiles(t *testing.T) {
	ctx := context.Background()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "hostashi.db"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = st.Close() }()

	m := RPCInstanceMigration{DB: st, Dir: filepath.Join(t.TempDir(), "instance-export"), Version: "1.0.0"}

	if _, err := m.Export(ctx); err != nil {
		t.Fatal(err)
	}

	fi, err := os.Lstat(m.Dir)
	if err != nil || fi.Mode() != os.ModeDir|0o700 {
		t.Fatalf("dir %v %v", fi.Mode(), err)
	}

	for _, name := range []string{instancemig.SnapshotFile, instancemig.ManifestFile} {
		if _, err := os.Lstat(filepath.Join(m.Dir, name)); err != nil {
			t.Fatal(err)
		}
	}

	if err := m.RemoveExport(); err != nil {
		t.Fatal(err)
	}

	if err := m.RemoveExport(); err != nil {
		t.Fatalf("second remove: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(m.Dir, instancemig.ManifestFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("manifest still there: %v", err)
	}
}
