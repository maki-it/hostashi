// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestSetWordPressDatabase(t *testing.T) {
	s, _, st := newService(t)
	ctx := t.Context()

	if _, err := s.SetWordPressDatabase(ctx, 1, "blog", "blog_wp", "blog_wp"); !errors.Is(err, ErrNoWordPress) {
		t.Fatalf("without agent: %v", err)
	}

	f := &fakeWP{}
	s.EnableWordPress(f)

	for _, n := range []string{"blog", "shop"} {
		if _, err := s.Create(ctx, 1, CreateRequest{Name: n, PHP: "8.4", Domains: []string{n + ".example.com"}}); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := s.CreateDatabase(ctx, 1, NewDatabase{Site: "blog", Name: "blog_wp", User: "blog_wp"}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.CreateDatabase(ctx, 1, NewDatabase{Site: "shop", Name: "shop_wp", User: "shop_wp"}); err != nil {
		t.Fatal(err)
	}

	// No wp-config.php yet.
	if _, err := s.SetWordPressDatabase(ctx, 1, "blog", "blog_wp", "blog_wp"); !errors.Is(err, ErrNoWPConfig) {
		t.Fatalf("no wp-config.php: %v", err)
	}

	f.config = true

	for name, c := range map[string][3]string{
		"other site's database": {"blog", "shop_wp", "shop_wp"},
		"other database's user": {"blog", "blog_wp", "shop_wp"},
		"unknown database":      {"blog", "nope", "blog_wp"},
	} {
		if _, err := s.SetWordPressDatabase(ctx, 1, c[0], c[1], c[2]); !errors.Is(err, ErrDatabaseNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := s.SetWordPressDatabase(ctx, 1, "blog", "a;b", "blog_wp"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad name: %v", err)
	}

	if len(f.dbConfigs) != 0 {
		t.Fatalf("started %+v", f.dbConfigs)
	}

	got, err := s.SetWordPressDatabase(ctx, 1, "blog", "blog_wp", "blog_wp")
	if err != nil {
		t.Fatal(err)
	}

	if got.Host != "localhost" || !strings.HasPrefix(got.Backup, ".hostashi/import/wp-config-") || got.Status.State != "running" || len(f.dbConfigs) != 1 {
		t.Fatalf("start %+v", got)
	}

	req := f.dbConfigs[0]
	if req.Database != "blog_wp" || req.User != "blog_wp" || req.PHP != "8.4" || len(req.Password) < agentapi.MinWPPassword {
		t.Fatalf("request %+v", req)
	}

	var n int
	if err := st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE action = ?`, "site.wordpress.database", &n); err != nil || n != 1 {
		t.Fatalf("audit %d %v", n, err)
	}

	if err := st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE instr(detail, ?) > 0`, req.Password, &n); err != nil || n != 0 {
		t.Fatalf("password in the audit log: %d %v", n, err)
	}
}
