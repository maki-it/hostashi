// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/resticctl"
)

// replaceFixture makes a home with live files and a filled restore
// directory, as the extraction leaves it.
func replaceFixture(t *testing.T) (home, dir string) {
	t.Helper()

	home = filepath.Join(t.TempDir(), "blog")
	dir = "restore-20261204-160000"

	files := map[string]string{
		"htdocs/old.txt":              "live",
		".ssh/authorized_keys":        "live key",
		".sessions/sess_1":            "live session",
		"restore-earlier/x.txt":       "earlier restore",
		".deploy/repo/HEAD":           "live repo",
		".deploy/results/1.json":      "live result",
		".deploy/releases/1/a":        "live release",
		"logs/access.log":             "live log",
		dir + "/htdocs/new.txt":       "restored",
		dir + "/.ssh/other_key":       "old key",
		dir + "/.deploy/repo/OLD":     "old repo",
		dir + "/.deploy/releases/2/a": "restored release",
	}

	for rel, content := range files {
		p := filepath.Join(home, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	return home, dir
}

func readFile(t *testing.T, p string) string {
	t.Helper()

	b, err := os.ReadFile(p)
	if err != nil {
		return "<" + err.Error() + ">"
	}

	return string(b)
}

func TestReplaceHome(t *testing.T) {
	home, dir := replaceFixture(t)

	if err := replaceHome(home, owner(), dir, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}

	for rel, want := range map[string]string{
		"htdocs/new.txt":         "restored",
		".ssh/authorized_keys":   "live key",
		".sessions/sess_1":       "live session",
		"restore-earlier/x.txt":  "earlier restore",
		".deploy/repo/HEAD":      "live repo",
		".deploy/results/1.json": "live result",
		".deploy/releases/2/a":   "restored release",
	} {
		if got := readFile(t, filepath.Join(home, rel)); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}

	for _, rel := range []string{"htdocs/old.txt", ".ssh/other_key", ".deploy/repo/OLD", ".deploy/releases/1", "logs", dir} {
		if _, err := os.Lstat(filepath.Join(home, rel)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s still there: %v", rel, err)
		}
	}

	names, _ := os.ReadDir(home)
	for _, n := range names {
		if strings.HasPrefix(n.Name(), RestoreOldPrefix) {
			t.Errorf("replaced files left in %s", n.Name())
		}
	}
}

// A failed move puts every entry back where it was.
func TestReplaceHomeRollsBack(t *testing.T) {
	home, dir := replaceFixture(t)

	orig := renameat

	t.Cleanup(func() { renameat = orig })

	renameat = func(from int, a string, to int, b string) error {
		if a == ".deploy" && b == ".deploy" {
			var st unix.Stat_t
			// Fail on the way in: the restored deploy folder.
			if unix.Fstatat(from, ".deploy/releases/2", &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
				return unix.EXDEV
			}
		}

		return orig(from, a, to, b)
	}

	err := replaceHome(home, owner(), dir, slog.New(slog.DiscardHandler))
	if err == nil || !strings.Contains(err.Error(), "nothing changed") {
		t.Fatalf("got %v", err)
	}

	for rel, want := range map[string]string{
		"htdocs/old.txt":        "live",
		"logs/access.log":       "live log",
		".deploy/releases/1/a":  "live release",
		dir + "/htdocs/new.txt": "restored",
	} {
		if got := readFile(t, filepath.Join(home, rel)); got != want {
			t.Errorf("%s: %q, want %q", rel, got, want)
		}
	}
}

func TestReplaceHomeRefusesForeignRestoreDir(t *testing.T) {
	home, dir := replaceFixture(t)

	if err := replaceHome(home, owner()+1, dir, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("home of another user accepted")
	}

	if err := replaceHome(home, owner(), "../x", slog.New(slog.DiscardHandler)); err == nil {
		t.Error("restore directory outside the home accepted")
	}

	// A symlink in place of the restore directory is not followed.
	if err := os.Symlink(filepath.Join(home, dir), filepath.Join(home, "restore-link")); err != nil {
		t.Fatal(err)
	}

	if err := replaceHome(home, owner(), "restore-link", slog.New(slog.DiscardHandler)); err == nil {
		t.Error("symlinked restore directory accepted")
	}

	if got := readFile(t, filepath.Join(home, "htdocs/old.txt")); got != "live" {
		t.Errorf("live file changed: %q", got)
	}
}

type safetyRepoFake struct {
	tags     []string
	paths    []string
	excludes []string
	db       string
	err      error
}

func (f *safetyRepoFake) Backup(_ context.Context, tags, excludes []string, paths ...string) (resticctl.Summary, error) {
	f.tags, f.excludes, f.paths = tags, excludes, paths

	return resticctl.Summary{SnapshotID: "safe"}, f.err
}

func (f *safetyRepoFake) BackupDatabase(_ context.Context, tags []string, db string) (resticctl.Summary, error) {
	f.tags, f.db = tags, db

	return resticctl.Summary{SnapshotID: "safedb"}, f.err
}

func TestSafetySnapshot(t *testing.T) {
	site := Site{Name: "blog", Home: "/home/blog", Databases: []string{"blog_wp"}}

	f := &safetyRepoFake{}
	if id, err := safetySnapshot(t.Context(), f, site, agentapi.BackupRestorePart{Kind: KindFiles}); err != nil || id != "safe" {
		t.Fatalf("files: %q %v", id, err)
	}

	if !slices.Equal(f.tags, []string{"site:blog", "kind:files", agentapi.RestoreSafetyTag}) || !slices.Equal(f.paths, []string{"/home/blog"}) || !slices.Equal(f.excludes, []string{"/home/blog/.sessions"}) {
		t.Errorf("files snapshot: %+v", f)
	}

	f = &safetyRepoFake{}
	if id, err := safetySnapshot(t.Context(), f, site, agentapi.BackupRestorePart{Kind: KindDB, Database: "blog_wp"}); err != nil || id != "safedb" || f.db != "blog_wp" || !slices.Contains(f.tags, agentapi.RestoreSafetyTag) {
		t.Fatalf("db: %q %v %+v", id, err, f)
	}

	if _, err := safetySnapshot(t.Context(), f, site, agentapi.BackupRestorePart{Kind: KindDB, Database: "other_db"}); !errors.Is(err, ErrReplaceExternal) {
		t.Errorf("database not local: %v", err)
	}

	f = &safetyRepoFake{err: errors.New("target down")}
	if _, err := safetySnapshot(t.Context(), f, site, agentapi.BackupRestorePart{Kind: KindFiles}); err == nil {
		t.Error("failed safety snapshot accepted")
	}
}

func TestStartRestoreReplace(t *testing.T) {
	a, _ := readyAgent(t)
	ctx := context.Background()
	files, db := strings.Repeat("ab", 32), strings.Repeat("cd", 32)

	if err := WriteSnapshots(a.StatusDir, []SnapshotEntry{
		{ID: files, Kind: KindFiles, Site: "blog"},
		{ID: db, Kind: KindDB, Site: "blog", Database: "ext_db"},
	}); err != nil {
		t.Fatal(err)
	}

	r, err := a.StartRestoreRequest(ctx, agentapi.BackupRestoreRequest{Site: "blog", Snapshot: files, Replace: true})
	if err != nil || !r.Replace {
		t.Fatalf("files in place: %+v %v", r, err)
	}

	r.State = agentapi.RestoreDone
	if err := writeJSON(a.StatusDir, restoreFile(r.ID), r); err != nil {
		t.Fatal(err)
	}

	// ext_db is not a database of blog on this server.
	if _, err := a.StartRestoreRequest(ctx, agentapi.BackupRestoreRequest{Site: "blog", Snapshot: db, Replace: true}); !errors.Is(err, ErrReplaceExternal) {
		t.Errorf("external database in place: %v", err)
	}

	if _, err := a.StartRestoreRequest(ctx, agentapi.BackupRestoreRequest{Site: "blog", Snapshot: files, Target: "shop", Replace: true}); !errors.Is(err, ErrInvalid) {
		t.Errorf("in place into another site: %v", err)
	}
}

func TestListSafety(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	old := SnapshotEntry{ID: strings.Repeat("aa", 32), Time: time.Now().UTC().Add(-time.Hour), Kind: KindFiles, Site: "blog"}

	if err := WriteSnapshots(dir, []SnapshotEntry{old}); err != nil {
		t.Fatal(err)
	}

	cfg := RunConfig{StatusDir: dir}.withDefaults()
	listSafety(cfg, "blog", agentapi.BackupRestorePart{Kind: KindDB, Database: "blog_wp"}, strings.Repeat("bb", 32))

	got, err := ReadSnapshots(dir, owner())
	if err != nil || len(got) != 2 || got[0].ID != strings.Repeat("bb", 32) || got[0].Reason != SafetyReason ||
		got[0].Database != "blog_wp" || got[1].ID != old.ID {
		t.Fatalf("list: %+v, %v", got, err)
	}

	// The tag is read back from the repository the same way.
	if e := entries([]resticctl.Snapshot{{ID: "x", Tags: []string{"site:blog", "kind:files", agentapi.RestoreSafetyTag}}}); len(e) != 1 || e[0].Reason != SafetyReason {
		t.Errorf("entries: %+v", e)
	}
}
