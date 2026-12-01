// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"log/slog"
	"time"

	"github.com/maki-it/hostashi/internal/sysconf"
)

// PHP pools started on demand (ADR-0085): a master that has done nothing
// for phpIdleAfter is stopped; its socket unit starts it on the next
// request.
const (
	// phpIdleEvery is how often the agent looks at the masters.
	phpIdleEvery = time.Minute
	// phpIdleAfter is how long a master must be idle before it stops.
	phpIdleAfter = 15 * time.Minute
	// phpIdleCPU is the CPU time a master may use per look and still
	// count as idle: the master itself wakes up now and then, a request
	// takes far more [E: about 1 ms per minute for an idle master].
	phpIdleCPU = 50 * time.Millisecond
)

// phpIdle stops idle PHP masters of pools started on demand.
type phpIdle struct {
	// units lists the services of the pools started on demand.
	units func() ([]string, error)
	// states reads them over D-Bus (sysconf.Client.ServiceStates).
	states func(ctx context.Context, units []string) ([]sysconf.UnitState, error)
	// sleep stops one (php.Manager.Sleep).
	sleep func(ctx context.Context, unit string) error
	after time.Duration
	log   *slog.Logger

	seen map[string]phpSample
}

// phpSample is what the last look saw of one running master.
type phpSample struct {
	cpu       uint64    // CPUUsageNSec, ^uint64(0) without accounting
	idleSince time.Time // since when it has done nothing
}

// check looks at every running master once and stops those idle for
// longer than after. A master counts as busy when it has a worker (more
// than its own task) or used more than phpIdleCPU since the last look.
// Without either number from systemd it never counts as idle.
func (p *phpIdle) check(ctx context.Context, now time.Time) {
	units, err := p.units()
	if err != nil || len(units) == 0 {
		if err != nil {
			p.warn(ctx, "list php pools started on demand", err)
		}

		p.seen = nil

		return
	}

	states, err := p.states(ctx, units)
	if err != nil {
		p.warn(ctx, "read php pool states", err)

		return
	}

	none := ^uint64(0)
	seen := make(map[string]phpSample, len(states))

	for _, st := range states {
		if st.Active != "active" {
			continue // asleep, starting or failed: nothing to stop
		}

		prev, known := p.seen[st.Name]
		cur := phpSample{cpu: st.CPUUsageNSec, idleSince: prev.idleSince}

		workers := st.TasksCurrent != none && st.TasksCurrent > 1
		cpuKnown := st.CPUUsageNSec != none && prev.cpu != none
		busyCPU := cpuKnown && st.CPUUsageNSec-prev.cpu > uint64(phpIdleCPU)

		switch {
		case !known, workers, busyCPU:
			cur.idleSince = now
		case st.TasksCurrent == none && !cpuKnown:
			cur.idleSince = now // nothing to tell idle from busy
		}

		if now.Sub(cur.idleSince) >= p.after {
			if err := p.sleep(ctx, st.Name); err != nil {
				p.warn(ctx, "stop idle php pool", err, "unit", st.Name)
			} else if p.log != nil {
				p.log.InfoContext(ctx, "idle php pool stopped", "unit", st.Name, "idle", now.Sub(cur.idleSince).Round(time.Second))
			}

			continue
		}

		seen[st.Name] = cur
	}

	p.seen = seen
}

func (p *phpIdle) warn(ctx context.Context, msg string, err error, args ...any) {
	if p.log != nil {
		p.log.WarnContext(ctx, msg, append([]any{"err", err}, args...)...)
	}
}

// run checks every phpIdleEvery until ctx ends.
func (p *phpIdle) run(ctx context.Context) {
	t := time.NewTicker(phpIdleEvery)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			p.check(ctx, now)
		}
	}
}
