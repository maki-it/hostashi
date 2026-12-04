// SPDX-License-Identifier: AGPL-3.0-or-later

package servermon

import (
	"context"
	"time"

	"github.com/maki-it/hostashi/internal/store"
)

// Restore reads the 15 s points of the last hour back from SQLite into the
// ring buffers, so the 1 h range survives a panel restart such as an
// upgrade (ADR-0052 addendum 3). The points also refill the open 5 min and
// 1 h buckets, so the first point stored after the restart averages the
// whole step and not only the part after it. Without stored points, or on
// an error, the buffers start empty as before.
//
// Restore is meant for the start, before the first Sample; it does
// nothing to a ring that already holds points.
func (m *Monitor) Restore(ctx context.Context) {
	since := m.now().Add(-time.Hour)

	hosts, err := m.Store.HostLiveSamples(ctx, since)
	if err != nil {
		m.log().WarnContext(ctx, "servermon: restore live samples", "err", err)
	}

	var sites map[string][]store.SiteSample

	if m.SiteAgent != nil && m.SiteStore != nil {
		if sites, err = m.SiteStore.SiteLiveSamples(ctx, since); err != nil {
			m.log().WarnContext(ctx, "servermon: restore site live samples", "err", err)
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.ring) == 0 && len(hosts) > 0 {
		m.ring = append(m.ring, hosts[max(0, len(hosts)-RingSize):]...)
		// The stored points were written as the buckets got them; closed
		// buckets are already in SQLite, so only the open ones count.
		m.b5, m.b1 = bucket{}, bucket{}

		for _, h := range m.ring {
			feed(&m.b5, store.HostTier5m, h)
			feed(&m.b1, store.HostTier1h, h)
		}
	}

	s := &m.sites
	if len(s.ring) > 0 || len(sites) == 0 {
		return
	}

	s.ring, s.b5, s.b1 = map[string][]store.SiteSample{}, map[string]*siteBucket{}, map[string]*siteBucket{}

	for name, pts := range sites {
		pts = pts[max(0, len(pts)-RingSize):]
		s.ring[name] = pts

		for _, p := range pts {
			feedSite(s.b5, store.HostTier5m, p)
			feedSite(s.b1, store.HostTier1h, p)
		}
	}
}
