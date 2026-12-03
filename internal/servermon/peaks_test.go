// SPDX-License-Identifier: AGPL-3.0-or-later

package servermon

import (
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

// A tier point keeps the highest 15 s values of its step next to the
// averages (ADR-0052 addendum 1), so one spike survives the 5 min and 1 h
// tiers; a 1 h point takes the peaks of the 15 s points, not of 5 min
// averages.
func TestBucketPeaks(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	var b5, b1 bucket

	var last5, last1 store.HostSample

	for i := range 20 { // five minutes of 15 s points
		h := store.HostSample{
			At: start.Add(time.Duration(i) * SampleEvery), CPUBusy: 2, CPUIOWait: 1, Load1: 0.1, MemUsed: 100,
			Net: []store.HostNetSample{{Name: "eth0", Rx: 10, Tx: 10}},
		}
		if i == 7 {
			h.CPUBusy, h.Load1, h.MemUsed = 82, 3, 900
			h.Net[0].Tx = 2_000_010
		}

		h.FillPeaks()

		for _, p := range feed(&b5, store.HostTier5m, h) {
			last5 = p.h
		}

		for _, p := range feed(&b1, store.HostTier1h, h) {
			last1 = p.h
		}
	}

	for name, p := range map[string]store.HostSample{"5m": last5, "1h": last1} {
		if p.CPUBusy != 6 || p.CPUBusyMax != 82 || p.Load1Max != 3 || p.MemUsedMax != 900 || p.CPUIOWaitMax != 1 {
			t.Fatalf("%s %+v", name, p)
		}

		if n := p.Net[0]; n.Tx != 100_010 || n.TxMax != 2_000_010 || n.RxMax != 10 {
			t.Fatalf("%s net %+v", name, n)
		}
	}

	// The next step starts without the old peak.
	pts := feed(&b5, store.HostTier5m, store.HostSample{At: start.Add(5 * time.Minute), CPUBusy: 1})
	if len(pts) != 1 || pts[0].h.CPUBusyMax != 82 {
		t.Fatalf("closed %+v", pts)
	}

	for range 3 {
		pts = feed(&b5, store.HostTier5m, store.HostSample{At: start.Add(5*time.Minute + SampleEvery), CPUBusy: 1})
	}

	if len(pts) != 1 || pts[0].h.CPUBusyMax != 1 {
		t.Fatalf("new step %+v", pts)
	}
}

func TestSiteBucketPeaks(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	buckets := map[string]*siteBucket{}

	var last store.SiteSample

	for i := range 8 {
		p := store.SiteSample{Site: "shop", At: start.Add(time.Duration(i) * SampleEvery), CPU: 1, Mem: 10, HTTPOut: 100}
		if i == 3 {
			p.CPU, p.Mem, p.HTTPOut, p.IOWrite = 41, 50, 8100, 800
		}

		for _, q := range feedSite(buckets, store.HostTier5m, p) {
			last = q
		}
	}

	if last.CPU != 6 || last.CPUMax != 41 || last.MemMax != 50 || last.HTTPOut != 1100 || last.HTTPOutMax != 8100 || last.IOWriteMax != 800 || last.IOReadMax != 0 {
		t.Fatalf("%+v", last)
	}
}

// Disk I/O (ADR-0052 addendum 2): rates come from the counters of the
// same disk in two samples; a disk without counters stays without I/O,
// and a tier point averages the rates and keeps their peaks.
func TestDiskIO(t *testing.T) {
	t0 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	disk := func(name string, rd, wr, busy uint64) agentapi.HostDisk {
		return agentapi.HostDisk{Name: name, TotalBytes: 100, FreeBytes: 40, IO: &agentapi.HostDiskIO{ReadBytes: rd, WriteBytes: wr, BusyMs: busy}}
	}

	prev := agentapi.HostStats{Disks: []agentapi.HostDisk{disk("root", 1000, 2000, 100), {Name: "pool", TotalBytes: 10}, disk("new", 0, 0, 0)}}
	cur := agentapi.HostStats{Disks: []agentapi.HostDisk{
		disk("root", 1000+15*300, 2000+15*600, 100+1500), // 1.5 s busy in 15 s
		{Name: "pool", TotalBytes: 10},
		disk("new", 0, 0, 0),
		disk("added", 5, 5, 5), // not in prev
	}}
	cur.Disks[2].IO = nil // counters gone (remount)

	h, ok := Derive(t0, prev, t0.Add(15*time.Second), cur)
	if !ok || len(h.Disks) != 4 {
		t.Fatalf("%v %+v", ok, h.Disks)
	}

	if d := h.Disks[0]; !d.IO || d.Read != 300 || d.Write != 600 || d.Busy != 10 || d.Used != 60 || d.WriteMax != 600 {
		t.Fatalf("root %+v", d)
	}

	for _, d := range h.Disks[1:] {
		if d.IO || d.Read != 0 || d.Busy != 0 {
			t.Fatalf("%s %+v", d.Name, d)
		}
	}

	// A counter that went back gives no rate.
	back := agentapi.HostStats{Disks: []agentapi.HostDisk{disk("root", 10, 2000+15*600, 100)}}
	if h, _ := Derive(t0, prev, t0.Add(15*time.Second), back); h.Disks[0].IO {
		t.Fatalf("reset %+v", h.Disks[0])
	}

	// Busy is capped at 100 %.
	full := agentapi.HostStats{Disks: []agentapi.HostDisk{disk("root", 1000, 2000, 100+20000)}}
	if h, _ := Derive(t0, prev, t0.Add(15*time.Second), full); h.Disks[0].Busy != 100 {
		t.Fatalf("busy %+v", h.Disks[0])
	}

	var b bucket

	var last store.HostSample

	for i := range 4 {
		p := store.HostSample{At: t0.Add(time.Duration(i) * SampleEvery), Disks: []store.HostDiskSample{
			{Name: "root", Used: uint64(i), IO: true, Read: 100, Write: 10, Busy: 2},
			{Name: "pool", Used: 7},
		}}
		if i == 2 {
			p.Disks[0].Write, p.Disks[0].Busy = 410, 50
		}

		if i == 3 {
			p.Disks[0].IO, p.Disks[0].Read, p.Disks[0].Write, p.Disks[0].Busy = false, 0, 0, 0 // a sample without rate
		}

		for _, q := range feed(&b, store.HostTier5m, p) {
			last = q.h
		}
	}

	if r := last.Disks[0]; !r.IO || r.Used != 3 || r.Read != 75 || r.Write != 107.5 || r.WriteMax != 410 || r.BusyMax != 50 || r.ReadMax != 100 {
		t.Fatalf("root %+v", r)
	}

	if p := last.Disks[1]; p.IO || p.Read != 0 || p.Used != 7 {
		t.Fatalf("pool %+v", p)
	}
}
