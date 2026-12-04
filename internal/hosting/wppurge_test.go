// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"slices"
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

func TestWordPressObjectCachePlugin(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	now := time.Date(2026, 11, 29, 14, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	wp, task := &fakeWP{db: "blog_wp"}, &fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	s.EnableWordPress(wp)
	s.EnableWordPressTasks(task)
	s.EnableObjectCache(&fakeCacheAgent{applied: map[string]int{}})

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	last := func() string {
		if len(task.starts) == 0 {
			return ""
		}

		return task.starts[len(task.starts)-1].Kind
	}

	// Turning the cache on connects WordPress at once.
	if _, err := s.SetObjectCache(ctx, 1, "blog", true, 0); err != nil {
		t.Fatal(err)
	}

	if len(task.starts) != 1 || last() != agentapi.WPTaskObjectCacheOn {
		t.Fatalf("on: %d %s", len(task.starts), last())
	}

	// The plugin's drop-in with another socket, as after an import, is
	// pointed at the site's cache.
	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskObjectCacheOn, State: agentapi.DeploySucceeded, Started: now}
	wp.dropIn = agentapi.WPRedisDropIn

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 2 || last() != agentapi.WPTaskObjectCacheOn {
		t.Fatalf("other socket: %d %v", len(task.starts), err)
	}

	// Connected: nothing more.
	wp.socket = true
	task.starts = task.starts[:1]

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 1 {
		t.Fatalf("connected: %d %v", len(task.starts), err)
	}

	// Off: the drop-in goes.
	if _, err := s.SetObjectCache(ctx, 1, "blog", false, 0); err != nil {
		t.Fatal(err)
	}

	if len(task.starts) != 2 || last() != agentapi.WPTaskObjectCacheOff {
		t.Fatalf("off: %d %s", len(task.starts), last())
	}

	// Another plugin's drop-in is never touched, on or off.
	wp.dropIn = "W3 Total Cache"
	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskObjectCacheOff, State: agentapi.DeploySucceeded, Started: now}

	if _, err := s.SetObjectCache(ctx, 1, "blog", true, 0); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetObjectCache(ctx, 1, "blog", false, 0); err != nil {
		t.Fatal(err)
	}

	if len(task.starts) != 2 {
		t.Fatalf("other drop-in: %d %s", len(task.starts), last())
	}

	// Both caches want a change: the page cache plugin first, the object
	// cache on the next read.
	wp.dropIn = ""

	if _, err := s.SetObjectCache(ctx, 1, "blog", true, 0); err != nil {
		t.Fatal(err)
	}

	if last() != agentapi.WPTaskObjectCacheOn {
		t.Fatalf("on again: %s", last())
	}

	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskObjectCacheOn, State: agentapi.DeployFailed, Started: now}

	if _, err := s.SetPageCache(ctx, 1, "blog", PageCacheSettings{Enabled: true, Preset: agentapi.PageCacheWordPress, Minutes: 10}); err != nil {
		t.Fatal(err)
	}

	// The object cache task failed just now, so the purge plugin goes
	// first; the failed one waits its ten minutes.
	if last() != agentapi.WPTaskPurgeOn {
		t.Fatalf("both: %s", last())
	}

	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskPurgeOn, State: agentapi.DeploySucceeded, Started: now}
	wp.purge = "current"
	n := len(task.starts)

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != n+1 || last() != agentapi.WPTaskObjectCacheOn {
		t.Fatalf("object cache after the plugin: %d %s %v", len(task.starts)-n, last(), err)
	}
}

// After the panel starts, sites with WordPress rules get their plugin
// replaced without anyone opening them; other sites are left alone.
func TestRefreshPurgePlugins(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	wp, task := &fakeWP{db: "blog_wp", purge: "current"}, &fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	s.EnableWordPress(wp)
	s.EnableWordPressTasks(task)

	for _, n := range []string{"blog", "shop", "plain"} {
		if _, err := s.Create(ctx, 1, CreateRequest{Name: n, PHP: "8.4", Domains: []string{n + ".example.com"}}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "files", Domains: []string{"files.example.com"}}); err != nil {
		t.Fatal(err)
	}

	for n, preset := range map[string]string{"blog": agentapi.PageCacheWordPress, "shop": agentapi.PageCacheWooCommerce, "plain": agentapi.PageCachePHP} {
		if _, err := s.SetPageCache(ctx, 1, n, PageCacheSettings{Enabled: true, Preset: preset, Minutes: 10}); err != nil {
			t.Fatal(err)
		}
	}

	// Up to date: nothing starts.
	task.starts = nil

	s.refreshPurgePlugins(ctx)

	if len(task.starts) != 0 {
		t.Fatalf("current: %+v", task.starts)
	}

	// An older plugin is replaced on both WordPress sites, not on the
	// one with PHP rules.
	wp.purge = "changed"

	s.refreshPurgePlugins(ctx)

	var got []string

	for _, r := range task.starts {
		if r.Kind != agentapi.WPTaskPurgeOn {
			t.Fatalf("kind: %+v", r)
		}

		got = append(got, r.Site)
	}

	slices.Sort(got)

	if !slices.Equal(got, []string{"blog", "shop"}) {
		t.Fatalf("sites: %v", got)
	}
}
