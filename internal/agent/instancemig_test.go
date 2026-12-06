// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/certs"
	"github.com/maki-it/hostashi/internal/cpimport"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/migratekey"
)

func TestInstanceMigrationOps(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))
	dir := filepath.Join(t.TempDir(), "migrate")
	c, _ := startSiteAgentCfg(t, Config{InstanceMigration: &migratekey.Keys{Dir: dir, HostKey: filepath.Join(dir, "none.pub")}})
	ctx := context.Background()

	_, err = agentapi.InstanceMigrationAllow.Call(ctx, c, agentapi.InstanceMigrationAllowRequest{PublicKey: key, From: "203.0.113.0/24"})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	g, err := agentapi.InstanceMigrationAllow.Call(ctx, c, agentapi.InstanceMigrationAllowRequest{PublicKey: key, From: "203.0.113.7"})
	if err != nil || !g.Active || g.Fingerprint != ssh.FingerprintSHA256(pk) {
		t.Fatalf("allow %+v %v", g, err)
	}

	g, err = agentapi.InstanceMigrationGet.Call(ctx, c, agentapi.InstanceMigrationGetRequest{})
	if err != nil || !g.Active || g.From != "203.0.113.7" {
		t.Fatalf("get %+v %v", g, err)
	}

	g, err = agentapi.InstanceMigrationRevoke.Call(ctx, c, agentapi.InstanceMigrationRevokeRequest{})
	if err != nil || g.Active {
		t.Fatalf("revoke %+v %v", g, err)
	}
}

func TestInstanceSourceOps(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "instance-source")
	c, _ := startSiteAgentCfg(t, Config{InstanceSource: &cpsource.Source{Dir: dir, Comment: "hostashi-migrate"}})
	ctx := context.Background()

	got, err := agentapi.InstanceSourceGet.Call(ctx, c, agentapi.InstanceSourceGetRequest{})
	if err != nil || got != (agentapi.InstanceSourceInfo{}) {
		t.Fatalf("empty get %+v %v", got, err)
	}

	_, err = agentapi.InstanceSourceHostKey.Call(ctx, c, agentapi.InstanceSourceHostKeyRequest{Key: "x"})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	info, err := agentapi.InstanceSourceSet.Call(ctx, c, agentapi.InstanceSourceSetRequest{Host: "203.0.113.5", Port: 22})
	if err != nil || info.Host != "203.0.113.5" || info.Ready || info.HostKey != "" {
		t.Fatalf("set %+v %v", info, err)
	}

	key, err := agentapi.DecodeMigrationCode(info.Code)
	if err != nil {
		t.Fatalf("code %q: %v", info.Code, err)
	}

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	hk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	info, err = agentapi.InstanceSourceHostKey.Call(ctx, c, agentapi.InstanceSourceHostKeyRequest{Key: string(ssh.MarshalAuthorizedKey(hk))})
	if err != nil || !info.Ready || info.HostKey != ssh.FingerprintSHA256(hk) {
		t.Fatalf("host key %+v %v", info, err)
	}

	// Another port of the same host keeps the key but drops the pin.
	info, err = agentapi.InstanceSourceSet.Call(ctx, c, agentapi.InstanceSourceSetRequest{Host: "203.0.113.5", Port: 2222})
	if err != nil || info.Ready {
		t.Fatalf("new port %+v %v", info, err)
	}

	if k2, _ := agentapi.DecodeMigrationCode(info.Code); k2 != key {
		t.Fatal("the key changed with the address")
	}

	info, err = agentapi.InstanceSourceDelete.Call(ctx, c, agentapi.InstanceSourceDeleteRequest{})
	if err != nil || info != (agentapi.InstanceSourceInfo{}) {
		t.Fatalf("delete %+v %v", info, err)
	}
}

type fakeImportUnits struct{ started int }

func (u *fakeImportUnits) StartInstanceImport(context.Context) error {
	u.started++

	return nil
}

