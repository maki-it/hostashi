// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

type fakeWPTask struct {
	starts []agentapi.WPTaskRequest
	status agentapi.WPTaskStatus
	dumps  []agentapi.WPDump
}

func (f *fakeWPTask) WPDumps(_ context.Context, _ agentapi.WPTaskStatusRequest) (agentapi.WPDumpList, error) {
	return agentapi.WPDumpList{Dumps: f.dumps}, nil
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

func TestUpdateAndRestoreWordPress(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	f := &fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	s.EnableWordPressTasks(f)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetPageCache(ctx, 1, "blog", PageCacheSettings{Enabled: true, Preset: agentapi.PageCacheWordPress, Minutes: 10}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.UpdateWordPress(ctx, 1, "blog", WordPressUpdate{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("nothing to update: %v", err)
	}

	if _, err := s.UpdateWordPress(ctx, 1, "blog", WordPressUpdate{Plugins: []string{"all", "x"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("all and a slug: %v", err)
	}

	st, err := s.UpdateWordPress(ctx, 1, "blog", WordPressUpdate{Core: true, Plugins: []string{"akismet"}})
	if err != nil || st.State != agentapi.DeployRunning || len(f.starts) != 1 || f.starts[0].Kind != agentapi.WPTaskUpdate ||
		!f.starts[0].Core || f.starts[0].Plugins[0] != "akismet" {
		t.Fatalf("%+v %v %+v", st, err, f.starts)
	}

	// The finished update brings the overview it read at its end.
	f.status = agentapi.WPTaskStatus{
		Kind: agentapi.WPTaskUpdate, State: agentapi.DeployFailed, Started: time.Now(),
		Overview: &agentapi.WPOverview{Version: "7.1.5", Plugins: []agentapi.WPPlugin{}, Themes: []agentapi.WPPlugin{}},
		Update:   &agentapi.WPUpdateResult{Dump: "20261129T100000Z-before-update.sql", Items: []agentapi.WPUpdateItem{{Kind: "plugin", Name: "akismet", Error: "x"}}},
	}

	got, err := s.WordPressOverview(ctx, "blog")
	if err != nil || got.Overview == nil || got.Overview.Version != "7.1.5" || got.Task.Update == nil {
		t.Fatalf("%+v %v", got, err)
	}

	// Its end purged the page cache, once.
	if _, err := s.WordPressOverview(ctx, "blog"); err != nil || !slices.Equal(ag.purges, []string{"blog"}) {
		t.Fatalf("purges %v %v", ag.purges, err)
	}

	f.dumps = []agentapi.WPDump{{Name: "20261129T100000Z-before-update.sql", Size: 10}}

	dumps, err := s.WordPressDumps(ctx, "blog")
	if err != nil || len(dumps) != 1 {
		t.Fatalf("%+v %v", dumps, err)
	}

	if _, err := s.RestoreWordPressDump(ctx, 1, "blog", dumps[0].Name, "Blog"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("wrong confirmation: %v", err)
	}

	if _, err := s.RestoreWordPressDump(ctx, 1, "blog", "../x.sql", "blog"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad dump: %v", err)
	}

	if _, err := s.RestoreWordPressDump(ctx, 1, "blog", dumps[0].Name, "blog"); err != nil || len(f.starts) != 2 ||
		f.starts[1].Kind != agentapi.WPTaskRestore || f.starts[1].Dump != dumps[0].Name {
		t.Fatalf("%v %+v", err, f.starts)
	}
}

func TestSetWordPressAutoUpdates(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	f := &fakeWPTask{status: agentapi.WPTaskStatus{
		Kind: agentapi.WPTaskInspect, State: agentapi.DeploySucceeded, Started: time.Now(),
		Overview: &agentapi.WPOverview{
			Version: "7.1.4",
			Plugins: []agentapi.WPPlugin{{Name: "akismet", Status: "active", AutoUpdate: true}, {Name: "hello", Status: "inactive"}},
			Themes:  []agentapi.WPPlugin{{Name: "twentytwentyfive", Status: "active"}},
		},
	}}
	s.EnableWordPressTasks(f)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	// The panel learns the overview.
	if _, err := s.WordPressOverview(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetWordPressAutoUpdates(ctx, 1, "blog", WordPressAutoUpdates{Plugins: []string{"all"}, Enable: true}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("all: %v", err)
	}

	// akismet has them already.
	if _, err := s.SetWordPressAutoUpdates(ctx, 1, "blog", WordPressAutoUpdates{Plugins: []string{"akismet"}, Enable: true}); !errors.Is(err, ErrInvalid) || len(f.starts) != 0 {
		t.Fatalf("nothing to change: %v %+v", err, f.starts)
	}

	_, err := s.SetWordPressAutoUpdates(ctx, 1, "blog", WordPressAutoUpdates{Plugins: []string{"akismet", "hello"}, Themes: []string{"twentytwentyfive"}, Enable: true})
	if err != nil || len(f.starts) != 1 || f.starts[0].Kind != agentapi.WPTaskAutoUpdates || !f.starts[0].Enable ||
		!slices.Equal(f.starts[0].Plugins, []string{"hello"}) || !slices.Equal(f.starts[0].Themes, []string{"twentytwentyfive"}) {
		t.Fatalf("%v %+v", err, f.starts)
	}
}
