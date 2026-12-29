// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestGitOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["blog.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/git", cookie: c})

	var v gitJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &v); rec.Code != http.StatusOK || err != nil || v.Configured || v.Branch != "main" || v.BuildTimeoutMinutes != 15 {
		t.Fatalf("defaults: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/nope/git", cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("missing site: %d", rec.Code)
	}

	base := `"branch":"main","deployDir":"htdocs","keep":5,"buildTimeoutMinutes":15`

	for body, want := range map[string]int{
		`{"url":"file:///srv/x","auth":"none",` + base + `}`:                                                                          http.StatusUnprocessableEntity,
		`{"url":"https://github.com/a/b","auth":"token",` + base + `}`:                                                                http.StatusUnprocessableEntity,
		`{"url":"https://github.com/a/b","auth":"none","branch":"main","deployDir":"../x","keep":5,"buildTimeoutMinutes":15}`:         http.StatusUnprocessableEntity,
		`{"url":"https://github.com/a/b","auth":"none",` + base + `,"buildTimeoutMinutes":0}`:                                         http.StatusUnprocessableEntity,
		`{"url":"git@github.com:acme/blog.git","auth":"ssh",` + base + `,"shared":[".env"],"commands":["composer install --no-dev"]}`: http.StatusOK,
	} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/git", cookie: c, body: body}); rec.Code != want {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/git", cookie: c})
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil || !v.Configured || !strings.HasPrefix(v.PublicKey, "ssh-ed25519 ") || v.Shared[0] != ".env" || v.UpdatedAt == "" {
		t.Fatalf("set: %s", rec.Body)
	}

	if strings.Contains(rec.Body.String(), "PRIVATE") {
		t.Fatal("private key in the answer")
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/git/key", cookie: c})

	var k gitJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &k); rec.Code != http.StatusOK || err != nil || k.PublicKey == v.PublicKey {
		t.Fatalf("new key: %d %s", rec.Code, rec.Body)
	}

	// The host key: a bad one is refused, a confirmed one is pinned with
	// its fingerprint.
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/git/hostkey", cookie: c, body: `{"key":"ssh-ed25519 AAAA"}`}); rec.Code != http.StatusBadRequest ||
		!strings.Contains(rec.Body.String(), "invalid_host_key") {
		t.Fatalf("bad host key: %d %s", rec.Code, rec.Body)
	}

	hk := strings.Fields(k.PublicKey)[0] + " " + strings.Fields(k.PublicKey)[1]

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/git/hostkey", cookie: c, body: `{"key":"` + hk + `"}`})
	if err := json.Unmarshal(rec.Body.Bytes(), &v); rec.Code != http.StatusOK || err != nil || v.HostKey != hk || !strings.HasPrefix(v.HostKeyFingerprint, "SHA256:") {
		t.Fatalf("host key: %d %s", rec.Code, rec.Body)
	}

	// A token is accepted and never shown.
	body := `{"url":"https://github.com/acme/blog.git","auth":"token","tokenUser":"x-access-token","token":"ghp_s3cr3t",` + base + `}`
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/git", cookie: c, body: body}); rec.Code != http.StatusOK ||
		strings.Contains(rec.Body.String(), "s3cr3t") || !strings.Contains(rec.Body.String(), `"hasToken":true`) {
		t.Fatalf("token: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/git/hostkey/scan", cookie: c}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "not_ssh") {
		t.Fatalf("scan over https: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/audit?action=site.git", cookie: c}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "s3cr3t") {
		t.Errorf("audit: %d %s", rec.Code, rec.Body)
	}

	// Reading the site does not allow changing the setting.
	read := bearerHeader(e.createToken(t, c, `{"name":"r","scopes":["sites:read"]}`).Token)
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/git", header: read}); rec.Code != http.StatusOK {
		t.Errorf("read with sites:read: %d", rec.Code)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/sites/blog/git", header: read}); rec.Code != http.StatusForbidden {
		t.Errorf("delete with sites:read: %d", rec.Code)
	}

	write := bearerHeader(e.createToken(t, c, `{"name":"w","scopes":["git:write"]}`).Token)
	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/sites/blog/git", header: write}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/sites/blog/git", cookie: c}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "git_not_configured") {
		t.Errorf("delete twice: %d %s", rec.Code, rec.Body)
	}
}

// TestGitHostKeyScanPrivate: the panel itself connects for a host key scan,
// so an agency or its token must not send it into a private network, by
// address or by name; admins and managers may (ADR-0088).
func TestGitHostKeyScanPrivate(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	var asked []string

	e.sites.SetHostKeyScanner(func(_ context.Context, addr, _ string) (ssh.PublicKey, error) {
		asked = append(asked, addr)

		return nil, errors.New("connection refused")
	})
	e.sites.SetResolver(mapResolver{
		"internal.example.net": {netip.MustParseAddr("203.0.113.8"), netip.MustParseAddr("10.0.0.5")},
	})

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["blog.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	ada, uid := matrixLogin(t, e, c, "ada", "agency")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(uid, "/grants"), cookie: c, body: `{"sites":["blog"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	manager, _ := matrixLogin(t, e, c, "mona", "manager")
	token := bearerHeader(e.createToken(t, ada, `{"name":"w","scopes":["git:write"]}`).Token)

	scan := func(o reqOpts) *httptest.ResponseRecorder {
		o.method, o.path = "POST", "/api/v1/sites/blog/git/hostkey/scan"

		return e.do(t, o)
	}

	for _, host := range []string{"10.0.0.5", "192.168.1.10:2222", "100.64.0.10", "[fd00::1]", "internal.example.net"} {
		body := `{"url":"ssh://git@` + host + `/acme/blog.git","auth":"ssh","branch":"main","deployDir":"htdocs","keep":5,"buildTimeoutMinutes":15}`
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/git", cookie: ada, body: body}); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", host, rec.Code, rec.Body)
		}

		for who, o := range map[string]reqOpts{"agency": {cookie: ada}, "agency token": {header: token}} {
			if rec := scan(o); rec.Code != http.StatusForbidden || errCode(t, rec) != "private_target" {
				t.Errorf("%s, %s: %d %s, want 403 private_target", who, host, rec.Code, rec.Body)
			}
		}

		if len(asked) != 0 {
			t.Fatalf("%s: the panel connected to %v", host, asked)
		}

		for who, cookie := range map[string]*http.Cookie{"manager": manager, "admin": c} {
			if rec := scan(reqOpts{cookie: cookie}); rec.Code != http.StatusBadGateway || len(asked) == 0 {
				t.Errorf("%s, %s: %d %s, want a connection", who, host, rec.Code, rec.Body)
			}

			asked = nil
		}
	}
}
