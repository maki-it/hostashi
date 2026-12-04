// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"math"
	"testing"
	"time"
)

func TestHostLiveSamples(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	base := time.Unix(2_000_000, 0).UTC()

	h := HostSample{
		At: base, CPUBusy: 12, Load1: 0.5, MemUsed: 100, MemTotal: 1000,
		Disks: []HostDiskSample{{Name: "/", Total: 10, Used: 5, IO: true, Read: 7}},
		Net:   []HostNetSample{{Name: "eth0", Rx: 3, Tx: 4}},
	}
	if err := s.PutHostLiveSample(ctx, h); err != nil {
		t.Fatal(err)
	}

	// Same time again replaces; nil slices are stored as empty lists.
	h2 := HostSample{At: base.Add(15 * time.Second), CPUBusy: 40}
	for _, p := range []HostSample{h2, {At: base.Add(15 * time.Second), CPUBusy: 50}} {
		if err := s.PutHostLiveSample(ctx, p); err != nil {
			t.Fatal(err)
		}
	}

	got, err := s.HostLiveSamples(ctx, base)
	if err != nil || len(got) != 2 {
		t.Fatalf("%+v %v", got, err)
	}

	if g := got[0]; !g.At.Equal(base) || g.CPUBusy != 12 || g.CPUBusyMax != 12 || g.MemTotal != 1000 ||
		len(g.Disks) != 1 || g.Disks[0].Read != 7 || len(g.Net) != 1 || g.Net[0].TxMax != 4 {
		t.Fatalf("first %+v", g)
	}

	if g := got[1]; g.CPUBusy != 50 || g.Net == nil || g.Disks == nil {
		t.Fatalf("second %+v", g)
	}

	if got, err := s.HostLiveSamples(ctx, base.Add(time.Second)); err != nil || len(got) != 1 {
		t.Fatalf("since %+v %v", got, err)
	}

	if err := s.PruneLiveSamples(ctx, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	if got, _ := s.HostLiveSamples(ctx, time.Time{}); len(got) != 1 || got[0].CPUBusy != 50 {
		t.Fatalf("after prune %+v", got)
	}
}

func TestSiteLiveSamples(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	base := time.Unix(2_000_000, 0).UTC()

	for _, name := range []string{"shop", "blog"} {
		if _, err := s.CreateSite(ctx, name, "default", "", []string{name + ".example.com"}, base); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.PutSiteLiveSamples(ctx, nil); err != nil {
		t.Fatal(err)
	}

	err := s.PutSiteLiveSamples(ctx, []SiteSample{
		{Site: "shop", At: base, CPU: 50, Mem: 100, HTTPReq: 2},
		{Site: "shop", At: base.Add(15 * time.Second), CPU: 60, IORead: math.NaN(), HTTPOut: math.Inf(1)},
		{Site: "blog", At: base, CPU: 5},
		{Site: "gone", At: base, CPU: 99}, // not in the store: skipped
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.SiteLiveSamples(ctx, base)
	if err != nil || len(got) != 2 || len(got["shop"]) != 2 || len(got["blog"]) != 1 {
		t.Fatalf("%+v %v", got, err)
	}

	if p := got["shop"][0]; p.Site != "shop" || !p.At.Equal(base) || p.CPU != 50 || p.CPUMax != 50 || p.Mem != 100 || p.HTTPReq != 2 {
		t.Fatalf("shop %+v", p)
	}

	if p := got["shop"][1]; p.CPU != 60 || p.IORead != 0 || p.HTTPOut != 0 {
		t.Fatalf("shop later %+v", p)
	}

	if err := s.DeleteSite(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if err := s.PruneLiveSamples(ctx, base.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	got, err = s.SiteLiveSamples(ctx, time.Time{})
	if err != nil || len(got) != 1 || len(got["shop"]) != 1 || got["shop"][0].CPU != 60 {
		t.Fatalf("after delete and prune %+v %v", got, err)
	}
}
