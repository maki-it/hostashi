// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

func TestInstanceMigrationHoldsCertificatesAndCron(t *testing.T) {
	s, _, st := newService(t)
	ctx := t.Context()

	// The fake certificate counts its days from 1970.
	s.now = func() time.Time { return time.Unix(0, 0).Add(1000 * 24 * time.Hour) }

	iss := &fakeIssuer{validDays: 1090}
	s.EnableTLS(iss)

	cr := &fakeCron{applied: map[string][]agentapi.CronJob{}}
	s.EnableCron(cr)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.CreateCronJob(ctx, 1, "blog", CronInput{Schedule: "@daily", Command: "php run.php"}); err != nil {
		t.Fatal(err)
	}

	if err := st.SetInstanceMigrationState(ctx, store.InstanceMigration{Role: store.InstanceTarget, State: store.InstanceImported}, time.Now()); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetTLS(ctx, 1, "blog", true); err != nil {
		t.Fatal(err)
	}

	s.RenewDue(ctx)

	if iss.calls != 0 {
		t.Fatalf("certificate requested while held: %d", iss.calls)
	}

	if got, _ := s.Get(ctx, "blog"); got.TLSError != "" {
		t.Fatalf("holding recorded a failure: %q", got.TLSError)
	}

	if _, err := s.obtain(ctx, "blog", []string{"blog.example.com"}, store.ChallengeHTTP); !errors.Is(err, ErrInstanceHeld) {
		t.Fatalf("obtain while held: %v", err)
	}

	if err := s.SyncCron(ctx); err != nil {
		t.Fatal(err)
	}

	if got := cr.applied["blog"]; len(got) != 1 || !got[0].Paused {
		t.Fatalf("cron while held: %+v", got)
	}

	// The stored setting is untouched.
	if jobs, err := s.CronJobs(ctx, "blog"); err != nil || len(jobs) != 1 || jobs[0].Paused {
		t.Fatalf("stored jobs %+v %v", jobs, err)
	}

	if err := st.SetInstanceMigrationState(ctx, store.InstanceMigration{Role: store.InstanceTarget, State: store.InstanceClosed}, time.Now()); err != nil {
		t.Fatal(err)
	}

	s.RenewDue(ctx)

	if iss.calls != 1 {
		t.Fatalf("no certificate after close: %d", iss.calls)
	}

	if err := s.SyncCron(ctx); err != nil {
		t.Fatal(err)
	}

	if got := cr.applied["blog"]; len(got) != 1 || got[0].Paused {
		t.Fatalf("cron after close: %+v", got)
	}
}
