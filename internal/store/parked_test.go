// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParkedDomains(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.PutParked(ctx, "blog.example.com", 0, 0, true, now); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("site domain: %v", err)
	}

	if _, ok, err := s.PutParked(ctx, "soon.example.net", 0, 0, true, now); err != nil || ok {
		t.Fatalf("park: %v %v", ok, err)
	}

	page, err := s.CreateStatusPage(ctx, "Coming", "parking", strings.Repeat("a", 64), map[string][]byte{"index.html": []byte("x")}, now)
	if err != nil {
		t.Fatal(err)
	}

	old, ok, err := s.PutParked(ctx, "soon.example.net", 0, page, false, now)
	if err != nil || !ok || old.Page != 0 || !old.TLS {
		t.Fatalf("change: %+v %v %v", old, ok, err)
	}

	if _, _, err := s.PutParked(ctx, "other.example.net", 0, page+10, true, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown page: %v", err)
	}

	if err := s.DeleteStatusPage(ctx, page); !errors.Is(err, ErrPageInUse) {
		t.Fatalf("page in use: %v", err)
	}

	if p, _ := s.StatusPageByID(ctx, page); !slices.Equal(p.Parked, []string{"soon.example.net"}) {
		t.Fatalf("parked %v", p.Parked)
	}

	if err := s.RestoreParked(ctx, "soon.example.net", old, true, now); err != nil {
		t.Fatal(err)
	}

	p, err := s.ParkedDomain(ctx, "soon.example.net")
	if err != nil || p.Page != 0 || !p.TLS {
		t.Fatalf("restored %+v %v", p, err)
	}

	if err := s.SetParkedCert(ctx, p.ID, now.Add(90*24*time.Hour), now); err != nil {
		t.Fatal(err)
	}

	if err := s.SetParkedTLSLive(ctx, []int64{p.ID}); err != nil {
		t.Fatal(err)
	}

	if p, _ := s.ParkedDomain(ctx, "soon.example.net"); !p.TLSLive || p.TLSNotAfter.IsZero() {
		t.Fatalf("tls %+v", p)
	}

	// A site that takes the domain ends the parking.
	if _, err := s.ReplaceSiteDomains(ctx, "blog", []string{"blog.example.com", "soon.example.net"}, now); err != nil {
		t.Fatal(err)
	}

	if _, err := s.ParkedDomain(ctx, "soon.example.net"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("still parked: %v", err)
	}

	if err := s.DeleteParked(ctx, "soon.example.net"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}

	all, err := s.ParkedDomains(ctx)
	if err != nil || len(all) != 0 {
		t.Fatalf("%v %v", all, err)
	}
}

func TestParkedCertificateSource(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, _, err := s.PutParked(ctx, "soon.example.net", 0, 0, false, now); err != nil {
		t.Fatal(err)
	}

	p, _ := s.ParkedDomain(ctx, "soon.example.net")
	if p.TLSSource != TLSLetsEncrypt || p.TLSCertSource != "" || !p.TLSTrusted {
		t.Fatalf("defaults %+v", p)
	}

	if err := s.SetParkedCustomCert(ctx, p.ID, now.Add(time.Hour), false, now); err != nil {
		t.Fatal(err)
	}

	p, _ = s.ParkedDomain(ctx, "soon.example.net")
	if !p.TLS || p.TLSSource != TLSCustom || p.TLSCertSource != TLSCustom || p.TLSTrusted {
		t.Fatalf("custom %+v", p)
	}

	// Changing the page keeps the certificate source.
	if _, _, err := s.PutParked(ctx, "soon.example.net", 0, 0, true, now); err != nil {
		t.Fatal(err)
	}

	if p, _ = s.ParkedDomain(ctx, "soon.example.net"); p.TLSSource != TLSCustom {
		t.Fatalf("after put %+v", p)
	}

	if err := s.SetParkedTLSSource(ctx, p.ID, TLSLetsEncrypt, now); err != nil {
		t.Fatal(err)
	}

	if err := s.SetParkedTLSSource(ctx, p.ID, "x", now); err == nil {
		t.Fatal("bad source accepted")
	}

	if err := s.RequestParkedRenew(ctx, p.ID, 10*time.Minute, now); err != nil {
		t.Fatal(err)
	}

	if err := s.RequestParkedRenew(ctx, p.ID, 10*time.Minute, now.Add(time.Minute)); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("again: %v", err)
	}

	if err := s.RequestParkedRenew(ctx, 999, 10*time.Minute, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}

	if err := s.SetParkedCert(ctx, p.ID, now.Add(90*24*time.Hour), now); err != nil {
		t.Fatal(err)
	}

	p, _ = s.ParkedDomain(ctx, "soon.example.net")
	if p.TLSCertSource != TLSLetsEncrypt || p.TLSRenewForced || !p.TLSTrusted {
		t.Fatalf("after LE %+v", p)
	}

	if err := s.ClearParkedCert(ctx, p.ID, now); err != nil {
		t.Fatal(err)
	}

	if p, _ = s.ParkedDomain(ctx, "soon.example.net"); p.TLSCertSource != "" || !p.TLSNotAfter.IsZero() {
		t.Fatalf("cleared %+v", p)
	}

	if err := s.ClearParkedCert(ctx, 999, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("clear unknown: %v", err)
	}
}

