// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/typo3rel"
)

type fakeTYPO3 struct {
	req    agentapi.TYPO3StatusRequest
	status agentapi.TYPO3Status
	info   typo3rel.Info
	err    error
	asked  []string

	mu      sync.Mutex
	tasks   []agentapi.TYPO3TaskRequest
	taskErr error
	// running is how many status calls still show a running task.
	running int
}

func (f *fakeTYPO3) TYPO3Status(_ context.Context, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.req = req
	st := f.status

	if f.running > 0 {
		f.running--
		st.Task = &agentapi.TYPO3Task{Kind: agentapi.TYPO3CacheFlush, State: agentapi.DeployRunning}
	}

	return st, nil
}

func (f *fakeTYPO3) TYPO3TaskStart(_ context.Context, req agentapi.TYPO3TaskRequest) (agentapi.TYPO3Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.tasks = append(f.tasks, req)

	return agentapi.TYPO3Task{Kind: req.Kind, State: agentapi.DeployRunning}, f.taskErr
}

func (f *fakeTYPO3) Info(_ context.Context, installed string) (typo3rel.Info, error) {
	f.asked = append(f.asked, installed)

	return f.info, f.err
}

func TestTYPO3(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	if _, err := s.TYPO3(ctx, "shop"); !errors.Is(err, ErrNoTYPO3) {
		t.Fatalf("without agent: %v", err)
	}

	f := &fakeTYPO3{}
	s.EnableTYPO3(f, f)

	for _, r := range []CreateRequest{
		{Name: "shop", PHP: "8.4", Domains: []string{"shop.example.com"}},
		{Name: "plain", Domains: []string{"plain.example.com"}},
	} {
		if _, err := s.Create(ctx, 1, r); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.TYPO3(ctx, "plain"); !errors.Is(err, ErrSiteType) {
		t.Errorf("static site: %v", err)
	}

	// No TYPO3, or one without a version: nobody asks for releases.
	for _, st := range []agentapi.TYPO3Status{{}, {Installed: true, Mode: agentapi.TYPO3Classic}} {
		f.status = st

		got, err := s.TYPO3(ctx, "shop")
		if err != nil || got.Installed != st.Installed || got.Release != nil || len(f.asked) != 0 {
			t.Errorf("%+v: %+v, %v, asked %v", st, got, err, f.asked)
		}
	}

	f.status = agentapi.TYPO3Status{Installed: true, Version: "13.4.42"}
	f.info = typo3rel.Info{Latest: "13.4.42", FreeUntil: now.Add(time.Hour)}

	got, err := s.TYPO3(ctx, "shop")
	if err != nil || got.Ended || got.Release == nil || f.req.Site != "shop" {
		t.Errorf("supported: %+v, %v", got, err)
	}

	now = now.Add(2 * time.Hour)

	if got, err = s.TYPO3(ctx, "shop"); err != nil || !got.Ended {
		t.Errorf("ended: %+v, %v", got, err)
	}

	f.err = errors.New("down")

	if got, err = s.TYPO3(ctx, "shop"); err != nil || got.Release != nil || got.Ended || got.Version != "13.4.42" {
		t.Errorf("release service down: %+v, %v", got, err)
	}
}

func TestTYPO3Tasks(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.FlushTYPO3Caches(ctx, 1, "shop"); !errors.Is(err, ErrNoTYPO3) {
		t.Fatalf("without agent: %v", err)
	}

	f := &fakeTYPO3{}
	s.EnableTYPO3(f, f)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "shop", PHP: "8.4", Domains: []string{"shop.example.com"}}); err != nil {
		t.Fatal(err)
	}

	for _, lock := range []bool{true, false} {
		if _, err := s.LockTYPO3Backend(ctx, 1, "shop", lock); err != nil {
			t.Fatal(err)
		}
	}

	if len(f.tasks) != 2 || f.tasks[0].Kind != agentapi.TYPO3BackendLock || f.tasks[1].Kind != agentapi.TYPO3BackendUnlock || f.tasks[0].PHP != "8.4" {
		t.Errorf("tasks: %+v", f.tasks)
	}

	f.taskErr = errors.New("busy")

	if _, err := s.LockTYPO3Backend(ctx, 1, "shop", true); err == nil {
		t.Error("the agent's error is lost")
	}

	// A site that waits for its deletion runs nothing.
	ag.deleteErr = errors.New("processes are running")

	if err := s.Delete(ctx, 1, "shop"); err == nil {
		t.Fatal("deleted")
	}

	n := len(f.tasks)
	if _, err := s.FlushTYPO3Caches(ctx, 1, "shop"); !errors.Is(err, ErrState) || len(f.tasks) != n {
		t.Errorf("site being deleted: %v", err)
	}
}

