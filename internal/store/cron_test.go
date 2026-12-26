// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCronJobs(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	site, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	nice := 5

	a, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "php a.php"}, 2, now)
	if err != nil || a.ID == 0 || a.Nice != nil || a.Paused {
		t.Fatalf("insert %+v %v", a, err)
	}

	b, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@daily", Command: "b", TimeoutSec: 60, Nice: &nice, Paused: true}, 2, now)
	if err != nil || b.Nice == nil || *b.Nice != 5 || !b.Paused || b.TimeoutSec != 60 {
		t.Fatalf("insert %+v %v", b, err)
	}

	if _, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@daily", Command: "c"}, 2, now); !errors.Is(err, ErrTooMany) {
		t.Fatalf("limit: %v", err)
	}

	changed := a
	changed.Command, changed.Paused = "php other.php", true

	old, err := s.UpdateCronJob(ctx, changed, now.Add(time.Minute))
	if err != nil || old.Command != "php a.php" {
		t.Fatalf("update %+v %v", old, err)
	}

	if got, _ := s.CronJob(ctx, site.ID, a.ID); got.Command != "php other.php" || !got.Paused {
		t.Fatalf("after update %+v", got)
	}

	if err := s.RestoreCronJob(ctx, old); err != nil {
		t.Fatal(err)
	}

	if got, _ := s.CronJob(ctx, site.ID, a.ID); got.Command != "php a.php" || got.Paused {
		t.Fatalf("restored %+v", got)
	}

	gone, err := s.DeleteCronJob(ctx, site.ID, b.ID)
	if err != nil || gone.ID != b.ID {
		t.Fatalf("delete %+v %v", gone, err)
	}

	if _, err := s.CronJob(ctx, site.ID, b.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}

	if err := s.RestoreCronJob(ctx, gone); err != nil {
		t.Fatal(err)
	}

	if _, err := s.DeleteCronJob(ctx, site.ID+1, a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other site: %v", err)
	}

	jobs, err := s.CronJobs(ctx, site.ID)
	if err != nil || len(jobs) != 2 || jobs[0].ID != a.ID || jobs[1].ID != b.ID {
		t.Fatalf("list %+v %v", jobs, err)
	}

	// A deleted site takes its jobs with it.
	if err := s.DeleteSite(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if jobs, _ := s.CronJobs(ctx, site.ID); len(jobs) != 0 {
		t.Fatalf("left %+v", jobs)
	}
}

func TestManagedCronJob(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	site, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.ManagedCronJob(ctx, site.ID, CronManagedWordPress); !errors.Is(err, ErrNotFound) {
		t.Fatalf("none: %v", err)
	}

	if _, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "own"}, 5, now); err != nil {
		t.Fatal(err)
	}

	j, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "*/5 * * * *", Command: "wp", Managed: CronManagedWordPress}, 5, now)
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.ManagedCronJob(ctx, site.ID, CronManagedWordPress)
	if err != nil || got.ID != j.ID || got.Managed != CronManagedWordPress {
		t.Fatalf("managed %+v %v", got, err)
	}

	// One managed job of a kind per site.
	if _, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@daily", Command: "wp", Managed: CronManagedWordPress}, 5, now); err == nil {
		t.Fatal("second managed job")
	}
}

// A deleted job's id is not given to a new one: the job's units and the
// journal entries of its runs are named after it.
func TestCronJobIDsNotReused(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	site, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	a, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "a"}, 5, now)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.DeleteCronJob(ctx, site.ID, a.ID); err != nil {
		t.Fatal(err)
	}

	b, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "b"}, 5, now)
	if err != nil {
		t.Fatal(err)
	}

	if b.ID <= a.ID {
		t.Fatalf("new job got id %d after deleted job %d", b.ID, a.ID)
	}

	// Restoring a job with its id after a failed apply still works and
	// moves the sequence on.
	if err := s.RestoreCronJob(ctx, CronJob{ID: b.ID + 10, SiteID: site.ID, Schedule: "@daily", Command: "c", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	c, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "d"}, 5, now)
	if err != nil || c.ID <= b.ID+10 {
		t.Fatalf("after restore %+v %v", c, err)
	}
}

