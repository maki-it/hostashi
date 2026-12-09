// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"net"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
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

// systemResolver is the resolver of the panel process.
var systemResolver doctor.Resolver = net.DefaultResolver
