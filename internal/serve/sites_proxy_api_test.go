// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// mapResolver answers from a fixed table.
type mapResolver map[string][]netip.Addr

func (m mapResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	a, ok := m[host]
	if !ok {
		return nil, errors.New("no such host")
	}

	return a, nil
}

func TestProxySiteOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	dns := mapResolver{
		"backend.example.net": {netip.MustParseAddr("10.0.0.6"), netip.MustParseAddr("10.0.0.5")},
		"other.example.net":   {netip.MustParseAddr("192.168.1.9")},
		"rebind.example.net":  {netip.MustParseAddr("10.0.0.5"), netip.MustParseAddr("127.0.0.1")},
		"meta.example.net":    {netip.MustParseAddr("169.254.169.254")},
	}
	e.sites.SetResolver(dns)

	for body, want := range map[string]int{
		`{"name":"app","domains":["app.example.com"],"type":"proxy"}`:                                                     http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"proxy":{"target":"http://10.0.0.5"}}`:                               http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"redirect","proxy":{"target":"http://10.0.0.5"}}`:             http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"http://127.0.0.1:8444"}}`:          http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"http://169.254.169.254/latest"}}`:  http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"http://rebind.example.net"}}`:      http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"http://meta.example.net"}}`:        http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"http://missing.example.net"}}`:     http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"https://app.example.com"}}`:        http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","php":"8.4","proxy":{"target":"http://10.0.0.5"}}`:    http.StatusUnprocessableEntity,
		`{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"http://backend.example.net/a;b"}}`: http.StatusUnprocessableEntity,
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: body}); rec.Code != want {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	rec := e.do(t, reqOpts{
		method: "POST", path: "/api/v1/sites", cookie: c,
		body: `{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"https://backend.example.net/base","targetHost":true}}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	var site siteJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &site); err != nil || site.Type != "proxy" || site.Account || site.Redirect != nil ||
		!reflect.DeepEqual(site.Proxy, &proxyJSON{Target: "https://backend.example.net/base", TargetHost: true}) {
		t.Fatalf("site %+v %v", site, err)
	}

	if len(ag.created) != 0 {
		t.Fatalf("account created: %v", ag.created)
	}

	ws := ag.web.Sites[0]
	if ws.User != "app" || ws.PHP != "" || ws.Redirect != nil ||
		!reflect.DeepEqual(ws.Proxy, &agentapi.WebProxy{Target: "https://backend.example.net/base", TargetHost: true}) ||
		!slices.Equal(ws.ProxyAddrs, []string{"10.0.0.5:443", "10.0.0.6:443"}) {
		t.Fatalf("web state %+v", ws)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/app/proxy", cookie: c, body: `{"target":"http://other.example.net:8080","insecure":true}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}

	if ws := ag.web.Sites[0]; ws.Proxy == nil || ws.Proxy.Target != "http://other.example.net:8080" || !ws.Proxy.Insecure || ws.Proxy.TargetHost ||
		!slices.Equal(ws.ProxyAddrs, []string{"192.168.1.9:8080"}) {
		t.Fatalf("after set %+v", ws)
	}

	for _, body := range []string{`{"target":"http://[::1]"}`, `{"target":"http://rebind.example.net"}`, `{"target":"https://app.example.com"}`} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/app/proxy", cookie: c, body: body}); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("set %s: %d %s", body, rec.Code, rec.Body)
		}
	}

	// A name that stops resolving does not fail the apply: the site goes
	// without addresses, and the agent keeps the live ones.
	delete(dns, "other.example.net")

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/app/domains", cookie: c, body: `{"domains":["app.example.com","www.app.example.com"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("domains: %d %s", rec.Code, rec.Body)
	}

	if ws := ag.web.Sites[0]; ws.Proxy == nil || len(ws.ProxyAddrs) != 0 {
		t.Fatalf("unresolved %+v", ws)
	}

	// The target cannot become a domain of the site.
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/app/domains", cookie: c, body: `{"domains":["app.example.com","other.example.net"]}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("domain loop: %d %s", rec.Code, rec.Body)
	}

	for _, req := range []reqOpts{
		{method: "PUT", path: "/api/v1/sites/app/php", body: `{"php":"8.4"}`},
		{method: "PUT", path: "/api/v1/sites/app/web", body: `{"dir":"","spa":false,"assetCache":false}`},
		{method: "PUT", path: "/api/v1/sites/app/php-programs", body: `{"enabled":true}`},
		{method: "PUT", path: "/api/v1/sites/app/redirect", body: `{"target":"https://x.example.com","status":301}`},
		{method: "GET", path: "/api/v1/sites/app/files?path=/"},
	} {
		req.cookie = c
		if rec := e.do(t, req); rec.Code != http.StatusConflict || errCode(t, rec) != "wrong_site_type" {
			t.Errorf("%s %s: %d %s", req.method, req.path, rec.Code, rec.Body)
		}
	}

	// Snippets work on a reverse proxy site (ADR-0086).
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/app/snippets", cookie: c, body: `{"server":"add_header X-A b;","root":""}`}); rec.Code != http.StatusOK {
		t.Errorf("snippets: %d %s", rec.Code, rec.Body)
	}

	if ws := ag.web.Sites[0]; ws.Snippets == nil || ws.Snippets.Server != "add_header X-A b;" {
		t.Errorf("snippets in the web state: %+v", ws)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["blog.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("blog: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/proxy", cookie: c, body: `{"target":"http://10.0.0.5"}`}); rec.Code != http.StatusConflict {
		t.Errorf("proxy on blog: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/sites/app", cookie: c}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
}

// TestProxyPrivateTargetRoles: a user with a grant may point the site's
// proxy at a public address, but a target that is or resolves to a private
// network needs an admin or manager (second own security review,
// 2026-11-26).
func TestProxyPrivateTargetRoles(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	e.sites.SetResolver(mapResolver{
		"public.example.net":   {netip.MustParseAddr("203.0.113.7")},
		"internal.example.net": {netip.MustParseAddr("203.0.113.8"), netip.MustParseAddr("10.0.0.5")},
	})

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"app","domains":["app.example.com"],"type":"proxy","proxy":{"target":"http://public.example.net"}}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	user, uid := matrixLogin(t, e, c, "gina", "user")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(uid, "/grants"), cookie: c, body: `{"sites":["app"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	manager, _ := matrixLogin(t, e, c, "mona", "manager")

	set := func(cookie *http.Cookie, target string) *httptest.ResponseRecorder {
		return e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/app/proxy", cookie: cookie, body: `{"target":"` + target + `"}`})
	}

	if rec := set(user, "http://public.example.net:8080"); rec.Code != http.StatusOK {
		t.Fatalf("user, public target: %d %s", rec.Code, rec.Body)
	}

	for _, target := range []string{"http://10.0.0.5", "http://192.168.1.1:8006", "http://172.16.0.1", "http://100.64.0.1", "http://[fd00::1]", "http://[::ffff:10.0.0.5]", "http://internal.example.net"} {
		if rec := set(user, target); rec.Code != http.StatusForbidden || errCode(t, rec) != "private_target" {
			t.Errorf("user, %s: %d %s, want 403 private_target", target, rec.Code, rec.Body)
		}
	}

	if ws := ag.web.Sites[0]; ws.Proxy == nil || ws.Proxy.Target != "http://public.example.net:8080" {
		t.Fatalf("a refused target reached the web state: %+v", ws.Proxy)
	}

	for who, cookie := range map[string]*http.Cookie{"manager": manager, "admin": c} {
		if rec := set(cookie, "http://10.0.0.5"); rec.Code != http.StatusOK {
			t.Errorf("%s, private target: %d %s", who, rec.Code, rec.Body)
		}
	}
}

// An agency creates sites and changes their type, but a proxy target in a
// private network stays with admins and managers on every way in: create,
// type change and the proxy route (ADR-0088, ADR-0054).
func TestProxyPrivateTargetAgency(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	e.sites.SetResolver(mapResolver{
		"public.example.net":   {netip.MustParseAddr("203.0.113.7")},
		"internal.example.net": {netip.MustParseAddr("10.0.0.5")},
	})

	ada, uid := matrixLogin(t, e, c, "ada", "agency")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(uid, ""), cookie: c, body: `{"maxSites":3}`}); rec.Code != http.StatusOK {
		t.Fatalf("set maximum: %d %s", rec.Code, rec.Body)
	}

	create := func(cookie *http.Cookie, name, target string) *httptest.ResponseRecorder {
		return e.do(t, reqOpts{
			method: "POST", path: "/api/v1/sites", cookie: cookie,
			body: `{"name":"` + name + `","domains":["` + name + `.example.com"],"type":"proxy","proxy":{"target":"` + target + `"}}`,
		})
	}

	for _, target := range []string{"http://10.0.0.5:8006", "http://internal.example.net"} {
		if rec := create(ada, "inner", target); rec.Code != http.StatusForbidden || errCode(t, rec) != "private_target" {
			t.Errorf("agency creates %s: %d %s, want 403 private_target", target, rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/inner", cookie: c}); rec.Code != http.StatusNotFound {
		t.Fatalf("a refused create left a site: %d %s", rec.Code, rec.Body)
	}

	if rec := create(ada, "outer", "http://public.example.net"); rec.Code != http.StatusCreated {
		t.Fatalf("agency, public target: %d %s", rec.Code, rec.Body)
	}

	// The type change of a granted static site.
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: ada, body: `{"name":"plain","domains":["plain.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("agency, static site: %d %s", rec.Code, rec.Body)
	}

	retype := func(cookie *http.Cookie, target string) *httptest.ResponseRecorder {
		return e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/plain/type", cookie: cookie, body: `{"type":"proxy","proxy":{"target":"` + target + `"}}`})
	}

	if rec := retype(ada, "http://internal.example.net"); rec.Code != http.StatusForbidden || errCode(t, rec) != "private_target" {
		t.Errorf("agency type change to a private target: %d %s, want 403 private_target", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/plain", cookie: ada}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"type":"static"`) {
		t.Fatalf("a refused type change changed the site: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/outer/proxy", cookie: ada, body: `{"target":"http://10.0.0.5"}`}); rec.Code != http.StatusForbidden || errCode(t, rec) != "private_target" {
		t.Errorf("agency proxy change to a private target: %d %s", rec.Code, rec.Body)
	}

	for _, ws := range ag.web.Sites {
		if ws.Proxy != nil && ws.Proxy.Target != "http://public.example.net" {
			t.Fatalf("a refused target reached the web state: %+v", ws.Proxy)
		}
	}

	// Admins keep both ways.
	if rec := create(c, "admininner", "http://10.0.0.5:8006"); rec.Code != http.StatusCreated {
		t.Errorf("admin creates a private target: %d %s", rec.Code, rec.Body)
	}

	if rec := retype(c, "http://internal.example.net"); rec.Code != http.StatusOK {
		t.Errorf("admin type change to a private target: %d %s", rec.Code, rec.Body)
	}
}
