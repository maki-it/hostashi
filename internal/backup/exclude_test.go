// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/resticctl"
)

func TestExclude(t *testing.T) {
	a, _ := readyAgent(t)
	writeRegistry(t, a.StateDir, "blog", "shop")

	if x, err := a.Exclusions(); err != nil || len(x) != 0 || x == nil {
		t.Fatalf("empty: %#v, %v", x, err)
	}

	if _, err := a.Exclude(agentapi.BackupExcludeRequest{Site: "../x", Excluded: true}); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad name: %v", err)
	}

	if _, err := a.Exclude(agentapi.BackupExcludeRequest{Site: "none", Excluded: true}); !errors.Is(err, ErrSiteNotFound) {
		t.Errorf("unknown site: %v", err)
	}

	x, err := a.Exclude(agentapi.BackupExcludeRequest{Site: "shop", Excluded: true})
	if err != nil || len(x) != 1 || x[0].Site != "shop" || x[0].Since.IsZero() {
		t.Fatalf("exclude shop: %+v, %v", x, err)
	}

	since := x[0].Since

	x, err = a.Exclude(agentapi.BackupExcludeRequest{Site: "blog", Excluded: true})
	if err != nil || len(x) != 2 || x[0].Site != "blog" || x[1].Site != "shop" {
		t.Fatalf("sorted by name: %+v, %v", x, err)
	}

	// Excluding again keeps the first time.
	if x, err = a.Exclude(agentapi.BackupExcludeRequest{Site: "shop", Excluded: true}); err != nil || !x[1].Since.Equal(since) {
		t.Errorf("again: %+v, %v", x, err)
	}

	info, err := a.Get()
	if err != nil || len(info.Excluded) != 2 {
		t.Errorf("get: %+v, %v", info.Excluded, err)
	}

	if x, err = a.Exclude(agentapi.BackupExcludeRequest{Site: "blog"}); err != nil || len(x) != 1 || x[0].Site != "shop" {
		t.Errorf("include: %+v, %v", x, err)
	}

	// Including a site that is not excluded, or that does not exist,
	// changes nothing.
	if x, err = a.Exclude(agentapi.BackupExcludeRequest{Site: "none"}); err != nil || len(x) != 1 {
		t.Errorf("include unknown: %+v, %v", x, err)
	}
}

func TestExclusionsDropDeletedSites(t *testing.T) {
	a, _ := readyAgent(t)
	writeRegistry(t, a.StateDir, "blog", "shop")

	for _, s := range []string{"blog", "shop"} {
		if _, err := a.Exclude(agentapi.BackupExcludeRequest{Site: s, Excluded: true}); err != nil {
			t.Fatal(err)
		}
	}

	// site.delete drops the entry at once.
	if err := a.Forgotten("blog"); err != nil {
		t.Fatal(err)
	}

	if err := a.Forgotten("none"); err != nil {
		t.Errorf("unknown: %v", err)
	}

	if x, err := ReadExclusions(a.ConfigDir, owner()); err != nil || len(x) != 1 || x[0].Site != "shop" {
		t.Errorf("after delete: %+v, %v", x, err)
	}

	// A site that is gone without site.delete is dropped on the next read.
	writeRegistry(t, a.StateDir, "blog")

	if x, err := a.Exclusions(); err != nil || len(x) != 0 {
		t.Errorf("read: %+v, %v", x, err)
	}

	if x, err := ReadExclusions(a.ConfigDir, owner()); err != nil || len(x) != 0 {
		t.Errorf("file: %+v, %v", x, err)
	}
}

func TestReadExclusionsRejects(t *testing.T) {
	for name, body := range map[string]string{
		"bad name":      `[{"site":"../x","since":"2026-12-01T10:00:00Z"}]`,
		"twice":         `[{"site":"blog","since":"2026-12-01T10:00:00Z"},{"site":"blog","since":"2026-12-01T10:00:00Z"}]`,
		"unknown field": `[{"site":"blog","since":"2026-12-01T10:00:00Z","files":false}]`,
		"not a list":    `{"site":"blog"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, ExcludedFile), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}

			if _, err := ReadExclusions(dir, owner()); err == nil {
				t.Error("accepted")
			}
		})
	}

	if x, err := ReadExclusions(filepath.Join(t.TempDir(), "missing"), owner()); err != nil || x == nil || len(x) != 0 {
		t.Errorf("missing directory: %#v, %v", x, err)
	}
}

func TestSkip(t *testing.T) {
	all := []Site{{Name: "a"}, {Name: "b", Databases: []string{"b_db"}}, {Name: "c"}}

	rest, skipped := Skip(all, []agentapi.BackupExclusion{{Site: "b"}, {Site: "gone"}})
	if len(rest) != 2 || rest[0].Name != "a" || rest[1].Name != "c" || !reflect.DeepEqual(skipped, []string{"b"}) {
		t.Errorf("got %+v, %v", rest, skipped)
	}

	// The excluded site's databases are not planned either.
	for _, it := range Plan(rest, nil) {
		if it.Site == "b" {
			t.Errorf("planned %+v", it)
		}
	}

	if rest, skipped := Skip(all, nil); len(rest) != 3 || skipped != nil {
		t.Errorf("none: %+v, %v", rest, skipped)
	}
}

// An excluded site is still live: its old snapshots stay, also with an
// expiry for deleted sites, and the status names it.
func TestRunKeepsExcludedSiteSnapshots(t *testing.T) {
	now := time.Date(2026, 12, 1, 2, 0, 0, 0, time.UTC)
	repo := &fakeRepo{snaps: []resticctl.Snapshot{
		{ID: strings.Repeat("a", 64), Time: now.AddDate(0, 0, -90), Tags: []string{"site:shop", "kind:files"}},
	}}

	s := settingsWithTarget()
	s.DeletedSiteDays = 30

	r := &Runner{
		Repo: repo, Settings: s, Now: func() time.Time { return now }, Lstat: fakeFS(nil, nil),
		Live: map[string]bool{"blog": true, "shop": true}, Skipped: []string{"shop"},
	}

	st := r.Run(context.Background(), Plan([]Site{{Name: "blog", Home: "/home/blog"}}, nil))
	if len(repo.forgotten) != 0 || !reflect.DeepEqual(st.Skipped, []string{"shop"}) {
		t.Errorf("forgotten %v, status %+v", repo.forgotten, st)
	}

	for _, it := range st.Items {
		if it.Site == "shop" {
			t.Errorf("backed up %+v", it)
		}
	}
}
