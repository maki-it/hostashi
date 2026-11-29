// SPDX-License-Identifier: AGPL-3.0-or-later

package certs

import (
	"bytes"
	"errors"
	"os"
	"testing"
	"time"
)

// installed gives name a live pair for domains, valid until na.
func installed(t *testing.T, s *Store, ca *testCA, name string, domains []string, na time.Time) {
	t.Helper()

	csr, err := s.CSR(name, domains)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.Install(name, ca.sign(t, csr, time.Now().Add(-time.Minute), na)); err != nil {
		t.Fatal(err)
	}
}

func TestCopy(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	ca := newCA(t)
	installed(t, s, ca, "blog", []string{"blog.example.com", "www.blog.example.com"}, time.Now().Add(5*24*time.Hour))

	info, err := s.Copy("blog", "_park-7", []string{"www.blog.example.com"})
	if err != nil {
		t.Fatal(err)
	}

	if len(info.Domains) != 2 || info.NotAfter.IsZero() || info.Fingerprint == "" || info.Trusted {
		t.Fatalf("info %+v", info)
	}

	for _, pair := range [][2]string{{s.KeyPath("blog"), s.KeyPath("_park-7")}, {s.CertPath("blog"), s.CertPath("_park-7")}} {
		a, _ := os.ReadFile(pair[0])

		b, err := os.ReadFile(pair[1])
		if err != nil || !bytes.Equal(a, b) {
			t.Fatalf("%s differs from %s: %v", pair[1], pair[0], err)
		}

		st, err := os.Stat(pair[1])
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", pair[1], st, err)
		}
	}

	if ok, err := s.Covers("_park-7", []string{"www.blog.example.com"}); !ok || err != nil {
		t.Fatalf("covers %v %v", ok, err)
	}

	// The site keeps its pair.
	if ok, _ := s.Covers("blog", []string{"blog.example.com"}); !ok {
		t.Fatal("site lost its certificate")
	}

	// Removing the site leaves the copy.
	if err := s.Remove("blog"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Live("_park-7"); err != nil {
		t.Fatalf("copy gone with the site: %v", err)
	}
}

func TestCopyWildcard(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	installed(t, s, newCA(t), "shop", []string{"example.com", "*.example.com"}, time.Now().Add(30*24*time.Hour))

	if _, err := s.Copy("shop", "_park-1", []string{"shop.example.com"}); err != nil {
		t.Fatal(err)
	}

	var missing *MissingNamesError
	if _, err := s.Copy("shop", "_park-2", []string{"a.b.example.com"}); !errors.As(err, &missing) || missing.Names[0] != "a.b.example.com" {
		t.Fatalf("two labels below a wildcard: %v", err)
	}
}

func TestCopyRejects(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	ca := newCA(t)
	now := time.Now()
	installed(t, s, ca, "blog", []string{"blog.example.com"}, now.Add(30*24*time.Hour))

	var missing *MissingNamesError
	if _, err := s.Copy("blog", "_park-1", []string{"shop.example.com"}); !errors.As(err, &missing) {
		t.Fatalf("uncovered: %v", err)
	}

	if _, err := s.Copy("none", "_park-1", []string{"blog.example.com"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no source: %v", err)
	}

	for _, c := range []struct{ from, to string }{
		{"blog", "blog"}, {"../blog", "_park-1"}, {"blog", "../x"}, {"blog", ""},
	} {
		if _, err := s.Copy(c.from, c.to, []string{"blog.example.com"}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q -> %q: %v", c.from, c.to, err)
		}
	}

	if _, err := s.Copy("blog", "_park-1", []string{"bad domain"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad domain: %v", err)
	}

	// Less than a day left: not worth keeping.
	s.Now = func() time.Time { return now.Add(30*24*time.Hour - time.Hour) }
	if _, err := s.Copy("blog", "_park-1", []string{"blog.example.com"}); !errors.Is(err, ErrValidity) {
		t.Fatalf("almost expired: %v", err)
	}

	// Nothing was written for any refused copy.
	if _, err := os.Stat(s.CertPath("_park-1")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused copy left files: %v", err)
	}
}
