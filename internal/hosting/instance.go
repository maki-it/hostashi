// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// instanceHeld reports whether this server is the new server of an
// instance migration that is not closed, or the old server after it
// finished (ADR-0094). Only the live server requests certificates and
// runs cron jobs: here none is requested, and cron jobs reach the agent
// paused. When the state cannot be read, it holds:
// two servers renewing the same certificates or running the same jobs is
// worse than a late start.
func (s *Service) instanceHeld(ctx context.Context) bool {
	held, err := s.st.InstanceHeld(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "read the instance migration state; holding certificates and cron jobs", "err", err)

		return true
	}

	return held
}

// InstanceCertNames returns the certificate names the imported state
// expects on the agent: every site and parked domain with a certificate,
// and the panel when it has one (ADR-0094).
func (s *Service) InstanceCertNames(ctx context.Context) ([]string, error) {
	sites, err := s.st.Sites(ctx)
	if err != nil {
		return nil, err
	}

	parked, err := s.st.ParkedDomains(ctx)
	if err != nil {
		return nil, err
	}

	names := []string{}

	for _, site := range sites {
		if !site.TLSNotAfter.IsZero() {
			names = append(names, site.Name)
		}
	}

	for _, p := range parked {
		if !p.TLSNotAfter.IsZero() {
			names = append(names, agentapi.ParkName(p.ID))
		}
	}

	panel, err := s.PanelTLS(ctx)
	if err != nil {
		return nil, err
	}

	if !panel.NotAfter.IsZero() {
		names = append(names, agentapi.PanelCert)
	}

	return names, nil
}

// ForgetCerts drops the certificate state of names (as InstanceCertNames
// returns them) whose pair did not reach this server: HTTPS for them waits
// for the renewal after the close, or for an upload of an own certificate.
func (s *Service) ForgetCerts(ctx context.Context, names []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var (
		sites  []string
		parked []int64
		panel  bool
	)

	for _, n := range names {
		switch id, ok := parkID(n); {
		case n == agentapi.PanelCert:
			panel = true
		case ok:
			parked = append(parked, id)
		default:
			sites = append(sites, n)
		}
	}

	if err := s.st.ForgetCerts(ctx, sites, parked, s.now()); err != nil {
		return err
	}

	if !panel {
		return nil
	}

	p, err := s.PanelTLS(ctx)
	if err != nil {
		return err
	}

	p.Domains, p.NotAfter, p.Live = []string{}, time.Time{}, false

	return s.savePanelTLS(ctx, p)
}

// parkID returns the parked domain of a certificate name from
// agentapi.ParkName.
func parkID(name string) (int64, bool) {
	rest, ok := strings.CutPrefix(name, agentapi.ParkPrefix)
	if !ok {
		return 0, false
	}

	id, err := strconv.ParseInt(rest, 10, 64)

	return id, err == nil && id > 0
}
