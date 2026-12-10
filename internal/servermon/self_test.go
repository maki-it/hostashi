// SPDX-License-Identifier: AGPL-3.0-or-later

package servermon

import (
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

func unit(part, name string, usec, mem uint64) agentapi.SelfUnit {
	return agentapi.SelfUnit{Part: part, Unit: name, CPUUsec: usec, MemoryBytes: mem, MemoryKnown: true}
}

func TestDeriveSelf(t *testing.T) {
	prev := []agentapi.SelfUnit{
		unit(agentapi.SelfPanel, "hostashi.service", 1_000_000, 50),
		unit(agentapi.SelfAgent, "hostashi-agent.service", 5_000_000, 70),
		unit(agentapi.SelfJobs, "hostashi-backup-site@a.service", 90_000_000, 400), // ends
		unit(agentapi.SelfJobs, "hostashi-scan@a.service", 2_000_000, 10),
	}
	cur := []agentapi.SelfUnit{
		unit(agentapi.SelfPanel, "hostashi.service", 1_500_000, 60),             // 0.5 s in 10 s: 5 %
		unit(agentapi.SelfAgent, "hostashi-agent.service", 1_000_000, 30),       // restarted: 1 s counts
		unit(agentapi.SelfJobs, "hostashi-scan@a.service", 7_000_000, 20),       // 5 s
		unit(agentapi.SelfJobs, "hostashi-backup-site@b.service", 3_000_000, 5), // new: 3 s
	}

	got := deriveSelf(prev, cur, 10)
	want := []store.HostSelfSample{
		{Part: agentapi.SelfPanel, CPU: 5, Mem: 60, Units: 1},
		{Part: agentapi.SelfAgent, CPU: 10, Mem: 30, Units: 1},
		{Part: agentapi.SelfJobs, CPU: 80, Mem: 25, Units: 2},
	}

	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}

	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, got[i], want[i])
		}
	}

	// No job running: the part is there with zero; the database tool only
	// when it runs.
	got = deriveSelf(nil, []agentapi.SelfUnit{unit(agentapi.SelfAdminer, "hostashi-adminer.service", 0, 9)}, 15)
	if len(got) != 4 || got[0] != (store.HostSelfSample{Part: agentapi.SelfPanel}) || got[1].Part != agentapi.SelfAgent ||
		got[2] != (store.HostSelfSample{Part: agentapi.SelfAdminer, Mem: 9, Units: 1}) || got[3] != (store.HostSelfSample{Part: agentapi.SelfJobs}) {
		t.Fatalf("%+v", got)
	}

	// An agent without the field: no parts at all.
	if got := deriveSelf(prev, nil, 15); got != nil {
		t.Fatalf("%+v", got)
	}
}

func TestSelfTiers(t *testing.T) {
	st := openStore(t)
	ag := &fakeAgent{}
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	m := &Monitor{Agent: ag, Store: st, Now: func() time.Time { return now }}
	ctx := t.Context()

	var busy, idle, panel uint64

	for i := range 21 { // 5 min of 15 s samples and the first of the next step
		busy, idle, panel = busy+25, idle+75, panel+1_500_000 // 10 % of a core
		s := stats(busy, idle, 0, 0)
		s.Self = []agentapi.SelfUnit{unit(agentapi.SelfPanel, "hostashi.service", panel, uint64(100+i))}

		// A backup runs for the second and third sample only.
		if i == 1 || i == 2 {
			s.Self = append(s.Self, unit(agentapi.SelfJobs, "hostashi-backup.service", uint64(i)*15_000_000, 1000))
		}

		ag.stats = s

		m.Sample(ctx)

		now = now.Add(SampleEvery)
	}

	live, _, err := m.Series(ctx, Range1h)
	if err != nil || len(live) != 20 || live[0].Self[0].CPU != 10 || live[0].Self[0].CPUMax != 10 {
		t.Fatalf("1h %+v %v", live, err)
	}

	if j := live[1].Self[2]; j.Part != agentapi.SelfJobs || j.CPU != 100 || j.Units != 1 {
		t.Fatalf("job %+v", live[1].Self)
	}

	five, _, err := m.Series(ctx, Range24h)
	if err != nil || len(five) == 0 {
		t.Fatal(err)
	}

	p := five[0]
	if len(p.Self) != 3 || p.Self[0].Part != agentapi.SelfPanel || p.Self[0].CPU < 9.99 || p.Self[0].CPU > 10.01 {
		t.Fatalf("5m %+v", p.Self)
	}

	// 19 points in the first step; the job ran in two of them at 100 %.
	jobs := p.Self[2]
	if jobs.CPUMax != 100 || jobs.Units != 1 || jobs.MemMax != 1000 || jobs.CPU < 200.0/19-0.01 || jobs.CPU > 200.0/19+0.01 {
		t.Fatalf("jobs %+v", jobs)
	}

	// The stored row reads back the same way after a restart.
	m2 := &Monitor{Agent: ag, Store: st, Now: func() time.Time { return now }}

	again, _, err := m2.Series(ctx, Range24h)
	if err != nil || len(again[0].Self) != 3 || again[0].Self[2] != jobs {
		t.Fatalf("stored %+v %v", again, err)
	}
}
