// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/store"
)

type nopUnits struct{ runs, siteRuns int }

func (u *nopUnits) StartRun(context.Context) error             { u.runs++; return nil }
func (u *nopUnits) Reload(context.Context) error               { return nil }
func (u *nopUnits) EnableTimer(context.Context) error          { return nil }
func (u *nopUnits) DisableTimer(context.Context) error         { return nil }
func (u *nopUnits) StartRestore(context.Context, string) error { return nil }
func (u *nopUnits) StartTest(context.Context) error            { return nil }
func (u *nopUnits) StartSiteRun(context.Context, string) error { u.siteRuns++; return nil }

// localBackups is Backups with the real agent side in a temp directory and
// a fixed host key for the scan.
type localBackups struct {
	a       *backup.Agent
	hostKey ssh.PublicKey
	scanErr error
	copies  int
	imports []string // database and path of each import
}

func (l *localBackups) Get(context.Context) (agentapi.BackupInfo, error) { return l.a.Get() }
func (l *localBackups) Set(ctx context.Context, s agentapi.BackupSettings) (agentapi.BackupInfo, error) {
	return l.a.Set(ctx, s)
}

func (l *localBackups) SetHostKey(ctx context.Context, k string) (agentapi.BackupInfo, error) {
	return l.a.SetHostKey(ctx, k)
}

func (l *localBackups) Run(ctx context.Context) error {
	l.copies++
	return l.a.StartRun(ctx)
}

func (l *localBackups) Status(context.Context) (agentapi.BackupStatus, error) { return l.a.Status() }

func (l *localBackups) Snapshots(_ context.Context, site string) ([]agentapi.BackupSnapshot, error) {
	return l.a.Snapshots(site)
}

func (l *localBackups) SnapshotSites(context.Context) (agentapi.BackupSitesResponse, error) {
	all, err := l.a.SnapshotSites()
	if err != nil {
		return agentapi.BackupSitesResponse{}, err
	}

	marks, err := l.a.Marks()

	return agentapi.BackupSitesResponse{Sites: all, Marks: marks}, err
}

func (l *localBackups) Forget(_ context.Context, req agentapi.BackupForgetRequest) ([]agentapi.BackupForgetMark, error) {
	return l.a.Forget(req)
}

func (l *localBackups) Exclude(_ context.Context, req agentapi.BackupExcludeRequest) ([]agentapi.BackupExclusion, error) {
	return l.a.Exclude(req)
}

func (l *localBackups) Restore(ctx context.Context, req agentapi.BackupRestoreRequest) (agentapi.BackupRestore, error) {
	return l.a.StartRestoreRequest(ctx, req)
}

func (l *localBackups) SiteRun(ctx context.Context, req agentapi.BackupSiteRunRequest) (agentapi.BackupSiteRun, error) {
	return l.a.StartSiteRun(ctx, req)
}

func (l *localBackups) GetSiteRun(_ context.Context, id string) (agentapi.BackupSiteRun, error) {
	return l.a.GetSiteRun(id)
}

func (l *localBackups) GetRestore(_ context.Context, id string) (agentapi.BackupRestore, error) {
	return l.a.GetRestore(id)
}

func (l *localBackups) Import(_ context.Context, database, path string, replace bool) (agentapi.DBJob, error) {
	entry := database + " " + path
	if replace {
		entry += " replace"
	}

	l.imports = append(l.imports, entry)

	return agentapi.DBJob{ID: "0123456789abcdef", Kind: "import", Database: database, Path: path, State: agentapi.JobRunning}, nil
}

