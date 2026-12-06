// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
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

// SiteList stands for the agent registry.
func (f *fakeAgent) SiteList(context.Context) ([]agentapi.SiteInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := []agentapi.SiteInfo{}
	for u := range f.accounts {
		out = append(out, agentapi.SiteInfo{User: u})
	}

	return out, nil
}

func TestMaterializeImported(t *testing.T) {
	s, ag, st := newService(t)
	ctx := t.Context()

	cr := &fakeCron{applied: map[string][]agentapi.CronJob{}}
	s.EnableCron(cr)

	for _, name := range []string{"shop", "blog"} {
		if _, err := s.Create(ctx, 1, CreateRequest{Name: name, Domains: []string{name + ".example.com"}}); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := s.CreateCronJob(ctx, 1, "shop", CronInput{Schedule: "@daily", Command: "php run.php"}); err != nil {
		t.Fatal(err)
	}

	if err := st.SetInstanceMigrationState(ctx, store.InstanceMigration{Role: store.InstanceTarget, State: store.InstanceImported}, time.Now()); err != nil {
		t.Fatal(err)
	}

	// Imported database rows; the agent has none of them yet but blog's.
	for _, name := range []string{"shop", "blog"} {
		if _, err := st.CreateDatabase(ctx, name, name+"_db", time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	// The new server: the rows are there, the agent knows only blog (an
	// earlier run got that far).
	ag.mu.Lock()
	ag.accounts = map[string]bool{"blog": true}
	ag.dbs = map[string]string{"blog_db": "blog"}
	ag.web = agentapi.WebApplyRequest{}
	ag.createErr = errors.New("useradd failed")
	ag.mu.Unlock()

	cr.applied = map[string][]agentapi.CronJob{}

	err := s.MaterializeImported(ctx, nil)
	if err == nil || !strings.Contains(err.Error(), "site shop: account: useradd failed") {
		t.Fatalf("failed account: %v", err)
	}

	if got := ag.live(); got != "[]" {
		t.Fatalf("web state sent without every account: %s", got)
	}

	ag.mu.Lock()
	ag.createErr = nil
	ag.mu.Unlock()

	var seen []string

	if err := s.MaterializeImported(ctx, func(done, total int, site string) {
		seen = append(seen, fmt.Sprintf("%d/%d %s", done, total, site))
	}); err != nil {
		t.Fatal(err)
	}

	if !ag.accounts["shop"] || !ag.accounts["blog"] {
		t.Fatalf("accounts %v", ag.accounts)
	}

	if got := ag.live(); got != "[blog=[blog.example.com] shop=[shop.example.com]]" {
		t.Fatalf("web %s", got)
	}

	if got := cr.applied["shop"]; len(got) != 1 || !got[0].Paused {
		t.Fatalf("cron %+v", got)
	}

	if len(seen) != 2 || seen[1] != "2/2 shop" {
		t.Fatalf("progress %v", seen)
	}

	if ag.dbs["shop_db"] != "shop" || ag.dbs["blog_db"] != "blog" {
		t.Fatalf("databases %v", ag.dbs)
	}
}
