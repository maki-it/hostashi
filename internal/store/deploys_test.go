// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSiteDeploys(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0).UTC()

	site, err := s.CreateSite(ctx, "blog", "default", "8.4", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	d, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: site.ID, Kind: DeployKindDeploy, Source: DeploySourcePanel}, now)
	if err != nil {
		t.Fatal(err)
	}

	if d.Release != strconv.FormatInt(d.ID, 10) || d.State != DeployQueued || !d.Active() {
		t.Fatalf("created %+v", d)
	}

	if _, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: site.ID, Kind: DeployKindDeploy, Source: DeploySourceAPI}, now); !errors.Is(err, ErrDeployBusy) {
		t.Fatalf("second run: %v", err)
	}

	if err := s.StartSiteDeploy(ctx, d.ID, now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if active, _ := s.ActiveSiteDeploys(ctx); len(active) != 1 || active[0].State != DeployRunning || active[0].Started.IsZero() {
		t.Fatalf("active %+v", active)
	}

	sha := strings.Repeat("ab", 20)
	if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: d.ID, State: DeploySucceeded, Commit: sha, Author: "Kim", Message: strings.Repeat("x", 2000)}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	got, err := s.SiteDeploy(ctx, site.ID, d.ID)
	if err != nil || got.State != DeploySucceeded || got.Commit != sha || len(got.Message) != 1024 || got.Finished.IsZero() {
		t.Fatalf("finished %+v %v", got, err)
	}

	// Finishing twice is not found; so is a run of another site.
	if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: d.ID, State: DeployFailed}, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("finish twice: %v", err)
	}

	if _, err := s.SiteDeploy(ctx, site.ID+1, d.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other site: %v", err)
	}

	if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: d.ID, State: DeployRunning}, now); err == nil {
		t.Fatal("finish as running accepted")
	}

	// A rollback keeps its target release and the commit fields.
	r, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: site.ID, Kind: DeployKindRollback, Source: DeploySourcePanel, Release: d.Release, Commit: sha, Actor: 0}, now)
	if err != nil || r.Release != d.Release {
		t.Fatalf("rollback %+v %v", r, err)
	}

	if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: r.ID, State: DeployFailed, Error: "release gone"}, now); err != nil {
		t.Fatal(err)
	}

	if got, _ := s.SiteDeploy(ctx, site.ID, r.ID); got.Commit != sha || got.Error != "release gone" {
		t.Fatalf("rollback after finish %+v", got)
	}

	if kept, _ := s.KeptReleases(ctx, site.ID, 5); !slices.Equal(kept, []string{d.Release}) {
		t.Fatalf("kept %v", kept)
	}

	// The history keeps the newest MaxDeployHistory runs.
	for range MaxDeployHistory + 5 {
		x, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: site.ID, Kind: DeployKindDeploy, Source: DeploySourceWebhook}, now)
		if err != nil {
			t.Fatal(err)
		}

		if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: x.ID, State: DeployFailed}, now); err != nil {
			t.Fatal(err)
		}
	}

	all, err := s.SiteDeploys(ctx, site.ID, 1000)
	if err != nil || len(all) != MaxDeployHistory || all[0].ID < all[1].ID {
		t.Fatalf("history %d %v", len(all), err)
	}
}

func TestMarkReleasesRemoved(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0).UTC()

	site, err := s.CreateSite(ctx, "blog", "default", "8.4", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	run := func(state string) SiteDeploy {
		t.Helper()

		d, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: site.ID, Kind: DeployKindDeploy, Source: DeploySourcePanel}, now)
		if err != nil {
			t.Fatal(err)
		}

		if state != DeployQueued {
			if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: d.ID, State: state}, now); err != nil {
				t.Fatal(err)
			}
		}

		return d
	}

	gone, failed, kept, queued := run(DeploySucceeded), run(DeployFailed), run(DeploySucceeded), run(DeployQueued)

	if err := s.MarkReleasesRemoved(ctx, site.ID, []string{kept.Release, "0-initial"}); err != nil {
		t.Fatal(err)
	}

	want := map[int64]bool{gone.ID: true, failed.ID: true, kept.ID: false, queued.ID: false}

	for id, removed := range want {
		d, err := s.SiteDeploy(ctx, site.ID, id)
		if err != nil || d.ReleaseRemoved != removed {
			t.Fatalf("deploy %d %+v %v, want removed %v", id, d, err, removed)
		}
	}

	// No release left: every finished run is marked, the flag stays.
	if err := s.MarkReleasesRemoved(ctx, site.ID, nil); err != nil {
		t.Fatal(err)
	}

	if d, _ := s.SiteDeploy(ctx, site.ID, kept.ID); !d.ReleaseRemoved {
		t.Fatalf("kept %+v", d)
	}

	if d, _ := s.SiteDeploy(ctx, site.ID, queued.ID); d.ReleaseRemoved {
		t.Fatalf("queued %+v", d)
	}
}

