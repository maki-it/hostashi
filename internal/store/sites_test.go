// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestSiteStoreRoundTrip(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	site, err := s.CreateSite(ctx, "blog", "default", "8.4", []string{"blog.example.com", "www.blog.example.com"}, now)
	if err != nil || site.ID == 0 || site.State != SiteCreating {
		t.Fatalf("%+v %v", site, err)
	}

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"other.example.com"}, now); !errors.Is(err, ErrSiteExists) {
		t.Fatalf("duplicate name: %v", err)
	}

	if _, err := s.CreateSite(ctx, "shop", "default", "", []string{"www.blog.example.com"}, now); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("taken domain: %v", err)
	}

	// The failed create left nothing behind.
	if _, err := s.SiteByName(ctx, "shop"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("shop: %v", err)
	}

	if err := s.SetSiteState(ctx, "blog", SiteActive, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	old, err := s.ReplaceSiteDomains(ctx, "blog", []string{"www.blog.example.com", "blog.example.org"}, now)
	if err != nil || fmt.Sprint(old) != "[blog.example.com www.blog.example.com]" {
		t.Fatalf("replace: %v %v", old, err)
	}

	got, err := s.SiteByName(ctx, "blog")
	if err != nil || got.State != SiteActive || got.PHP != "8.4" || fmt.Sprint(got.Domains) != "[www.blog.example.com blog.example.org]" {
		t.Fatalf("got %+v %v", got, err)
	}

	if oldPHP, err := s.SetSitePHP(ctx, "blog", "8.3", now); err != nil || oldPHP != "8.4" {
		t.Fatalf("set php: %q %v", oldPHP, err)
	}

	if _, err := s.SetSitePHP(ctx, "blog", "8.4; x", now); err == nil {
		t.Fatal("bad php version stored")
	}

	if _, err := s.SetSitePHP(ctx, "nope", "8.4", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	if _, err := s.CreateSite(ctx, "shop", "default", "", []string{"shop.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if _, err := s.ReplaceSiteDomains(ctx, "shop", []string{"blog.example.org"}, now); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("steal domain: %v", err)
	}

	all, err := s.Sites(ctx)
	if err != nil || len(all) != 2 || all[0].Name != "blog" || all[0].PHP != "8.3" || all[1].PHP != "" || fmt.Sprint(all[1].Domains) != "[shop.example.com]" {
		t.Fatalf("sites %+v %v", all, err)
	}

	if err := s.DeleteSite(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	// The domains went with the site and are free again.
	if _, err := s.ReplaceSiteDomains(ctx, "shop", []string{"blog.example.org"}, now); err != nil {
		t.Fatal(err)
	}

	if err := s.SetSiteState(ctx, "blog", SiteActive, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("state of deleted site: %v", err)
	}
}

func TestSiteTLSColumns(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if old, err := s.SetSiteTLS(ctx, "blog", true, now); err != nil || old {
		t.Fatalf("set tls: %v %v", old, err)
	}

	if err := s.SetSiteTLSError(ctx, "blog", "DNS problem: NXDOMAIN", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	got, err := s.SiteByName(ctx, "blog")
	if err != nil || !got.TLS || got.TLSError != "DNS problem: NXDOMAIN" || !got.TLSFailedAt.Equal(now.Add(time.Minute)) || !got.TLSNotAfter.IsZero() {
		t.Fatalf("%+v %v", got, err)
	}

	notAfter := now.Add(90 * 24 * time.Hour)
	if err := s.SetSiteCert(ctx, "blog", []string{"blog.example.com", "www.blog.example.com"}, notAfter, now); err != nil {
		t.Fatal(err)
	}

	all, err := s.Sites(ctx)
	if err != nil || len(all) != 1 || fmt.Sprint(all[0].TLSDomains) != "[blog.example.com www.blog.example.com]" ||
		!all[0].TLSNotAfter.Equal(notAfter) || all[0].TLSError != "" || !all[0].TLSFailedAt.IsZero() {
		t.Fatalf("%+v %v", all, err)
	}

	if err := s.SetSiteTLSError(ctx, "blog", strings.Repeat("ä", 800), now); err != nil {
		t.Fatalf("long error: %v", err)
	}

	if old, err := s.SetSiteHSTS(ctx, "blog", true, now); err != nil || old {
		t.Fatalf("hsts on: %v %v", old, err)
	}

	if got, err := s.SiteByName(ctx, "blog"); err != nil || !got.HSTS {
		t.Fatalf("hsts not stored: %+v %v", got, err)
	}

	if _, err := s.SetSiteHSTS(ctx, "nope", true, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("hsts of a missing site: %v", err)
	}

	if old, err := s.SetSiteDisabled(ctx, "blog", true, now); err != nil || old {
		t.Fatalf("disable: %v %v", old, err)
	}

	if got, err := s.SiteByName(ctx, "blog"); err != nil || !got.Disabled || !got.HSTS {
		t.Fatalf("disabled not stored: %+v %v", got, err)
	}

	if old, err := s.SetSiteDisabled(ctx, "blog", false, now); err != nil || !old {
		t.Fatalf("enable: %v %v", old, err)
	}

	if _, err := s.SetSiteDisabled(ctx, "nope", true, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("disable a missing site: %v", err)
	}

	if old, err := s.SetSiteTLS(ctx, "blog", false, now); err != nil || !old {
		t.Fatalf("tls off: %v %v", old, err)
	}

	if err := s.SetSiteCert(ctx, "nope", nil, now, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

func TestSiteCertificateSource(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	got, _ := s.SiteByName(ctx, "blog")
	if got.TLSSource != TLSLetsEncrypt || got.TLSCertSource != "" || !got.TLSTrusted {
		t.Fatalf("defaults %+v", got)
	}

	if err := s.SetSiteCert(ctx, "blog", []string{"blog.example.com"}, now.Add(90*24*time.Hour), now); err != nil {
		t.Fatal(err)
	}

	// Renew now: once, then not again within the pause.
	if err := s.RequestSiteRenew(ctx, "blog", 10*time.Minute, now); err != nil {
		t.Fatal(err)
	}

	if err := s.RequestSiteRenew(ctx, "blog", 10*time.Minute, now.Add(9*time.Minute)); !errors.Is(err, ErrTooSoon) {
		t.Fatalf("again: %v", err)
	}

	if err := s.RequestSiteRenew(ctx, "nosuch", 10*time.Minute, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	got, _ = s.SiteByName(ctx, "blog")
	if !got.TLSRenewForced || !got.TLSRenewAt.Equal(now) || got.TLSCertSource != TLSLetsEncrypt {
		t.Fatalf("after renew request %+v", got)
	}

	// A failure ends the forced renewal; the pause stays.
	if err := s.SetSiteTLSError(ctx, "blog", "boom", now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if got, _ = s.SiteByName(ctx, "blog"); got.TLSRenewForced {
		t.Fatal("still forced after failure")
	}

	if err := s.SetSiteCustomCert(ctx, "blog", []string{"*.example.com", "example.com"}, now.Add(365*24*time.Hour), false, now); err != nil {
		t.Fatal(err)
	}

	got, _ = s.SiteByName(ctx, "blog")
	if !got.TLS || got.TLSSource != TLSCustom || got.TLSCertSource != TLSCustom || got.TLSTrusted || fmt.Sprint(got.TLSDomains) != "[*.example.com example.com]" {
		t.Fatalf("custom %+v", got)
	}

	if old, err := s.SetSiteTLSSource(ctx, "blog", TLSLetsEncrypt, now); err != nil || old != TLSCustom {
		t.Fatalf("source %q %v", old, err)
	}

	got, _ = s.SiteByName(ctx, "blog")
	if got.TLSSource != TLSLetsEncrypt || got.TLSCertSource != TLSCustom || got.TLSNotAfter.IsZero() {
		t.Fatalf("the live certificate must stay: %+v", got)
	}

	if _, err := s.SetSiteTLSSource(ctx, "blog", "other", now); err == nil {
		t.Fatal("unknown source accepted")
	}

	if err := s.ClearSiteCert(ctx, "blog", now); err != nil {
		t.Fatal(err)
	}

	got, _ = s.SiteByName(ctx, "blog")
	if got.TLSCertSource != "" || len(got.TLSDomains) != 0 || !got.TLSNotAfter.IsZero() || got.TLSSource != TLSLetsEncrypt || !got.TLSTrusted {
		t.Fatalf("cleared %+v", got)
	}
}

func TestSiteWWWRedirect(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com", "www.blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if site, err := s.SiteByName(ctx, "blog"); err != nil || site.WWWRedirect != "" {
		t.Fatalf("default: %q %v", site.WWWRedirect, err)
	}

	if old, err := s.SetSiteWWWRedirect(ctx, "blog", "to-www", now); err != nil || old != "" {
		t.Fatalf("set: %q %v", old, err)
	}

	if old, err := s.SetSiteWWWRedirect(ctx, "blog", "to-non-www", now); err != nil || old != "to-www" {
		t.Fatalf("change: %q %v", old, err)
	}

	if site, err := s.SiteByName(ctx, "blog"); err != nil || site.WWWRedirect != "to-non-www" {
		t.Fatalf("read back: %q %v", site.WWWRedirect, err)
	}

	// The column refuses anything else.
	if _, err := s.SetSiteWWWRedirect(ctx, "blog", "both", now); err == nil {
		t.Error("unknown mode stored")
	}

	if _, err := s.SetSiteWWWRedirect(ctx, "nope", "to-www", now); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: %v", err)
	}
}

func TestSitePHPMode(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	if _, err := s.CreateSite(ctx, "blog", "default", "8.4", []string{"blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if site, err := s.SiteByName(ctx, "blog"); err != nil || site.PHPMode != PHPModeServer {
		t.Fatalf("new site: %q %v", site.PHPMode, err)
	}

	if old, err := s.SetSitePHPMode(ctx, "blog", PHPModeOnDemand, now); err != nil || old != PHPModeServer {
		t.Fatalf("set: %q %v", old, err)
	}

	if site, err := s.SiteByName(ctx, "blog"); err != nil || site.PHPMode != PHPModeOnDemand {
		t.Fatalf("after set: %q %v", site.PHPMode, err)
	}

	if old, err := s.SetSitePHPMode(ctx, "blog", PHPModeAlways, now); err != nil || old != PHPModeOnDemand {
		t.Fatalf("always: %q %v", old, err)
	}

	if _, err := s.SetSitePHPMode(ctx, "blog", "sometimes", now); err == nil {
		t.Fatal("unknown mode accepted")
	}

	if _, err := s.SetSitePHPMode(ctx, "gone", PHPModeAlways, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}
}
