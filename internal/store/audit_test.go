// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func auditFixture(t *testing.T) *Store {
	t.Helper()

	s := open(t, dbPath(t))
	ctx := context.Background()

	u, err := s.CreateFirstUser(ctx, "kim", "hash")
	if err != nil {
		t.Fatal(err)
	}

	for _, r := range []struct {
		at, action, target, detail string
		user                       bool
	}{
		{"2026-11-01T10:00:00.000Z", "login", "kim", `{"ip":"192.0.2.1"}`, true},
		{"2026-11-02T10:00:00.000Z", "site.create", "Shop", `{}`, true},
		{"2026-11-03T10:00:00.000Z", "site.cert.upload", "shop", `{"source":"own"}`, true},
		{"2026-11-04T10:00:00.000Z", "site.certificate", "blog", `{}`, true},
		{"2026-11-05T10:00:00.000Z", "login.failed", "a%b_c", `{"ip":"192.0.2.9"}`, false},
		{"2026-11-06T10:00:00.000Z", "sitex.create", "abc", `{}`, true},
	} {
		var uid any
		if r.user {
			uid = u.ID
		}

		if err := s.RawExec(ctx, `INSERT INTO audit_log (at, user_id, actor, action, target, detail)
			VALUES (?, ?, coalesce((SELECT username FROM users WHERE id = ?), ''), ?, ?, ?)`,
			r.at, uid, uid, r.action, r.target, r.detail); err != nil {
			t.Fatal(err)
		}
	}

	return s
}

func auditIDs(es []AuditEntry) []int64 {
	out := make([]int64, 0, len(es))
	for _, e := range es {
		out = append(out, e.ID)
	}

	return out
}

func TestAuditEntriesFilter(t *testing.T) {
	s := auditFixture(t)
	ctx := context.Background()

	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC) }

	for name, tc := range map[string]struct {
		f    AuditFilter
		want []int64
	}{
		"all newest first": {AuditFilter{}, []int64{6, 5, 4, 3, 2, 1}},
		// "site" matches site.* but neither sitex.create nor a longer word.
		"action prefix":      {AuditFilter{Action: "site"}, []int64{4, 3, 2}},
		"action exact":       {AuditFilter{Action: "site.cert"}, []int64{3}},
		"action no wildcard": {AuditFilter{Action: "site_"}, nil},
		"action leaf":        {AuditFilter{Action: "login"}, []int64{5, 1}},
		"actor":              {AuditFilter{Actor: "kim"}, []int64{6, 4, 3, 2, 1}},
		"actor none":         {AuditFilter{Actor: "Kim"}, nil},
		"target case":        {AuditFilter{Target: "SHOP"}, []int64{3, 2}},
		"target wildcards":   {AuditFilter{Target: "%"}, []int64{5}},
		"target underscore":  {AuditFilter{Target: "b_c"}, []int64{5}},
		"target literal _":   {AuditFilter{Target: "_"}, []int64{5}},
		"since":              {AuditFilter{Since: day(5)}, []int64{6, 5}},
		"until exclusive":    {AuditFilter{Until: day(2).Add(10 * time.Hour)}, []int64{1}},
		"range":              {AuditFilter{Since: day(2), Until: day(4)}, []int64{3, 2}},
		"combined":           {AuditFilter{Action: "site", Target: "shop", Since: day(3)}, []int64{3}},
	} {
		t.Run(name, func(t *testing.T) {
			got, more, err := s.AuditEntries(ctx, tc.f, 0, 50)
			if err != nil {
				t.Fatal(err)
			}

			if more || !slices.Equal(auditIDs(got), tc.want) {
				t.Errorf("got %v more=%v, want %v", auditIDs(got), more, tc.want)
			}
		})
	}
}

func TestAuditEntriesPaging(t *testing.T) {
	s := auditFixture(t)
	ctx := context.Background()

	var (
		all    []int64
		before int64
	)

	for range 10 {
		page, more, err := s.AuditEntries(ctx, AuditFilter{}, before, 4)
		if err != nil {
			t.Fatal(err)
		}

		all = append(all, auditIDs(page)...)

		if !more {
			break
		}

		before = page[len(page)-1].ID
	}

	if !slices.Equal(all, []int64{6, 5, 4, 3, 2, 1}) {
		t.Fatalf("pages: %v", all)
	}

	// The page holds exactly the rest: no further page.
	page, more, err := s.AuditEntries(ctx, AuditFilter{}, 3, 2)
	if err != nil || more || !slices.Equal(auditIDs(page), []int64{2, 1}) {
		t.Fatalf("last page: %v %v %v", auditIDs(page), more, err)
	}

	if _, _, err := s.AuditEntries(ctx, AuditFilter{}, 0, 0); err == nil {
		t.Error("limit 0 accepted")
	}
}

