// SPDX-License-Identifier: AGPL-3.0-or-later

package deployunit

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func dirsOf(t *testing.T, e *env) map[string]string {
	t.Helper()

	got, err := readDirs(e.m.Dir, uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}

	return got
}

func TestRecordDir(t *testing.T) {
	e := newEnv(t)
	ctx := t.Context()

	if got := dirsOf(t, e); len(got) != 0 {
		t.Fatalf("before any switch %v", got)
	}

	mkRelease(t, e.home, "1", "one")

	if _, err := e.m.Switch(ctx, agentapi.DeploySwitchRequest{Site: "blog", Release: "1", Dir: "htdocs"}); err != nil {
		t.Fatal(err)
	}

	if got := dirsOf(t, e); !reflect.DeepEqual(got, map[string]string{"blog": "htdocs"}) {
		t.Fatalf("after switch %v", got)
	}

	// A prune with another directory (the settings changed) records it.
	if _, err := e.m.Prune(ctx, agentapi.DeployPruneRequest{Site: "blog", Dir: "public", Keep: []string{}}); err != nil {
		t.Fatal(err)
	}

	if got := dirsOf(t, e); !reflect.DeepEqual(got, map[string]string{"blog": "public"}) {
		t.Fatalf("after prune %v", got)
	}

	fi, err := os.Stat(filepath.Join(e.m.Dir, dirsFile))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("state file %v %v", fi, err)
	}

	if err := e.m.Remove(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if got := dirsOf(t, e); len(got) != 0 {
		t.Fatalf("after remove %v", got)
	}
}

func TestReadDirsDropsBadEntries(t *testing.T) {
	dir := filepath.Join(t.TempDir(), StateSubdir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	raw := `{"blog": "htdocs", "BAD USER": "htdocs", "shop": "../etc", "app": ".deploy/releases"}`
	if err := os.WriteFile(filepath.Join(dir, dirsFile), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := ReadDirs(filepath.Dir(dir), uint32(os.Getuid()))
	if err != nil || !reflect.DeepEqual(got, map[string]string{"blog": "htdocs"}) {
		t.Fatalf("got %v %v", got, err)
	}

	// Broken JSON and a loose mode are errors.
	if err := os.WriteFile(filepath.Join(dir, dirsFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := ReadDirs(filepath.Dir(dir), uint32(os.Getuid())); err == nil {
		t.Fatal("broken JSON read")
	}

	if err := os.Chmod(filepath.Join(dir, dirsFile), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ReadDirs(filepath.Dir(dir), uint32(os.Getuid())); err == nil {
		t.Fatal("loose mode read")
	}

	// No state directory at all: no deploys yet.
	if got, err := ReadDirs(t.TempDir()+"/none", uint32(os.Getuid())); err != nil || len(got) != 0 {
		t.Fatalf("missing %v %v", got, err)
	}
}

func TestBackupSkips(t *testing.T) {
	home := filepath.Join(t.TempDir(), "blog")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}

	skips := func(dir string, maxPaths int) []string {
		t.Helper()

		got, err := BackupSkips(home, dir, maxPaths)
		if err != nil {
			t.Fatal(err)
		}

		return got
	}

	// No Git deploy: nothing to leave out.
	if got := skips("htdocs", 32); got != nil {
		t.Fatalf("no deploy %v", got)
	}

	for _, r := range []string{agentapi.InitialRelease, "3", "4", "5"} {
		mkRelease(t, home, r, r)
	}

	if err := os.MkdirAll(filepath.Join(home, ".deploy/repo"), 0o755); err != nil {
		t.Fatal(err)
	}

	cache := home + "/.deploy/repo"
	rel := func(r string) string { return home + "/.deploy/releases/" + r }

	// Before the first switch, or without a known directory, only the
	// cache goes.
	if got := skips("htdocs", 32); !reflect.DeepEqual(got, []string{cache}) {
		t.Fatalf("no link %v", got)
	}

	if err := os.Symlink(".deploy/releases/4", filepath.Join(home, "htdocs")); err != nil {
		t.Fatal(err)
	}

	if got := skips("", 32); !reflect.DeepEqual(got, []string{cache}) {
		t.Fatalf("no dir %v", got)
	}

	if got := skips("../x", 32); !reflect.DeepEqual(got, []string{cache}) {
		t.Fatalf("bad dir %v", got)
	}

	// Live 4 and the initial release stay, 3 and 5 go.
	if got := skips("htdocs", 32); !reflect.DeepEqual(got, []string{cache, rel("3"), rel("5")}) {
		t.Fatalf("live 4 %v", got)
	}

	// Too many to fit: all releases are kept.
	if got := skips("htdocs", 2); !reflect.DeepEqual(got, []string{cache}) {
		t.Fatalf("no room %v", got)
	}

	// A link that leads elsewhere keeps the releases.
	if err := os.Remove(filepath.Join(home, "htdocs")); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("/etc", filepath.Join(home, "htdocs")); err != nil {
		t.Fatal(err)
	}

	if got := skips("htdocs", 32); !reflect.DeepEqual(got, []string{cache}) {
		t.Fatalf("foreign link %v", got)
	}

	// A deploy directory in a sub folder.
	if err := os.MkdirAll(filepath.Join(home, "web"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink("../.deploy/releases/5", filepath.Join(home, "web/app")); err != nil {
		t.Fatal(err)
	}

	if got := skips("web/app", 32); !reflect.DeepEqual(got, []string{cache, rel("3"), rel("4")}) {
		t.Fatalf("sub folder %v", got)
	}

	if _, err := BackupSkips(filepath.Join(home, "missing"), "htdocs", 32); err == nil {
		t.Fatal("missing home")
	}
}
