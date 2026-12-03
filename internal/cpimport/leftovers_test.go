// SPDX-License-Identifier: AGPL-3.0-or-later

package cpimport

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sites"
)

// leftoverHome is a site home after an import, an activation and a change
// of wp-config.php, with things that look alike but are not leftovers.
func leftoverHome(t *testing.T, a *Agent) string {
	t.Helper()

	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}

	home := filepath.Join(a.StateDir, "pool", "blog")
	must(t, os.Mkdir(home, 0o750))
	must(t, os.Chown(home, 2000, 2000))

	dir := func(rel string, uid int) {
		p := filepath.Join(home, rel)
		must(t, os.MkdirAll(p, 0o700))
		must(t, os.Chown(p, uid, uid))
	}
	file := func(rel, body string, uid int) {
		p := filepath.Join(home, rel)
		must(t, os.WriteFile(p, []byte(body), 0o600))
		must(t, os.Chown(p, uid, uid))
	}

	dir(sites.WebRootName, 2000)
	file(sites.WebRootName+"/index.php", "site", 2000)
	dir(agentapi.CloudPanelImportDBDir, 2000)
	file(agentapi.CloudPanelImportDBDir+"/blog_wp-20261122-164003.sql", "0123456789", 2000)
	dir("htdocs-before-import-20261122-165530", 2000)
	dir("htdocs-before-import-20261122-165530/sub", 2000)
	file("htdocs-before-import-20261122-165530/a.html", "abc", 2000)
	file("htdocs-before-import-20261122-165530/sub/b.html", "de", 2000)
	dir(".hostashi", 2000)
	dir(".hostashi/import", 2000)
	file(".hostashi/import/wp-config-20261122T175800Z.php", "<?php", 2000)
	file(".hostashi/import/notes.txt", "x", 2000)
	// Not leftovers: other names, someone else's directory, a symlink.
	dir("htdocs-before-import-old", 2000)
	dir("cloudpanel-import", 0)
	must(t, os.Symlink("/etc", filepath.Join(home, "htdocs-before-import-20261122-170000")))

	return home
}

func TestLeftovers(t *testing.T) {
	a, _ := newAgent(t, true)
	home := leftoverHome(t, a)

	got, err := a.Leftovers("blog")
	must(t, err)

	type entry struct {
		path, kind   string
		bytes, files int64
	}

	var short []entry
	for _, l := range got {
		short = append(short, entry{l.Path, l.Kind, l.Bytes, l.Files})
	}

	want := []entry{
		{".hostashi/import/wp-config-20261122T175800Z.php", agentapi.LeftoverWPConfig, 5, 1},
		{agentapi.CloudPanelImportDBDir, agentapi.LeftoverDumps, 10, 1},
		{"htdocs-before-import-20261122-165530", agentapi.LeftoverWebRoot, 5, 2},
	}

	if !reflect.DeepEqual(short, want) {
		t.Fatalf("got %+v", short)
	}

	removed, err := a.RemoveLeftovers("blog", []string{
		"htdocs-before-import-20261122-165530", agentapi.CloudPanelImportDBDir, ".hostashi/import/wp-config-20261122T175800Z.php",
	})
	must(t, err)

	if len(removed) != 3 {
		t.Fatalf("removed %v", removed)
	}

	for _, rel := range []string{"htdocs-before-import-20261122-165530", agentapi.CloudPanelImportDBDir, ".hostashi/import/wp-config-20261122T175800Z.php"} {
		if _, err := os.Lstat(filepath.Join(home, rel)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s is still there: %v", rel, err)
		}
	}

	for _, rel := range []string{sites.WebRootName + "/index.php", ".hostashi/import/notes.txt", "htdocs-before-import-old", "cloudpanel-import"} {
		if _, err := os.Lstat(filepath.Join(home, rel)); err != nil {
			t.Errorf("%s is gone: %v", rel, err)
		}
	}

	// Gone already counts as removed.
	if r, err := a.RemoveLeftovers("blog", []string{agentapi.CloudPanelImportDBDir}); err != nil || len(r) != 1 {
		t.Fatalf("again: %v %v", r, err)
	}
}

func TestRemoveLeftoversRefused(t *testing.T) {
	a, _ := newAgent(t, true)
	home := leftoverHome(t, a)

	for _, paths := range [][]string{{sites.WebRootName}, {"../blog"}, {".hostashi/import/notes.txt"}, {}} {
		if _, err := a.RemoveLeftovers("blog", paths); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", paths, err)
		}
	}

	// cloudpanel-import belongs to root here, so it is not the site's.
	if _, err := a.RemoveLeftovers("blog", []string{agentapi.CloudPanelImportDir}); err == nil {
		t.Fatal("removed a directory of another user")
	}

	// A symlink in place of a kept web root is not followed.
	if _, err := a.RemoveLeftovers("blog", []string{"htdocs-before-import-20261122-170000"}); err == nil {
		t.Fatal("removed through a symlink")
	}

	if _, err := os.Stat("/etc/hostname"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(filepath.Join(home, "htdocs-before-import-20261122-170000")); err != nil {
		t.Fatal(err)
	}

	if _, err := a.RemoveLeftovers("nosite", []string{agentapi.CloudPanelImportDBDir}); !errors.Is(err, ErrNoSite) {
		t.Fatalf("no site: %v", err)
	}
}