func (l *localBackups) ImportJob(_ context.Context, id string) (agentapi.DBJob, error) {
	if id != "0123456789abcdef" {
		return agentapi.DBJob{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown job"}
	}

	return agentapi.DBJob{ID: id, State: agentapi.JobDone}, nil
}

func (l *localBackups) StartTest(ctx context.Context, t *agentapi.BackupTarget) (agentapi.BackupTest, error) {
	return l.a.StartTest(ctx, t)
}

func (l *localBackups) TestResult(context.Context) (agentapi.BackupTest, error) {
	return l.a.TestResult()
}

func (l *localBackups) ScanHostKey(context.Context, agentapi.BackupTarget) (ssh.PublicKey, error) {
	return l.hostKey, l.scanErr
}

func newBackupAPI(t *testing.T) (*apiEnv, *localBackups, *nopUnits) {
	t.Helper()

	e := newAPIWithAgent(t, &stubAgent{})
	dir := t.TempDir()
	status := filepath.Join(dir, "status")

	if err := os.Mkdir(status, 0o700); err != nil {
		t.Fatal(err)
	}

	units := &nopUnits{}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	hk, _ := ssh.NewPublicKey(pub)
	lb := &localBackups{
		a:       &backup.Agent{ConfigDir: filepath.Join(dir, "config"), StatusDir: status, DropIn: filepath.Join(dir, "window.conf"), Units: units},
		hostKey: hk,
	}

	ok := func(context.Context) error { return nil }
	e.h = Handler(Config{}, Deps{PingAgent: ok, PingDB: ok, Auth: e.svc, Sites: e.sites, Backups: lb, Settings: e.settings})

	return e, lb, units
}

func TestBackupsOverHTTP(t *testing.T) {
	e, lb, units := newBackupAPI(t)
	c := e.adminCookie(t)

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ready":false`) || !strings.Contains(rec.Body.String(), `"daily":7`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/hostkey/scan", cookie: c}); rec.Code != http.StatusConflict {
		t.Errorf("scan without target: %d %s", rec.Code, rec.Body)
	}

	settings := `{"version":1,"target":{"user":"u123456","host":"u123456.your-storagebox.de","port":23,"path":"hostashi"},` +
		`"retention":{"daily":7,"weekly":4,"monthly":6},"windowStart":1,"windowEnd":5,"readParts":12}`

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/backups/settings", cookie: c, body: settings})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"publicKey":"ssh-ed25519 `) {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}

	// Nothing returned by the API contains the repository password.
	pw, _ := os.ReadFile(filepath.Join(lb.a.ConfigDir, backup.PasswordFile))
	if strings.Contains(rec.Body.String(), strings.TrimSpace(string(pw))) || strings.Contains(rec.Body.String(), "PRIVATE KEY") {
		t.Fatal("secret in the response")
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/run", cookie: c}); rec.Code != http.StatusConflict {
		t.Errorf("run before host key: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/hostkey/scan", cookie: c})

	var scan struct {
		Key         string `json:"key"`
		Fingerprint string `json:"fingerprint"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &scan) != nil || scan.Fingerprint != ssh.FingerprintSHA256(lb.hostKey) {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/backups/hostkey", cookie: c, body: `{"key":"` + scan.Key + `"}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ready":true`) || !strings.Contains(rec.Body.String(), `"overdue":false`) {
		t.Fatalf("confirm host key: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/run", cookie: c}); rec.Code != http.StatusAccepted || units.runs != 1 || lb.copies != 2 {
		t.Errorf("run: %d %s, runs %d", rec.Code, rec.Body, units.runs)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/panel", cookie: c}); rec.Code != http.StatusOK || rec.Body.String() != "{\"snapshots\":[]}\n" {
		t.Errorf("panel: %d %q", rec.Code, rec.Body)
	}

	// A site the panel does not know has no snapshots of its own; those
	// of deleted sites are under /api/v1/backups/deleted (ADR-0074).
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/backups", cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown site: %d %q", rec.Code, rec.Body)
	}

	cases := []struct {
		method, path, body string
		code               int
	}{
		{"PUT", "/api/v1/backups/settings", `{"version":1,"retention":{"daily":0},"windowStart":1,"windowEnd":5}`, http.StatusUnprocessableEntity},
		{"PUT", "/api/v1/backups/settings", `{"version":1,"target":{"user":"u1","host":"127.0.0.1","port":23,"path":"x"},"retention":{"daily":7},"windowStart":1,"windowEnd":5}`, http.StatusUnprocessableEntity},
		{"PUT", "/api/v1/backups/settings", `{"version":1,"repository":"s3:x"}`, http.StatusBadRequest},
		{"PUT", "/api/v1/backups/hostkey", `{"key":"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAAAgQC"}`, http.StatusUnprocessableEntity},
		{"GET", "/api/v1/sites/..%2Fetc/backups", ``, http.StatusNotFound},
	}
	for _, tc := range cases {
		if rec := e.do(t, reqOpts{method: tc.method, path: tc.path, cookie: c, body: tc.body}); rec.Code != tc.code {
			t.Errorf("%s %s %s: %d, want %d: %s", tc.method, tc.path, tc.body, rec.Code, tc.code, rec.Body)
		}
	}

	lb.scanErr = errors.New("connection refused")

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/hostkey/scan", cookie: c}); rec.Code != http.StatusBadGateway || strings.Contains(rec.Body.String(), "refused") {
		t.Errorf("unreachable target: %d %s", rec.Code, rec.Body)
	}
}

func TestBackupScopes(t *testing.T) {
	e, _, _ := newBackupAPI(t)
	c := e.adminCookie(t)

	read := e.createToken(t, c, `{"name":"r","scopes":["backups:read"],"expiresInDays":1}`)

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups", header: bearerHeader(read.Token)}); rec.Code != http.StatusOK {
		t.Errorf("read with backups:read: %d %s", rec.Code, rec.Body)
	}

	for _, o := range []reqOpts{
		{method: "PUT", path: "/api/v1/backups/settings", body: `{}`},
		{method: "POST", path: "/api/v1/backups/run"},
		{method: "PUT", path: "/api/v1/backups/hostkey", body: `{"key":"x"}`},
	} {
		o.header = bearerHeader(read.Token)
		if rec := e.do(t, o); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s with backups:read: %d", o.method, o.path, rec.Code)
		}
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("without login: %d", rec.Code)
	}
}

func TestRestoreOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)

	state := t.TempDir()
	if err := os.Chmod(state, 0o700); err != nil {
		t.Fatal(err)
	}

	pool := filepath.Join(state, "pool")
	_ = os.Mkdir(pool, 0o755)

	reg := `{"version":1,"pools":[{"name":"default","path":"` + pool + `"}],"sites":[{"user":"blog","uid":2000,"gid":2000,"pool":"default"}]}`
	if err := os.WriteFile(filepath.Join(state, "sites.json"), []byte(reg), 0o600); err != nil {
		t.Fatal(err)
	}

	lb.a.StateDir, lb.a.UnitDir = state, t.TempDir()

	settings := `{"version":1,"target":{"user":"u1","host":"u1.your-storagebox.de","port":23,"path":"x"},"retention":{"daily":7},"windowStart":1,"windowEnd":5}`
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/backups/settings", cookie: c, body: settings}); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}

	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(lb.hostKey)))
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/backups/hostkey", cookie: c, body: `{"key":"` + key + `"}`}); rec.Code != http.StatusOK {
		t.Fatalf("host key: %d %s", rec.Code, rec.Body)
	}

	for _, site := range []string{`{"name":"blog","domains":["blog.example.com"]}`, `{"name":"shop","domains":["shop.example.com"]}`} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: site}); rec.Code != http.StatusCreated {
			t.Fatalf("create site: %d %s", rec.Code, rec.Body)
		}
	}

	for _, db := range []string{`{"name":"blog_old"}`, `{"name":"shop_db"}`} {
		site := strings.Split(db, `"`)[3][:4]
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/" + site + "/databases", cookie: c, body: db}); rec.Code != http.StatusCreated {
			t.Fatalf("create database: %d %s", rec.Code, rec.Body)
		}
	}

	// The panel records creation times in seconds.
	time.Sleep(1100 * time.Millisecond)

	snap := strings.Repeat("ab", 32)
	if err := backup.WriteSnapshots(lb.a.StatusDir, []backup.SnapshotEntry{{ID: snap, Kind: backup.KindDB, Site: "blog", Database: "blog_wp", Time: time.Now().UTC()}}); err != nil {
		t.Fatal(err)
	}

	for _, p := range []string{
		"/api/v1/sites/blog/backups/" + strings.Repeat("cd", 32) + "/restore",
		"/api/v1/sites/shop/backups/" + snap + "/restore",
		"/api/v1/sites/blog/backups/abc/restore",
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: p, cookie: c}); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/backups/" + snap + "/restore", cookie: c})

	var r agentapi.BackupRestore
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &r) != nil || r.State != "queued" || r.Database != "blog_wp" {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/backups/" + snap + "/restore", cookie: c}); rec.Code != http.StatusConflict {
		t.Errorf("second restore: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/restores/" + r.ID, cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dir":"`+r.Dir+`"`) {
		t.Errorf("get: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/restores/0000000000000000", cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown restore: %d %s", rec.Code, rec.Body)
	}

	// The restored dump goes into a database of the site created after the
	// restore, never into an older one.
	importPath := "/api/v1/backups/restores/" + r.ID + "/import"
	if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: c, body: `{"database":"blog_new"}`}); rec.Code != http.StatusConflict {
		t.Errorf("import before the restore is done: %d %s", rec.Code, rec.Body)
	}

	// The record as restores wrote it before ADR-0008 addendum 2, without
	// parts: the import still finds the dump.
	r.State, r.Parts = agentapi.RestoreDone, nil

	raw, _ := json.Marshal(r)
	if err := os.WriteFile(filepath.Join(lb.a.StatusDir, "restore-"+r.ID+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/databases", cookie: c, body: `{"name":"blog_new"}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create database: %d %s", rec.Code, rec.Body)
	}

	for body, code := range map[string]int{
		`{"database":"blog_old"}`:  http.StatusConflict,
		`{"database":"blog_none"}`: http.StatusNotFound,
		`{"database":"shop_db"}`:   http.StatusNotFound,
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: c, body: body}); rec.Code != code {
			t.Errorf("import %s: %d %s", body, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "POST", path: importPath, cookie: c, body: `{"database":"blog_new"}`})
	if rec.Code != http.StatusAccepted || len(lb.imports) != 1 || lb.imports[0] != "blog_new "+r.Dir+"/blog_wp.sql" {
		t.Fatalf("import: %d %s %v", rec.Code, rec.Body, lb.imports)
	}

	// A PostgreSQL dump (ADR-0051) does not load into this machine's
	// MariaDB, and a file name that is not the database's dump is refused.
	for file, code := range map[string]string{"blog_wp.dump": "wrong_server", "other.sql": "not_a_dump"} {
		r.DumpFile = file

		raw, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(lb.a.StatusDir, "restore-"+r.ID+".json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}

		rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: c, body: `{"database":"blog_new"}`})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), code) || len(lb.imports) != 1 {
			t.Errorf("%s: %d %s", file, rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/imports/0123456789abcdef", cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"done"`) {
		t.Errorf("import status: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/imports/fedcba9876543210", cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown import: %d %s", rec.Code, rec.Body)
	}

	// Only the high-risk scope may restore.
	write := e.createToken(t, c, `{"name":"w","scopes":["backups:read","backups:write"],"expiresInDays":1}`)
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/backups/" + snap + "/restore", header: bearerHeader(write.Token)}); rec.Code != http.StatusForbidden {
		t.Errorf("restore with backups:write: %d", rec.Code)
	}
}

