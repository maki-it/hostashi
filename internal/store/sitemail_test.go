// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestSiteMailLogAndLimits(t *testing.T) {
	ctx := t.Context()
	s := open(t, filepath.Join(t.TempDir(), "m.db"))
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	site, err := s.CreateSite(ctx, "shop", "default", "8.4", []string{"shop.example"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := s.SiteMail(ctx, site.ID); ok || err != nil {
		t.Fatalf("no row: %v %v", ok, err)
	}

	m := DefaultSiteMail(site.ID, "shop.example")
	m.Enabled = true

	if err := s.SetSiteMail(ctx, m, now); err != nil {
		t.Fatal(err)
	}

	if n, err := s.SitesWithMail(ctx); n != 1 || err != nil {
		t.Fatalf("sites with mail %d %v", n, err)
	}

	for i, e := range []MailLogEntry{
		{At: now.Add(-15 * 24 * time.Hour), Count: 7, Result: SiteMailSent},
		{At: now.Add(-2 * time.Hour), Count: 3, Result: SiteMailSent},
		{At: now.Add(-time.Minute), Count: 2, Result: SiteMailSent},
		{At: now, Count: 50, Result: SiteMailLimited},
	} {
		e.SiteID, e.Sender, e.Recipients = site.ID, "wordpress@shop.example", "a@x.test"
		if err := s.AddMailLog(ctx, e); err != nil {
			t.Fatal(i, err)
		}
	}

	if n, _ := s.MailSentSince(ctx, site.ID, now.Add(-time.Hour)); n != 2 {
		t.Fatalf("last hour %d", n)
	}

	if n, _ := s.MailSentSince(ctx, 0, now.Add(-24*time.Hour)); n != 5 {
		t.Fatalf("server, last day %d", n)
	}

	if n, err := s.PruneMailLog(ctx, now); n != 1 || err != nil {
		t.Fatalf("pruned %d %v", n, err)
	}

	page, err := s.SiteMailLog(ctx, site.ID, 0, 2)
	if err != nil || len(page) != 2 || page[0].Result != SiteMailLimited {
		t.Fatalf("page %+v %v", page, err)
	}

	rest, err := s.SiteMailLog(ctx, site.ID, page[1].ID, 10)
	if err != nil || len(rest) != 1 {
		t.Fatalf("next page %+v %v", rest, err)
	}

	// Deleting the site takes its mail rows along.
	if _, err := s.w.ExecContext(ctx, `DELETE FROM sites WHERE id = ?`, site.ID); err != nil {
		t.Fatal(err)
	}

	if n, _ := s.MailSentSince(ctx, 0, now.Add(-24*time.Hour)); n != 0 {
		t.Fatalf("rows left after the site: %d", n)
	}
}

func TestSenderDomains(t *testing.T) {
	ctx := t.Context()
	s := open(t, filepath.Join(t.TempDir(), "d.db"))
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)

	a, err := s.CreateSite(ctx, "shop", "default", "8.4", []string{"shop.example"}, now)
	if err != nil {
		t.Fatal(err)
	}

	b, err := s.CreateSite(ctx, "blog", "default", "8.4", []string{"blog.example"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if err := s.AddSenderDomain(ctx, a.ID, "news.example", now); err != nil {
		t.Fatal(err)
	}

	if err := s.AddSenderDomain(ctx, a.ID, "news.example", now); err != nil {
		t.Fatalf("again: %v", err)
	}

	if err := s.AddSenderDomain(ctx, b.ID, "news.example", now); !errors.Is(err, ErrSenderDomainTaken) {
		t.Fatalf("other site: %v", err)
	}

	for i := range MaxSenderDomains - 1 {
		if err := s.AddSenderDomain(ctx, a.ID, fmt.Sprintf("d%d.example", i), now); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.AddSenderDomain(ctx, a.ID, "one-more.example", now); !errors.Is(err, ErrTooManySenderDomains) {
		t.Fatalf("limit: %v", err)
	}

	if err := s.VerifySenderDomain(ctx, a.ID, "news.example", now); err != nil {
		t.Fatal(err)
	}

	if err := s.VerifySenderDomain(ctx, b.ID, "news.example", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("verify another site's: %v", err)
	}

	if _, err := s.AddDKIMKey(ctx, DKIMKey{SiteID: a.ID, Domain: "news.example", RSA: []byte("k"), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}

	list, err := s.SenderDomains(ctx, a.ID)
	if err != nil || len(list) != MaxSenderDomains || list[len(list)-1].Domain != "news.example" || list[len(list)-1].VerifiedAt.IsZero() {
		t.Fatalf("list %+v %v", list, err)
	}

	if err := s.DeleteSenderDomain(ctx, a.ID, "news.example"); err != nil {
		t.Fatal(err)
	}

	if keys, err := s.SiteDKIMKeys(ctx, a.ID); err != nil || len(keys) != 0 {
		t.Fatalf("key kept: %v %v", keys, err)
	}

	if err := s.DeleteSenderDomain(ctx, a.ID, "news.example"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("twice: %v", err)
	}
}
