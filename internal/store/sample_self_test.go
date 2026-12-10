// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"
)

// Hostashi's own use is kept per point (ADR-0052 addendum 4); a row from
// before migration 0091 reads back without it, and a broken value is an
// error, not a silent zero.
func TestSampleSelf(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	base := time.Unix(2_000_000, 0).UTC()

	h := HostSample{At: base, Self: []HostSelfSample{
		{Part: "panel", CPU: 2, Mem: 100, Units: 1},
		{Part: "jobs", CPU: 10, CPUMax: 90, Mem: 5, MemMax: 50, Units: 2},
	}}
	if err := s.PutHostSample(ctx, HostTier5m, h); err != nil {
		t.Fatal(err)
	}

	if h.Self[0].CPUMax != 0 {
		t.Fatal("PutHostSample changed the caller's slice")
	}

	if _, err := s.w.ExecContext(ctx, `INSERT INTO host_samples (tier, at, cpu_busy, cpu_iowait, cpu_steal, load1, mem_used, mem_total,
		swap_used, swap_total, disks, net) VALUES (300, ?, 7, 2, 0, 0.4, 50, 100, 0, 0, '[]', '[]')`,
		base.Add(5*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}

	got, err := s.HostSamples(ctx, HostTier5m, base)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}

	if p := got[0].Self; len(p) != 2 || p[0] != (HostSelfSample{Part: "panel", CPU: 2, CPUMax: 2, Mem: 100, MemMax: 100, Units: 1}) ||
		p[1] != (HostSelfSample{Part: "jobs", CPU: 10, CPUMax: 90, Mem: 5, MemMax: 50, Units: 2}) {
		t.Fatalf("self %+v", p)
	}

	if got[1].Self != nil {
		t.Fatalf("old row %+v", got[1].Self)
	}

	if _, err := s.w.ExecContext(ctx, `UPDATE host_samples SET self = 'nope' WHERE at = ?`, base.Unix()); err != nil {
		t.Fatal(err)
	}

	if _, err := s.HostSamples(ctx, HostTier5m, base); err == nil {
		t.Fatal("broken self read without error")
	}
}