// readyRestores sets up the target and its host key, an agent registry of
// the given sites, and the same sites in the panel.
func readyRestores(t *testing.T, e *apiEnv, lb *localBackups, c *http.Cookie, names ...string) {
	t.Helper()

	state := t.TempDir()
	if err := os.Chmod(state, 0o700); err != nil {
		t.Fatal(err)
	}

	pool := filepath.Join(state, "pool")
	_ = os.Mkdir(pool, 0o755)

	var regSites []string
	for i, n := range names {
		regSites = append(regSites, fmt.Sprintf(`{"user":"%s","uid":%d,"gid":%d,"pool":"default"}`, n, 2000+i, 2000+i))
	}

	reg := `{"version":1,"pools":[{"name":"default","path":"` + pool + `"}],"sites":[` + strings.Join(regSites, ",") + `]}`
	if err := os.WriteFile(filepath.Join(state, "sites.json"), []byte(reg), 0o600); err != nil {
		t.Fatal(err)
	}

	lb.a.StateDir, lb.a.UnitDir = state, t.TempDir()

	settings := `{"version":1,"target":{"user":"u1","host":"u1.your-storagebox.de","port":23,"path":"x"},"retention":{"daily":7},"windowStart":1,"windowEnd":5}`
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/backups/settings", cookie: c, body: settings}); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}

	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(lb.hostKey)))
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/backups/hostkey", cookie: c, body: `{"key":"` + key + `"}`}); rec.Code != http.StatusOK {
		t.Fatalf("host key: %d %s", rec.Code, rec.Body)
	}

	for _, n := range names {
		body := `{"name":"` + n + `","domains":["` + n + `.example.com"]}`
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: body}); rec.Code != http.StatusCreated {
			t.Fatalf("create site: %d %s", rec.Code, rec.Body)
		}
	}
}