func TestAuditEntryFields(t *testing.T) {
	s := auditFixture(t)
	ctx := context.Background()

	got, _, err := s.AuditEntries(ctx, AuditFilter{Action: "login"}, 0, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}

	failed, login := got[0], got[1]
	if failed.UserID != nil || failed.Actor != "" || string(failed.Detail) != `{"ip":"192.0.2.9"}` {
		t.Errorf("failed login: %+v", failed)
	}

	if login.UserID == nil || *login.UserID != 1 || login.Actor != "kim" || login.Target != "kim" ||
		!login.At.Equal(time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)) || login.At.Location() != time.UTC {
		t.Errorf("login: %+v", login)
	}

	// An entry written by Audit reads back with its time.
	if err := s.Audit(ctx, nil, "audit.export", "", map[string]string{"format": "csv"}); err != nil {
		t.Fatal(err)
	}

	got, _, err = s.AuditEntries(ctx, AuditFilter{Action: "audit"}, 0, 1)
	if err != nil || len(got) != 1 || time.Since(got[0].At) > time.Minute || string(got[0].Detail) != `{"format":"csv"}` {
		t.Fatalf("new entry: %+v %v", got, err)
	}
}

func TestEachAuditEntry(t *testing.T) {
	s := auditFixture(t)
	ctx := context.Background()

	var ids []int64

	err := s.EachAuditEntry(ctx, AuditFilter{Action: "site"}, func(e AuditEntry) error {
		ids = append(ids, e.ID)

		return nil
	})
	if err != nil || !slices.Equal(ids, []int64{2, 3, 4}) {
		t.Fatalf("oldest first: %v %v", ids, err)
	}

	stop := errors.New("stop")
	n := 0

	err = s.EachAuditEntry(ctx, AuditFilter{}, func(AuditEntry) error {
		n++

		return stop
	})
	if !errors.Is(err, stop) || n != 1 {
		t.Fatalf("stop: %v after %d", err, n)
	}
}

