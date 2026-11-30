// SPDX-License-Identifier: AGPL-3.0-or-later

package files

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveLink(t *testing.T) {
	r, home, outside := newRoot(t)

	// .deploy/releases/44/index.php, htdocs/current -> ../.deploy/releases/44
	if err := os.MkdirAll(filepath.Join(home, ".deploy", "releases", "44"), 0o755); err != nil {
		t.Fatal(err)
	}

	write(t, filepath.Join(home, ".deploy", "releases", "44", "index.php"), "x")

	links := map[string]string{
		"app":               ".deploy/releases/44",
		"app-slash":         ".deploy/releases/44/",
		"htdocs/up":         "../.deploy/releases/44/index.php",
		"htdocs/sub/self":   ".",
		"htdocs/sub/home":   "../..",
		"htdocs/sub/climb":  "../../..",
		"htdocs/sub/sneaky": "../../htdocs/../../outside",
		"abs":               filepath.Join(home, "htdocs", "sub"),
		"abs-home":          home,
		"abs-out":           outside,
		"abs-prefix":        home + "x/y",
		"abs-dotdot":        home + "/../outside",
		"broken":            "missing",
		"broken-dir":        "missing/a",
		"notdir":            "htdocs/index.php/x",
		"chain":             "app",                // -> app -> .deploy/releases/44
		"chain-file":        "htdocs/up",          // -> ../.deploy/.../index.php
		"chain-out":         "link",               // -> /outside
		"via-link":          "app/index.php",      // a link in the middle
		"via-link-up":       "app/../../releases", // .. after a link climbs from its target
		"loop-a":            "loop-b",
		"loop-b":            "loop-a",
		"fifo-link":         "fifo",
	}
	for n, target := range links {
		if err := os.Symlink(target, filepath.Join(home, n)); err != nil {
			t.Fatal(err)
		}
	}

	tests := []struct {
		link   string
		status string
		path   string
		typ    string
	}{
		{"app", LinkInside, ".deploy/releases/44", "dir"},
		{"app-slash", LinkInside, ".deploy/releases/44", "dir"},
		{"htdocs/up", LinkInside, ".deploy/releases/44/index.php", "file"},
		{"htdocs/sub/self", LinkInside, "htdocs/sub", "dir"},
		{"htdocs/sub/home", LinkInside, "", "dir"},
		{"htdocs/sub/climb", LinkOutside, "", ""},
		{"htdocs/sub/sneaky", LinkOutside, "", ""},
		{"abs", LinkInside, "htdocs/sub", "dir"},
		{"abs-home", LinkInside, "", "dir"},
		{"abs-out", LinkOutside, "", ""},
		{"abs-prefix", LinkOutside, "", ""},
		{"abs-dotdot", LinkOutside, "", ""},
		{"broken", LinkBroken, "", ""},
		{"broken-dir", LinkBroken, "", ""},
		{"notdir", LinkBroken, "", ""},
		{"chain", LinkInside, ".deploy/releases/44", "dir"},
		{"chain-file", LinkInside, ".deploy/releases/44/index.php", "file"},
		{"chain-out", LinkOutside, "", ""},
		{"via-link", LinkInside, ".deploy/releases/44/index.php", "file"},
		{"via-link-up", LinkInside, ".deploy/releases", "dir"},
		{"loop-a", LinkBroken, "", ""},
		{"fifo-link", LinkInside, "fifo", "other"},
	}

	for _, tc := range tests {
		target, err := os.Readlink(filepath.Join(home, tc.link))
		if err != nil {
			t.Fatal(err)
		}

		got := r.ResolveLink(tc.link, target)
		if got.Status != tc.status || got.Path != tc.path || got.Type != tc.typ {
			t.Errorf("%s -> %s: got %+v, want %s %q %s", tc.link, target, got, tc.status, tc.path, tc.typ)
		}
	}
}

func TestResolveLinkInvalidTargets(t *testing.T) {
	r, _, _ := newRoot(t)

	for _, target := range []string{"", "a\x00b", strings.Repeat("a", MaxNameBytes+1)} {
		if got := r.ResolveLink("x", target); got.Status != LinkBroken {
			t.Errorf("%q: got %+v, want broken", target, got)
		}
	}
}

// A home that is not an absolute path never matches an absolute target.
func TestResolveLinkRelativeHome(t *testing.T) {
	r, home, _ := newRoot(t)
	r.home = "home"

	if got := r.ResolveLink("x", filepath.Join(home, "htdocs")); got.Status != LinkOutside {
		t.Errorf("got %+v, want outside", got)
	}
}

func TestListResolvesLinks(t *testing.T) {
	r, home, _ := newRoot(t)

	if err := os.Symlink("sub", filepath.Join(home, "htdocs", "s")); err != nil {
		t.Fatal(err)
	}

	l, err := r.List("htdocs")
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range l.Entries {
		if e.Name == "s" && (e.Link == nil || e.Link.Status != LinkInside || e.Link.Path != "htdocs/sub") {
			t.Errorf("s: %+v", e.Link)
		}

		if e.Type != "symlink" && e.Link != nil {
			t.Errorf("%s: link info on a %s", e.Name, e.Type)
		}
	}

	top, err := r.List("")
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range top.Entries {
		if e.Name == "link" && (e.Link == nil || e.Link.Status != LinkOutside) {
			t.Errorf("link: %+v", e.Link)
		}
	}
}