// Runs are numbered per site from 1, deploys and rollbacks alike; a
// rollback carries the number of the deploy it goes back to.
func TestSiteDeployNumbers(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0).UTC()

	run := func(siteID int64, kind, release string) SiteDeploy {
		t.Helper()

		d, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: siteID, Kind: kind, Source: DeploySourcePanel, Release: release}, now)
		if err != nil {
			t.Fatal(err)
		}

		if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: d.ID, State: DeploySucceeded}, now); err != nil {
			t.Fatal(err)
		}

		return d
	}

	a, err := s.CreateSite(ctx, "aa", "default", "8.4", []string{"a.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	b, err := s.CreateSite(ctx, "bb", "default", "8.4", []string{"b.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	for want := int64(1); want <= 3; want++ {
		if d := run(a.ID, DeployKindDeploy, ""); d.Number != want || d.ReleaseNumber != want {
			t.Fatalf("site a run %d: %+v", want, d)
		}
	}

	first := run(b.ID, DeployKindDeploy, "")
	if first.Number != 1 || first.ReleaseNumber != 1 || first.ID == 1 {
		t.Fatalf("site b first: %+v", first)
	}

	run(b.ID, DeployKindDeploy, "")

	back := run(b.ID, DeployKindRollback, first.Release)
	if back.Number != 3 || back.ReleaseNumber != 1 {
		t.Fatalf("rollback: %+v", back)
	}

	if got, _ := s.SiteDeploy(ctx, b.ID, back.ID); got.Number != 3 || got.ReleaseNumber != 1 {
		t.Fatalf("stored rollback: %+v", got)
	}

	// A rollback to a release no run is known for has release number 0.
	if gone := run(b.ID, DeployKindRollback, "999"); gone.Number != 4 || gone.ReleaseNumber != 0 {
		t.Fatalf("rollback to unknown: %+v", gone)
	}

	// Numbers keep counting when the history drops old runs.
	for range MaxDeployHistory {
		run(a.ID, DeployKindDeploy, "")
	}

	list, err := s.SiteDeploys(ctx, a.ID, 1)
	if err != nil || len(list) != 1 || list[0].Number != 3+MaxDeployHistory {
		t.Fatalf("after trim: %+v %v", list, err)
	}
}

// The migration numbers the runs already stored per site, in their order,
// and gives rollbacks the number of their target.
func TestDeployNumbersMigration(t *testing.T) {
	migrations = migrationsBefore(t, "deploy_numbers")

	t.Cleanup(func() { migrations = embedded })

	ctx := context.Background()
	p := dbPath(t)

	s, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}

	pre := []string{
		`INSERT INTO sites (id, name, pool, state, type, php, created_at, updated_at) VALUES (1, 'aa', 'default', 'active', 'static', '', 1, 1)`,
		`INSERT INTO sites (id, name, pool, state, type, php, created_at, updated_at) VALUES (2, 'bb', 'default', 'active', 'static', '', 1, 1)`,
	}

	runs := []struct {
		id      int64
		site    int64
		kind    string
		release string
	}{
		{10, 1, "deploy", "10"},
		{11, 1, "deploy", "11"},
		{69, 2, "deploy", "69"},
		{70, 1, "rollback", "10"},
		{71, 2, "deploy", "71"},
		{72, 2, "rollback", "5"},
	}

	for _, r := range runs {
		pre = append(pre, `INSERT INTO site_deploys (id, site_id, release_dir, kind, source, state, created_at)
			VALUES (`+strconv.FormatInt(r.id, 10)+`, `+strconv.FormatInt(r.site, 10)+`, '`+r.release+`', '`+r.kind+`', 'panel', 'succeeded', 1)`)
	}

	for _, q := range pre {
		if err := s.RawExec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	_ = s.Close()

	migrations = embedded

	s = open(t, p)

	want := map[int64][2]int64{10: {1, 1}, 11: {2, 2}, 70: {3, 1}, 69: {1, 1}, 71: {2, 2}, 72: {3, 0}}

	for _, site := range []int64{1, 2} {
		list, err := s.SiteDeploys(ctx, site, 10)
		if err != nil {
			t.Fatal(err)
		}

		for _, d := range list {
			if w := want[d.ID]; d.Number != w[0] || d.ReleaseNumber != w[1] || d.Release == "" {
				t.Errorf("run %d: number %d release %d, want %v", d.ID, d.Number, d.ReleaseNumber, w)
			}
		}
	}

	// The next run of site b goes on from its own count.
	d, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: 2, Kind: DeployKindDeploy, Source: DeploySourceAPI}, time.Unix(2, 0))
	if err != nil || d.Number != 4 || d.Release != strconv.FormatInt(d.ID, 10) {
		t.Fatalf("next: %+v %v", d, err)
	}
}

func TestLatestSiteDeploys(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0).UTC()

	blog, err := s.CreateSite(ctx, "blog", "default", "8.4", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	shop, err := s.CreateSite(ctx, "shop", "default", "8.4", []string{"shop.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if got, err := s.LatestSiteDeploys(ctx); err != nil || len(got) != 0 {
		t.Fatalf("no runs: %v %v", got, err)
	}

	// Two runs of blog, the second still queued; none of shop.
	first, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: blog.ID, Kind: DeployKindDeploy, Source: DeploySourcePanel}, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.FinishSiteDeploy(ctx, SiteDeploy{ID: first.ID, State: DeployFailed}, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	second, err := s.CreateSiteDeploy(ctx, SiteDeploy{SiteID: blog.ID, Kind: DeployKindDeploy, Source: DeploySourceAPI}, now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.LatestSiteDeploys(ctx)
	if err != nil || len(got) != 1 || got[blog.ID].ID != second.ID || got[blog.ID].Number != 2 || got[blog.ID].State != DeployQueued {
		t.Fatalf("latest %+v %v", got, err)
	}

	if _, ok := got[shop.ID]; ok {
		t.Fatal("shop has a run")
	}
}
