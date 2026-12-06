// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"slices"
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

func TestInstanceCertNamesAndForget(t *testing.T) {
	s, _, st := newService(t)
	ctx := t.Context()
	now := time.Now()

	for _, name := range []string{"shop", "blog"} {
		if _, err := s.Create(ctx, 1, CreateRequest{Name: name, Domains: []string{name + ".example.com"}}); err != nil {
			t.Fatal(err)
		}
	}

	if err := st.SetSiteCert(ctx, "shop", []string{"shop.example.com"}, now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}

	if _, _, err := st.PutParked(ctx, "old.example.com", 0, 0, true, now); err != nil {
		t.Fatal(err)
	}

	p, err := st.ParkedDomain(ctx, "old.example.com")
	if err != nil {
		t.Fatal(err)
	}

	if err := st.SetParkedCert(ctx, p.ID, now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}

	s.panelDomain = "panel.example.com"
	if err := s.savePanelTLS(ctx, PanelTLS{Domains: []string{"panel.example.com"}, NotAfter: now.Add(time.Hour), Live: true}); err != nil {
		t.Fatal(err)
	}

	names, err := s.InstanceCertNames(ctx)
	if err != nil || !slices.Equal(names, []string{"shop", agentapi.ParkName(p.ID), agentapi.PanelCert}) {
		t.Fatalf("names %v %v", names, err)
	}

	if err := s.ForgetCerts(ctx, names); err != nil {
		t.Fatal(err)
	}

	if names, err := s.InstanceCertNames(ctx); err != nil || len(names) != 0 {
		t.Fatalf("after forget %v %v", names, err)
	}

	if site, _ := s.Get(ctx, "shop"); len(site.TLSDomains) != 0 || site.TLSLive {
		t.Fatalf("site %+v", site)
	}

	if pt, err := s.PanelTLS(ctx); err != nil || pt.Live || len(pt.Domains) != 0 {
		t.Fatalf("panel %+v %v", pt, err)
	}
}