// Snapshots of deleted sites, and of an earlier site whose name a newer
// site took, stay reachable for administrators and restore into an
// existing site (ADR-0074).
func TestDeletedSiteBackupsOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog", "shop")

	now := time.Now().UTC()
	earlier := now.AddDate(-1, 0, 0)
	gone, goneDB, oldBlog, blog := strings.Repeat("a1", 32), strings.Repeat("a2", 32), strings.Repeat("b1", 32), strings.Repeat("b2", 32)

	if err := backup.WriteSnapshots(lb.a.StatusDir, []backup.SnapshotEntry{
		{ID: blog, Kind: backup.KindFiles, Site: "blog", Time: now.Add(time.Minute)},
		{ID: goneDB, Kind: backup.KindDB, Site: "old", Database: "old_wp", Time: earlier.Add(time.Hour)},
		{ID: gone, Kind: backup.KindFiles, Site: "old", Time: earlier},
		{ID: oldBlog, Kind: backup.KindFiles, Site: "blog", Time: earlier},
	}); err != nil {
		t.Fatal(err)
	}

	// The site of a reused name sees only its own snapshots.
	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/backups", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), blog) || strings.Contains(rec.Body.String(), oldBlog) {
		t.Errorf("site list: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/backups/" + oldBlog + "/restore", cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("earlier site's snapshot through the site: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/deleted", cookie: c})

	var list deletedSiteListJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Sites) != 2 {
		t.Fatalf("deleted: %d %s", rec.Code, rec.Body)
	}

	if d := list.Sites[0]; d.Name != "blog" || !d.Earlier || d.Snapshots != 1 || !d.Newest.Equal(earlier) {
		t.Errorf("earlier site: %+v", d)
	}

	if d := list.Sites[1]; d.Name != "old" || d.Earlier || d.Snapshots != 2 || !d.Oldest.Equal(earlier) || !d.Newest.Equal(earlier.Add(time.Hour)) {
		t.Errorf("deleted site: %+v", d)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/deleted/old", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), gone) || !strings.Contains(rec.Body.String(), goneDB) {
		t.Errorf("deleted snapshots: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/deleted/blog", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), oldBlog) || strings.Contains(rec.Body.String(), `"`+blog+`"`) {
		t.Errorf("earlier snapshots: %d %s", rec.Code, rec.Body)
	}

	for _, p := range []string{"/api/v1/backups/deleted/shop", "/api/v1/backups/deleted/none", "/api/v1/backups/deleted/..%2Fx"} {
		if rec := e.do(t, reqOpts{method: "GET", path: p, cookie: c}); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}

	restore := func(name, snap string) string { return "/api/v1/backups/deleted/" + name + "/" + snap + "/restore" }

	cases := []struct {
		path, body, code string
		status           int
	}{
		{restore("old", gone), `{"target":"none"}`, "target_not_found", http.StatusNotFound},
		{restore("old", gone), `{"target":""}`, "invalid_argument", http.StatusUnprocessableEntity},
		{restore("old", gone), `{"target":"../blog"}`, "invalid_argument", http.StatusUnprocessableEntity},
		{restore("old", blog), `{"target":"shop"}`, "not_found", http.StatusNotFound},
		{restore("blog", blog), `{"target":"blog"}`, "not_found", http.StatusNotFound},
		{restore("blog", oldBlog), `{"target":"shop"}`, "source_exists", http.StatusConflict},
		{restore("old", "abc"), `{"target":"shop"}`, "not_found", http.StatusNotFound},
	}
	for _, tc := range cases {
		rec := e.do(t, reqOpts{method: "POST", path: tc.path, cookie: c, body: tc.body})
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"`+tc.code+`"`) {
			t.Errorf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
	}

	// Restoring needs the high-risk scope.
	write := e.createToken(t, c, `{"name":"w","scopes":["backups:read","backups:write"],"expiresInDays":1}`)
	if rec := e.do(t, reqOpts{method: "POST", path: restore("old", goneDB), header: bearerHeader(write.Token), body: `{"target":"shop"}`}); rec.Code != http.StatusForbidden {
		t.Errorf("restore with backups:write: %d", rec.Code)
	}

	rec = e.do(t, reqOpts{method: "POST", path: restore("old", goneDB), cookie: c, body: `{"target":"shop"}`})

	var r agentapi.BackupRestore
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &r) != nil || r.Site != "shop" || r.Source != "old" || r.Database != "old_wp" {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "backup.restore.deleted"}, 0, 1)
	if err != nil || len(entries) != 1 || entries[0].Target != "shop" || !strings.Contains(string(entries[0].Detail), `"source":"old"`) {
		t.Errorf("audit: %+v, %v", entries, err)
	}

	// The restore belongs to the target: its dump goes into a new
	// database of shop.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/restores/" + r.ID, cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"site":"shop"`) {
		t.Errorf("get: %d %s", rec.Code, rec.Body)
	}
}

