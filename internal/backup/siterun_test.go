// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestStartSiteRun(t *testing.T) {
	a, units := readyAgent(t)
	writeRegistry(t, a.StateDir, "blog", "shop")

	ctx := context.Background()
	req := agentapi.BackupSiteRunRequest{Site: "blog", NotWithin: 30 * time.Minute}

	r, err := a.StartSiteRun(ctx, req)
	if err != nil {
		t.Fatal(err)
	}

	if r.State != agentapi.RestoreQueued || r.Site != "blog" || len(units.calls) != 1 || units.calls[0] != "site-run "+r.ID {
		t.Fatalf("job %+v, units %v", r, units.calls)
	}

	if got, err := a.GetSiteRun(r.ID); err != nil || got.ID != r.ID {
		t.Errorf("get: %+v %v", got, err)
	}

	// One job at a time on the server, whatever the site.
	if _, err := a.StartSiteRun(ctx, agentapi.BackupSiteRunRequest{Site: "shop"}); !errors.Is(err, ErrSiteRunBusy) {
		t.Errorf("second job: %v", err)
	}

	r.State = agentapi.RestoreDone
	if err := writeJSON(a.StatusDir, siteRunFile(r.ID), r); err != nil {
		t.Fatal(err)
	}

	// The same site within the gap: refused with the time it is possible.
	var ts *TooSoonError
	if _, err := a.StartSiteRun(ctx, req); !errors.As(err, &ts) || !ts.Next.Equal(r.Created.Add(30*time.Minute)) {
		t.Errorf("too soon: %v", err)
	}

	// Without a gap (an admin), and for another site, it starts.
	if _, err := a.StartSiteRun(ctx, agentapi.BackupSiteRunRequest{Site: "shop", NotWithin: 30 * time.Minute}); err != nil {
		t.Errorf("other site: %v", err)
	}
}

func TestStartSiteRunFailedDoesNotCount(t *testing.T) {
	a, _ := readyAgent(t)
	ctx := context.Background()
	req := agentapi.BackupSiteRunRequest{Site: "blog", NotWithin: 30 * time.Minute}

	r, err := a.StartSiteRun(ctx, req)
	if err != nil {
		t.Fatal(err)
	}

	r.State = agentapi.RestoreFailed
	if err := writeJSON(a.StatusDir, siteRunFile(r.ID), r); err != nil {
		t.Fatal(err)
	}

	if _, err := a.StartSiteRun(ctx, req); err != nil {
		t.Errorf("after a failed job: %v", err)
	}
}

func TestStartSiteRunRefuses(t *testing.T) {
	ctx := context.Background()

	a, units := newAgent(t)
	if _, err := a.StartSiteRun(ctx, agentapi.BackupSiteRunRequest{Site: "blog"}); !errors.Is(err, ErrNotReady) {
		t.Errorf("not ready: %v", err)
	}

	a, units = readyAgent(t)

	for name, req := range map[string]agentapi.BackupSiteRunRequest{
		"bad name":     {Site: "../etc"},
		"negative gap": {Site: "blog", NotWithin: -time.Second},
		"gap too long": {Site: "blog", NotWithin: 25 * time.Hour},
	} {
		if _, err := a.StartSiteRun(ctx, req); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := a.StartSiteRun(ctx, agentapi.BackupSiteRunRequest{Site: "nosuch"}); !errors.Is(err, ErrSiteNotFound) {
		t.Errorf("unknown site: %v", err)
	}

	if _, err := a.Exclude(agentapi.BackupExcludeRequest{Site: "blog", Excluded: true}); err != nil {
		t.Fatal(err)
	}

	if _, err := a.StartSiteRun(ctx, agentapi.BackupSiteRunRequest{Site: "blog"}); !errors.Is(err, ErrSiteExcluded) {
		t.Errorf("excluded site: %v", err)
	}

	if _, err := a.Exclude(agentapi.BackupExcludeRequest{Site: "blog"}); err != nil {
		t.Fatal(err)
	}

	// While the scheduled run holds its lock.
	unlock, err := lock(filepath.Join(a.StatusDir, runLock))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := a.StartSiteRun(ctx, agentapi.BackupSiteRunRequest{Site: "blog"}); !errors.Is(err, ErrRunning) {
		t.Errorf("during a run: %v", err)
	}

	unlock()

	for _, c := range units.calls {
		if strings.HasPrefix(c, "site-run") {
			t.Errorf("a refused job started a unit: %v", units.calls)
		}
	}

	if _, err := a.GetSiteRun(strings.Repeat("0", 16)); !errors.Is(err, ErrSiteRunNotFound) {
		t.Errorf("unknown job: %v", err)
	}

	if _, err := a.GetSiteRun("../x"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad id: %v", err)
	}
}

// A backup of a site on demand replaces that site's results in the last
// run's status, with its own time, and leaves the rest alone.
func TestMergeSiteItems(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	finished := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	at := finished.Add(13 * time.Hour)

	if err := WriteStatus(dir, Status{Version: StatusVersion, Finished: finished, Items: []ItemResult{
		{Kind: KindFiles, Site: "blog", Error: "connection refused"},
		{Kind: KindDB, Site: "blog", Database: "blog_wp"},
		{Kind: KindFiles, Site: "shop"},
		{Kind: KindPanel},
	}}); err != nil {
		t.Fatal(err)
	}

	if err := mergeSiteItems(dir, "blog", []ItemResult{{Kind: KindFiles, Site: "blog", SnapshotID: "new"}}, at); err != nil {
		t.Fatal(err)
	}

	st, err := ReadStatus(dir, uint32(unix.Geteuid()))
	if err != nil {
		t.Fatal(err)
	}

	if !st.Finished.Equal(finished) || len(st.Items) != 3 {
		t.Fatalf("status %+v", st)
	}

	var blog *ItemResult

	for i, it := range st.Items {
		if it.Site == "blog" {
			if blog != nil {
				t.Errorf("two items of blog: %+v", st.Items)
			}

			blog = &st.Items[i]
		}
	}

	if blog == nil || blog.SnapshotID != "new" || blog.Error != "" || !blog.At.Equal(at) {
		t.Errorf("blog: %+v", blog)
	}

	if !st.OK {
		t.Error("status still failed after the failed item was saved again")
	}
}
