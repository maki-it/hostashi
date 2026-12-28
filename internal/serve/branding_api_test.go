// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/branding"
)

func brandingBody(t *testing.T, e *apiEnv, o reqOpts, want int) brandingJSON {
	t.Helper()

	rec := e.do(t, o)
	if rec.Code != want {
		t.Fatalf("%s %s: %d %s", o.method, o.path, rec.Code, rec.Body)
	}

	var out brandingJSON
	if want == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}

	return out
}

func TestBrandingAPI(t *testing.T) {
	e := newAPI(t)
	c := e.adminCookie(t)

	const path = "/api/v1/settings/branding"

	if got := brandingBody(t, e, reqOpts{method: "GET", path: path, cookie: c}, 200); got != (brandingJSON{}) {
		t.Fatalf("default: %+v", got)
	}

	for _, p := range []string{"/api/branding/logo", "/api/branding/theme.css"} {
		if rec := e.do(t, reqOpts{method: "GET", path: p}); rec.Code != http.StatusNotFound {
			t.Fatalf("%s without a brand: %d", p, rec.Code)
		}
	}

	brandingBody(t, e, reqOpts{method: "PUT", path: path, body: `{"color":"red"}`, cookie: c}, 422)
	brandingBody(t, e, reqOpts{method: "PUT", path: path, body: `{"supportUrl":"javascript:alert(1)"}`, cookie: c}, 422)
	brandingBody(t, e, reqOpts{method: "PUT", path: path, body: `{"name":"X"}`}, 401)

	got := brandingBody(t, e, reqOpts{method: "PUT", path: path, body: `{"name":" Acme ","color":"#FFDD00","supportUrl":"mailto:help@example.com","hideDocs":true}`, cookie: c}, 200)
	if got.Name != "Acme" || got.Color != "#ffdd00" || got.Colors == nil || got.Colors.Light == got.Color {
		t.Fatalf("stored: %+v", got)
	}

	if d := e.lastAuditDiff(t, c, "settings.branding"); d["name"].New == nil || *d["name"].New != "Acme" {
		t.Fatalf("audit: %+v", d)
	}

	rec := e.do(t, reqOpts{method: "GET", path: "/api/branding/theme.css?v=ffdd00"})
	if rec.Code != 200 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") ||
		!strings.Contains(rec.Header().Get("Cache-Control"), "immutable") || rec.Body.String() != branding.ThemeCSS("#ffdd00") {
		t.Fatalf("theme: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/branding/theme.css?v=old"}); rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("other version cached: %v", rec.Header())
	}

	upload := func(field, content string, want int) brandingJSON {
		t.Helper()

		var b bytes.Buffer

		m := multipart.NewWriter(&b)

		f, err := m.CreateFormFile(field, "logo.svg")
		if err != nil {
			t.Fatal(err)
		}

		_, _ = f.Write([]byte(content))
		_ = m.Close()

		return brandingBody(t, e, reqOpts{method: "PUT", path: path + "/logo", body: b.String(), header: map[string]string{"Content-Type": m.FormDataContentType()}, cookie: c}, want)
	}

	const svg = `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`

	upload("file", "GIF89a", 422)
	upload("other", svg, 422)
	upload("file", strings.Repeat("x", branding.MaxLogoBytes+1), 413)

	got = upload("file", svg, 200)
	if !strings.HasPrefix(got.Logo, "/api/branding/logo?v=") || got.Name != "Acme" {
		t.Fatalf("logo: %+v", got)
	}

	rec = e.do(t, reqOpts{method: "GET", path: got.Logo})
	if h := rec.Header(); rec.Code != 200 || rec.Body.String() != svg || h.Get("Content-Type") != "image/svg+xml" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != branding.LogoCSP {
		t.Fatalf("served logo: %d %v", rec.Code, h)
	}

	if csp := branding.LogoCSP; !strings.Contains(csp, "sandbox") || strings.Contains(csp, "allow-") || strings.Contains(csp, "script-src") {
		t.Fatalf("policy: %s", csp)
	}

	// Saving the texts keeps the logo; removing the logo keeps the texts.
	if got = brandingBody(t, e, reqOpts{method: "PUT", path: path, body: `{"name":"Acme 2"}`, cookie: c}, 200); got.Logo == "" || got.Color != "" {
		t.Fatalf("logo lost: %+v", got)
	}

	if got = brandingBody(t, e, reqOpts{method: "DELETE", path: path + "/logo", cookie: c}, 200); got.Logo != "" || got.Name != "Acme 2" {
		t.Fatalf("delete: %+v", got)
	}
}
