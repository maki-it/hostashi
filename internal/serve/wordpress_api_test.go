// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
)

type stubWP struct {
	reqs []agentapi.WPInstallRequest
	err  error
	// st, when set, is the status the agent reports.
	st        *agentapi.WPInstallStatus
	dbConfigs []agentapi.WPDBConfigRequest
}

func (s *stubWP) WPInstallStart(_ context.Context, req agentapi.WPInstallRequest) (agentapi.WPInstallStatus, error) {
	if s.err != nil {
		return agentapi.WPInstallStatus{}, s.err
	}

	s.reqs = append(s.reqs, req)

	return agentapi.WPInstallStatus{Site: req.Site, State: "running"}, nil
}

func (s *stubWP) WPDBConfigStart(_ context.Context, req agentapi.WPDBConfigRequest) (agentapi.WPInstallStatus, error) {
	s.dbConfigs = append(s.dbConfigs, req)

	return agentapi.WPInstallStatus{Site: req.Site, State: "running"}, nil
}

func (s *stubWP) WPInstallStatus(_ context.Context, req agentapi.WPStatusRequest) (agentapi.WPInstallStatus, error) {
	if s.st != nil {
		return *s.st, nil
	}

	return agentapi.WPInstallStatus{Site: req.Site, State: "failed", Error: "core install failed", Log: "Error: no database"}, nil
}

func TestWordPressOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	const body = `{"locale":"en_US","title":"Blog","adminUser":"kim","adminEmail":"kim@example.com"}`

	for _, b := range []string{
		`{"name":"blog","php":"8.4","domains":["blog.example.com"]}`,
		`{"name":"docs","domains":["docs.example.com"]}`,
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: b}); rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
	}

	// Without the agent part, the routes say so.
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress", cookie: c, body: body}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "wordpress_unavailable") {
		t.Fatalf("unavailable: %d %s", rec.Code, rec.Body)
	}

	wp := &stubWP{}
	e.sites.EnableWordPress(wp)

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress", cookie: c, body: body})
	if rec.Code != http.StatusAccepted || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("start: %d %s", rec.Code, rec.Body)
	}

	var got wordPressStartJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.State != "running" || got.Database != "blog_wp" ||
		got.AdminPassword == "" || got.AdminPassword != wp.reqs[0].AdminPassword {
		t.Fatalf("start: %+v %v", got, err)
	}

	// The panel keeps no copy: the status never shows the password.
	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/wordpress", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"failed"`) || strings.Contains(rec.Body.String(), got.AdminPassword) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}

	// How an installed WordPress uses the object cache (ADR-0080 part 5).
	for st, want := range map[agentapi.WPInstallStatus]string{
		{State: "none", Installed: true}: `"objectCache":{"connected":false}`,
		{State: "none", Installed: true, ObjectCacheDropIn: agentapi.WPRedisDropIn, ObjectCacheSocket: true}: `"objectCache":{"connected":true}`,
		{State: "none", Installed: true, ObjectCacheDropIn: agentapi.WPRedisDropIn}:                          `"objectCache":{"connected":false}`,
		{State: "none", Installed: true, ObjectCacheDropIn: "W3 Total Cache"}:                                `"objectCache":{"connected":false,"otherDropIn":"W3 Total Cache"}`,
	} {
		wp.st = &st

		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/wordpress", cookie: c})
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) {
			t.Errorf("%+v: %d %s", st, rec.Code, rec.Body)
		}
	}

	wp.st = nil

	for name, tc := range map[string]struct {
		site, body string
		code       int
	}{
		"static site":  {"docs", body, http.StatusConflict},
		"unknown site": {"none", body, http.StatusNotFound},
		"admin user":   {"blog", strings.Replace(body, `"kim"`, `"admin"`, 1), http.StatusUnprocessableEntity},
		"language":     {"blog", strings.Replace(body, "en_US", "fr_FR", 1), http.StatusUnprocessableEntity},
		"unknown key":  {"blog", strings.Replace(body, "{", `{"dbHost":"db.example.com",`, 1), http.StatusBadRequest},
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/" + tc.site + "/wordpress", cookie: c, body: tc.body}); rec.Code != tc.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	// The agent refuses a document root with files: 409 with its reason.
	wp.err = &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "the document root is not empty"}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress", cookie: c, body: body}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "not empty") {
		t.Fatalf("not empty: %d %s", rec.Code, rec.Body)
	}

	// A token needs databases:write as well, for the install and the
	// reinstall.
	tok := e.createToken(t, c, `{"name":"wp","scopes":["sites:read","sites:write"]}`)
	for _, p := range []string{"/api/v1/sites/blog/wordpress", "/api/v1/sites/blog/wordpress/reinstall"} {
		if rec := e.do(t, reqOpts{method: "POST", path: p, header: bearerHeader(tok.Token), body: body}); rec.Code != http.StatusForbidden ||
			!strings.Contains(rec.Body.String(), "databases:write") {
			t.Fatalf("scope %s: %d %s", p, rec.Code, rec.Body)
		}
	}

	// Writing a database into an existing wp-config.php: only with one,
	// only a database of the site and one of its users, and a token needs
	// databases:write too. The new password is never answered.
	const dbPath = "/api/v1/sites/blog/wordpress/database"

	dbBody := `{"database":"blog_wp","user":"blog_wp"}`

	if rec := e.do(t, reqOpts{method: "POST", path: dbPath, cookie: c, body: dbBody}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "no_wp_config") {
		t.Fatalf("without wp-config.php: %d %s", rec.Code, rec.Body)
	}

	wp.st = &agentapi.WPInstallStatus{State: "succeeded", Installed: true, Config: true, Database: "old_wp", DBUser: "old_wp", DBHost: "127.0.0.1"}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/wordpress", cookie: c}); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"config":true,"dbUser":"old_wp","dbHost":"127.0.0.1"`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: dbPath, header: bearerHeader(tok.Token), body: dbBody}); rec.Code != http.StatusForbidden {
		t.Fatalf("scope: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: dbPath, cookie: c, body: `{"database":"nope","user":"blog_wp"}`}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown database: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: dbPath, cookie: c, body: dbBody})
	if rec.Code != http.StatusAccepted || len(wp.dbConfigs) != 1 || strings.Contains(rec.Body.String(), wp.dbConfigs[0].Password) ||
		!strings.Contains(rec.Body.String(), `"host":"localhost","backup":".hostashi/import/wp-config-`) {
		t.Fatalf("set database: %d %s", rec.Code, rec.Body)
	}

	wp.st = nil

	// The reinstall needs the site's name as confirmation.
	wp.err = nil
	reinstall := strings.Replace(body, "{", `{"confirm":"blog",`, 1)

	for name, b := range map[string]string{
		"no confirm":    body,
		"wrong confirm": strings.Replace(body, "{", `{"confirm":"blog.example.com",`, 1),
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/reinstall", cookie: c, body: b}); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	n := len(wp.reqs)

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/reinstall", cookie: c, body: reinstall})
	if rec.Code != http.StatusAccepted || len(wp.reqs) != n+1 || !wp.reqs[n].Reinstall || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("reinstall: %d %s", rec.Code, rec.Body)
	}
}