func TestInstanceImportOps(t *testing.T) {
	src := &cpsource.Source{Dir: filepath.Join(t.TempDir(), "instance-source"), Comment: "hostashi-migrate"}
	units := &fakeImportUnits{}
	imp := &instancemig.ImportAgent{Dir: filepath.Join(t.TempDir(), "instance-import"), Source: src, Units: units}
	st := &certs.Store{Dir: filepath.Join(t.TempDir(), "tls")}
	c, _ := startSiteAgentCfg(t, Config{InstanceSource: src, InstanceImport: imp, Certs: st})
	ctx := context.Background()

	_, err := agentapi.InstanceImportGet.Call(ctx, c, agentapi.InstanceImportGetRequest{})
	wantCode(t, err, agentrpc.CodeNotFound)

	// Not paired yet.
	_, err = agentapi.InstanceImportStart.Call(ctx, c, agentapi.InstanceImportStartRequest{})
	wantCode(t, err, agentrpc.CodePrecondition)

	if _, err := src.Set(agentapi.CloudPanelSource{Host: "203.0.113.5", Port: 22}); err != nil {
		t.Fatal(err)
	}

	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := src.SetHostKey(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))); err != nil {
		t.Fatal(err)
	}

	r, err := agentapi.InstanceImportStart.Call(ctx, c, agentapi.InstanceImportStartRequest{})
	if err != nil || r.State != agentapi.ImportQueued || units.started != 1 {
		t.Fatalf("start %+v %v (%d)", r, err, units.started)
	}

	_, err = agentapi.InstanceImportStart.Call(ctx, c, agentapi.InstanceImportStartRequest{})
	wantCode(t, err, agentrpc.CodeConflict)

	r, err = agentapi.InstanceImportGet.Call(ctx, c, agentapi.InstanceImportGetRequest{})
	if err != nil || r.State != agentapi.ImportQueued {
		t.Fatalf("get %+v %v", r, err)
	}

	// Nothing fetched yet.
	_, err = agentapi.InstanceCertsAdopt.Call(ctx, c, agentapi.InstanceCertsAdoptRequest{Names: []string{"shop"}})
	wantCode(t, err, agentrpc.CodeNotFound)

	_, err = agentapi.InstanceCertsAdopt.Call(ctx, c, agentapi.InstanceCertsAdoptRequest{Names: []string{"../shop"}})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	_, err = agentapi.InstanceCertsAdopt.Call(ctx, c, agentapi.InstanceCertsAdoptRequest{Names: []string{"shop", "shop"}})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	chain, key := selfSigned(t, "shop.example.com")
	pair := filepath.Join(imp.Dir, "tls", "shop")

	if err := os.MkdirAll(pair, 0o700); err != nil {
		t.Fatal(err)
	}

	for f, b := range map[string]string{"key.pem": key, "cert.pem": chain} {
		if err := os.WriteFile(filepath.Join(pair, f), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := agentapi.InstanceCertsAdopt.Call(ctx, c, agentapi.InstanceCertsAdoptRequest{Names: []string{"shop", agentapi.PanelCert}})
	if err != nil || len(got.Certs) != 2 || got.Certs[0].Error != "" || got.Certs[0].Missing || got.Certs[0].NotAfter.IsZero() || !got.Certs[1].Missing {
		t.Fatalf("adopt %+v %v", got, err)
	}

	if ok, err := st.Covers("shop", []string{"shop.example.com"}); err != nil || !ok {
		t.Fatalf("not live: %v %v", ok, err)
	}
}

type fakeFilesUnits struct{ started []string }

func (u *fakeFilesUnits) Reload(context.Context) error { return nil }

func (u *fakeFilesUnits) StartImport(_ context.Context, id string) error {
	u.started = append(u.started, id)

	return nil
}

func TestInstanceFilesOps(t *testing.T) {
	src := &cpsource.Source{Dir: filepath.Join(t.TempDir(), "instance-source"), Comment: "hostashi-migrate"}
	imp := &cpimport.Agent{Dir: filepath.Join(t.TempDir(), "instance-files"), UnitDir: t.TempDir(), Source: src, Units: &fakeFilesUnits{}, Unit: "hostashi-instance-files@"}
	c, _ := startSiteAgentCfg(t, Config{InstanceSource: src, InstanceFiles: imp, DB: newDBManager(t, &recordingDB{})})
	ctx := context.Background()

	got, err := agentapi.InstanceFilesList.Call(ctx, c, agentapi.InstanceFilesListRequest{})
	if err != nil || len(got.Copies) != 0 {
		t.Fatalf("empty list %+v %v", got, err)
	}

	for _, req := range []agentapi.InstanceFilesRequest{
		{Site: "../shop", Home: "/home/shop"},
		{Site: "shop", Home: "home/shop"},
		{Site: "shop", Home: ""},
	} {
		_, err = agentapi.InstanceFilesStart.Call(ctx, c, req)
		wantCode(t, err, agentrpc.CodeInvalidArgument)
	}

	// The home must end in the site's name.
	_, err = agentapi.InstanceFilesStart.Call(ctx, c, agentapi.InstanceFilesRequest{Site: "shop", Home: "/home/other"})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	// Not paired yet.
	_, err = agentapi.InstanceFilesStart.Call(ctx, c, agentapi.InstanceFilesRequest{Site: "shop", Home: "/home/shop"})
	wantCode(t, err, agentrpc.CodePrecondition)

	// No copy read any database users yet.
	_, err = agentapi.InstanceDBAdopt.Call(ctx, c, agentapi.InstanceDBAdoptRequest{Site: "shop"})
	wantCode(t, err, agentrpc.CodeNotFound)

	_, err = agentapi.InstanceDBAdopt.Call(ctx, c, agentapi.InstanceDBAdoptRequest{Site: "../shop"})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	// A user whose database is not copied.
	_, err = agentapi.InstanceFilesStart.Call(ctx, c, agentapi.InstanceFilesRequest{
		Site: "shop", Home: "/home/shop", Users: []agentapi.InstanceDBUser{{User: "shop_wp", Database: "shop_db"}},
	})
	wantCode(t, err, agentrpc.CodeInvalidArgument)
}

func TestInstanceBackupAdopt(t *testing.T) {
	src := &cpsource.Source{Dir: filepath.Join(t.TempDir(), "instance-source"), Comment: "hostashi-migrate"}
	imp := &instancemig.ImportAgent{Dir: filepath.Join(t.TempDir(), "instance-import"), Source: src, Units: &fakeImportUnits{}}
	base := t.TempDir()
	b := &backup.Agent{ConfigDir: filepath.Join(base, "config"), StatusDir: base, DropIn: filepath.Join(base, "timer.d", "window.conf")}
	c, _ := startSiteAgentCfg(t, Config{InstanceSource: src, InstanceImport: imp, Backup: b})
	ctx := context.Background()

	_, err := agentapi.InstanceBackupAdopt.Call(ctx, c, agentapi.InstanceBackupAdoptRequest{})
	wantCode(t, err, agentrpc.CodeNotFound)

	// Fetched: settings without a target, so nothing runs yet.
	dir := filepath.Join(imp.Dir, "backup")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := backup.WriteSettings(dir, backup.DefaultSettings()); err != nil {
		t.Fatal(err)
	}

	info, err := agentapi.InstanceBackupAdopt.Call(ctx, c, agentapi.InstanceBackupAdoptRequest{})
	if err != nil || info.Ready {
		t.Fatalf("adopt %+v %v", info, err)
	}

	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("fetched files kept: %v", err)
	}
}