func TestReinsertParked(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, _, err := s.PutParked(ctx, "soon.example.net", 0, 0, true, now); err != nil {
		t.Fatal(err)
	}

	if err := s.SetParkedCert(ctx, 1, now.Add(90*24*time.Hour), now); err != nil {
		t.Fatal(err)
	}

	before, err := s.ParkedDomain(ctx, "soon.example.net")
	if err != nil {
		t.Fatal(err)
	}

	// A site takes the domain over, which ends the parking.
	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"soon.example.net"}, now); err != nil {
		t.Fatal(err)
	}

	if _, err := s.ParkedDomain(ctx, "soon.example.net"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("still parked: %v", err)
	}

	// While the site owns it, it cannot be parked again.
	if err := s.ReinsertParked(ctx, []Parked{before}); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("taken: %v", err)
	}

	if err := s.DeleteSite(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if err := s.ReinsertParked(ctx, nil); err != nil {
		t.Fatal(err)
	}

	if err := s.ReinsertParked(ctx, []Parked{before}); err != nil {
		t.Fatal(err)
	}

	after, err := s.ParkedDomain(ctx, "soon.example.net")
	if err != nil || after != before {
		t.Fatalf("after %+v\nbefore %+v\n%v", after, before, err)
	}

	// Twice is a conflict, and nothing of the batch is stored.
	if err := s.ReinsertParked(ctx, []Parked{{ID: 7, Domain: "new.example.net", TLSSource: TLSLetsEncrypt, CreatedAt: now, UpdatedAt: now}, before}); err == nil {
		t.Fatal("duplicate accepted")
	}

	if _, err := s.ParkedDomain(ctx, "new.example.net"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("partial batch stored: %v", err)
	}
}