// Deleting the backups of a deleted site marks them for the next run; the
// name must be typed, a live site's own snapshots are never marked, and
// the mark can be taken back (ADR-0074).
func TestDeleteDeletedSiteBackupsOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog")

	now := time.Now().UTC()
	earlier := now.AddDate(-1, 0, 0)

	if err := backup.WriteSnapshots(lb.a.StatusDir, []backup.SnapshotEntry{
		{ID: strings.Repeat("a1", 32), Kind: backup.KindFiles, Site: "old", Time: earlier},
		{ID: strings.Repeat("b1", 32), Kind: backup.KindFiles, Site: "blog", Time: earlier},
		{ID: strings.Repeat("b2", 32), Kind: backup.KindFiles, Site: "blog", Time: now.Add(time.Minute)},
	}); err != nil {
		t.Fatal(err)
	}

	removal := func(name string) string { return "/api/v1/backups/deleted/" + name + "/removal" }

	for _, tc := range []struct {
		path, body, code string
		status           int
	}{
		{removal("old"), `{"confirm":"blog"}`, "confirm_mismatch", http.StatusUnprocessableEntity},
		{removal("old"), `{}`, "confirm_mismatch", http.StatusUnprocessableEntity},
		{removal("none"), `{"confirm":"none"}`, "not_found", http.StatusNotFound},
		{removal("..%2Fx"), `{"confirm":"../x"}`, "not_found", http.StatusNotFound},
	} {
		rec := e.do(t, reqOpts{method: "PUT", path: tc.path, cookie: c, body: tc.body})
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), `"`+tc.code+`"`) {
			t.Errorf("%s %s: %d %s", tc.path, tc.body, rec.Code, rec.Body)
		}
	}

	// It needs the high-risk scope backups:delete.
	write := e.createToken(t, c, `{"name":"w","scopes":["backups:read","backups:write","backups:restore"],"expiresInDays":1}`)
	if rec := e.do(t, reqOpts{method: "PUT", path: removal("old"), header: bearerHeader(write.Token), body: `{"confirm":"old"}`}); rec.Code != http.StatusForbidden {
		t.Errorf("without backups:delete: %d", rec.Code)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: removal("old"), cookie: c, body: `{"confirm":"old"}`}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"site":"old"`) {
		t.Fatalf("mark: %d %s", rec.Code, rec.Body)
	}

	// The earlier site of blog: only what is older than the current site.
	rec := e.do(t, reqOpts{method: "PUT", path: removal("blog"), cookie: c, body: `{"confirm":"blog"}`})

	var marks forgetMarksJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &marks) != nil || len(marks.Marks) != 2 || marks.Marks[1].Before.IsZero() {
		t.Fatalf("mark earlier site: %d %s", rec.Code, rec.Body)
	}

	if m := marks.Marks[1]; m.Covers("blog", now.Add(time.Minute)) || !m.Covers("blog", earlier) {
		t.Errorf("earlier mark %+v covers the current site", m)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/deleted", cookie: c})
	if rec.Code != http.StatusOK || strings.Count(rec.Body.String(), `"markedAt":"`) != 2 {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: removal("old"), cookie: c}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"site":"old"`) {
		t.Errorf("cancel: %d %s", rec.Code, rec.Body)
	}

	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "backup.delete"}, 0, 5)
	if err != nil || len(entries) != 3 {
		t.Errorf("audit: %+v, %v", entries, err)
	}
}

func TestBackupTestOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/test", cookie: c}); rec.Code != http.StatusConflict {
		t.Errorf("test without a target: %d %s", rec.Code, rec.Body)
	}

	sftp := `{"target":{"user":"u1","host":"nas.example.lan","port":22,"path":"x"}}`
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/test", cookie: c, body: sftp}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unsaved SFTP target: %d %s", rec.Code, rec.Body)
	}

	s3 := `{"target":{"kind":"s3","user":"","host":"","port":0,"path":"","s3":{"endpoint":"fsn1.your-objectstorage.com","bucket":"maki-backups",` +
		`"accessKeyId":"AKIAEXAMPLE01","secretAccessKey":"s3cr3t-value"}}}`

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/test", cookie: c, body: s3})
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"running":true`) || strings.Contains(rec.Body.String(), "s3cr3t") {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/test", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"repository":"s3:https://fsn1.your-objectstorage.com/maki-backups"`) {
		t.Fatalf("get: %d %s", rec.Code, rec.Body)
	}

	// The test saved nothing.
	if info, _ := lb.a.Get(); info.Settings.Target != nil {
		t.Fatalf("target saved: %+v", info.Settings.Target)
	}

	// Saving the S3 target never returns the secret.
	settings := `{"version":1,"target":{"kind":"s3","user":"","host":"","port":0,"path":"","s3":{"endpoint":"fsn1.your-objectstorage.com","bucket":"maki-backups",` +
		`"accessKeyId":"AKIAEXAMPLE01","secretAccessKey":"s3cr3t-value"}},"retention":{"daily":7,"weekly":4,"monthly":6},"windowStart":1,"windowEnd":5,"readParts":12}`

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/backups/settings", cookie: c, body: settings})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "s3cr3t") || !strings.Contains(rec.Body.String(), `"s3SecretSet":true`) || !strings.Contains(rec.Body.String(), `"ready":true`) {
		t.Fatalf("set S3: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/backups/hostkey/scan", cookie: c}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no_host_key") {
		t.Errorf("scan for S3: %d %s", rec.Code, rec.Body)
	}

	// The audit log says that the secret changed, never what it is.
	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "backup.settings"}, 0, 5)
	if err != nil || len(entries) != 1 {
		t.Fatalf("audit: %+v, %v", entries, err)
	}

	got := entries[0]
	if got.Target != "s3:https://fsn1.your-objectstorage.com/maki-backups" || strings.Contains(string(got.Detail)+string(got.Diff), "s3cr3t") ||
		!strings.Contains(string(got.Diff), `"secret":{"old":null,"new":"changed"}`) {
		t.Errorf("audit entry: %s %s %s", got.Target, got.Detail, got.Diff)
	}
}

func TestExcludeSiteFromBackupsOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog")

	path := func(name string) string { return "/api/v1/sites/" + name + "/backups/exclusion" }

	for _, p := range []string{path("none"), path("..%2Fx")} {
		if rec := e.do(t, reqOpts{method: "PUT", path: p, cookie: c}); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", p, rec.Code, rec.Body)
		}
	}

	// It needs backups:write.
	read := e.createToken(t, c, `{"name":"r","scopes":["backups:read"],"expiresInDays":1}`)
	if rec := e.do(t, reqOpts{method: "PUT", path: path("blog"), header: bearerHeader(read.Token)}); rec.Code != http.StatusForbidden {
		t.Errorf("without backups:write: %d", rec.Code)
	}

	rec := e.do(t, reqOpts{method: "PUT", path: path("blog"), cookie: c})

	var out backupExclusionsJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Excluded) != 1 || out.Excluded[0].Site != "blog" {
		t.Fatalf("exclude: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups", cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"excluded":[{"site":"blog"`) {
		t.Errorf("info: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: path("blog"), cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"excluded":[]`) {
		t.Errorf("include: %d %s", rec.Code, rec.Body)
	}

	for action, n := range map[string]int{"backup.exclude": 1, "backup.include": 1} {
		entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: action}, 0, 5)
		if err != nil || len(entries) != n || entries[0].Target != "blog" {
			t.Errorf("audit %s: %+v, %v", action, entries, err)
		}
	}
}