func TestAuditActions(t *testing.T) {
	s := auditFixture(t)

	got, err := s.AuditActions(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	want := []string{"login", "login.failed", "site.cert.upload", "site.certificate", "site.create", "sitex.create"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v", got)
	}
}

func TestAuditIPAndDiff(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := context.Background()

	u, err := s.CreateFirstUser(ctx, "kim", "hash")
	if err != nil {
		t.Fatal(err)
	}

	// Without a request there is no address.
	if err := s.Audit(ctx, nil, "cron.run", "shop", nil); err != nil {
		t.Fatal(err)
	}

	rctx := WithClientIP(ctx, "::ffff:192.0.2.7")
	diff := DiffOf(map[string]string{"php": "8.3", "workers": "4"}, map[string]string{"php": "8.4", "workers": "4", "hsts": "on"})

	if err := s.AuditChange(rctx, &u.ID, "site.update", "shop", map[string]string{"php": "8.4"}, diff); err != nil {
		t.Fatal(err)
	}

	got, _, err := s.AuditEntries(ctx, AuditFilter{}, 0, 10)
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}

	if got[1].IP != "" || string(got[1].Diff) != "{}" {
		t.Errorf("background entry: ip %q diff %s", got[1].IP, got[1].Diff)
	}

	if got[0].IP != "192.0.2.7" || string(got[0].Diff) != `{"hsts":{"old":null,"new":"on"},"php":{"old":"8.3","new":"8.4"}}` {
		t.Errorf("change: ip %q diff %s", got[0].IP, got[0].Diff)
	}

	byIP, _, err := s.AuditEntries(ctx, AuditFilter{IP: "192.0.2.7"}, 0, 10)
	if err != nil || len(byIP) != 1 || byIP[0].ID != got[0].ID {
		t.Errorf("ip filter: %v %v", byIP, err)
	}

	for name, q := range map[string]string{
		"update ip":   `UPDATE audit_log SET ip = '198.51.100.1'`,
		"update diff": `UPDATE audit_log SET diff = '{}'`,
		"bad diff":    `INSERT INTO audit_log (action, diff) VALUES ('x', '[]')`,
		"long ip":     `INSERT INTO audit_log (action, ip) VALUES ('x', '` + strings.Repeat("1", 46) + `')`,
	} {
		if err := s.RawExec(ctx, q); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestWithClientIP(t *testing.T) {
	ctx := context.Background()

	for in, want := range map[string]string{
		"192.0.2.1": "192.0.2.1", "2001:db8::1": "2001:db8::1", "::ffff:10.0.0.1": "10.0.0.1",
		"": "", "localhost": "", "192.0.2.1:80": "",
	} {
		if got := ClientIP(WithClientIP(ctx, in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestAuditMarksTheAPIToken(t *testing.T) {
	s := open(t, dbPath(t))
	tok := WithAPIToken(t.Context(), 7, "wordpress")

	cases := []struct {
		name string
		ctx  context.Context
		want map[string]string
	}{
		{"session", t.Context(), map[string]string{"via": "x"}},
		// The marks win over detail keys of the same name.
		{"token", tok, map[string]string{"via": "token", "apiToken": "wordpress", "apiTokenId": "7"}},
		{"mcp", WithMCPTool(tok, "purge_site_page_cache"), map[string]string{"via": "mcp", "mcpTool": "purge_site_page_cache", "apiToken": "wordpress", "apiTokenId": "7"}},
		{"bulk", WithBulk(t.Context(), "AAAAAAAAAAAAAAAAAAAA-_"), map[string]string{"via": "x", "bulk": "AAAAAAAAAAAAAAAAAAAA-_"}},
		// A bulk mark of the wrong form is dropped, not stored.
		{"badbulk", WithBulk(t.Context(), "short"), map[string]string{"via": "x"}},
	}

	for _, c := range cases {
		if err := s.Audit(c.ctx, nil, "test."+c.name, "alpha", map[string]string{"via": "x"}); err != nil {
			t.Fatal(err)
		}

		got, _, err := s.AuditEntries(t.Context(), AuditFilter{Action: "test." + c.name}, 0, 10)
		if err != nil || len(got) != 1 {
			t.Fatalf("%s: %v %v", c.name, got, err)
		}

		var d map[string]string
		if err := json.Unmarshal(got[0].Detail, &d); err != nil {
			t.Fatal(err)
		}

		if len(d) != len(c.want) {
			t.Errorf("%s: %v, want %v", c.name, d, c.want)
		}

		for k, v := range c.want {
			if d[k] != v {
				t.Errorf("%s: %s = %q, want %q", c.name, k, d[k], v)
			}
		}
	}

	if got, _, err := s.AuditEntries(t.Context(), AuditFilter{Via: "token"}, 0, 10); err != nil || len(got) != 1 || got[0].Action != "test.token" {
		t.Fatalf("via token: %v %v", got, err)
	}

	if got, _, err := s.AuditEntries(t.Context(), AuditFilter{Bulk: "AAAAAAAAAAAAAAAAAAAA-_"}, 0, 10); err != nil || len(got) != 1 || got[0].Action != "test.bulk" {
		t.Fatalf("bulk: %v %v", got, err)
	}
}

func TestValidBulkID(t *testing.T) {
	for id, want := range map[string]bool{
		"AAAAAAAAAAAAAAAAAAAA-_":  true,
		"abcdefghijklmnopqrstuv":  true,
		"":                        false,
		"AAAAAAAAAAAAAAAAAAAAA":   false,
		"AAAAAAAAAAAAAAAAAAAAAAA": false,
		"AAAAAAAAAAAAAAAAAAAA+/":  false,
		"AAAAAAAAAAAAAAAAAAAA\n_": false,
		"AAAAAAAAAAAAAAAAAAAAä":   false,
	} {
		if got := ValidBulkID(id); got != want {
			t.Errorf("ValidBulkID(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestDiffOf(t *testing.T) {
	if d := DiffOf(map[string]string{"a": "1"}, map[string]string{"a": "1"}); len(d) != 0 {
		t.Errorf("equal: %v", d)
	}

	if d := DiffOf(nil, nil); len(d) != 0 {
		t.Errorf("nil: %v", d)
	}

	d := DiffOf(map[string]string{"gone": "x", "same": "s", "empty": ""}, map[string]string{"same": "s", "empty": "now", "new": ""})
	if len(d) != 3 || d["gone"].New != nil || *d["gone"].Old != "x" || *d["empty"].Old != "" || *d["empty"].New != "now" ||
		d["new"].Old != nil || *d["new"].New != "" {
		t.Errorf("diff: %+v", d)
	}
}

func TestAuditIPBackfill(t *testing.T) {
	ctx := context.Background()

	// A database at 0043 with entries that kept the address in detail.ip.
	old := fstest.MapFS{}

	entries, err := fs.ReadDir(embedded, "migrations")
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range entries {
		if e.Name() < "0044" {
			b, err := fs.ReadFile(embedded, "migrations/"+e.Name())
			if err != nil {
				t.Fatal(err)
			}

			old["migrations/"+e.Name()] = &fstest.MapFile{Data: b}
		}
	}

	db, err := sql.Open("sqlite", dsn(dbPath(t), false))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	if err := migrate(ctx, db, old); err != nil {
		t.Fatal(err)
	}

	for _, detail := range []string{`{"ip":"192.0.2.5"}`, `{"ip":7}`, `{}`, `{"ip":"` + strings.Repeat("1", 46) + `"}`} {
		if _, err := db.ExecContext(ctx, `INSERT INTO audit_log (action, detail) VALUES ('login', ?)`, detail); err != nil {
			t.Fatal(err)
		}
	}

	if err := migrate(ctx, db, embedded); err != nil {
		t.Fatal(err)
	}

	rows, err := db.QueryContext(ctx, `SELECT ip, diff FROM audit_log ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = rows.Close() }()

	var got []string

	for rows.Next() {
		var ip, diff string
		if err := rows.Scan(&ip, &diff); err != nil {
			t.Fatal(err)
		}

		got = append(got, ip+"|"+diff)
	}

	if want := []string{"192.0.2.5|{}", "|{}", "|{}", "|{}"}; !slices.Equal(got, want) {
		t.Errorf("after 0044: %q, want %q", got, want)
	}
}
