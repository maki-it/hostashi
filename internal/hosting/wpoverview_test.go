// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

type fakeWPTask struct {
	starts []agentapi.WPTaskRequest
	status agentapi.WPTaskStatus
}

func (f *fakeWPTask) WPTaskStart(_ context.Context, req agentapi.WPTaskRequest) (agentapi.WPTaskStatus, error) {
	if err := req.Validate(); err != nil {
		return agentapi.WPTaskStatus{}, err
	}

	f.starts = append(f.starts, req)

	return agentapi.WPTaskStatus{Site: req.Site, Kind: req.Kind, State: agentapi.DeployRunning}, nil
}

func (f *fakeWPTask) WPTaskStatus(_ context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPTaskStatus, error) {
	st := f.status
	st.Site = req.Site

	return st, nil
}

func TestWordPressOverview(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	if _, err := s.WordPressOverview(ctx, "blog"); !errors.Is(err, ErrNoWordPress) {
		t.Fatalf("without agent: %v", err)
	}

	f := &fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	s.EnableWordPressTasks(f)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	got, err := s.WordPressOverview(ctx, "blog")
	if err != nil || got.Overview != nil || !got.Stale || got.Task.State != agentapi.WPNone {
		t.Fatalf("%+v %v", got, err)
	}

	st, err := s.RefreshWordPressOverview(ctx, "blog")
	if err != nil || st.State != agentapi.DeployRunning || len(f.starts) != 1 || f.starts[0].PHP != "8.4" || f.starts[0].Kind != agentapi.WPTaskInspect {
		t.Fatalf("%+v %v %+v", st, err, f.starts)
	}

	// The inspect task succeeded: its overview is kept.
	started := now.Add(-time.Minute)
	f.status = agentapi.WPTaskStatus{
		Kind: agentapi.WPTaskInspect, State: agentapi.DeploySucceeded, Started: started,
		Overview: &agentapi.WPOverview{Version: "7.1.4", CoreUpdate: "7.1.5", Plugins: []agentapi.WPPlugin{}, Themes: []agentapi.WPPlugin{}},
	}

	got, err = s.WordPressOverview(ctx, "blog")
	if err != nil || got.Overview == nil || got.Overview.CoreUpdate != "7.1.5" || got.Stale || !got.Checked.Equal(started) || got.Task.Overview != nil {
		t.Fatalf("%+v %v", got, err)
	}

	// A later task of another kind does not drop it.
	f.status = agentapi.WPTaskStatus{Kind: "update", State: agentapi.DeployRunning, Started: now}

	got, err = s.WordPressOverview(ctx, "blog")
	if err != nil || got.Overview == nil || got.Overview.Version != "7.1.4" || got.Task.State != agentapi.DeployRunning {
		t.Fatalf("%+v %v", got, err)
	}

	// After six hours it is stale.
	now = now.Add(WPOverviewMaxAge + time.Minute)

	if got, _ = s.WordPressOverview(ctx, "blog"); !got.Stale || got.Overview == nil {
		t.Fatalf("%+v", got)
	}

	// Deleting the site forgets it.
	if err := s.Delete(ctx, 1, "blog"); err != nil {
		t.Fatal(err)
	}

	s.wpov.mu.Lock()
	_, kept := s.wpov.m["blog"]
	s.wpov.mu.Unlock()

	if kept {
		t.Fatal("overview of a deleted site kept")
	}
}

func TestWordPressOverviewSiteType(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	s.EnableWordPressTasks(&fakeWPTask{})

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "files", Domains: []string{"files.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RefreshWordPressOverview(ctx, "files"); !errors.Is(err, ErrSiteType) {
		t.Fatalf("static site: %v", err)
	}

	if _, err := s.WordPressOverview(ctx, "missing"); err == nil {
		t.Fatal("unknown site")
	}
}