// An agency excludes its own sites from the backups and sees that on the
// site, but learns nothing about other sites (ADR-0088, question 4).
func TestAgencyExcludesOwnSiteOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog", "shop")

	path := func(name string) string { return "/api/v1/sites/" + name + "/backups/exclusion" }

	if rec := e.do(t, reqOpts{method: "PUT", path: path("shop"), cookie: c}); rec.Code != http.StatusOK {
		t.Fatalf("admin exclude shop: %d %s", rec.Code, rec.Body)
	}

	ada, aid := matrixLogin(t, e, c, "ada", "agency")
	gina, gid := matrixLogin(t, e, c, "gina", "user")

	for _, id := range []int64{aid, gid} {
		if rec := e.do(t, reqOpts{method: "PUT", path: userPath(id, "/grants"), cookie: c, body: `{"sites":["blog"]}`}); rec.Code != http.StatusOK {
			t.Fatalf("grant: %d %s", rec.Code, rec.Body)
		}
	}

	// A user may not, an agency without the site gets the 404 of a missing
	// site.
	if rec := e.do(t, reqOpts{method: "PUT", path: path("blog"), cookie: gina}); rec.Code != http.StatusForbidden {
		t.Errorf("user: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: path("shop"), cookie: ada}); rec.Code != http.StatusNotFound {
		t.Errorf("agency on another site: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "PUT", path: path("blog"), cookie: ada})

	var out backupExclusionsJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil || len(out.Excluded) != 1 || out.Excluded[0].Site != "blog" {
		t.Fatalf("agency exclude: %d %s", rec.Code, rec.Body)
	}

	// The site's snapshot list tells everyone with the site.
	for _, who := range []*http.Cookie{ada, gina} {
		if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/backups", cookie: who}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"excluded":{"site":"blog"`) {
			t.Errorf("site list: %d %s", rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: path("blog"), cookie: ada}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"excluded":[]`) {
		t.Errorf("agency include: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/backups", cookie: ada}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"excluded"`) {
		t.Errorf("site list after include: %d %s", rec.Code, rec.Body)
	}

	// The admin still sees shop.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups", cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"excluded":[{"site":"shop"`) {
		t.Errorf("admin info: %d %s", rec.Code, rec.Body)
	}
}

// A user sees how their site fared in the last run, but never the run's
// error texts, which can name the backup target (ADR-0008 addendum 1).
func TestSiteBackupStateForUserOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog", "shop")

	secret := "sftp://u1@u1.your-storagebox.de: connection refused"
	now := time.Now().UTC()

	if err := backup.WriteStatus(lb.a.StatusDir, backup.Status{
		Version: backup.StatusVersion, Started: now.Add(-time.Hour), Finished: now, Error: secret,
		Items: []backup.ItemResult{
			{Kind: backup.KindFiles, Site: "blog"},
			{Kind: backup.KindDB, Site: "blog", Database: "blog_wp", Error: secret},
			{Kind: backup.KindFiles, Site: "shop"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	gina, gid := matrixLogin(t, e, c, "gina", "user")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(gid, "/grants"), cookie: c, body: `{"sites":["blog"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/backups", cookie: gina})

	var out backupSnapshotListJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("site list: %d %s", rec.Code, rec.Body)
	}

	if out.State == nil || !out.State.Ready || out.State.LastRun == nil || out.State.LastRun.OK || !out.State.LastRun.At.Equal(now) {
		t.Errorf("state: %+v", out.State)
	}

	if strings.Contains(rec.Body.String(), "refused") || strings.Contains(rec.Body.String(), "storagebox") {
		t.Errorf("error text reached a user: %s", rec.Body)
	}

	// Another site does not exist for the user.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/shop/backups", cookie: gina}); rec.Code != http.StatusNotFound {
		t.Errorf("foreign site: %d %s", rec.Code, rec.Body)
	}

	// A token limited to blog reads blog's state, not shop's.
	tok := e.createToken(t, c, `{"name":"ci","scopes":["backups:read"],"sites":["blog"]}`)
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/backups", header: bearerHeader(tok.Token)}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"lastRun"`) {
		t.Errorf("token own site: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/shop/backups", header: bearerHeader(tok.Token)}); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("token foreign site: %d %s", rec.Code, rec.Body)
	}
}

// Everyone with a site backs it up on demand; every role but admin waits
// 30 minutes between two, and nobody but admins reads error texts
// (ADR-0008 addendum 1).
func TestSiteBackupRunOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog", "shop")

	gina, gid := matrixLogin(t, e, c, "gina", "user")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(gid, "/grants"), cookie: c, body: `{"sites":["blog"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	run := func(who *http.Cookie, site string) *httptest.ResponseRecorder {
		return e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/" + site + "/backups/run", cookie: who})
	}

	// finish marks a job as done or failed, as its unit would.
	finish := func(id, state, msg string) {
		t.Helper()

		r, err := lb.a.GetSiteRun(id)
		if err != nil {
			t.Fatal(err)
		}

		r.State, r.Error = state, msg
		r.Items = []agentapi.BackupItemResult{{Kind: "files", Site: r.Site, Error: msg}}

		raw, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(lb.a.StatusDir, "site-run-"+id+".json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if rec := run(gina, "shop"); rec.Code != http.StatusNotFound {
		t.Errorf("foreign site: %d %s", rec.Code, rec.Body)
	}

	rec := run(gina, "blog")

	var job agentapi.BackupSiteRun
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &job) != nil || job.Site != "blog" {
		t.Fatalf("user run: %d %s", rec.Code, rec.Body)
	}

	if rec := run(c, "shop"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "backup_busy") {
		t.Errorf("second job at once: %d %s", rec.Code, rec.Body)
	}

	finish(job.ID, agentapi.RestoreDone, "")

	secret := "sftp u1@u1.your-storagebox.de: connection refused"

	// The user waits; the admin does not.
	rec = run(gina, "blog")
	if rec.Code != http.StatusTooManyRequests || !strings.Contains(rec.Body.String(), "backup_too_soon") || rec.Header().Get("Retry-After") == "" {
		t.Errorf("too soon: %d %s %v", rec.Code, rec.Body, rec.Header())
	}

	rec = run(c, "blog")

	var adminJob agentapi.BackupSiteRun
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &adminJob) != nil {
		t.Fatalf("admin run: %d %s", rec.Code, rec.Body)
	}

	finish(adminJob.ID, agentapi.RestoreFailed, secret)

	// The user follows the job of their site without the error text; the
	// admin reads it.
	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/site-runs/" + adminJob.ID, cookie: gina})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "refused") || !strings.Contains(rec.Body.String(), `"state":"failed"`) {
		t.Errorf("user reads job: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/site-runs/" + adminJob.ID, cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "refused") {
		t.Errorf("admin reads job: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/site-runs/" + strings.Repeat("0", 16), cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown job: %d %s", rec.Code, rec.Body)
	}

	// A job of a site the user does not have does not exist for them.
	rec = run(c, "shop")

	var shopJob agentapi.BackupSiteRun
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &shopJob) != nil {
		t.Fatalf("admin run shop: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/backups/site-runs/" + shopJob.ID, cookie: gina}); rec.Code != http.StatusNotFound {
		t.Errorf("user reads foreign job: %d %s", rec.Code, rec.Body)
	}

	finish(shopJob.ID, agentapi.RestoreDone, "")

	// A token needs the scope backups:run and reaches only its sites.
	read := e.createToken(t, c, `{"name":"read","scopes":["backups:read"]}`)
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/backups/run", header: bearerHeader(read.Token)}); rec.Code != http.StatusForbidden {
		t.Errorf("token without scope: %d %s", rec.Code, rec.Body)
	}

	limited := e.createToken(t, c, `{"name":"ci","scopes":["backups:run"],"sites":["blog"]}`)
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/backups/run", header: bearerHeader(limited.Token)}); rec.Code != http.StatusNotFound && rec.Code != http.StatusForbidden {
		t.Errorf("site-limited token on another site: %d %s", rec.Code, rec.Body)
	}

	// An excluded site is refused.
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/shop/backups/exclusion", cookie: c}); rec.Code != http.StatusOK {
		t.Fatalf("exclude: %d %s", rec.Code, rec.Body)
	}

	if rec := run(c, "shop"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "site_excluded") {
		t.Errorf("excluded site: %d %s", rec.Code, rec.Body)
	}

	// Every start is in the audit log.
	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "backup.site.run"}, 0, 10)
	if err != nil || len(entries) != 3 {
		t.Errorf("audit: %+v, %v", entries, err)
	}
}

// A user restores their site in place: the restore is recorded as such and
// audited, and its dump goes over the live database only after the safety
// snapshot, never over another one (ADR-0008 addendum 1).
func TestRestoreInPlaceOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog", "shop")

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/databases", cookie: c, body: `{"name":"blog_wp"}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create database: %d %s", rec.Code, rec.Body)
	}

	// The agent's registry names blog_wp as blog's database on this server.
	reg := `{"version":1,"databases":[{"name":"blog_wp","site":"blog","users":[]}]}`
	if err := os.WriteFile(filepath.Join(lb.a.StateDir, "databases.json"), []byte(reg), 0o600); err != nil {
		t.Fatal(err)
	}

	// Database creation times are kept in seconds: blog_wp must predate
	// the restore for the database_not_new check.
	time.Sleep(1100 * time.Millisecond)

	gina, gid := matrixLogin(t, e, c, "gina", "user")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(gid, "/grants"), cookie: c, body: `{"sites":["blog"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	now := time.Now().UTC().Add(time.Minute)
	dbSnap, extSnap, shopSnap := strings.Repeat("ab", 32), strings.Repeat("cd", 32), strings.Repeat("ef", 32)

	if err := backup.WriteSnapshots(lb.a.StatusDir, []backup.SnapshotEntry{
		{ID: dbSnap, Kind: backup.KindDB, Site: "blog", Database: "blog_wp", Time: now},
		{ID: extSnap, Kind: backup.KindDB, Site: "blog", Database: "blog_ext", Time: now},
		{ID: shopSnap, Kind: backup.KindFiles, Site: "shop", Time: now},
	}); err != nil {
		t.Fatal(err)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/backups/" + shopSnap + "/restore", cookie: gina, body: `{"replace":true}`}); rec.Code != http.StatusNotFound {
		t.Errorf("foreign site in place: %d %s", rec.Code, rec.Body)
	}

	// blog_ext is not in the agent's registry: on another server.
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/backups/" + extSnap + "/restore", cookie: gina, body: `{"replace":true}`}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "external_database") {
		t.Errorf("external database in place: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/backups/" + dbSnap + "/restore", cookie: gina, body: `{"replace":true}`})

	var r agentapi.BackupRestore
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &r) != nil || !r.Replace {
		t.Fatalf("restore in place: %d %s", rec.Code, rec.Body)
	}

	importPath := "/api/v1/backups/restores/" + r.ID + "/import"

	// finish ends the restore as its unit would, with or without a safety
	// snapshot.
	finish := func(safety string) {
		t.Helper()

		r.State, r.SafetySnapshot, r.DumpFile = agentapi.RestoreDone, safety, "blog_wp.sql"
		r.Parts[0].SafetySnapshot, r.Parts[0].DumpFile, r.Parts[0].Restored = safety, "blog_wp.sql", true

		raw, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(lb.a.StatusDir, "restore-"+r.ID+".json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	finish("")

	if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: gina, body: `{"database":"blog_wp","replace":true}`}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not_in_place") {
		t.Errorf("without a safety snapshot: %d %s", rec.Code, rec.Body)
	}

	finish(strings.Repeat("99", 32))

	// Without replace the old rule holds: never over an existing database.
	if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: gina, body: `{"database":"blog_wp"}`}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "database_not_new") {
		t.Errorf("plain import over the live database: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/databases", cookie: c, body: `{"name":"blog_other"}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create database: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: gina, body: `{"database":"blog_other","replace":true}`}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "wrong_database") {
		t.Errorf("in place over another database: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: gina, body: `{"database":"blog_wp","replace":true}`}); rec.Code != http.StatusAccepted {
		t.Fatalf("in place: %d %s", rec.Code, rec.Body)
	}

	if len(lb.imports) != 1 || lb.imports[0] != "blog_wp "+r.Dir+"/blog_wp.sql replace" {
		t.Errorf("imports: %v", lb.imports)
	}

	for action, n := range map[string]int{"backup.restore": 1, "backup.restore.database": 1} {
		entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: action}, 0, 5)

		// The filter matches by prefix: backup.restore also finds
		// backup.restore.database.
		var exact []store.AuditEntry

		for _, entry := range entries {
			if entry.Action == action {
				exact = append(exact, entry)
			}
		}

		if err != nil || len(exact) != n || exact[0].Target != "blog" {
			t.Errorf("audit %s: %+v, %v", action, exact, err)
		}
	}
}

