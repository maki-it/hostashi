// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Notes per site (ADR-0099): admins and managers read and write both
// notes, the agency of a site only its agency note, users none.
func TestSiteNotesAPI(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	for _, body := range []string{`{"name":"shop","domains":["shop.example.com"]}`, `{"name":"blog","domains":["blog.example.com"]}`} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: body}); rec.Code != http.StatusCreated {
			t.Fatalf("site: %d %s", rec.Code, rec.Body)
		}
	}

	mona, _ := matrixLogin(t, e, c, "mona", "manager")
	ada, aid := matrixLogin(t, e, c, "ada", "agency")
	uwe, uid := matrixLogin(t, e, c, "uwe", "user")

	for _, id := range []int64{aid, uid} {
		if rec := e.do(t, reqOpts{method: "PUT", path: userPath(id, "/grants"), cookie: c, body: `{"sites":["shop"]}`}); rec.Code != http.StatusOK {
			t.Fatalf("grant: %d %s", rec.Code, rec.Body)
		}
	}

	put := func(cookie *http.Cookie, site, kind, body string) (int, noteJSON) {
		t.Helper()

		b, _ := json.Marshal(map[string]string{"body": body})
		rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/" + site + "/notes/" + kind, cookie: cookie, body: string(b)})

		var out noteJSON
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}

		return rec.Code, out
	}

	get := func(cookie *http.Cookie, site, kind string) (int, noteJSON) {
		t.Helper()

		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/" + site + "/notes/" + kind, cookie: cookie})

		var out noteJSON
		if rec.Code == http.StatusOK {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
		}

		return rec.Code, out
	}

	// No note yet: an empty one, without date.
	if code, n := get(c, "shop", "internal"); code != http.StatusOK || n.Body != "" || n.UpdatedAt != nil || n.MaxLength != 10000 || n.Kind != "internal" {
		t.Fatalf("empty: %d %+v", code, n)
	}

	if code, n := put(c, "shop", "internal", "Contact: Jane\nPays late"); code != http.StatusOK || n.Body != "Contact: Jane\nPays late" || n.UpdatedAt == nil || n.UpdatedBy != "kim" {
		t.Fatalf("admin internal: %d %+v", code, n)
	}

	if code, n := put(mona, "shop", "agency", "Theme by Ada"); code != http.StatusOK || n.UpdatedBy != "mona" {
		t.Fatalf("manager agency: %d %+v", code, n)
	}

	if code, n := get(mona, "shop", "internal"); code != http.StatusOK || n.Body != "Contact: Jane\nPays late" {
		t.Fatalf("manager reads internal: %d %+v", code, n)
	}

	// The agency of the site: its agency note only.
	if code, n := get(ada, "shop", "agency"); code != http.StatusOK || n.Body != "Theme by Ada" {
		t.Fatalf("agency reads agency: %d %+v", code, n)
	}

	if code, n := put(ada, "shop", "agency", "Theme by Ada, child theme"); code != http.StatusOK || n.UpdatedBy != "ada" {
		t.Fatalf("agency writes agency: %d %+v", code, n)
	}

	for _, c := range []struct {
		name   string
		cookie *http.Cookie
		site   string
		kind   string
		want   int
	}{
		{"agency internal", ada, "shop", "internal", http.StatusForbidden},
		{"agency internal other site", ada, "blog", "internal", http.StatusForbidden},
		{"agency other site", ada, "blog", "agency", http.StatusNotFound},
		{"user", uwe, "shop", "agency", http.StatusForbidden},
		{"user internal", uwe, "shop", "internal", http.StatusForbidden},
		{"unknown kind", c, "shop", "secret", http.StatusNotFound},
		{"manager unknown site", mona, "gone", "agency", http.StatusNotFound},
		{"unknown site", c, "gone", "internal", http.StatusNotFound},
	} {
		if code, _ := get(c.cookie, c.site, c.kind); code != c.want {
			t.Errorf("%s: GET %d, want %d", c.name, code, c.want)
		}

		if code, _ := put(c.cookie, c.site, c.kind, "x"); code != c.want {
			t.Errorf("%s: PUT %d, want %d", c.name, code, c.want)
		}
	}

	if _, n := get(c, "shop", "internal"); n.Body != "Contact: Jane\nPays late" {
		t.Fatalf("refused writes changed the note: %+v", n)
	}

	// Invalid text and a missing body are refused.
	if code, _ := put(c, "shop", "internal", "bell\a"); code != http.StatusUnprocessableEntity {
		t.Fatalf("control character: %d", code)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/shop/notes/internal", cookie: c, body: `{}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("missing body: %d %s", rec.Code, rec.Body)
	}

	// A long note with multi-byte characters fits the request limit.
	if code, n := put(c, "blog", "internal", strings.Repeat("😀", 10000)); code != http.StatusOK || len([]rune(n.Body)) != 10000 {
		t.Fatalf("long note: %d", code)
	}

	if code, _ := put(c, "blog", "internal", strings.Repeat("x", 10001)); code != http.StatusUnprocessableEntity {
		t.Fatalf("too long: %d", code)
	}

	// The site list marks the notes each role may read.
	marks := func(cookie *http.Cookie) map[string]siteMarksJSON {
		t.Helper()

		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites", cookie: cookie})

		var out siteListJSON
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("list: %d %s", rec.Code, rec.Body)
		}

		return out.Marks
	}

	if m := marks(mona); m["shop"].Notes["internal"] != "Contact: Jane" || m["shop"].Notes["agency"] != "Theme by Ada, child theme" || len([]rune(m["blog"].Notes["internal"])) != 121 {
		t.Fatalf("manager marks: %+v", m)
	}

	if m := marks(ada); len(m["shop"].Notes) != 1 || m["shop"].Notes["agency"] == "" {
		t.Fatalf("agency marks: %+v", m)
	}

	if m := marks(uwe); m["shop"].Notes != nil {
		t.Fatalf("user marks: %+v", m)
	}

	// Deleting a note removes its mark.
	if code, n := put(c, "shop", "internal", ""); code != http.StatusOK || n.Body != "" || n.UpdatedAt != nil {
		t.Fatalf("clear: %d %+v", code, n)
	}

	if m := marks(c); len(m["shop"].Notes) != 1 {
		t.Fatalf("after clear: %+v", m)
	}
}
