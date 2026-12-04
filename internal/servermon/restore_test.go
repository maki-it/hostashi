// SPDX-License-Identifier: AGPL-3.0-or-later

package servermon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

// TestRestoreAfterRestart is the upgrade case: the panel stops after a
// while and a new Monitor on the same database starts. The 1 h range and
// ranking keep their points and the open 5 min bucket keeps its average.
func TestRestoreAfterRestart(t *testing.T) {
	st := openStore(t)
	ctx := t.Context()
	base := time.Unix(3_000_000, 0).UTC() // a multiple of 300 and 3600

	if _, err := st.CreateSite(ctx, "shop", "default", "", []string{"shop.example.com"}, base); err != nil {
		t.Fatal(err)
	}

	now := base
	clock := func() time.Time { return now }
	ag, sa := &fakeAgent{}, &fakeSiteAgent{}
	m := &Monitor{Agent: ag, Store: st, SiteAgent: sa, SiteStore: st, Now: clock}

	var busy, idle uint64

	// 31 readings 15 s apart: 30 points (+15 s … +7 m 30 s), the last 11
	// in the open bucket from base+5m.
	for i := range 31 {
		busy, idle = busy+25, idle+75
		ag.stats = stats(busy, idle, 0, uint64(i)*1500)
		sa.set(agentapi.SiteUsage{Name: "shop", CPUUsec: uint64(i) * 3_750_000, MemoryBytes: 300, MemoryKnown: true})
		m.Sample(ctx)
		m.SampleSites(ctx)

		if i < 30 {
			now = now.Add(SampleEvery)
		}
	}

	before, _, err := m.Series(ctx, Range1h)
	if err != nil || len(before) != 30 {
		t.Fatalf("before: %d points %v", len(before), err)
	}

	// The restart: a minute later, a new Monitor on the same store.
	now = now.Add(time.Minute)
	ag.stats = stats(busy+50, idle+150, 0, 31*1500)
	m2 := &Monitor{Agent: ag, Store: st, SiteAgent: sa, SiteStore: st, Now: clock}
	m2.Restore(ctx)

	after, step, err := m2.Series(ctx, Range1h)
	if err != nil || step != 15 || len(after) != 30 {
		t.Fatalf("after: %d points step %d %v", len(after), step, err)
	}

	for i := range after {
		if !after[i].At.Equal(before[i].At) || after[i].CPUBusy != before[i].CPUBusy || after[i].CPUBusyMax != before[i].CPUBusyMax ||
			len(after[i].Net) != 1 || after[i].Net[0].Rx != before[i].Net[0].Rx {
			t.Fatalf("point %d: %+v, want %+v", i, after[i], before[i])
		}
	}

	pts, _, err := m2.SiteSeries(ctx, "shop", Range1h)
	if err != nil || len(pts) != 30 || pts[0].CPU != 25 || pts[0].Mem != 300 {
		t.Fatalf("site after: %d points %v", len(pts), err)
	}

	if r, err := m2.SiteRanking(ctx, Range1h, SortCPU); err != nil || len(r) != 1 || r[0].CPUAvg != 25 {
		t.Fatalf("ranking after: %+v %v", r, err)
	}

	// The open buckets came back with all their points.
	if m2.b5.n != 11 || !m2.b5.start.Equal(base.Add(5*time.Minute)) || m2.b1.n != 30 {
		t.Fatalf("host buckets: 5m %d from %v, 1h %d", m2.b5.n, m2.b5.start, m2.b1.n)
	}

	if b := m2.sites.b5["shop"]; b == nil || b.n != 11 {
		t.Fatalf("site bucket %+v", b)
	}

	// Sampling goes on: the first reading is only the new base, the
	// second adds a point to the restored ones.
	m2.Sample(ctx)

	now = now.Add(SampleEvery)
	ag.stats = stats(busy+75, idle+225, 0, 32*1500)

	m2.Sample(ctx)

	if pts, _, _ := m2.Series(ctx, Range1h); len(pts) != 31 {
		t.Fatalf("after sampling on: %d points", len(pts))
	}

	// A second Restore leaves a filled ring alone.
	m2.Restore(ctx)

	if pts, _, _ := m2.Series(ctx, Range1h); len(pts) != 31 {
		t.Fatalf("second restore: %d points", len(pts))
	}

	// Points older than an hour are neither restored nor kept by Prune.
	now = now.Add(time.Hour + time.Second)

	m2.Prune(ctx)

	m3 := &Monitor{Agent: ag, Store: st, SiteAgent: sa, SiteStore: st, Now: clock}
	m3.Restore(ctx)

	if pts, _, _ := m3.Series(ctx, Range1h); len(pts) != 0 {
		t.Fatalf("old points restored: %d", len(pts))
	}

	if got, err := st.HostLiveSamples(ctx, time.Time{}); err != nil || len(got) != 0 {
		t.Fatalf("after prune %d %v", len(got), err)
	}
}

// failingLive fails every read of the stored 15 s points.
type failingLive struct{ *store.Store }

func (failingLive) HostLiveSamples(context.Context, time.Time) ([]store.HostSample, error) {
	return nil, errors.New("disk")
}

func TestRestoreError(t *testing.T) {
	now := time.Unix(3_000_000, 0).UTC()
	m := &Monitor{Agent: &fakeAgent{}, Store: failingLive{openStore(t)}, Now: func() time.Time { return now }}
	m.Restore(t.Context())

	if pts, _, err := m.Series(t.Context(), Range1h); err != nil || len(pts) != 0 {
		t.Fatalf("%+v %v", pts, err)
	}
}
