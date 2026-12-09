// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/sitemail"
)

type fakeMail struct {
	mu       sync.Mutex
	st       agentapi.MailEngineStatus
	installs int
}

func (f *fakeMail) MailEngineStatus(context.Context) (agentapi.MailEngineStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.st, nil
}

func (f *fakeMail) ServerAddrs(context.Context) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("203.0.113.5")}, nil
}

func (f *fakeMail) MailEngineSet(_ context.Context, req agentapi.MailEngineSetRequest) (agentapi.MailEngineStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if req.On {
		f.installs++
		f.st.State = agentapi.ScanEngineInstalling
	}

	return f.st, nil
}

func TestSiteMail(t *testing.T) {
	s, _, st := newService(t)
	ctx := t.Context()

	if _, err := s.SiteMail(ctx, "blog"); !errors.Is(err, ErrNoSiteMail) {
		t.Fatalf("without the feature: %v", err)
	}

	box, err := secrets.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}

	f := &fakeMail{st: agentapi.MailEngineStatus{State: agentapi.ScanEngineOff, Firewall: true}}
	p := &sitemail.Panel{
		Store: st, Box: box, Log: slog.New(slog.DiscardHandler),
		Deliver: func(context.Context, string, []string, []byte) error { return nil },
	}
	handle := s.EnableSiteMail(f, p)

	var turnedOn []string

	s.ObserveSiteMailOn(func(_ context.Context, site, by string, _ time.Time) { turnedOn = append(turnedOn, site+" by "+by) })

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com", "news.example.com"}}); err != nil {
		t.Fatal(err)
	}

	v, err := s.SiteMail(ctx, "blog")
	if err != nil || v.Settings.Enabled || v.Settings.Sender != "wordpress@blog.example.com" || v.Settings.PerHour != 100 || len(v.Records) != 0 {
		t.Fatalf("defaults %+v %v", v, err)
	}

	bad := []string{"x@other.example", "a b@blog.example.com", "@blog.example.com", "noat"}
	for _, b := range bad {
		if _, err := s.SetSiteMail(ctx, 1, "blog", SiteMailChange{Sender: &b}); !errors.Is(err, ErrInvalid) {
			t.Errorf("sender %q: %v", b, err)
		}
	}

	h, d := 600, 500
	if _, err := s.SetSiteMail(ctx, 1, "blog", SiteMailChange{PerHour: &h, PerDay: &d}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("hour above day: %v", err)
	}

	// The firewall off: mail stays off.
	f.st.Firewall = false
	on := true

	if _, err := s.SetSiteMail(ctx, 1, "blog", SiteMailChange{Enabled: &on}); err == nil || !strings.Contains(err.Error(), "firewall") {
		t.Fatalf("no firewall: %v", err)
	}

	f.st.Firewall = true
	sender := "Info@News.example.com"

	v, err = s.SetSiteMail(ctx, 1, "blog", SiteMailChange{Enabled: &on, Sender: &sender})
	if err != nil {
		t.Fatal(err)
	}

	if !v.Settings.Enabled || v.Settings.Sender != "info@news.example.com" || f.installs != 1 || len(v.Records) != 1 ||
		v.Records[0].Name != "hostashi._domainkey.news.example.com" || !strings.HasPrefix(v.Records[0].Value, "v=DKIM1; k=rsa; p=") {
		t.Fatalf("on: %+v installs %d", v, f.installs)
	}

	// Admins hear of it once, not on later changes.
	if _, err := s.SetSiteMail(ctx, 1, "blog", SiteMailChange{Enabled: &on}); err != nil {
		t.Fatal(err)
	}

	if len(turnedOn) != 1 || !strings.HasPrefix(turnedOn[0], "blog by ") {
		t.Fatalf("observed %v", turnedOn)
	}

	// The keys stay the same when the page is read again.
	again, err := s.SiteMail(ctx, "blog")
	if err != nil || again.Records[0].Value != v.Records[0].Value {
		t.Fatalf("records changed: %v", err)
	}

	// Postfix still installing: the intake says try later.
	if a := handle(ctx, "blog", []string{"-t"}, []byte("To: a@x.test\n\nx")); a.Result != sitemail.TempFail || !strings.Contains(a.Text, "installing") {
		t.Fatalf("while installing: %+v", a)
	}

	// The DNS check: nothing published yet.
	s.mail.lookup = func(context.Context, string) ([]string, error) { return nil, nil }

	domain, checks, err := s.SiteMailDNS(ctx, "blog", "")
	if err != nil || domain != "news.example.com" || len(checks) != 3 || checks[1].Want != "v=spf1 ip4:203.0.113.5 ~all" {
		t.Fatalf("dns %s %+v %v", domain, checks, err)
	}

	// Another domain of the site has its own DKIM record.
	domain, checks, err = s.SiteMailDNS(ctx, "blog", "blog.example.com")
	if err != nil || domain != "blog.example.com" || len(checks) != 3 || !slices.ContainsFunc(checks, func(c sitemail.DNSCheck) bool { return c.Name == "hostashi._domainkey.blog.example.com" }) {
		t.Fatalf("dns of another domain %s %+v %v", domain, checks, err)
	}

	// A further sender domain: not usable before its DKIM record shows.
	for _, d := range []string{"blog.example.com", "not a domain", ""} {
		if _, err := s.AddSenderDomain(ctx, 1, "blog", d); !errors.Is(err, ErrInvalid) {
			t.Errorf("sender domain %q: %v", d, err)
		}
	}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "other", PHP: "8.4", Domains: []string{"other.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.AddSenderDomain(ctx, 1, "blog", "other.example.com"); err == nil || !strings.Contains(err.Error(), "another site") {
		t.Fatalf("another site's domain: %v", err)
	}

	v, err = s.AddSenderDomain(ctx, 1, "blog", "Mail.Example.ORG")
	if err != nil || len(v.SenderDomains) != 1 || v.SenderDomains[0].Domain != "mail.example.org" || !v.SenderDomains[0].VerifiedAt.IsZero() ||
		v.SenderDomains[0].Record.Name != "hostashi._domainkey.mail.example.org" || slices.Contains(v.Domains, "mail.example.org") {
		t.Fatalf("add: %+v %v", v.SenderDomains, err)
	}

	if _, err := s.AddSenderDomain(ctx, 1, "other", "mail.example.org"); err == nil || !strings.Contains(err.Error(), "another site") {
		t.Fatalf("taken: %v", err)
	}

	moved := "info@mail.example.org"
	if _, err := s.SetSiteMail(ctx, 1, "blog", SiteMailChange{Sender: &moved}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("sender on an unverified domain: %v", err)
	}

	if _, err := s.VerifySenderDomain(ctx, 1, "blog", "mail.example.org"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("verify without record: %v", err)
	}

	rec := v.SenderDomains[0].Record
	s.mail.lookup = func(_ context.Context, name string) ([]string, error) {
		if name == rec.Name {
			return []string{rec.Value}, nil
		}

		return nil, nil
	}

	v, err = s.VerifySenderDomain(ctx, 1, "blog", "mail.example.org")
	if err != nil || v.SenderDomains[0].VerifiedAt.IsZero() || !slices.Contains(v.Domains, "mail.example.org") {
		t.Fatalf("verify: %+v %v", v.SenderDomains, err)
	}

	if _, err := s.SetSiteMail(ctx, 1, "blog", SiteMailChange{Sender: &moved}); err != nil {
		t.Fatalf("sender on a verified domain: %v", err)
	}

	if domain, _, err := s.SiteMailDNS(ctx, "blog", "unknown.example"); !errors.Is(err, ErrNoSenderDomain) {
		t.Fatalf("dns of an unknown domain: %s %v", domain, err)
	}

	if _, err := s.RemoveSenderDomain(ctx, 1, "blog", "mail.example.org"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("remove the sender's domain: %v", err)
	}

	if _, err := s.SetSiteMail(ctx, 1, "blog", SiteMailChange{Sender: &sender}); err != nil {
		t.Fatal(err)
	}

	v, err = s.RemoveSenderDomain(ctx, 1, "blog", "mail.example.org")
	if err != nil || len(v.SenderDomains) != 0 {
		t.Fatalf("remove: %+v %v", v.SenderDomains, err)
	}

	if _, err := s.RemoveSenderDomain(ctx, 1, "blog", "mail.example.org"); !errors.Is(err, ErrNoSenderDomain) {
		t.Fatalf("remove twice: %v", err)
	}

	actions, err := st.AuditActions(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(strings.Join(actions, " "), "site.mail.set") {
		t.Fatalf("no audit entry: %v", actions)
	}
}
