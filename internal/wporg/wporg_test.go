// SPDX-License-Identifier: AGPL-3.0-or-later

package wporg

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func md5Of(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
func shaOf(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }

func archive(t *testing.T, files map[string]string) string {
	t.Helper()

	var b bytes.Buffer

	z := zip.NewWriter(&b)
	for n, body := range files {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}

		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}

	if err := z.Close(); err != nil {
		t.Fatal(err)
	}

	return b.String()
}

// server answers paths (with their query) and counts the requests.
func server(t *testing.T, answers map[string]string) (*Source, map[string]int) {
	t.Helper()

	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.RequestURI()]++

		if r.UserAgent() != "hostashi" {
			t.Errorf("user agent %q", r.UserAgent())
		}

		body, ok := answers[r.URL.RequestURI()]
		if !ok {
			http.NotFound(w, r)

			return
		}

		if body == "500" {
			w.WriteHeader(http.StatusInternalServerError)

			return
		}

		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	return &Source{Dir: t.TempDir() + "/cache", API: srv.URL, Downloads: srv.URL}, hits
}

const (
	coreURI = "/core/checksums/1.0/?locale=de_DE&version=7.2"
	formURI = "/plugin-checksums/form/1.2.json"
)

func TestFiles(t *testing.T) {
	ctx := t.Context()
	s, hits := server(t, map[string]string{
		coreURI: `{"checksums":{"wp-login.php":"` + strings.ToUpper(md5Of("login")) + `","index.php":"` + md5Of("index") + `"}}`,
		formURI: `{"plugin":"form","files":{"form.php":{"md5":"` + md5Of("a") + `","sha256":"` + shaOf("a") + `"},"b.php":{"md5":["` + md5Of("b") + `","` + md5Of("c") + `"]}}}`,
		"/core/checksums/1.0/?locale=en_US&version=99": `{"checksums":false}`,
		"/plugin-checksums/broken/1.json":              `{"files":`,
		"/plugin-checksums/evil/1.json":                `{"files":{"../../x":{"md5":"` + md5Of("a") + `"}}}`,
		"/plugin-checksums/down/1.json":                "500",
		"/plugin-checksums/empty/1.json":               `{"files":{}}`,
	})

	want := []agentapi.OriginalFile{{Path: "index.php", Sums: []string{md5Of("index")}}, {Path: "wp-login.php", Sums: []string{md5Of("login")}}}
	for range 2 {
		if got, err := s.Files(ctx, Version{Version: "7.2", Locale: "de_DE"}); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("core: %v %v", got, err)
		}
	}

	if hits[coreURI] != 1 {
		t.Errorf("%d requests for the same version", hits[coreURI])
	}

	want = []agentapi.OriginalFile{{Path: "b.php", Sums: []string{md5Of("b"), md5Of("c")}}, {Path: "form.php", Sums: []string{shaOf("a")}}}
	if got, err := s.Files(ctx, Version{Slug: "form", Version: "1.2"}); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("plugin: %v %v", got, err)
	}

	// Two weeks later it asks again.
	s.Now = func() time.Time { return time.Now().Add(sumsAge + time.Hour) }
	if _, err := s.Files(ctx, Version{Version: "7.2", Locale: "de_DE"}); err != nil || hits[coreURI] != 2 {
		t.Errorf("old answer: %v, %d requests", err, hits[coreURI])
	}

	for _, v := range []Version{
		{Version: "99"},
		{Slug: "paid", Version: "1"},
		{Slug: "empty", Version: "1"},
		{Slug: "../x", Version: "1"},
		{Slug: "form", Version: "1/2"},
		{Version: "7.2", Locale: "x&y"},
	} {
		if _, err := s.Files(ctx, v); !errors.Is(err, ErrUnknown) {
			t.Errorf("%+v: %v", v, err)
		}
	}

	for _, slug := range []string{"broken", "evil", "down"} {
		if _, err := s.Files(ctx, Version{Slug: slug, Version: "1"}); err == nil || errors.Is(err, ErrUnknown) {
			t.Errorf("%s: %v", slug, err)
		}
	}

	// Neither a broken answer nor one for an unknown version is kept.
	if es, err := os.ReadDir(s.Dir); err != nil || len(es) != 1 {
		t.Errorf("kept %v %v", es, err)
	}
}

func TestFile(t *testing.T) {
	ctx := t.Context()
	s, hits := server(t, map[string]string{
		coreURI:                            `{"checksums":{"wp-login.php":"` + md5Of("login") + `"}}`,
		"/release/de_DE/wordpress-7.2.zip": archive(t, map[string]string{"wordpress/wp-login.php": "login", "wp-login.php": "no"}),
		"/core/checksums/1.0/?locale=en_US&version=7.2": `{"checksums":{"wp-login.php":"` + md5Of("login") + `"}}`,
		"/release/wordpress-7.2.zip":                    archive(t, map[string]string{"wordpress/wp-login.php": "login"}),
		formURI:                                         `{"files":{"form.php":{"sha256":"` + shaOf("a") + `"},"bad.php":{"sha256":"` + shaOf("a") + `"},"none.php":{"sha256":"` + shaOf("a") + `"},"big.js":{"sha256":"` + shaOf(strings.Repeat("x", 100)) + `"}}}`,
		"/plugin/form.1.2.zip":                          archive(t, map[string]string{"form/form.php": "a", "form/bad.php": "evil", "form/big.js": strings.Repeat("x", 100)}),
	})

	for _, v := range []Version{{Version: "7.2", Locale: "de_DE"}, {Version: "7.2"}, {Version: "7.2", Locale: "en_US"}} {
		if b, err := s.File(ctx, v, "wp-login.php", 50); err != nil || string(b) != "login" {
			t.Errorf("%+v: %q %v", v, b, err)
		}
	}

	form := Version{Slug: "form", Version: "1.2"}
	if b, err := s.File(ctx, form, "form.php", 50); err != nil || string(b) != "a" {
		t.Errorf("plugin: %q %v", b, err)
	}

	for name, want := range map[string]error{"none.php": ErrNoFile, "other.php": ErrNoFile, "big.js": ErrTooLarge} {
		if _, err := s.File(ctx, form, name, 50); !errors.Is(err, want) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := s.File(ctx, form, "bad.php", 50); err == nil || !strings.Contains(err.Error(), "published checksum") {
		t.Errorf("a file with another content: %v", err)
	}

	if n := hits["/plugin/form.1.2.zip"]; n != 1 {
		t.Errorf("%d downloads of one archive", n)
	}
}
