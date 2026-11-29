// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestWordPressRewriteAfterDomainChange(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	now := time.Date(2026, 11, 29, 16, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	wp, task := &fakeWP{db: "blog_wp"}, &fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	s.EnableWordPress(wp)
	s.EnableWordPressTasks(task)

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"old.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "files", Domains: []string{"files.example.com"}}); err != nil {
		t.Fatal(err)
	}

	// Only a PHP site's WordPress.
	if _, _, err := s.ChangeDomains(ctx, 1, "files", DomainsRequest{Domains: []string{"f.example.com"}, RewriteWordPress: true}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("static site: %v", err)
	}

	// The change is live at once: the rewrite is due and starts.
	if _, _, err := s.ChangeDomains(ctx, 1, "blog", DomainsRequest{Domains: []string{"new.example.com"}, RewriteWordPress: true}); err != nil {
		t.Fatal(err)
	}

	s.stepRewrites(ctx)

	if len(task.starts) != 1 || task.starts[0].Kind != agentapi.WPTaskRewrite || task.starts[0].From != "old.example.com" || task.starts[0].URL != "http://new.example.com" {
		t.Fatalf("starts: %+v", task.starts)
	}

	// While it runs, no other task starts.
	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskRewrite, State: agentapi.DeployRunning, Started: now}

	s.stepRewrites(ctx)

	if len(task.starts) != 1 {
		t.Fatalf("running: %+v", task.starts)
	}

	// A failure stays with the dump and is not started again.
	task.status = agentapi.WPTaskStatus{
		Kind: agentapi.WPTaskRewrite, State: agentapi.DeployFailed, Started: now, Error: "the run failed",
		Log: "Error: Table 'wp_posts' is marked as crashed\n", Update: &agentapi.WPUpdateResult{Dump: "20261129T160000Z-before-update.sql"},
	}

	s.stepRewrites(ctx)

	rw, err := s.WordPressRewrite(ctx, "blog")
	if err != nil || rw == nil || rw.Dump != "20261129T160000Z-before-update.sql" || rw.Error != "Table 'wp_posts' is marked as crashed" {
		t.Fatalf("failed: %+v %v", rw, err)
	}

	s.stepRewrites(ctx)

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil || len(task.starts) != 1 {
		t.Fatalf("failed started again: %+v %v", task.starts, err)
	}

	// Retry starts it again; success removes it.
	now = now.Add(time.Minute)

	if err := s.RetryWordPressRewrite(ctx, 1, "blog"); err != nil {
		t.Fatal(err)
	}

	s.stepRewrites(ctx)

	if len(task.starts) != 2 {
		t.Fatalf("retry: %+v", task.starts)
	}

	task.status = agentapi.WPTaskStatus{Kind: agentapi.WPTaskRewrite, State: agentapi.DeploySucceeded, Started: now}

	if _, err := s.WordPressStatus(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if rw, err := s.WordPressRewrite(ctx, "blog"); err != nil || rw != nil {
		t.Fatalf("done: %+v %v", rw, err)
	}

	if err := s.DismissWordPressRewrite(ctx, 1, "blog"); !errors.Is(err, ErrNoRewrite) {
		t.Fatalf("dismiss none: %v", err)
	}

	// Without the option, or with the same primary domain, nothing is
	// queued.
	if _, _, err := s.ChangeDomains(ctx, 1, "blog", DomainsRequest{Domains: []string{"other.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.ChangeDomains(ctx, 1, "blog", DomainsRequest{Domains: []string{"other.example.com", "www.other.example.com"}, RewriteWordPress: true}); err != nil {
		t.Fatal(err)
	}

	if rw, _ := s.WordPressRewrite(ctx, "blog"); rw != nil {
		t.Fatalf("queued: %+v", rw)
	}

	// No WordPress any more: the rewrite is dropped.
	if _, _, err := s.ChangeDomains(ctx, 1, "blog", DomainsRequest{Domains: []string{"last.example.com"}, RewriteWordPress: true}); err != nil {
		t.Fatal(err)
	}

	wp.db = ""

	s.stepRewrites(ctx)

	if rw, _ := s.WordPressRewrite(ctx, "blog"); rw != nil {
		t.Fatalf("kept without WordPress: %+v", rw)
	}
}

func TestWordPressRewriteWaitsForCertificate(t *testing.T) {
	s, _, _ := newService(t)
	ctx := t.Context()

	now := time.Unix(0, 0).Add(1000 * 24 * time.Hour)
	s.now = func() time.Time { return now }

	s.EnableWordPress(&fakeWP{db: "blog_wp"})
	s.EnableWordPressTasks(&fakeWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}})

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"old.example.com"}}); err != nil {
		t.Fatal(err)
	}

	iss := &fakeIssuer{validDays: 1090}
	s.EnableTLS(iss)

	if _, err := s.SetTLS(ctx, 1, "blog", true); err != nil {
		t.Fatal(err)
	}

	s.RenewDue(ctx)

	iss.err = errors.New("acme: NXDOMAIN new.example.com")

	_, c, err := s.ChangeDomains(ctx, 1, "blog", DomainsRequest{Domains: []string{"new.example.com"}, RewriteWordPress: true})
	if err != nil || c == nil || !c.RewriteWordPress {
		t.Fatalf("pending: %+v %v", c, err)
	}

	s.RenewDue(ctx)

	// Nothing to rewrite while the old domain is live.
	if rw, _ := s.WordPressRewrite(ctx, "blog"); rw != nil {
		t.Fatalf("before the certificate: %+v", rw)
	}

	iss.err = nil
	now = now.Add(RetryAfter + time.Minute)

	s.RenewDue(ctx)

	rw, err := s.WordPressRewrite(ctx, "blog")
	if err != nil || rw == nil || rw.From != "old.example.com" || rw.URL != "https://new.example.com" {
		t.Fatalf("after the certificate: %+v %v", rw, err)
	}
}