// Files and a database of one backup are restored together in place; the
// dump comes from its own directory and goes only over its own database
// (ADR-0008 addendum 2).
func TestRestorePartsOverHTTP(t *testing.T) {
	e, lb, _ := newBackupAPI(t)
	c := e.adminCookie(t)
	readyRestores(t, e, lb, c, "blog", "shop")

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/databases", cookie: c, body: `{"name":"blog_wp"}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create database: %d %s", rec.Code, rec.Body)
	}

	reg := `{"version":1,"databases":[{"name":"blog_wp","site":"blog","users":[]}]}`
	if err := os.WriteFile(filepath.Join(lb.a.StateDir, "databases.json"), []byte(reg), 0o600); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Add(time.Minute)
	files, db, older, shop := strings.Repeat("ab", 32), strings.Repeat("cd", 32), strings.Repeat("12", 32), strings.Repeat("ef", 32)

	if err := backup.WriteSnapshots(lb.a.StatusDir, []backup.SnapshotEntry{
		{ID: db, Kind: backup.KindDB, Site: "blog", Database: "blog_wp", Time: now.Add(time.Second)},
		{ID: files, Kind: backup.KindFiles, Site: "blog", Time: now},
		{ID: older, Kind: backup.KindDB, Site: "blog", Database: "blog_wp", Time: now.Add(-30 * time.Second)},
		{ID: shop, Kind: backup.KindFiles, Site: "shop", Time: now},
	}); err != nil {
		t.Fatal(err)
	}

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/backups", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"id":"`+db+`"`) || !strings.Contains(rec.Body.String(), `"backup":"`+files+`"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	path := "/api/v1/sites/blog/backups/" + files + "/restore"
	for body, code := range map[string]int{
		`{"include":["abc"]}`:                          http.StatusBadRequest,
		`{"include":["` + files + `"]}`:                http.StatusBadRequest,
		`{"include":["` + shop + `"]}`:                 http.StatusNotFound,
		`{"include":["` + older + `"],"replace":true}`: http.StatusConflict,
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: path, cookie: c, body: body}); rec.Code != code {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "POST", path: path, cookie: c, body: `{"include":["` + db + `"],"replace":true}`})

	var r agentapi.BackupRestore
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &r) != nil || len(r.Parts) != 2 || r.Parts[1].Dir != r.Dir+backup.RestoreDumpDirSuffix {
		t.Fatalf("restore: %d %s", rec.Code, rec.Body)
	}

	r.State = agentapi.RestoreDone
	r.Parts[0].SafetySnapshot, r.SafetySnapshot = strings.Repeat("98", 32), strings.Repeat("98", 32)
	r.Parts[1].SafetySnapshot, r.Parts[1].DumpFile = strings.Repeat("99", 32), "blog_wp.sql"

	raw, _ := json.Marshal(r)
	if err := os.WriteFile(filepath.Join(lb.a.StatusDir, "restore-"+r.ID+".json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	importPath := "/api/v1/backups/restores/" + r.ID + "/import"
	if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: c, body: `{"database":"blog_wp","dump":"blog_none","replace":true}`}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "not_a_dump") {
		t.Errorf("unknown dump: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: importPath, cookie: c, body: `{"database":"blog_wp","dump":"blog_wp","replace":true}`}); rec.Code != http.StatusAccepted {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}

	if len(lb.imports) != 1 || lb.imports[0] != "blog_wp "+r.Dir+backup.RestoreDumpDirSuffix+"/blog_wp.sql replace" {
		t.Errorf("imports: %v", lb.imports)
	}

	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "backup.restore"}, 0, 5)
	if err != nil {
		t.Fatal(err)
	}

	found := false

	for _, en := range entries {
		if en.Action == "backup.restore" && strings.Contains(string(en.Detail), files+","+db) {
			found = true
		}
	}

	if !found {
		t.Errorf("audit: %+v", entries)
	}
}