func TestParkSiteDomains(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com", "www.blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if _, err := s.CreateSite(ctx, "shop", "default", "", []string{"shop.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if err := s.ParkSiteDomains(ctx, "nope", 0, []string{"blog.example.com"}, 0, false, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	for _, d := range []string{"shop.example.com", "free.example.com"} {
		if err := s.ParkSiteDomains(ctx, "blog", 0, []string{"blog.example.com", d}, 0, false, now); !errors.Is(err, ErrDomainTaken) {
			t.Fatalf("%s: %v", d, err)
		}
	}

	if err := s.ParkSiteDomains(ctx, "blog", 0, []string{"blog.example.com"}, 99, false, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown page: %v", err)
	}

	// Refused calls left nothing behind.
	if p, _ := s.ParkedDomains(ctx); len(p) != 0 {
		t.Fatalf("parked %+v", p)
	}

	if err := s.ParkSiteDomains(ctx, "blog", 0, []string{"blog.example.com"}, 0, true, now); err != nil {
		t.Fatal(err)
	}

	site, err := s.SiteByName(ctx, "blog")
	if err != nil || site.State != SiteDeleting {
		t.Fatalf("%+v %v", site, err)
	}

	if p, err := s.ParkedDomain(ctx, "blog.example.com"); err != nil || !p.TLS {
		t.Fatalf("%+v %v", p, err)
	}

	if err := s.UnparkSiteDomains(ctx, "blog", []string{"blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if site, _ := s.SiteByName(ctx, "blog"); site.State != SiteActive {
		t.Fatalf("state %s", site.State)
	}

	if _, err := s.ParkedDomain(ctx, "blog.example.com"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("still parked: %v", err)
	}

	// After the site row is gone, the parked domain stays.
	if err := s.ParkSiteDomains(ctx, "blog", 0, []string{"www.blog.example.com"}, 0, false, now); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteSite(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.ParkedDomain(ctx, "www.blog.example.com"); err != nil {
		t.Fatal(err)
	}
}

// TestParkedOwner checks the owner of parked domains (ADR-0088 addendum 1):
// set on a new domain, kept on changes and when put back, and gone with the
// account.
func TestParkedOwner(t *testing.T) {
	s, _, uid := grantsEnv(t)
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, _, err := s.PutParked(ctx, "mine.example.net", uid, 0, true, now); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.PutParked(ctx, "server.example.net", 0, 0, true, now); err != nil {
		t.Fatal(err)
	}

	// An admin's change keeps the owner, an owner never takes a
	// server-wide domain over.
	if _, _, err := s.PutParked(ctx, "mine.example.net", 0, 0, false, now); err != nil {
		t.Fatal(err)
	}

	if _, _, err := s.PutParked(ctx, "server.example.net", uid, 0, false, now); err != nil {
		t.Fatal(err)
	}

	if p, err := s.ParkedDomain(ctx, "mine.example.net"); err != nil || p.Owner != uid || p.TLS {
		t.Fatalf("mine: %+v %v", p, err)
	}

	if p, err := s.ParkedDomain(ctx, "server.example.net"); err != nil || p.Owner != 0 {
		t.Fatalf("server-wide: %+v %v", p, err)
	}

	if err := s.ParkSiteDomains(ctx, "alpha", uid, []string{"alpha.example"}, 0, false, now); err != nil {
		t.Fatal(err)
	}

	mine, err := s.ParkedDomainsOf(ctx, uid)
	if err != nil || len(mine) != 2 || mine[0].Domain != "alpha.example" || mine[1].Domain != "mine.example.net" {
		t.Fatalf("own list: %+v %v", mine, err)
	}

	// Putting a domain back keeps its owner.
	if err := s.DeleteParked(ctx, "mine.example.net"); err != nil {
		t.Fatal(err)
	}

	if err := s.ReinsertParked(ctx, []Parked{mine[1]}); err != nil {
		t.Fatal(err)
	}

	if p, err := s.ParkedDomain(ctx, "mine.example.net"); err != nil || p.Owner != uid {
		t.Fatalf("reinserted: %+v %v", p, err)
	}

	// A removed account leaves its parked domains server-wide.
	if err := s.RawExec(ctx, `DELETE FROM users WHERE id = ?`, uid); err != nil {
		t.Fatal(err)
	}

	if mine, err := s.ParkedDomainsOf(ctx, uid); err != nil || len(mine) != 0 {
		t.Fatalf("after removal: %+v %v", mine, err)
	}

	if p, err := s.ParkedDomain(ctx, "mine.example.net"); err != nil || p.Owner != 0 {
		t.Fatalf("server-wide after removal: %+v %v", p, err)
	}
}

// TestSetParkedOwner hands a parked domain to an agency and back; only an
// agency can own one (ADR-0088 addendum 1).
func TestSetParkedOwner(t *testing.T) {
	s, admin, uid := grantsEnv(t)
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, _, err := s.PutParked(ctx, "kim.example.net", 0, 0, true, now); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetParkedOwner(ctx, "nope.example.net", 0, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing domain: %v", err)
	}

	// The account is a user, the admin no agency, 999 nobody.
	for _, id := range []int64{uid, admin.ID, 999} {
		if _, err := s.SetParkedOwner(ctx, "kim.example.net", id, now); !errors.Is(err, ErrNotAgency) {
			t.Errorf("owner %d: %v", id, err)
		}
	}

	if err := s.RawExec(ctx, `UPDATE users SET role = 'agency' WHERE id = ?`, uid); err != nil {
		t.Fatal(err)
	}

	old, err := s.SetParkedOwner(ctx, "kim.example.net", uid, now)
	if err != nil || old.Owner != 0 {
		t.Fatalf("to agency: %+v %v", old, err)
	}

	if p, _ := s.ParkedDomain(ctx, "kim.example.net"); p.Owner != uid {
		t.Fatalf("owner %d", p.Owner)
	}

	if old, err := s.SetParkedOwner(ctx, "kim.example.net", 0, now); err != nil || old.Owner != uid {
		t.Fatalf("to server: %+v %v", old, err)
	}

	if p, _ := s.ParkedDomain(ctx, "kim.example.net"); p.Owner != 0 {
		t.Fatalf("owner %d after handing back", p.Owner)
	}
}

// TestSetOwnedParked sets the parked domains of an agency as a list, also
// when creating the account (ADR-0088 addendum 1).
func TestSetOwnedParked(t *testing.T) {
	s, _, uid := grantsEnv(t)
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	for _, d := range []string{"a.example", "b.example", "c.example"} {
		if _, _, err := s.PutParked(ctx, d, 0, 0, true, now); err != nil {
			t.Fatal(err)
		}
	}

	if _, _, err := s.SetOwnedParked(ctx, uid, []string{"a.example"}, now); !errors.Is(err, ErrNotAgency) {
		t.Fatalf("user: %v", err)
	}

	if _, _, err := s.SetOwnedParked(ctx, 999, nil, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("nobody: %v", err)
	}

	ada, err := s.CreateAccountWithGrants(ctx, "ada", "agency", inv(7, now), nil, []string{"A.example", "b.example"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if got, _ := s.OwnedParked(ctx, ada.ID); !slices.Equal(got, []string{"a.example", "b.example"}) {
		t.Fatalf("after create: %v", got)
	}

	// Nothing is created with an unknown domain or for another role.
	if _, err := s.CreateAccountWithGrants(ctx, "eve", "agency", inv(8, now), nil, []string{"nope.example"}, now); !errors.Is(err, ErrUnknownParked) {
		t.Fatalf("unknown: %v", err)
	}

	if _, err := s.CreateAccountWithGrants(ctx, "eve", "user", inv(9, now), nil, []string{"c.example"}, now); !errors.Is(err, ErrNotAgency) {
		t.Fatalf("user with parked: %v", err)
	}

	if _, err := s.UserByUsername(ctx, "eve"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("eve exists: %v", err)
	}

	added, removed, err := s.SetOwnedParked(ctx, ada.ID, []string{"b.example", "c.example"}, now)
	if err != nil || !slices.Equal(added, []string{"c.example"}) || !slices.Equal(removed, []string{"a.example"}) {
		t.Fatalf("set: %v %v %v", added, removed, err)
	}

	if p, _ := s.ParkedDomain(ctx, "a.example"); p.Owner != 0 {
		t.Fatalf("a.example still owned by %d", p.Owner)
	}

	if _, _, err := s.SetOwnedParked(ctx, ada.ID, []string{"b.example", "nope.example"}, now); !errors.Is(err, ErrUnknownParked) {
		t.Fatalf("unknown in list: %v", err)
	}

	// Nothing of the failed list was stored.
	if got, _ := s.OwnedParked(ctx, ada.ID); !slices.Equal(got, []string{"b.example", "c.example"}) {
		t.Fatalf("after failed set: %v", got)
	}

	if _, removed, err := s.SetOwnedParked(ctx, ada.ID, []string{}, now); err != nil || len(removed) != 2 {
		t.Fatalf("clear: %v %v", removed, err)
	}
}
