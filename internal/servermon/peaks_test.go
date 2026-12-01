// SPDX-License-Identifier: AGPL-3.0-or-later

package servermon

import (
	"testing"
	"time"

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
