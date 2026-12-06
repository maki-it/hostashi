// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type rotatedToken struct {
	createdToken

	Scopes []string `json:"scopes"`
	Sites  []string `json:"sites"`
}

func (e *apiEnv) rotate(t *testing.T, c *http.Cookie, id int64, body string) rotatedToken {
	t.Helper()

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/tokens/" + itoa(id) + "/rotate", body: body, cookie: c})
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body)
	}

	var out rotatedToken
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}

	return out
}

// TestRotateTokenOverHTTP checks rotation (ADR-0018 Addendum 1): a new
// secret for the same token, the old one ends at once, scopes and sites
// change only on request.
func TestRotateTokenOverHTTP(t *testing.T) {
	e, _ := newFullAPI(t)
	c := e.adminCookie(t)

	for _, s := range []string{"alpha", "beta"} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"` + s + `","domains":["` + s + `.example"]}`}); rec.Code >= 300 {
			t.Fatalf("create %s: %d %s", s, rec.Code, rec.Body)
		}
	}

	tok := e.createToken(t, c, `{"name":"deploy","scopes":["sites:read"],"expiresInDays":30,"sites":["alpha"]}`)

	same := e.rotate(t, c, tok.ID, `{}`)
	if same.ID != tok.ID || same.Token == tok.Token || !strings.HasPrefix(same.Token, same.Prefix) ||
		!slices.Equal(same.Scopes, []string{"sites:read"}) || !slices.Equal(same.Sites, []string{"alpha"}) {
		t.Fatalf("%+v", same)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/auth/me", header: bearerHeader(tok.Token)}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old secret: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/alpha", header: bearerHeader(same.Token)}); rec.Code != http.StatusOK {
		t.Fatalf("new secret: %d %s", rec.Code, rec.Body)
	}

	wider := e.rotate(t, c, tok.ID, `{"scopes":["sites:read","sites:write"],"allSites":true}`)
	if !slices.Equal(wider.Scopes, []string{"sites:read", "sites:write"}) || wider.Sites != nil {
		t.Fatalf("%+v", wider)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/beta", header: bearerHeader(wider.Token)}); rec.Code != http.StatusOK {
		t.Fatalf("every site: %d %s", rec.Code, rec.Body)
	}

	narrow := e.rotate(t, c, tok.ID, `{"sites":["beta"],"unlimited":true}`)
	if !slices.Equal(narrow.Sites, []string{"beta"}) || !narrow.Never || len(narrow.Warnings) == 0 {
		t.Fatalf("%+v", narrow)
	}

	for _, body := range []string{
		`{"sites":["beta"],"allSites":true}`, `{"sites":[]}`, `{"sites":["nope"]}`, `{"scopes":[]}`,
		`{"scopes":["*"]}`, `{"expiresInDays":366}`, `{"expiresInDays":5,"unlimited":true}`, `{"name":"renamed"}`, `not json`,
	} {
		rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/tokens/" + itoa(tok.ID) + "/rotate", body: body, cookie: c})
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	// A failed rotation leaves the current secret working.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/beta", header: bearerHeader(narrow.Token)}); rec.Code != http.StatusOK {
		t.Fatalf("after failed rotations: %d %s", rec.Code, rec.Body)
	}

	for _, path := range []string{"/api/v1/tokens/999/rotate", "/api/v1/tokens/abc/rotate", "/api/v1/tokens/0/rotate"} {
		if rec := e.do(t, reqOpts{method: "POST", path: path, body: `{}`, cookie: c}); rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/tokens/" + itoa(tok.ID), cookie: c}); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke: %d", rec.Code)
	}

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/tokens/" + itoa(tok.ID) + "/rotate", body: `{}`, cookie: c})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "revoked") {
		t.Fatalf("revoked: %d %s", rec.Code, rec.Body)
	}
}