// Migration 0088 keeps every job with its id, schedule and managed kind,
// and the next job gets an id above all of them.
func TestCronJobIDsMigration(t *testing.T) {
	migrations = migrationsBefore(t, "cron_job_ids")

	t.Cleanup(func() { migrations = embedded })

	p := dbPath(t)
	ctx := context.Background()

	s, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Unix(2_000_000, 0)

	site, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	nice := 3

	a, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "a", Nice: &nice, TimeoutSec: 120, Paused: true}, 5, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.RawExec(ctx, `INSERT INTO cron_jobs (id, site_id, schedule, command, managed, created_at, updated_at) VALUES (7, ?, '* * * * *', 'wp cron', 'wordpress', 1, 2)`, site.ID); err != nil {
		t.Fatal(err)
	}

	_ = s.Close()
	migrations = embedded
	s = open(t, p)

	got, err := s.CronJob(ctx, site.ID, a.ID)
	if err != nil || got.Command != "a" || got.Nice == nil || *got.Nice != 3 || got.TimeoutSec != 120 || !got.Paused || !got.CreatedAt.Equal(now) {
		t.Fatalf("job a after migration %+v %v", got, err)
	}

	m, err := s.ManagedCronJob(ctx, site.ID, "wordpress")
	if err != nil || m.ID != 7 || m.Command != "wp cron" {
		t.Fatalf("managed job after migration %+v %v", m, err)
	}

	// The unique index on the managed kind is back.
	if err := s.RawExec(ctx, `INSERT INTO cron_jobs (site_id, schedule, command, managed, created_at, updated_at) VALUES (?, '@daily', 'x', 'wordpress', 1, 2)`, site.ID); err == nil {
		t.Fatal("second managed job accepted")
	}

	if _, err := s.DeleteCronJob(ctx, site.ID, 7); err != nil {
		t.Fatal(err)
	}

	n, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "n"}, 5, now)
	if err != nil || n.ID != 8 {
		t.Fatalf("next id after migration %+v %v", n, err)
	}

	// The jobs still go with their site.
	if err := s.DeleteSite(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if jobs, err := s.CronJobs(ctx, site.ID); err != nil || len(jobs) != 0 {
		t.Fatalf("jobs of a deleted site %+v %v", jobs, err)
	}
}

// Migration 0093 allows the kind typo3 and keeps the jobs and the id
// counter, also when the job with the largest id is gone.
func TestCronTYPO3Migration(t *testing.T) {
	migrations = migrationsBefore(t, "cron_typo3")

	t.Cleanup(func() { migrations = embedded })

	p := dbPath(t)
	ctx := context.Background()

	s, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Unix(2_000_000, 0)

	site, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	ids := []int64{}

	for _, m := range []string{CronManagedWordPress, "", ""} {
		j, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "a" + m, Managed: m, Paused: m == ""}, 5, now)
		if err != nil {
			t.Fatal(err)
		}

		ids = append(ids, j.ID)
	}

	if _, err := s.DeleteCronJob(ctx, site.ID, ids[2]); err != nil {
		t.Fatal(err)
	}

	_ = s.Close()
	migrations = embedded
	s = open(t, p)

	jobs, err := s.CronJobs(ctx, site.ID)
	if err != nil || len(jobs) != 2 || jobs[0].ID != ids[0] || jobs[0].Managed != CronManagedWordPress || jobs[1].ID != ids[1] || !jobs[1].Paused || !jobs[1].CreatedAt.Equal(now) {
		t.Fatalf("jobs after migration %+v %v", jobs, err)
	}

	j, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "t", Managed: CronManagedTYPO3}, 5, now)
	if err != nil || j.ID != ids[2]+1 {
		t.Fatalf("typo3 job %+v %v, want an id above %d", j, err, ids[2])
	}

	if _, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "t", Managed: CronManagedTYPO3}, 5, now); err == nil {
		t.Error("second typo3 job accepted")
	}

	if _, err := s.InsertCronJob(ctx, CronJob{SiteID: site.ID, Schedule: "@hourly", Command: "t", Managed: "drupal"}, 5, now); err == nil {
		t.Error("unknown kind accepted")
	}
}
