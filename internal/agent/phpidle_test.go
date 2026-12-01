// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/sysconf"
)

type idleFake struct {
	units   []string
	states  map[string]sysconf.UnitState
	slept   []string
	listErr error
	readErr error
}

func (f *idleFake) idle() *phpIdle {
	return &phpIdle{
		units: func() ([]string, error) { return f.units, f.listErr },
		states: func(_ context.Context, units []string) ([]sysconf.UnitState, error) {
			if f.readErr != nil {
				return nil, f.readErr
			}

			out := make([]sysconf.UnitState, 0, len(units))
			for _, u := range units {
				out = append(out, f.states[u])
			}

			return out, nil
		},
		sleep: func(_ context.Context, unit string) error {
			f.slept = append(f.slept, unit)
			st := f.states[unit]
			st.Active = "inactive"
			f.states[unit] = st

			return nil
		},
		after: 15 * time.Minute,
	}
}

func master(name string, tasks, cpu uint64) sysconf.UnitState {
	return sysconf.UnitState{Name: name, Load: "loaded", Active: "active", TasksCurrent: tasks, CPUUsageNSec: cpu}
}

func TestPHPIdle(t *testing.T) {
	const (
		quiet = "hostashi-php-8.4@quiet.service"
		busy  = "hostashi-php-8.4@busy.service"
		work  = "hostashi-php-8.4@work.service"
		sleep = "hostashi-php-8.4@sleep.service"
	)

	f := &idleFake{
		units: []string{busy, quiet, sleep, work},
		states: map[string]sysconf.UnitState{
			quiet: master(quiet, 1, 1_000_000),
			busy:  master(busy, 1, 1_000_000),
			work:  master(work, 3, 1_000_000),
			sleep: {Name: sleep, Load: "loaded", Active: "inactive"},
		},
	}
	p := f.idle()
	ctx := t.Context()
	start := time.Unix(1_800_000_000, 0)

	for i := 0; i <= 16; i++ {
		now := start.Add(time.Duration(i) * time.Minute)

		// busy uses CPU every minute (requests answered by workers that
		// are gone again at each look); quiet only a little.
		st := f.states[busy]
		st.CPUUsageNSec += uint64(200 * time.Millisecond)
		f.states[busy] = st

		st = f.states[quiet]
		st.CPUUsageNSec += uint64(time.Millisecond)
		f.states[quiet] = st

		p.check(ctx, now)

		if i < 15 && len(f.slept) != 0 {
			t.Fatalf("minute %d: stopped %v", i, f.slept)
		}
	}

	// Only quiet: 15 minutes without workers or CPU.
	if !slices.Equal(f.slept, []string{quiet}) {
		t.Fatalf("stopped %v", f.slept)
	}

	// A master the socket started again begins a new idle period.
	st := f.states[quiet]
	st.Active = "active"
	f.states[quiet] = st
	f.slept = nil
	f.units = []string{quiet}

	p.check(ctx, start.Add(30*time.Minute))
	p.check(ctx, start.Add(40*time.Minute))

	if len(f.slept) != 0 {
		t.Fatalf("restarted master stopped after 10 minutes: %v", f.slept)
	}
}

func TestPHPIdleWithoutNumbers(t *testing.T) {
	const u = "hostashi-php-8.4@blind.service"

	none := ^uint64(0)
	f := &idleFake{units: []string{u}, states: map[string]sysconf.UnitState{u: master(u, none, none)}}
	p := f.idle()
	start := time.Unix(1_800_000_000, 0)

	for i := 0; i <= 30; i++ {
		p.check(t.Context(), start.Add(time.Duration(i)*time.Minute))
	}

	// Without tasks or CPU from systemd nothing tells idle from busy.
	if len(f.slept) != 0 {
		t.Fatalf("stopped %v", f.slept)
	}

	// Tasks alone are enough.
	f.states[u] = master(u, 1, none)

	for i := 31; i <= 47; i++ {
		p.check(t.Context(), start.Add(time.Duration(i)*time.Minute))
	}

	if !slices.Equal(f.slept, []string{u}) {
		t.Fatalf("stopped %v", f.slept)
	}
}

func TestPHPIdleErrors(t *testing.T) {
	const u = "hostashi-php-8.4@quiet.service"

	f := &idleFake{units: []string{u}, states: map[string]sysconf.UnitState{u: master(u, 1, 0)}}
	p := f.idle()
	start := time.Unix(1_800_000_000, 0)

	p.check(t.Context(), start)

	// A failed read keeps what was seen; the next good one goes on.
	f.readErr = errors.New("no bus")

	p.check(t.Context(), start.Add(10*time.Minute))

	f.readErr = nil

	p.check(t.Context(), start.Add(16*time.Minute))

	if !slices.Equal(f.slept, []string{u}) {
		t.Fatalf("stopped %v", f.slept)
	}

	// No pools on demand (any more): nothing is remembered.
	f.units = nil

	p.check(t.Context(), start.Add(17*time.Minute))

	if p.seen != nil {
		t.Fatalf("seen %v", p.seen)
	}

	f.listErr = errors.New("broken state")

	p.check(t.Context(), start.Add(18*time.Minute))
}
