// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"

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
	p := &sitemail.Panel{Store: st, Box: box, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Deliver: func(context.Context, string, []string, []byte) error { return nil }}
	handle := s.EnableSiteMail(f, p)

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

	if !v.Settings.Enabled || v.Settings.Sender != "info@news.example.com" || f.installs != 1 || len(v.Records) != 2 ||
		v.Records[0].Name != "hostashi._domainkey.news.example.com" || !strings.HasPrefix(v.Records[1].Value, "v=DKIM1; k=ed25519; p=") {
		t.Fatalf("on: %+v installs %d", v, f.installs)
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

	domain, checks, err := s.SiteMailDNS(ctx, "blog")
	if err != nil || domain != "news.example.com" || len(checks) != 4 || checks[2].Want != "v=spf1 ip4:203.0.113.5 ~all" {
		t.Fatalf("dns %s %+v %v", domain, checks, err)
	}

	actions, err := st.AuditActions(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(strings.Join(actions, " "), "site.mail.set") {
		t.Fatalf("no audit entry: %v", actions)
	}
}
