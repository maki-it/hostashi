// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestWordPressPurgePlugin(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	now := time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	wp, task := &fakeWP{db: "blog_wp"}, &fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	s.EnableWordPress(wp)
	s.EnableWordPressTasks(task)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	kinds := func() []string {
		var k []string
		for _, r := range task.starts {
			k = append(k, r.Kind)
		}

		return k
	}

	// No page cache, no plugin: nothing to do.
	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 0 {
		t.Fatalf("idle: %v %v", kinds(), err)
	}

	// The WordPress rules bring the plugin, at once and on the next read.
	if _, err := s.SetPageCache(ctx, 1, "blog", PageCacheSettings{Enabled: true, Preset: agentapi.PageCacheWordPress, Minutes: 10}); err != nil {
		t.Fatal(err)
	}

	if k := kinds(); len(k) != 1 || k[0] != agentapi.WPTaskPurgeOn {
		t.Fatalf("cache on: %v", k)
	}

	// While it runs, nothing new starts.
	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskPurgeOn, State: agentapi.DeployRunning, Started: now}
	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 1 {
		t.Fatalf("running: %v %v", kinds(), err)
	}

	// A failed run is not repeated on every read, but after ten minutes.
	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskPurgeOn, State: agentapi.DeployFailed, Started: now}
	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 1 {
		t.Fatalf("failed: %v %v", kinds(), err)
	}

	now = now.Add(11 * time.Minute)

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 2 {
		t.Fatalf("retry: %v %v", kinds(), err)
	}

	// In place: nothing more. A changed file is replaced.
	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskPurgeOn, State: agentapi.DeploySucceeded, Started: now}
	wp.purge = "current"

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 2 {
		t.Fatalf("current: %v %v", kinds(), err)
	}

	wp.purge = "changed"

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 3 || kinds()[2] != agentapi.WPTaskPurgeOn {
		t.Fatalf("changed: %v %v", kinds(), err)
	}

	// Other rules take it out again; a changed file stays then.
	wp.purge = "current"

	if _, err := s.SetPageCache(ctx, 1, "blog", PageCacheSettings{Enabled: true, Preset: agentapi.PageCachePHP, Minutes: 10}); err != nil {
		t.Fatal(err)
	}

	if k := kinds(); len(k) != 4 || k[3] != agentapi.WPTaskPurgeOff {
		t.Fatalf("other rules: %v", k)
	}

	wp.purge = "changed"

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 4 {
		t.Fatalf("changed without cache: %v %v", kinds(), err)
	}
}
