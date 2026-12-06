// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/migratekey"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/store"
)

// localInstanceMigration runs both sides in the test process: the agent's
// packages directly instead of over the socket.
type localInstanceMigration struct {
	keys   *migratekey.Keys
	src    *cpsource.Source
	db     *store.Store
	dir    string
	imp    string
	jobs   *fakeImportJobs
	certs  *fakeInstanceCerts
	sites  *fakeInstanceSites
	files  *fakeInstanceFiles
	runner *InstanceRunner

	backupsStopped int
}

// fakeInstanceSites stands for building the imported sites.
type fakeInstanceSites struct {
	mu      sync.Mutex
	runs    int
	err     error
	crons   int
	cronErr error
}

func (f *fakeInstanceSites) SyncCron(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.crons++

	return f.cronErr
}

func (f *fakeInstanceSites) MaterializeImported(_ context.Context, progress hosting.MaterializeProgress) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.runs++

	progress(1, 1, "shop")

	return f.err
}

// fakeInstanceCerts stands for the imported panel's certificate state.
type fakeInstanceCerts struct {
	names  []string
	forgot []string
}

func (f *fakeInstanceCerts) InstanceCertNames(context.Context) ([]string, error) { return f.names, nil }

func (f *fakeInstanceCerts) ForgetCerts(_ context.Context, names []string) error {
	f.forgot = append(f.forgot, names...)

	return nil
}

// fakeImportJobs stands for the agent's import job: the test puts the
// prepared files in place and sets the record.
type fakeImportJobs struct {
	l       *localInstanceMigration
	job     *agentapi.InstanceImport
	started int
	pools   []string
	php     []string
	// adopted answers instance.certs.adopt unless adoptErr is set.
	adopted  []agentapi.InstanceCert
	adoptErr error
	asked    []string
	mu       sync.Mutex
	// The close: how often the backup was adopted, its error, and what
	// was removed.
	backups       int
	backupErr     error
	dumpsRemoved  []string
	sourceDeleted bool
}

