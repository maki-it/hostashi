// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"testing"

	"github.com/maki-it/hostashi/internal/store"
)

func TestProxySiteSnippets(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "app", Domains: []string{"app.example.com"}, Proxy: &store.SiteProxy{Target: "http://10.0.0.5:8080/base"}, ProxyPrivate: true}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "old", Domains: []string{"old.example.com"}, Redirect: &store.SiteRedirect{Target: "https://new.example.com", Status: 301}}); err != nil {
		t.Fatal(err)
	}

	server := "location /ws/ {\n    proxy_pass http://10.0.0.5:8080/socket/;\n    proxy_read_timeout 1h;\n}\n"

	sn, err := s.SetSnippets(ctx, 1, "app", server, "proxy_read_timeout 120s;")
	if err != nil || sn.Server != server {
		t.Fatalf("set: %+v %v", sn, err)
	}

	// The check runs without an account, with the target as own target.
	req := ag.snippetReqs[len(ag.snippetReqs)-1]
	if req.Proxy == nil || req.Proxy.Target != "http://10.0.0.5:8080/base" || req.PHP || len(req.Domains) == 0 {
		t.Fatalf("check request: %+v", req)
	}

	var ws *struct{ server, root string }

	for _, w := range ag.web.Sites {
		if w.User == "app" && w.Snippets != nil {
			ws = &struct{ server, root string }{w.Snippets.Server, w.Snippets.Root}
		}

		if w.User == "old" && w.Snippets != nil {
			t.Fatalf("redirect site got snippets: %+v", w)
		}
	}

	if ws == nil || ws.server != server || ws.root != "proxy_read_timeout 120s;" {
		t.Fatalf("web state: %+v", ag.web.Sites)
	}

	var se *SnippetError

	for name, c := range map[string]struct{ server, root string }{
		"file":      {"location /x/ { alias /home/app/; }", ""},
		"own host":  {"", "proxy_set_header Host evil.example;"},
		"own pass":  {"", "proxy_pass http://10.0.0.5:8080;"},
		"own in if": {"location /x/ { if ($arg_a) { proxy_pass http://10.0.0.5:8080; } }", ""},
	} {
		if _, err := s.SetSnippets(ctx, 1, "app", c.server, c.root); !errors.As(err, &se) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := s.SetSnippets(ctx, 1, "old", "add_header X-A b;", ""); !errors.Is(err, ErrSiteType) {
		t.Fatalf("redirect: %v", err)
	}

	// The CloudPanel draft gets the own target and no home (ADR-0086).
	tg, err := s.SnippetTarget(ctx, "app")
	if err != nil || !tg.NoFiles || tg.Upstream != "http://10.0.0.5:8080" || tg.Home != "" {
		t.Fatalf("draft target: %+v %v", tg, err)
	}

	if _, err := s.SnippetTarget(ctx, "old"); !errors.Is(err, ErrSiteType) {
		t.Fatalf("redirect draft target: %v", err)
	}
}
