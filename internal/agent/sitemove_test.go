// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/siteslice"
)

func uidOf(t *testing.T, c *agentrpc.Client, user string) string {
	t.Helper()

	list, err := agentapi.SiteList.Call(context.Background(), c, agentapi.SiteListRequest{})
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range list.Sites {
		if s.User == user {
			return strconv.FormatUint(uint64(s.UID), 10)
		}
	}

	t.Fatalf("no site %s", user)

	return ""
}

func waitMoveJob(t *testing.T, c *agentrpc.Client, id string) agentapi.SiteHomeCopyJob {
	t.Helper()

	for range 200 {
		j, err := agentapi.SiteHomeCopyStatus.Call(context.Background(), c, agentapi.SiteHomeCopyStatusRequest{ID: id})
		if err != nil {
			t.Fatal(err)
		}

		if j.State != agentapi.JobRunning {
			return j
		}

		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("job %s still running", id)

	return agentapi.SiteHomeCopyJob{}
}

// stopSlices records the slices a move stops.
type stopSlices struct {
	nopReload

	mu      sync.Mutex
	stopped []string
}

func (s *stopSlices) StopSlice(_ context.Context, slice string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.stopped = append(s.stopped, slice)

	return nil
}

func (s *stopSlices) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return slices.Clone(s.stopped)
}

func TestSiteMoveOps(t *testing.T) {
	ctl := &stopSlices{}
	c, pool := startSiteAgentPools(t, Config{Slices: &siteslice.Manager{Dir: t.TempDir(), Ctl: ctl}}, "vol2")
	vol2 := filepath.Join(filepath.Dir(pool), "vol2")
	ctx := context.Background()

	if _, err := agentapi.SiteCreate.Call(ctx, c, agentapi.SiteCreateRequest{User: "blog"}); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(pool, "blog", sites.WebRootName, "index.html"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := agentapi.SiteMoveCopy.Call(ctx, c, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "default"})
	wantCode(t, err, agentrpc.CodeConflict)

	_, err = agentapi.SiteMoveCopy.Call(ctx, c, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol2", Sync: true, Since: time.Now()})
	wantCode(t, err, agentrpc.CodePrecondition)

	_, err = agentapi.SiteMoveCopy.Call(ctx, c, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "../x"})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	first, err := agentapi.SiteMoveCopy.Call(ctx, c, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol2"})
	if err != nil {
		t.Fatal(err)
	}

	if j := waitMoveJob(t, c, first.ID); j.State != agentapi.JobDone {
		t.Fatalf("first pass %+v", j)
	}

	// Only the final pass stops the site: the refused one above did, the
	// first pass did not.
	if got := ctl.list(); len(got) != 2 {
		t.Fatalf("stopped before the final pass: %v", got)
	}

	last, err := agentapi.SiteMoveCopy.Call(ctx, c, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol2", Sync: true, Since: first.Started})
	if err != nil {
		t.Fatal(err)
	}

	if j := waitMoveJob(t, c, last.ID); j.State != agentapi.JobDone || !j.Sync {
		t.Fatalf("final pass %+v", j)
	}

	if got := ctl.list(); len(got) != 4 || got[2] != "hostashi-site-blog.slice" || got[3] != "user-"+uidOf(t, c, "blog")+".slice" {
		t.Fatalf("stopped slices %v", got)
	}

	commit, err := agentapi.SiteMoveCommit.Call(ctx, c, agentapi.SiteMoveRequest{Site: "blog", Pool: "vol2"})
	if err != nil {
		t.Fatal(err)
	}

	if commit.OldPool != "default" {
		t.Errorf("old pool %q", commit.OldPool)
	}

	if b, err := os.ReadFile(filepath.Join(vol2, "blog", sites.WebRootName, "index.html")); err != nil || string(b) != "hi" {
		t.Fatalf("moved index.html: %q, %v", b, err)
	}

	// Committing again finds the site there already.
	_, err = agentapi.SiteMoveCommit.Call(ctx, c, agentapi.SiteMoveRequest{Site: "blog", Pool: "vol2"})
	wantCode(t, err, agentrpc.CodeConflict)

	retired, err := agentapi.SiteMoveRetire.Call(ctx, c, agentapi.SiteMoveRequest{Site: "blog", Pool: "default"})
	if err != nil {
		t.Fatal(err)
	}

	if retired.Name == "" {
		t.Error("no old home kept")
	}

	if _, err := os.Stat(filepath.Join(pool, sites.MovedDir, retired.Name, sites.WebRootName, "index.html")); err != nil {
		t.Errorf("old copy: %v", err)
	}

	moved, err := agentapi.PoolMovedList.Call(ctx, c, agentapi.PoolMovedListRequest{})
	if err != nil || len(moved.Homes) != 1 || moved.Homes[0].Name != retired.Name || moved.Homes[0].Site != "blog" || moved.Homes[0].Pool != "default" {
		t.Fatalf("old homes %+v %v", moved, err)
	}

	_, err = agentapi.PoolMovedDelete.Call(ctx, c, agentapi.PoolMovedDeleteRequest{Pool: "default", Name: "../" + retired.Name})
	wantCode(t, err, agentrpc.CodeInvalidArgument)

	if _, err := agentapi.PoolMovedDelete.Call(ctx, c, agentapi.PoolMovedDeleteRequest{Pool: "default", Name: retired.Name}); err != nil {
		t.Fatal(err)
	}

	if moved, err := agentapi.PoolMovedList.Call(ctx, c, agentapi.PoolMovedListRequest{}); err != nil || len(moved.Homes) != 0 {
		t.Fatalf("old homes after delete %+v %v", moved, err)
	}

	// A move back starts like any other; abort drops its copy.
	back, err := agentapi.SiteMoveCopy.Call(ctx, c, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "default"})
	if err != nil {
		t.Fatal(err)
	}

	waitMoveJob(t, c, back.ID)

	if _, err := agentapi.SiteMoveAbort.Call(ctx, c, agentapi.SiteMoveRequest{Site: "blog", Pool: "default"}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(pool, sites.MoveDir, "blog")); !os.IsNotExist(err) {
		t.Errorf("copy after abort: %v", err)
	}
}

func TestSiteMoveRevertOp(t *testing.T) {
	c, pool := startSiteAgentPools(t, Config{}, "vol2")
	ctx := context.Background()

	if _, err := agentapi.SiteCreate.Call(ctx, c, agentapi.SiteCreateRequest{User: "blog"}); err != nil {
		t.Fatal(err)
	}

	first, err := agentapi.SiteMoveCopy.Call(ctx, c, agentapi.SiteMoveCopyRequest{Site: "blog", Pool: "vol2"})
	if err != nil {
		t.Fatal(err)
	}

	waitMoveJob(t, c, first.ID)

	if _, err := agentapi.SiteMoveCommit.Call(ctx, c, agentapi.SiteMoveRequest{Site: "blog", Pool: "vol2"}); err != nil {
		t.Fatal(err)
	}

	if _, err := agentapi.SiteMoveRevert.Call(ctx, c, agentapi.SiteMoveRequest{Site: "blog", Pool: "default"}); err != nil {
		t.Fatal(err)
	}

	list, err := agentapi.SiteList.Call(ctx, c, agentapi.SiteListRequest{})
	if err != nil {
		t.Fatal(err)
	}

	for _, s := range list.Sites {
		if s.User == "blog" && s.Pool != "default" {
			t.Errorf("pool after revert %q", s.Pool)
		}
	}

	if _, err := os.Stat(filepath.Join(pool, "blog")); err != nil {
		t.Errorf("old home after revert: %v", err)
	}
}
