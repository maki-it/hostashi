// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/secrets"
	"github.com/maki-it/hostashi/internal/sitemail"
)

// ptrResolver answers PTR and forward lookups from maps and counts them.
type ptrResolver struct {
	ptr   map[string][]string
	ip    map[string][]netip.Addr
	calls int
}

func (r *ptrResolver) LookupAddr(_ context.Context, addr string) ([]string, error) {
	r.calls++

	if n, ok := r.ptr[addr]; ok {
		return n, nil
	}

	return nil, errors.New("NXDOMAIN")
}

func (r *ptrResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	return r.ip[host], nil
}

func TestMailPTRDoctor(t *testing.T) {
	s, _, st := newService(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)

	if c, err := s.MailPTRDoctor(ctx, now); c != nil || err != nil {
		t.Fatalf("without the feature: %v %v", c, err)
	}

	box, err := secrets.New(bytes.Repeat([]byte{3}, 32))
	if err != nil {
		t.Fatal(err)
	}

	f := &fakeMail{st: agentapi.MailEngineStatus{State: agentapi.ScanEngineOff, Firewall: true}}
	s.EnableSiteMail(f, &sitemail.Panel{Store: st, Box: box, Log: slog.New(slog.DiscardHandler)})

	r := &ptrResolver{
		ptr: map[string][]string{"203.0.113.5": {"web.example."}},
		ip:  map[string][]netip.Addr{"web.example": {netip.MustParseAddr("203.0.113.5")}},
	}
	s.mail.resolver = r

	// Postfix off: nothing to check.
	if c, err := s.MailPTRDoctor(ctx, now); c != nil || err != nil {
		t.Fatalf("mail off: %v %v", c, err)
	}

	f.st.State = agentapi.ScanEngineOn

	c, err := s.MailPTRDoctor(ctx, now)
	if err != nil || len(c) != 1 || c[0].ID != "service.mail.ptr" || c[0].Status != agentapi.DoctorOK || !strings.Contains(c[0].Summary, "web.example") {
		t.Fatalf("on: %+v %v", c, err)
	}

	// Reused within the hour, looked up again after.
	_, _ = s.MailPTRDoctor(ctx, now.Add(30*time.Minute))

	if r.calls != 1 {
		t.Fatalf("lookups within the hour: %d", r.calls)
	}

	r.ptr = nil

	c, _ = s.MailPTRDoctor(ctx, now.Add(time.Hour))
	if r.calls != 2 || c[0].Status != agentapi.DoctorWarn {
		t.Fatalf("after an hour: %d %+v", r.calls, c)
	}
}
