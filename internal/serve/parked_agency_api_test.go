// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// An agency parks the domains of its sites and reaches only its own parked
// domains (ADR-0088 addendum 1); every other parked domain answers 404 as
// if it did not exist.
func TestAgencyParkedDomains(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	for _, body := range []string{
		`{"name":"shop","php":"8.4","domains":["shop.example.com"]}`,
		`{"name":"blog","php":"8.4","domains":["blog.example.com"]}`,
	} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: body}); rec.Code != http.StatusCreated {
			t.Fatalf("create: %d %s", rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/kim.example.net", cookie: c, body: `{"tls":false}`}); rec.Code != http.StatusOK {
		t.Fatalf("admin parks: %d %s", rec.Code, rec.Body)
	}

	ada, uid := matrixLogin(t, e, c, "ada", "agency")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(uid, "/grants"), cookie: c, body: `{"sites":["shop"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	// A site that is not granted stays out of reach.
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/park", cookie: ada, body: `{"domains":["blog.example.com"],"tls":false,"confirm":"blog"}`}); rec.Code != http.StatusNotFound {
		t.Fatalf("park a foreign site: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/park", cookie: ada, body: `{"domains":["shop.example.com"],"tls":false,"confirm":"shop"}`}); rec.Code != http.StatusNoContent {
		t.Fatalf("park own site: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/new.example.org", cookie: ada, body: `{"tls":false}`}); rec.Code != http.StatusOK {
		t.Fatalf("agency parks a free domain: %d %s", rec.Code, rec.Body)
	}

	list := func(cookie *http.Cookie) map[string]bool {
		t.Helper()

		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/parked-domains", cookie: cookie})
		if rec.Code != http.StatusOK {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}

		var out parkedListJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}

		m := map[string]bool{}
		for _, p := range out.ParkedDomains {
			m[p.Domain] = p.Mine
		}

		return m
	}

	if got := list(ada); len(got) != 2 || !got["shop.example.com"] || !got["new.example.org"] {
		t.Fatalf("agency list: %v", got)
	}

	if got := list(c); len(got) != 3 || got["shop.example.com"] || got["kim.example.net"] {
		t.Fatalf("admin list: %v", got)
	}

	// The parking page names only the agency's parked domains to it.
	pages := func(cookie *http.Cookie) []string {
		t.Helper()

		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/status-pages", cookie: cookie})
		if rec.Code != http.StatusOK {
			t.Fatalf("pages: %d %s", rec.Code, rec.Body)
		}

		var out pageListJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}

		var all []string
		for _, p := range out.Pages {
			all = append(all, p.Parked...)
		}

		slices.Sort(all)

		return all
	}

	if got := pages(ada); !slices.Equal(got, []string{"new.example.org", "shop.example.com"}) {
		t.Fatalf("pages for the agency: %v", got)
	}

	if got := pages(c); len(got) != 3 {
		t.Fatalf("pages for the admin: %v", got)
	}

	// The admin's parked domain does not exist for the agency.
	for _, o := range []reqOpts{
		{method: "GET", path: "/api/v1/parked-domains/kim.example.net"},
		{method: "PUT", path: "/api/v1/parked-domains/kim.example.net", body: `{"tls":false}`},
		{method: "DELETE", path: "/api/v1/parked-domains/kim.example.net"},
		{method: "GET", path: "/api/v1/parked-domains/kim.example.net/tls/certificate"},
		{method: "PUT", path: "/api/v1/parked-domains/kim.example.net/tls/source", body: `{"source":"custom"}`},
	} {
		o.cookie = ada
		if rec := e.do(t, o); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s, want 404", o.method, o.path, rec.Code, rec.Body)
		}
	}

	// Nor can it take the admin's parked domain into its site.
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(uid, "/grants"), cookie: c, body: `{"sites":["blog"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant blog: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/domains", cookie: ada, body: `{"domains":["blog.example.com","kim.example.net"]}`}); rec.Code != http.StatusConflict {
		t.Fatalf("agency takes a server-wide parked domain: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/domains", cookie: ada, body: `{"domains":["blog.example.com","shop.example.com"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("agency takes its own parked domain: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/parked-domains/new.example.org", cookie: ada}); rec.Code != http.StatusOK {
		t.Fatalf("own: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/parked-domains/new.example.org", cookie: ada}); rec.Code != http.StatusNoContent {
		t.Fatalf("remove own: %d %s", rec.Code, rec.Body)
	}

	// A user has no parked domains at all.
	bob, _ := matrixLogin(t, e, c, "bob", "user")
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/parked-domains", cookie: bob}); rec.Code != http.StatusForbidden {
		t.Fatalf("user list: %d %s", rec.Code, rec.Body)
	}
}

// An admin hands a parked domain to an agency and back (ADR-0088
// addendum 1); nobody else may, and only an agency can own one.
func TestSetParkedDomainOwner(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/kim.example.net", cookie: c, body: `{"tls":false}`}); rec.Code != http.StatusOK {
		t.Fatalf("park: %d %s", rec.Code, rec.Body)
	}

	ada, aid := matrixLogin(t, e, c, "ada", "agency")
	mgr, _ := matrixLogin(t, e, c, "max", "manager")
	_, uid := matrixLogin(t, e, c, "bob", "user")

	owner := func(cookie *http.Cookie, body string) *httptest.ResponseRecorder {
		return e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/kim.example.net/owner", cookie: cookie, body: body})
	}

	for name, tc := range map[string]struct {
		cookie *http.Cookie
		body   string
		code   int
	}{
		"manager":   {mgr, fmt.Sprintf(`{"owner":%d}`, aid), http.StatusForbidden},
		"agency":    {ada, fmt.Sprintf(`{"owner":%d}`, aid), http.StatusForbidden},
		"to a user": {c, fmt.Sprintf(`{"owner":%d}`, uid), http.StatusUnprocessableEntity},
		"no owner":  {c, `{}`, http.StatusUnprocessableEntity},
		"negative":  {c, `{"owner":-1}`, http.StatusUnprocessableEntity},
		"unknown":   {c, `{"owner":999}`, http.StatusUnprocessableEntity},
	} {
		if rec := owner(tc.cookie, tc.body); rec.Code != tc.code {
			t.Errorf("%s: %d %s, want %d", name, rec.Code, rec.Body, tc.code)
		}
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/nope.example.net/owner", cookie: c, body: `{"owner":0}`}); rec.Code != http.StatusNotFound {
		t.Errorf("missing domain: %d %s", rec.Code, rec.Body)
	}

	rec := owner(c, fmt.Sprintf(`{"owner":%d}`, aid))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"owner":"ada"`) {
		t.Fatalf("hand over: %d %s", rec.Code, rec.Body)
	}

	// The agency reaches it now; the manager does not learn the owner.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/parked-domains/kim.example.net", cookie: ada}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mine":true`) {
		t.Fatalf("agency after hand-over: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/parked-domains", cookie: mgr}); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"owner"`) {
		t.Fatalf("manager list: %d %s", rec.Code, rec.Body)
	}

	if rec := owner(c, `{"owner":0}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"owner"`) {
		t.Fatalf("hand back: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/parked-domains/kim.example.net", cookie: ada}); rec.Code != http.StatusNotFound {
		t.Fatalf("agency after hand-back: %d %s", rec.Code, rec.Body)
	}

	var n int
	if err := e.st.RawCount(t.Context(), `SELECT count(*) FROM audit_log WHERE action = ?`, "parked.owner", &n); err != nil || n != 2 {
		t.Fatalf("audit %d %v", n, err)
	}
}

// An admin picks an agency's parked domains when inviting it and on its
// account page (ADR-0088 addendum 1).
func TestUserParkedDomains(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	for _, d := range []string{"a.example.net", "b.example.net"} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/" + d, cookie: c, body: `{"tls":false}`}); rec.Code != http.StatusOK {
			t.Fatalf("park: %d %s", rec.Code, rec.Body)
		}
	}

	create := func(body string) *httptest.ResponseRecorder {
		return e.do(t, reqOpts{method: "POST", path: "/api/v1/users", cookie: c, body: body})
	}

	if rec := create(`{"username":"bob","role":"user","parkedDomains":["a.example.net"]}`); rec.Code != http.StatusConflict || errCode(t, rec) != "not_agency" {
		t.Fatalf("user with parked domains: %d %s", rec.Code, rec.Body)
	}

	if rec := create(`{"username":"ada","role":"agency","parkedDomains":["nope.example.net"]}`); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "nope.example.net") {
		t.Fatalf("unknown parked domain: %d %s", rec.Code, rec.Body)
	}

	rec := create(`{"username":"ada","role":"agency","parkedDomains":["a.example.net"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	var created accountCreatedJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	path := fmt.Sprintf("/api/v1/users/%d/parked-domains", created.User.ID)

	owned := func() []string {
		t.Helper()

		rec := e.do(t, reqOpts{method: "GET", path: path, cookie: c})
		if rec.Code != http.StatusOK {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}

		var out ownedParkedJSON
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}

		return out.ParkedDomains
	}

	if got := owned(); !slices.Equal(got, []string{"a.example.net"}) {
		t.Fatalf("after create: %v", got)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: path, cookie: c, body: `{"parkedDomains":["b.example.net"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("set: %d %s", rec.Code, rec.Body)
	}

	if got := owned(); !slices.Equal(got, []string{"b.example.net"}) {
		t.Fatalf("after set: %v", got)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: path, cookie: c, body: `{}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("no list: %d %s", rec.Code, rec.Body)
	}

	// Managers and tokens do not manage accounts.
	mgr, _ := matrixLogin(t, e, c, "max", "manager")
	if rec := e.do(t, reqOpts{method: "PUT", path: path, cookie: mgr, body: `{"parkedDomains":[]}`}); rec.Code != http.StatusForbidden {
		t.Fatalf("manager: %d %s", rec.Code, rec.Body)
	}

	var n int
	if err := e.st.RawCount(t.Context(), `SELECT count(*) FROM audit_log WHERE action = ?`, "user.parked", &n); err != nil || n != 1 {
		t.Fatalf("audit %d %v", n, err)
	}
}
