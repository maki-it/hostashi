// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

func TestWordPressCron(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	wp, task := &fakeWP{db: "blog_wp"}, &fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	s.EnableWordPress(wp)
	s.EnableWordPressTasks(task)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetWordPressCron(ctx, 1, "blog", true); !errors.Is(err, ErrNoCron) {
		t.Fatalf("without cron: %v", err)
	}

	ag := &fakeCron{applied: map[string][]agentapi.CronJob{}}
	s.EnableCron(ag)

	// WP-Cron is on: no job.
	if _, err := s.WordPressStatus(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := s.WordPressCronJob(ctx, "blog"); err != nil || ok {
		t.Fatalf("job without the constant: %v %v", ok, err)
	}

	// The switch starts a task; the job follows the constant.
	st, err := s.SetWordPressCron(ctx, 1, "blog", true)
	if err != nil || st.Kind != agentapi.WPTaskCronOn || task.starts[0].Kind != agentapi.WPTaskCronOn {
		t.Fatalf("switch on: %+v %v", st, err)
	}

	wp.cronOff = true

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	j, ok, err := s.WordPressCronJob(ctx, "blog")
	if err != nil || !ok || j.Managed != store.CronManagedWordPress || j.Schedule != WordPressCronSchedule || j.Command != WordPressCronCommand("") {
		t.Fatalf("job: %+v %v %v", j, ok, err)
	}

	if got := ag.applied["blog"]; len(got) != 1 || got[0].Command != j.Command {
		t.Fatalf("applied %+v", got)
	}

	// Reading the state again changes nothing.
	if _, err := s.WordPressStatus(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if jobs, err := s.CronJobs(ctx, "blog"); err != nil || len(jobs) != 1 {
		t.Fatalf("jobs %+v %v", jobs, err)
	}

	// The managed job can be paused, nothing else.
	in := CronInput{Schedule: j.Schedule, Command: j.Command, TimeoutSec: j.TimeoutSec, Nice: j.Nice}

	for name, bad := range map[string]CronInput{
		"schedule": {Schedule: "@hourly", Command: j.Command, TimeoutSec: j.TimeoutSec, Nice: j.Nice},
		"command":  {Schedule: j.Schedule, Command: "true", TimeoutSec: j.TimeoutSec, Nice: j.Nice},
	} {
		if _, err := s.UpdateCronJob(ctx, 1, "blog", j.ID, bad); !errors.Is(err, ErrCronManaged) {
			t.Errorf("%s: %v", name, err)
		}
	}

	in.Paused = true

	if got, err := s.UpdateCronJob(ctx, 1, "blog", j.ID, in); err != nil || !got.Paused {
		t.Fatalf("pause: %+v %v", got, err)
	}

	if err := s.DeleteCronJob(ctx, 1, "blog", j.ID); !errors.Is(err, ErrCronManaged) {
		t.Fatalf("delete: %v", err)
	}

	// A paused job stays paused when the state is read again.
	if _, err := s.WordPressStatus(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if j, _, _ := s.WordPressCronJob(ctx, "blog"); !j.Paused {
		t.Fatalf("pause lost: %+v", j)
	}

	// The constant is gone: so is the job.
	wp.cronOff = false

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := s.WordPressCronJob(ctx, "blog"); err != nil || ok || len(ag.applied["blog"]) != 0 {
		t.Fatalf("job after the constant: %v %v %+v", ok, err, ag.applied)
	}
}
