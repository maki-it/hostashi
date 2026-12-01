// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"testing"
	"time"
)

// The 5 min and 1 h points keep their peaks (ADR-0052 addendum 1); a row
// from before migration 0081 has none and reads back with its averages.
func TestSamplePeaks(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	base := time.Unix(2_000_000, 0).UTC()

	h := HostSample{
		At: base, CPUBusy: 5, CPUIOWait: 1, Load1: 0.2, MemUsed: 100,
		CPUBusyMax: 80, CPUIOWaitMax: 9, Load1Max: 1.5, MemUsedMax: 400,
		Net: []HostNetSample{{Name: "eth0", Rx: 10, Tx: 20, RxMax: 1000, TxMax: 2_000_000}},
	}
	if err := s.PutHostSample(ctx, HostTier5m, h); err != nil {
		t.Fatal(err)
	}

	// A peak below its value is raised to the value when stored.
	low := HostSample{At: base.Add(5 * time.Minute), CPUBusy: 30, CPUBusyMax: 10, Net: []HostNetSample{{Name: "eth0", Rx: 5}}}
	if err := s.PutHostSample(ctx, HostTier5m, low); err != nil {
		t.Fatal(err)
	}

	if low.Net[0].RxMax != 0 {
		t.Fatal("PutHostSample changed the caller's slice")
	}

	if _, err := s.w.ExecContext(ctx, `INSERT INTO host_samples (tier, at, cpu_busy, cpu_iowait, cpu_steal, load1, mem_used, mem_total,
		swap_used, swap_total, disks, net) VALUES (300, ?, 7, 2, 0, 0.4, 50, 100, 0, 0, '[]', '[{"name":"eth0","rx":3,"tx":4}]')`,
		base.Add(10*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}

	got, err := s.HostSamples(ctx, HostTier5m, base)
	if err != nil || len(got) != 3 {
		t.Fatalf("%+v %v", got, err)
	}

	if g := got[0]; g.CPUBusyMax != 80 || g.CPUIOWaitMax != 9 || g.Load1Max != 1.5 || g.MemUsedMax != 400 || g.Net[0].RxMax != 1000 || g.Net[0].TxMax != 2_000_000 {
		t.Fatalf("peaks %+v", g)
	}

	if g := got[1]; g.CPUBusyMax != 30 || g.Net[0].RxMax != 5 {
		t.Fatalf("raised %+v", g)
	}

	if g := got[2]; g.CPUBusyMax != 7 || g.CPUIOWaitMax != 2 || g.Load1Max != 0.4 || g.MemUsedMax != 50 || g.Net[0].RxMax != 3 || g.Net[0].TxMax != 4 {
		t.Fatalf("old row %+v", g)
	}

	if _, err := s.CreateSite(ctx, "shop", "default", "", []string{"shop.example.com"}, base); err != nil {
		t.Fatal(err)
	}

	p := SiteSample{
		Site: "shop", At: base, CPU: 5, Mem: 100, IORead: 1, IOWrite: 2, HTTPIn: 3, HTTPOut: 4,
		CPUMax: 90, MemMax: 300, IOReadMax: 10, IOWriteMax: 20, HTTPInMax: 30, HTTPOutMax: 40,
	}
	if err := s.PutSiteSamples(ctx, HostTier5m, []SiteSample{p}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.w.ExecContext(ctx, `INSERT INTO site_samples (site_id, tier, at, cpu, mem, cache, tasks, io_read, io_write, http_req, http_in, http_out)
		SELECT id, 300, ?, 8, 500, 0, 0, 1, 1, 0, 1, 1 FROM sites WHERE name = 'shop'`, base.Add(5*time.Minute).Unix()); err != nil {
		t.Fatal(err)
	}

	sites, err := s.SiteSamples(ctx, HostTier5m, "shop", base)
	if err != nil || len(sites) != 2 {
		t.Fatalf("%+v %v", sites, err)
	}

	if sites[0] != p {
		t.Fatalf("site peaks %+v", sites[0])
	}

	if g := sites[1]; g.CPUMax != 8 || g.MemMax != 500 || g.HTTPOutMax != 1 {
		t.Fatalf("old site row %+v", g)
	}

	// The ranking's peaks are the highest 15 s values, also next to old rows.
	totals, err := s.SiteTotals(ctx, HostTier5m, base)
	if err != nil || len(totals) != 1 {
		t.Fatalf("%+v %v", totals, err)
	}

	if tt := totals[0]; tt.CPUMax != 90 || tt.MemMax != 500 {
		t.Fatalf("totals %+v", tt)
	}
}
