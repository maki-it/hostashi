// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/dnsq"
	"github.com/maki-it/hostashi/internal/doctor"
)

// ptrFor is how long a reverse lookup is reused: the Health page and the
// warning emails read the checks often.
const ptrFor = time.Hour

// mailPTR caches the reverse lookups of the server's addresses.
type mailPTR struct {
	ptrs    []doctor.PTR
	checked time.Time
}

// MailPTRDoctor checks the reverse DNS names of the server's public
// addresses while sites send email (ADR-0097). It runs in the panel, not
// in the agent: the agent has no network, so its lookups always failed.
func (s *Service) MailPTRDoctor(ctx context.Context, now time.Time) ([]agentapi.DoctorCheck, error) {
	if s.mail == nil {
		return nil, nil
	}

	st, err := s.mail.agent.MailEngineStatus(ctx)
	// An agent that does not answer, or Postfix off: the agent's own mail
	// check reports that.
	if err != nil || st.State != agentapi.ScanEngineOn {
		return nil, nil
	}

	m := s.mail

	m.ptrMu.Lock()
	defer m.ptrMu.Unlock()

	if m.ptr.checked.IsZero() || now.Sub(m.ptr.checked) >= ptrFor {
		addrs, err := m.agent.ServerAddrs(ctx)
		if err != nil {
			return nil, err
		}

		lctx, cancel := context.WithTimeout(ctx, dnsTimeout)
		defer cancel()

		m.ptr = mailPTR{ptrs: doctor.Reverse(lctx, m.resolver, addrs), checked: now}
	}

	return []agentapi.DoctorCheck{doctor.MailPTR(m.ptr.ptrs)}, nil
}

// systemResolver looks the reverse names up as the system does, but
// confirms them forward in public DNS, walking the delegations from the
// root servers: the server's own name often resolves differently on the
// server itself, from /etc/hosts (127.0.1.1 on Debian) or a split DNS
// (dnsmasq, FreeIPA). Receivers see the public answer. When the root
// servers cannot be reached, the zone's name servers as the system's
// resolvers name them are asked, then the resolvers themselves.
var systemResolver doctor.Resolver = dnsResolver{}

type dnsResolver struct{}

func (dnsResolver) LookupAddr(ctx context.Context, addr string) ([]string, error) {
	return net.DefaultResolver.LookupAddr(ctx, addr)
}

func (dnsResolver) LookupNetIP(ctx context.Context, _, host string) ([]netip.Addr, error) {
	r, err := (&dnsq.Client{Servers: dnsq.RootServers}).Iterative(ctx, host)
	if err == nil || errors.Is(err, dnsq.ErrNotFound) {
		return r.Addrs, err
	}

	c, err := dnsq.FromResolvConf(resolvConf)
	if err != nil {
		return nil, err
	}

	if r, err := c.Authoritative(ctx, host); err == nil {
		return r.Addrs, nil
	}

	r, err = c.Lookup(ctx, host)

	return r.Addrs, err
}

// resolvConf names the system's name servers.
const resolvConf = "/etc/resolv.conf"
