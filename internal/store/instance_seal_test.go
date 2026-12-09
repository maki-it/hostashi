// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/secrets"
)

func newBox(t *testing.T) *secrets.Box {
	t.Helper()

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}

	b, err := secrets.New(key)
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func mustSeal(t *testing.T, b *secrets.Box, plain, context string) []byte {
	t.Helper()

	s, err := b.Seal([]byte(plain), context)
	if err != nil {
		t.Fatal(err)
	}

	return s
}

type oldInstance struct {
	store          *Store
	box            *secrets.Box
	user, site, db int64
	dns            int64
}

// fillOldInstance builds a panel with a value in every sealed column, a
// setting of each kind and rows in tables that stay.
func fillOldInstance(t *testing.T) oldInstance {
	t.Helper()

	ctx := t.Context()
	now := time.Unix(2_000_000, 0)
	s := open(t, dbPath(t))
	box := newBox(t)

	u, err := s.CreateFirstUser(ctx, "kim", "hash")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.w.ExecContext(ctx, `UPDATE users SET totp_secret = ?, totp_pending_secret = ? WHERE id = ?`,
		mustSeal(t, box, "seed", secrets.TOTPContext(u.ID)), mustSeal(t, box, "next-seed", secrets.TOTPContext(u.ID)), u.ID); err != nil {
		t.Fatal(err)
	}

	if err := s.CreateSession(ctx, u.ID, bytes.Repeat([]byte{1}, 32), now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	site, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetAppEnv(ctx, site.ID, []SealedEnvVar{{Name: "API_KEY", Value: mustSeal(t, box, "k3y", secrets.AppEnvContext(site.ID, "API_KEY"))}}); err != nil {
		t.Fatal(err)
	}

	g := SiteGit{
		SiteID: site.ID, URL: "https://example.com/acme/blog.git", Branch: "main", DeployDir: "htdocs/blog.example.com",
		Keep: 5, BuildTimeout: 15 * time.Minute, Auth: "token", TokenUser: "x-access-token",
		Token:     mustSeal(t, box, "ghp_s3cr3t", secrets.GitContext(site.ID, secrets.GitToken)),
		SSHKey:    mustSeal(t, box, "-----BEGIN KEY-----", secrets.GitContext(site.ID, secrets.GitKey)),
		SSHPublic: "ssh-ed25519 AAAA hostashi-blog",
		WebhookID: "0123456789abcdef0123456789abcdef", WebhookSecret: mustSeal(t, box, "hook", secrets.GitContext(site.ID, secrets.GitHook)),
	}

	if err := s.SetSiteGit(ctx, g, now); err != nil {
		t.Fatal(err)
	}

	srv := newServer("db1")
	srv.Seal = func(id int64) ([]byte, error) { return box.Seal([]byte("dbpw"), secrets.DBServerContext(id)) }

	d, err := s.CreateDBServer(ctx, srv, now)
	if err != nil {
		t.Fatal(err)
	}

	a, err := s.CreateDNSAccount(ctx, NewDNSAccount{
		Label: "inwx", Provider: "inwx", Zones: []string{"example.com"},
		Seal: func(id int64) ([]byte, error) { return box.Seal([]byte(`{"user":"u"}`), secrets.DNSAccountContext(id)) },
	}, now)
	if err != nil {
		t.Fatal(err)
	}

	relay, _ := json.Marshal(map[string]any{
		"host": "smtp.example.com", "port": 587,
		passwordField: base64.StdEncoding.EncodeToString(mustSeal(t, box, "smtppw", secrets.SMTPContext)),
	})

	for k, v := range map[string]string{
		mailRelaySetting:              string(relay),
		"metrics.enabled":             "true",
		"acme.account.0123456789abcd": `"old-account"`,
		"firewall.rolledBackAudited":  "true",
	} {
		if err := s.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}

	for i := range 3 {
		if err := s.Audit(ctx, &u.ID, "site.create", "blog"+strconv.Itoa(i), nil); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.PutSiteSamples(ctx, HostTier5m, []SiteSample{{Site: "blog", At: now}}); err != nil {
		t.Fatal(err)
	}

	return oldInstance{store: s, box: box, user: u.ID, site: site.ID, db: d.ID, dns: a.ID}
}

func snapshot(t *testing.T, s *Store) string {
	t.Helper()

	p := filepath.Join(t.TempDir(), "panel.db")
	if err := s.CopyTo(t.Context(), p); err != nil {
		t.Fatal(err)
	}

	return p
}

func TestImportInstance(t *testing.T) {
	ctx := t.Context()
	old := fillOldInstance(t)
	schema, _ := old.store.SchemaVersion(ctx)
	path := snapshot(t, old.store)

	// A wrong old key fails before anything changes in the file.
	before, _ := os.ReadFile(path)

	if _, err := PrepareInstanceSnapshot(ctx, path, schema, newBox(t), newBox(t)); !errors.Is(err, ErrInstanceSnapshot) {
		t.Fatalf("wrong key: %v", err)
	}

	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("a failed preparation changed the snapshot")
	}

	if _, err := PrepareInstanceSnapshot(ctx, path, schema+1, old.box, newBox(t)); !errors.Is(err, ErrInstanceSnapshot) {
		t.Fatalf("other schema: %v", err)
	}

	box := newBox(t)

	n, err := PrepareInstanceSnapshot(ctx, path, schema, old.box, box)
	if err != nil {
		t.Fatal(err)
	}

	// Two TOTP seeds, three Git secrets, one env value, a database server,
	// a DNS account and the relay password.
	if n != 9 {
		t.Fatalf("resealed %d values", n)
	}

	if _, err := os.Stat(path + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("snapshot left a WAL file: %v", err)
	}

	// The new panel has its own first admin, a session and an ACME account.
	target := open(t, dbPath(t))

	admin, err := target.CreateFirstUser(ctx, "admin", "hash")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Unix(2_000_000, 0)
	if err := target.CreateSession(ctx, admin.ID, bytes.Repeat([]byte{2}, 32), now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if err := target.SetSetting(ctx, "acme.account.fedcba9876543210", `"new-account"`); err != nil {
		t.Fatal(err)
	}

	if err := target.Audit(ctx, &admin.ID, "instance.source.set", "old", nil); err != nil {
		t.Fatal(err)
	}

	triggers := func() string {
		t.Helper()

		var all string
		if err := target.db.QueryRowContext(ctx, `SELECT group_concat(sql, ';') FROM (SELECT sql FROM sqlite_schema WHERE type = 'trigger' ORDER BY name)`).Scan(&all); err != nil {
			t.Fatal(err)
		}

		return all
	}

	triggersBefore := triggers()

	if _, err := target.w.ExecContext(ctx, `INSERT INTO instance_migration (id, role, state, actor, started_at, updated_at) VALUES (1, 'target', 'importing', 'admin', 1, 1)`); err != nil {
		t.Fatal(err)
	}

	if err := target.ImportInstance(ctx, path); err != nil {
		t.Fatal(err)
	}

	count := func(q string, args ...any) int {
		t.Helper()

		var c int
		if err := target.db.QueryRowContext(ctx, q, args...).Scan(&c); err != nil {
			t.Fatal(err)
		}

		return c
	}

	if count(`SELECT count(*) FROM users`) != 1 || count(`SELECT count(*) FROM users WHERE username = 'kim' AND id = ?`, old.user) != 1 {
		t.Fatal("users not replaced")
	}

	if count(`SELECT count(*) FROM sessions`) != 0 || count(`SELECT count(*) FROM site_samples`) != 0 {
		t.Fatal("rows of tables that stay were imported or kept")
	}

	if count(`SELECT count(*) FROM settings WHERE key = 'acme.account.fedcba9876543210'`) != 1 ||
		count(`SELECT count(*) FROM settings WHERE key = 'acme.account.0123456789abcd'`) != 0 ||
		count(`SELECT count(*) FROM settings WHERE key = 'firewall.rolledBackAudited'`) != 0 ||
		count(`SELECT count(*) FROM settings WHERE key = 'metrics.enabled'`) != 1 {
		t.Fatal("settings")
	}

	// The old server's audit log keeps its ids; this panel's own entry
	// follows it without the account that is gone.
	if count(`SELECT count(*) FROM audit_log WHERE action = 'site.create' AND user_id = ? AND id <= 3`, old.user) != 3 ||
		count(`SELECT count(*) FROM audit_log WHERE action = 'instance.source.set' AND user_id IS NULL AND id > 3`) != 1 {
		t.Fatal("audit log")
	}

	if count(`SELECT count(*) FROM instance_migration WHERE state = 'importing' AND actor = 'admin'`) != 1 {
		t.Fatal("the import dropped this panel's migration state")
	}

	if triggers() != triggersBefore {
		t.Fatal("triggers changed")
	}

	if _, err := target.w.ExecContext(ctx, `DELETE FROM audit_log`); err == nil || !strings.Contains(err.Error(), "append-only") {
		t.Fatalf("audit log no longer append-only: %v", err)
	}

	opens := func(what string, sealed []byte, context, want string) {
		t.Helper()

		got, err := box.Open(sealed, context)
		if err != nil || string(got) != want {
			t.Errorf("%s: %q %v", what, got, err)
		}

		if _, err := old.box.Open(sealed, context); err == nil {
			t.Errorf("%s still opens with the old key", what)
		}
	}

	var totp, pending []byte
	if err := target.db.QueryRowContext(ctx, `SELECT totp_secret, totp_pending_secret FROM users WHERE id = ?`, old.user).Scan(&totp, &pending); err != nil {
		t.Fatal(err)
	}

	opens("totp", totp, secrets.TOTPContext(old.user), "seed")
	opens("pending totp", pending, secrets.TOTPContext(old.user), "next-seed")

	g, err := target.SiteGit(ctx, old.site)
	if err != nil {
		t.Fatal(err)
	}

	opens("git token", g.Token, secrets.GitContext(old.site, secrets.GitToken), "ghp_s3cr3t")
	opens("git key", g.SSHKey, secrets.GitContext(old.site, secrets.GitKey), "-----BEGIN KEY-----")
	opens("git hook", g.WebhookSecret, secrets.GitContext(old.site, secrets.GitHook), "hook")

	env, err := target.AppEnv(ctx, old.site)
	if err != nil || len(env) != 1 {
		t.Fatalf("env %v %v", env, err)
	}

	opens("app env", env[0].Value, secrets.AppEnvContext(old.site, "API_KEY"), "k3y")

	d, err := target.DBServerByName(ctx, "db1")
	if err != nil {
		t.Fatal(err)
	}

	opens("db server", d.SealedPassword, secrets.DBServerContext(old.db), "dbpw")

	var creds []byte
	if err := target.db.QueryRowContext(ctx, `SELECT credentials FROM dns_accounts WHERE id = ?`, old.dns).Scan(&creds); err != nil {
		t.Fatal(err)
	}

	opens("dns account", creds, secrets.DNSAccountContext(old.dns), `{"user":"u"}`)

	v, _, err := target.Setting(ctx, mailRelaySetting)
	if err != nil {
		t.Fatal(err)
	}

	var relay struct {
		Host     string `json:"host"`
		Password string `json:"password_sealed"`
	}

	if err := json.Unmarshal([]byte(v), &relay); err != nil || relay.Host != "smtp.example.com" {
		t.Fatalf("relay %s %v", v, err)
	}

	sealed, _ := base64.StdEncoding.DecodeString(relay.Password)
	opens("smtp", sealed, secrets.SMTPContext, "smtppw")

	// Now the panel has a site: a second import is refused.
	if err := target.ImportInstance(ctx, path); !errors.Is(err, ErrInstanceNotEmpty) {
		t.Fatalf("second import: %v", err)
	}
}

func TestImportInstanceRefusesOtherSchema(t *testing.T) {
	ctx := t.Context()
	old := fillOldInstance(t)
	path := snapshot(t, old.store)

	if _, err := old.store.w.ExecContext(ctx, `PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}

	other := snapshot(t, old.store)

	target := open(t, dbPath(t))
	if err := target.ImportInstance(ctx, other); !errors.Is(err, ErrInstanceSnapshot) {
		t.Fatalf("other schema: %v", err)
	}

	// The connection is usable again, foreign keys on, nothing attached.
	if err := target.ImportInstance(ctx, path); err != nil {
		t.Fatal(err)
	}

	var fk int
	if err := target.w.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign keys %d %v", fk, err)
	}
}

// TestMovingTablesReferenceOnlyMovingTables: the import empties the tables
// that stay and copies the others, which holds only while no moving row
// points at a row that stays behind.
func TestMovingTablesReferenceOnlyMovingTables(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()

	for _, name := range sortedTables(true) {
		rows, err := s.db.QueryContext(ctx, `SELECT "table" FROM pragma_foreign_key_list(?)`, name)
		if err != nil {
			t.Fatal(err)
		}

		for rows.Next() {
			var parent string
			if err := rows.Scan(&parent); err != nil {
				t.Fatal(err)
			}

			if !InstanceTables[parent].Move {
				t.Errorf("%s moves but references %s, which stays", name, parent)
			}
		}

		_ = rows.Close()
	}
}

// TestKeptTablesReferenceNothing: a table whose rows the importing panel
// keeps must not point at rows the import replaces.
func TestKeptTablesReferenceNothing(t *testing.T) {
	s := open(t, dbPath(t))

	for name, c := range InstanceTables {
		if !c.Keep {
			continue
		}

		var n int
		if err := s.db.QueryRowContext(t.Context(), `SELECT count(*) FROM pragma_foreign_key_list(?)`, name).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s is kept by the import but has %d foreign keys (%v)", name, n, err)
		}
	}
}

// notSealed are BLOB columns of moving tables that hold no sealed value:
// hashes, public data and file contents.
var notSealed = map[string]bool{
	"users.password_hash": true, "recovery_codes.code_hash": true, "passkeys.credential_id": true,
	"webauthn_handles.handle": true, "api_tokens.token_hash": true, "status_page_files.content": true,
}

// TestSealedColumnsComplete fails when a moving table gets a BLOB column
// that is neither in sealedColumns nor known to hold no secret, and when
// sealedColumns names a column that is gone or in a table that stays.
func TestSealedColumnsComplete(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()

	sealed := map[string]bool{}

	for _, c := range sealedColumns {
		if !InstanceTables[c.table].Move {
			t.Errorf("sealed column %s.%s is in a table that stays", c.table, c.column)
		}

		sealed[c.table+"."+c.column] = true
	}

	found := map[string]bool{}

	for _, name := range sortedTables(true) {
		rows, err := s.db.QueryContext(ctx, `SELECT name, upper(type) FROM pragma_table_info(?)`, name)
		if err != nil {
			t.Fatal(err)
		}

		for rows.Next() {
			var col, typ string
			if err := rows.Scan(&col, &typ); err != nil {
				t.Fatal(err)
			}

			id := name + "." + col
			found[id] = true

			if typ == "BLOB" && !sealed[id] && !notSealed[id] {
				t.Errorf("%s is a BLOB column: add it to sealedColumns if it holds a sealed value, else to notSealed (ADR-0094)", id)
			}
		}

		_ = rows.Close()
	}

	for id := range sealed {
		if !found[id] {
			t.Errorf("sealedColumns names %s, which is not a column of a moving table", id)
		}
	}
}

// sealCallSites lists every call of a two-argument Seal outside tests, by
// file and function, with how the instance migration handles its value. A
// new call fails TestSealCallSites until it is listed here, after its value
// is in sealedColumns, in the relay setting, or in a table that stays.
var sealCallSites = map[string]string{
	"internal/acme/acme.go:Save":                       "ACME account key, a setting that stays (settingStays)",
	"internal/auth/service.go:TOTPEnroll":              "users.totp_secret",
	"internal/auth/service.go:TOTPReplaceStart":        "users.totp_pending_secret",
	"internal/cpmigrate/cpmigrate.go:Upload":           "cloudpanel_reports, stays",
	"internal/hosting/appenv.go:SetAppEnv":             "site_app_env.value",
	"internal/hosting/dbservers.go:addDBServer":        "wrapper, sealed in RemoteDBServers.Seal",
	"internal/hosting/dbservers.go:Seal":               "db_servers.admin_password",
	"internal/hosting/dnsaccounts.go:AddDNSAccount":    "wrapper, sealed in DNSProviders.Seal",
	"internal/hosting/dnsaccounts.go:UpdateDNSAccount": "wrapper, sealed in DNSProviders.Seal",
	"internal/hosting/dnsaccounts.go:Seal":             "dns_accounts.credentials",
	"internal/hosting/git.go:SetGit":                   "site_git.token",
	"internal/hosting/git.go:newDeployKey":             "site_git.ssh_key",
	"internal/hosting/git_webhook.go:SetGitWebhook":    "site_git.webhook_secret",
	"internal/mail/outbox.go:Enqueue":                  "mail_outbox, stays",
	"internal/store/instance_seal.go:reseal":           "the instance migration itself",
	"internal/mail/store.go:Save":                      "mail.relay setting (resealMailRelay)",
	"internal/sitemail/panel.go:keys":                  "site_mail_dkim.rsa and site_mail_dkim.ed25519",
}

func TestSealCallSites(t *testing.T) {
	root := filepath.Join("..", "..")
	fset := token.NewFileSet()
	seen := map[string]bool{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if n := d.Name(); n == "node_modules" || n == ".git" || n == "web" || n == "secrets" {
				return filepath.SkipDir
			}

			return nil
		}

		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}

		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)

		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}

			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 2 {
					return true
				}

				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Seal" {
					seen[rel+":"+fn.Name.Name] = true
				}

				return true
			})
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var missing, gone []string

	for k := range seen {
		if _, ok := sealCallSites[k]; !ok {
			missing = append(missing, k)
		}
	}

	for k := range sealCallSites {
		if !seen[k] {
			gone = append(gone, k)
		}
	}

	slices.Sort(missing)
	slices.Sort(gone)

	for _, k := range missing {
		t.Errorf("new Seal call in %s: make sure an instance migration seals its value again (sealedColumns), then list it in sealCallSites (ADR-0094)", k)
	}

	for _, k := range gone {
		t.Errorf("sealCallSites lists %s, which no longer calls Seal", k)
	}

	_ = context.Background
}

func TestIdentRefusesOtherNames(t *testing.T) {
	if got := ident("site_app_env"); got != `"site_app_env"` {
		t.Fatalf("ident %s", got)
	}

	for _, bad := range []string{"", `x"; DROP TABLE users; --`, "Users", "a b", "mig.settings"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("ident(%q) did not panic", bad)
				}
			}()

			_ = ident(bad)
		}()
	}
}

func TestPrepareInstanceSnapshotMailRelay(t *testing.T) {
	for name, tc := range map[string]struct {
		value string
		n     int
		fails bool
	}{
		"email off":        {value: "null"},
		"no password":      {value: `{"host":"smtp.example.com"}`},
		"empty password":   {value: `{"host":"smtp.example.com","password_sealed":""}`},
		"not base64":       {value: `{"password_sealed":"%%%"}`, fails: true},
		"not an object":    {value: `[1]`, fails: true},
		"password no text": {value: `{"password_sealed":1}`, fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()

			s := open(t, dbPath(t))
			if err := s.SetSetting(ctx, mailRelaySetting, tc.value); err != nil {
				t.Fatal(err)
			}

			schema, _ := s.SchemaVersion(ctx)

			n, err := PrepareInstanceSnapshot(ctx, snapshot(t, s), schema, newBox(t), newBox(t))
			if tc.fails != (err != nil) || n != tc.n {
				t.Fatalf("%d %v", n, err)
			}
		})
	}
}
