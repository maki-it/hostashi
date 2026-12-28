// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/maki-it/hostashi/internal/branding"
)

const brandPage = `<!doctype html><html><head><link rel="icon" href="/favicon.ico" sizes="48x48" />
<link rel="icon" href="/favicon.svg" type="image/svg+xml" />
<link rel="apple-touch-icon" href="/apple-touch-icon.png" />
<title>Hostashi</title></head><body></body></html>`

func brandedIndex(t *testing.T, b branding.Brand) string {
	t.Helper()

	h := newHandler(fstest.MapFS{"index.html": {Data: []byte(brandPage)}}, func(context.Context) branding.Brand { return b })
	rec := get(t, h, http.MethodGet, "/", nil)

	if rec.Code != http.StatusOK || strings.Contains(rec.Header().Get("Content-Security-Policy"), "unsafe") {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}

	return rec.Body.String()
}

func TestBrandIndex(t *testing.T) {
	if got := brandedIndex(t, branding.Brand{}); got != brandPage {
		t.Fatalf("changed without a brand: %s", got)
	}

	got := brandedIndex(t, branding.Brand{
		Settings: branding.Settings{Name: "A & B's", Color: "#3355ff", SupportURL: "mailto:a@example.com", HideDocs: true},
		LogoType: "image/svg+xml", LogoSHA256: strings.Repeat("ab", 32),
	})

	for _, want := range []string{
		"<title>A &amp; B&#39;s</title>",
		`<link rel="stylesheet" id="hostashi-theme" href="/api/branding/theme.css?v=3355ff" />`,
		`<link rel="icon" href="/api/branding/logo?v=abababababababab" type="image/svg+xml" />`,
		`mailto:a@example.com`,
		`&#34;hideDocs&#34;:true`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s in %s", want, got)
		}
	}

	for _, bad := range []string{"favicon", "Hostashi<", "apple-touch"} {
		if strings.Contains(got, bad) {
			t.Errorf("still has %s: %s", bad, got)
		}
	}

	// Only a name: the built-in icons stay.
	if got := brandedIndex(t, branding.Brand{Settings: branding.Settings{Name: "X"}}); !strings.Contains(got, "/favicon.ico") || strings.Contains(got, "stylesheet") {
		t.Errorf("name only: %s", got)
	}

	// A value that got past the checks still cannot leave its attribute.
	if got := brandedIndex(t, branding.Brand{Settings: branding.Settings{Name: `"><script>x</script>`}}); strings.Contains(got, "<script") {
		t.Errorf("not escaped: %s", got)
	}
}