// AdoptCerts answers once, like the agent, which removes what it took.
func (f *fakeImportJobs) AdoptCerts(_ context.Context, names []string) (agentapi.InstanceCertsAdopted, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.adoptErr != nil {
		return agentapi.InstanceCertsAdopted{}, f.adoptErr
	}

	if f.asked != nil {
		return agentapi.InstanceCertsAdopted{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no certificates fetched from the old server wait"}
	}

	f.asked = names

	return agentapi.InstanceCertsAdopted{Certs: f.adopted}, nil
}

func (f *fakeImportJobs) StartImport(context.Context) (agentapi.InstanceImport, error) {
	f.started++
	f.job = &agentapi.InstanceImport{State: agentapi.ImportQueued, Created: time.Now().UTC()}

	return *f.job, nil
}

func (f *fakeImportJobs) ImportJob(context.Context) (agentapi.InstanceImport, error) {
	if f.job == nil {
		return agentapi.InstanceImport{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no import has run yet"}
	}

	return *f.job, nil
}

func (f *fakeImportJobs) Source(ctx context.Context) (agentapi.InstanceSourceInfo, error) {
	return f.l.Source(ctx)
}

func (f *fakeImportJobs) Offers(context.Context) ([]string, []string, error) {
	return f.pools, f.php, nil
}

func (f *fakeImportJobs) AdoptBackup(context.Context) (agentapi.BackupInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.backups++

	if f.backupErr != nil {
		return agentapi.BackupInfo{}, f.backupErr
	}

	return agentapi.BackupInfo{}, nil
}

func (f *fakeImportJobs) RemoveDumps(_ context.Context, site string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.dumpsRemoved = append(f.dumpsRemoved, site)

	return nil
}

func (f *fakeImportJobs) DeleteSource(ctx context.Context) (agentapi.InstanceSourceInfo, error) {
	f.mu.Lock()
	f.sourceDeleted = true
	f.mu.Unlock()

	if f.l == nil {
		return agentapi.InstanceSourceInfo{}, nil
	}

	return f.l.DeleteSource(ctx)
}

func (l *localInstanceMigration) StartImport(ctx context.Context, actor string) (InstanceImportStatus, error) {
	return l.rpc().StartImport(ctx, actor)
}

func (l *localInstanceMigration) ImportStatus(ctx context.Context) (InstanceImportStatus, error) {
	return l.rpc().ImportStatus(ctx)
}

func (l *localInstanceMigration) ApplyImport(ctx context.Context) (InstanceImportStatus, error) {
	return l.rpc().ApplyImport(ctx)
}

func (l *localInstanceMigration) Resume(ctx context.Context) (InstanceImportStatus, error) {
	return l.rpc().Resume(ctx)
}

func (l *localInstanceMigration) CloseImport(ctx context.Context) (InstanceImportStatus, error) {
	return l.rpc().CloseImport(ctx)
}

func (l *localInstanceMigration) StartFinal(ctx context.Context, sites []string) (InstanceImportStatus, error) {
	return l.rpc().StartFinal(ctx, sites)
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

	l := &localInstanceMigration{
		keys: &migratekey.Keys{Dir: filepath.Join(base, "migrate"), HostKey: hostKey},
		src:  &cpsource.Source{Dir: filepath.Join(base, "instance-source"), Comment: "hostashi-migrate"},
		db:   db,
		dir:  filepath.Join(base, "instance-export"),
		imp:  filepath.Join(base, "instance-import"),
	}
	l.jobs = &fakeImportJobs{l: l, pools: []string{"default"}, php: []string{"8.4"}}
	l.certs = &fakeInstanceCerts{}
	l.sites = &fakeInstanceSites{}
	l.files = &fakeInstanceFiles{}
	l.runner = &InstanceRunner{Ctx: t.Context(), Poll: time.Millisecond}
	t.Cleanup(l.runner.wg.Wait)

	return l
}

func (l *localInstanceMigration) Grant(ctx context.Context) (agentapi.InstanceMigrationGrant, error) {
	return l.keys.Get(ctx)
}

func (l *localInstanceMigration) Allow(ctx context.Context, req agentapi.InstanceMigrationAllowRequest) (agentapi.InstanceMigrationGrant, error) {
	return l.keys.Allow(ctx, req)
}

func (l *localInstanceMigration) Revoke(ctx context.Context) (agentapi.InstanceMigrationGrant, error) {
	return l.keys.Revoke(ctx)
}

func (l *localInstanceMigration) rpc() RPCInstanceMigration {
	return RPCInstanceMigration{
		DB: l.db, Dir: l.dir, Version: "1.0.0-test", Panel: l.db, ImportDir: l.imp, Jobs: l.jobs, Certs: l.certs, Sites: l.sites, Files: l.files, Runner: l.runner,
		PoolPaths: func(context.Context) (map[string]string, error) { return map[string]string{"default": "/home"}, nil },
	}
}

func (l *localInstanceMigration) Export(ctx context.Context) (instancemig.Manifest, error) {
	return l.rpc().Export(ctx)
}

func (l *localInstanceMigration) RemoveExport() error { return l.rpc().RemoveExport() }

func (l *localInstanceMigration) Freeze(ctx context.Context, actor, peer string) (bool, error) {
	return l.rpc().Freeze(ctx, actor, peer)
}

func (l *localInstanceMigration) Unfreeze(ctx context.Context) (bool, error) {
	return l.rpc().Unfreeze(ctx)
}

func (l *localInstanceMigration) Finished(ctx context.Context) (bool, error) {
	return l.rpc().Finished(ctx)
}

func (l *localInstanceMigration) StopBackups(context.Context) error {
	l.backupsStopped++

	return nil
}

func (l *localInstanceMigration) MarkFinished(ctx context.Context, actor string) error {
	return l.rpc().MarkFinished(ctx, actor)
}

func (l *localInstanceMigration) Frozen(ctx context.Context) (bool, error) {
	return l.rpc().Frozen(ctx)
}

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
		time.Until(g.Expires) < 71*time.Hour {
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

	m := RPCInstanceMigration{
		DB: st, Dir: filepath.Join(t.TempDir(), "instance-export"), Version: "1.0.0",
		PoolPaths: func(context.Context) (map[string]string, error) { return map[string]string{"default": "/home"}, nil },
	}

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

// prepareOldPanel puts what the import job leaves into the import
// directory: an old panel with the account "olduser", prepared for this
// server, and its manifest.
func prepareOldPanel(t *testing.T, l *localInstanceMigration, version string) {
	t.Helper()

	ctx := t.Context()

	old, err := store.Open(ctx, filepath.Join(t.TempDir(), "hostashi.db"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = old.Close() }()

	if _, err := old.CreateFirstUser(ctx, "olduser", "hash"); err != nil {
		t.Fatal(err)
	}

	exp := filepath.Join(t.TempDir(), "export")
	if err := os.Mkdir(exp, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := instancemig.Prepare(ctx, old, exp, version, map[string]string{"default": "/home"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	for _, f := range []string{instancemig.SnapshotFile, instancemig.ManifestFile} {
		b, err := os.ReadFile(filepath.Join(exp, f))
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(l.imp, f), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	schema, _ := old.SchemaVersion(ctx)

	box, err := secrets.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.PrepareInstanceSnapshot(ctx, filepath.Join(l.imp, instancemig.SnapshotFile), schema, box, box); err != nil {
		t.Fatal(err)
	}

	l.jobs.job = &agentapi.InstanceImport{State: agentapi.ImportDone, Step: agentapi.InstanceStepSeal, Created: time.Now().UTC()}
}

func importStatus(t *testing.T, e *apiEnv, c *http.Cookie, method, path string, want int) InstanceImportStatus {
	t.Helper()

	rec := e.do(t, reqOpts{method: method, path: path, cookie: c})

	var st InstanceImportStatus
	if rec.Code != want || (want == http.StatusOK && json.Unmarshal(rec.Body.Bytes(), &st) != nil) {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}

	return st
}

func TestInstanceImportOverHTTP(t *testing.T) {
	e, _ := newFullAPIMux(t)
	c := e.adminCookie(t)

	const imp = "/api/v1/migrations/instance/import"

	if st := importStatus(t, e, c, "GET", imp, http.StatusOK); st.State != "" || st.Job != nil || st.Problems == nil {
		t.Fatalf("before start: %+v", st)
	}

	// Not paired: the source has no address yet.
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/migrations/instance/source", cookie: c, body: `{"host":"203.0.113.7","port":22}`}); rec.Code != http.StatusOK {
		t.Fatalf("source: %d %s", rec.Code, rec.Body)
	}

	st := importStatus(t, e, c, "POST", imp, http.StatusOK)
	if st.State != instanceImporting || st.Job == nil || st.Job.State != agentapi.ImportQueued || e.instance.jobs.started != 1 {
		t.Fatalf("start: %+v", st)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: imp + "/apply", cookie: c}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "import_not_done") {
		t.Fatalf("apply before done: %d %s", rec.Code, rec.Body)
	}

	// The old server runs another release: the problem shows, apply refuses.
	prepareOldPanel(t, e.instance, "0.9.0")

	st = importStatus(t, e, c, "GET", imp, http.StatusOK)
	if st.Manifest == nil || len(st.Problems) != 1 || st.Problems[0].Code != "version_mismatch" {
		t.Fatalf("mismatch: %+v", st)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: imp + "/apply", cookie: c}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "version_mismatch") {
		t.Fatalf("apply with problems: %d %s", rec.Code, rec.Body)
	}

	// A new run empties the directory first.
	importStatus(t, e, c, "POST", imp, http.StatusOK)

	if _, err := os.Stat(filepath.Join(e.instance.imp, instancemig.SnapshotFile)); !os.IsNotExist(err) {
		t.Fatalf("old snapshot kept: %v", err)
	}

	prepareOldPanel(t, e.instance, "1.0.0-test")

	if st = importStatus(t, e, c, "GET", imp, http.StatusOK); len(st.Problems) != 0 || st.Manifest == nil {
		t.Fatalf("ready: %+v", st)
	}

	// The old server's certificates: one live, one never fetched, one
	// refused by the agent.
	e.instance.certs.names = []string{"shop", agentapi.PanelCert, "_park-3"}
	e.instance.jobs.adopted = []agentapi.InstanceCert{
		{Name: "shop", Domains: []string{"shop.example.com"}, NotAfter: time.Now().Add(time.Hour)},
		{Name: agentapi.PanelCert, Missing: true},
		{Name: "_park-3", Error: "certs: certificate is not valid now"},
	}

	st = importStatus(t, e, c, "POST", imp+"/apply", http.StatusOK)
	if st.State != instanceImported || st.Error != "" || st.Certs == nil || st.Certs.Adopted != 1 ||
		!slices.Equal(st.Certs.Missing, []string{agentapi.PanelCert}) || len(st.Certs.Failed) != 1 || st.Certs.Failed[0].Name != "_park-3" {
		t.Fatalf("apply: %+v %+v", st, st.Certs)
	}

	if !slices.Equal(e.instance.jobs.asked, e.instance.certs.names) || !slices.Equal(e.instance.certs.forgot, []string{agentapi.PanelCert, "_park-3"}) {
		t.Fatalf("asked %v, forgot %v", e.instance.jobs.asked, e.instance.certs.forgot)
	}

	// The accounts are the old server's now: this session is gone.
	if rec := e.do(t, reqOpts{method: "GET", path: imp, cookie: c}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session after import: %d", rec.Code)
	}

	ctx := t.Context()

	if _, err := e.st.UserByUsername(ctx, "olduser"); err != nil {
		t.Fatalf("old account: %v", err)
	}

	for _, f := range snapshotFiles {
		if _, err := os.Stat(filepath.Join(e.instance.imp, f)); !os.IsNotExist(err) {
			t.Errorf("%s kept after the import: %v", f, err)
		}
	}

	if _, err := os.Stat(filepath.Join(e.instance.imp, instancemig.ManifestFile)); err != nil {
		t.Errorf("manifest gone after the import: %v", err)
	}

	// The sites were built in the background, then their files copied
	// (the old panel had none).
	e.instance.runner.wg.Wait()

	row, err := e.st.InstanceMigrationState(ctx)
	if err != nil || row.Role != store.InstanceTarget || row.State != store.InstanceCopied || row.Peer != "203.0.113.7" || row.Actor != "kim" || row.Error != "" {
		t.Fatalf("row %+v %v", row, err)
	}

	if st, err := e.instance.ImportStatus(ctx); err != nil || st.Run == nil || st.Run.Running || st.Run.Step != instanceStepFiles || e.instance.sites.runs != 1 {
		t.Fatalf("run %+v %v", st.Run, err)
	}

	if _, err := e.instance.Resume(ctx); !errors.Is(err, errStepsNotDue) {
		t.Fatalf("resume when copied: %v", err)
	}

	// The panel's own entries follow the old log.
	entries, _, err := e.st.AuditEntries(ctx, store.AuditFilter{}, 0, 100)
	if err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	for _, a := range entries {
		seen[a.Action] = true
	}

	if !seen["instance.import.start"] || !seen["instance.import.apply"] {
		t.Fatalf("audit %v", seen)
	}

	if _, err := e.instance.StartImport(ctx, "olduser"); !errors.Is(err, errInstanceImported) {
		t.Fatalf("second start: %v", err)
	}
}

func TestInstanceImportRefusesPanelWithSites(t *testing.T) {
	e, _ := newFullAPIMux(t)
	c := e.adminCookie(t)

	if _, err := e.st.CreateSite(t.Context(), "blog", "default", "", []string{"blog.example.com"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/migrations/instance/import", cookie: c}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "target_not_empty") {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}

	if e.instance.jobs.started != 0 {
		t.Fatal("job started on a panel with sites")
	}
}

func TestInstanceImportKeepsImportWhenCertificatesFail(t *testing.T) {
	e, _ := newFullAPIMux(t)
	c := e.adminCookie(t)

	const imp = "/api/v1/migrations/instance/import"

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/migrations/instance/source", cookie: c, body: `{"host":"203.0.113.7","port":22}`}); rec.Code != http.StatusOK {
		t.Fatalf("source: %d %s", rec.Code, rec.Body)
	}

	importStatus(t, e, c, "POST", imp, http.StatusOK)
	prepareOldPanel(t, e.instance, "1.0.0-test")

	e.instance.certs.names = []string{"shop"}
	e.instance.jobs.adoptErr = errors.New("agent down")

	st := importStatus(t, e, c, "POST", imp+"/apply", http.StatusOK)
	if st.State != instanceImported || !strings.Contains(st.Error, "certificates: agent down") || st.Certs != nil {
		t.Fatalf("apply: %+v", st)
	}

	// The background run tries the certificates first and stops there.
	e.instance.runner.wg.Wait()

	ctx := t.Context()

	row, err := e.st.InstanceMigrationState(ctx)
	if err != nil || row.State != instanceImported || !strings.Contains(row.Error, "sites: agent down") || e.instance.sites.runs != 0 {
		t.Fatalf("row %+v %v", row, err)
	}

	if len(e.instance.certs.forgot) != 0 {
		t.Fatalf("forgot %v without an answer", e.instance.certs.forgot)
	}

	if got, err := e.instance.ImportStatus(ctx); err != nil || got.Error != row.Error {
		t.Fatalf("status %+v %v", got, err)
	}

	// Again, with the agent back.
	e.instance.jobs.mu.Lock()
	e.instance.jobs.adoptErr = nil
	e.instance.jobs.mu.Unlock()

	if _, err := e.instance.Resume(ctx); err != nil {
		t.Fatal(err)
	}

	e.instance.runner.wg.Wait()

	if row, err = e.st.InstanceMigrationState(ctx); err != nil || row.State != store.InstanceCopied || row.Error != "" || e.instance.sites.runs != 1 {
		t.Fatalf("after retry %+v %v", row, err)
	}
}
