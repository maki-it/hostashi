// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"slices"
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