// The page cache is emptied once, after the flush has ended.
func TestTYPO3FlushPurgesPageCache(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()
	f := &fakeTYPO3{running: 3}
	s.EnableTYPO3(f, f)

	site, err := s.Create(ctx, 1, CreateRequest{Name: "shop", PHP: "8.4", Domains: []string{"shop.example.com"}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetPageCache(ctx, 1, "shop", PageCacheSettings{Enabled: true, Preset: agentapi.PageCachePHP, Minutes: 10}); err != nil {
		t.Fatal(err)
	}

	ag.purges = nil

	if s.purgeAfterTYPO3Flush(ctx, site, time.Time{}, time.Millisecond); f.running != 0 || len(ag.purges) != 1 {
		t.Errorf("purges %v, %d polls left", ag.purges, f.running)
	}
}

func TestTYPO3Scheduler(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()
	f := &fakeTYPO3{status: agentapi.TYPO3Status{Installed: true, Mode: agentapi.TYPO3Composer, Dir: "htdocs"}}
	s.EnableTYPO3(f, nil)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "shop", PHP: "8.4", Domains: []string{"shop.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if err := s.SetTYPO3Scheduler(ctx, 1, "shop", true); !errors.Is(err, ErrNoCron) {
		t.Fatalf("without cron: %v", err)
	}

	ag := &fakeCron{applied: map[string][]agentapi.CronJob{}}
	s.EnableCron(ag)

	if err := s.SetTYPO3Scheduler(ctx, 1, "shop", true); !errors.Is(err, ErrNoTYPO3Scheduler) {
		t.Fatalf("without the extension: %v", err)
	}

	f.status.Scheduler = true

	// A job of the person does it already; a paused one does not count.
	in := CronInput{Schedule: "@hourly", Command: "php htdocs/vendor/bin/typo3 scheduler:run"}

	own, err := s.CreateCronJob(ctx, 1, "shop", in)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.SetTYPO3Scheduler(ctx, 1, "shop", true); !errors.Is(err, ErrTYPO3SchedulerRuns) {
		t.Fatalf("second scheduler: %v", err)
	}

	if got, err := s.TYPO3(ctx, "shop"); err != nil || got.OwnCron == nil || got.OwnCron.ID != own.ID || got.Cron != nil {
		t.Fatalf("own job: %+v %v", got, err)
	}

	in.Paused = true
	if _, err := s.UpdateCronJob(ctx, 1, "shop", own.ID, in); err != nil {
		t.Fatal(err)
	}

	want := func(command string) {
		t.Helper()

		got, err := s.TYPO3(ctx, "shop")
		if err != nil || got.Cron == nil {
			t.Fatalf("%+v %v", got, err)
		}

		// The state is read before a changed command is stored.
		j, err := s.CronJob(ctx, "shop", got.Cron.ID)
		if err != nil || j.Command != command || j.Schedule != "*/5 * * * *" || j.Managed != store.CronManagedTYPO3 {
			t.Fatalf("%+v %v, want %q", j, err, command)
		}

		if jobs := ag.applied["shop"]; len(jobs) != 2 || jobs[1].Command != command {
			t.Fatalf("applied %+v", jobs)
		}
	}

	for range 2 { // twice changes nothing
		if err := s.SetTYPO3Scheduler(ctx, 1, "shop", true); err != nil {
			t.Fatal(err)
		}
	}

	want("/usr/bin/php8.4 htdocs/vendor/bin/typo3 scheduler:run --no-interaction")

	// A new PHP version and a new layout reach the job.
	if _, err := s.SetPHP(ctx, 1, "shop", "8.5"); err != nil {
		t.Fatal(err)
	}

	if jobs := ag.applied["shop"]; jobs[1].Command != "/usr/bin/php8.5 htdocs/vendor/bin/typo3 scheduler:run --no-interaction" {
		t.Fatalf("after the PHP change: %+v", jobs)
	}

	f.status.Mode, f.status.Dir = agentapi.TYPO3Classic, "htdocs/site"

	want("/usr/bin/php8.5 htdocs/site/typo3/sysext/core/bin/typo3 scheduler:run --no-interaction")

	if err := s.SetTYPO3Scheduler(ctx, 1, "shop", false); err != nil {
		t.Fatal(err)
	}

	if got, err := s.TYPO3(ctx, "shop"); err != nil || got.Cron != nil || len(ag.applied["shop"]) != 1 {
		t.Fatalf("off: %+v %v", got, err)
	}

	// An agent that refuses the job leaves none behind.
	ag.fail = errors.New("no systemd")

	if err := s.SetTYPO3Scheduler(ctx, 1, "shop", true); err == nil {
		t.Fatal("the agent's error is lost")
	}

	if jobs, err := s.CronJobs(ctx, "shop"); err != nil || len(jobs) != 1 {
		t.Fatalf("jobs %+v %v", jobs, err)
	}
}
