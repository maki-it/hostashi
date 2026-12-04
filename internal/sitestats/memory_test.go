// SPDX-License-Identifier: AGPL-3.0-or-later

package sitestats

import (
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

const mib = 1 << 20

// memStat is a memory.stat with the fields the split reads.
func memStat(anon, file, shmem, active, inactive uint64) string {
	return fmt.Sprintf("anon %d\nfile %d\nkernel 0\nshmem %d\nactive_file %d\ninactive_file %d\nslab 1024\n", anon, file, shmem, active, inactive)
}

// fakeProc writes a process below a fake /proc.
func fakeProc(t *testing.T, root string, pid int, comm, cmdline string, rssKB, pssKB, privCleanKB, privDirtyKB, startTicks int) {
	t.Helper()

	writeFiles(t, filepath.Join(root, strconv.Itoa(pid)), map[string]string{
		"comm":    comm + "\n",
		"cmdline": cmdline + "\x00",
		"smaps_rollup": fmt.Sprintf("55d0e0000000-7ffd00000000 ---p 00000000 00:00 0 [rollup]\nRss: %d kB\nPss: %d kB\nPss_Anon: 1 kB\nShared_Clean: 9 kB\nPrivate_Clean: %d kB\nPrivate_Dirty: %d kB\nSwap: 0 kB\n",
			rssKB, pssKB, privCleanKB, privDirtyKB),
		// The name holds a space and a bracket, as a process may choose.
		"stat": fmt.Sprintf("%d (%s) x) S 1 1 1 0 -1 4194560 100 0 0 0 1 1 0 0 20 0 1 0 %d 1000 100\n", pid, comm, startTicks),
	})
}

func TestReadSiteMemory(t *testing.T) {
	tmp := t.TempDir()
	slice := filepath.Join(tmp, "cg", "hostashi-site-shop.slice")
	proc := filepath.Join(tmp, "proc")

	// The slice's own files are ignored; only its units count.
	writeFiles(t, slice, map[string]string{"memory.current": "1\n", "memory.stat": memStat(0, 0, 0, 0, 0)})
	writeFiles(t, filepath.Join(slice, "hostashi-php-8.4@shop.service"), map[string]string{
		// 200 MiB: 100 anon, 90 file (30 shmem, 40 active, 20 inactive), 10 kernel.
		"memory.current": strconv.Itoa(200 * mib),
		"memory.stat":    memStat(100*mib, 90*mib, 30*mib, 40*mib, 20*mib),
		"cgroup.procs":   "10\n11\n12\n",
	})
	writeFiles(t, filepath.Join(slice, "hostashi-valkey@shop.service"), map[string]string{
		"memory.current": strconv.Itoa(10 * mib),
		"memory.stat":    memStat(8*mib, 1*mib, 0, 1*mib, 0),
		"cgroup.procs":   "20\n",
	})
	// Not a unit: skipped. A unit without memory accounting: skipped.
	writeFiles(t, filepath.Join(slice, "not a unit"), map[string]string{"memory.current": "5\n"})
	writeFiles(t, filepath.Join(slice, "hostashi-node@shop.service"), map[string]string{"cgroup.procs": "30\n"})

	user := filepath.Join(tmp, "cg", "user-1003.slice")
	writeFiles(t, user, map[string]string{"memory.current": strconv.Itoa(4 * mib), "memory.stat": memStat(2*mib, 1*mib, 1*mib, 0, 0)})
	writeFiles(t, filepath.Join(user, "session-7.scope"), map[string]string{"cgroup.procs": "40\n"})

	writeFiles(t, proc, map[string]string{"stat": "cpu 1 2 3\nbtime 1764000000\n"})
	fakeProc(t, proc, 10, "php-fpm8.4", "php-fpm: master process (/var/lib/hostashi-agent/php/shop.conf)", 40000, 15000, 4000, 4000, 100)
	fakeProc(t, proc, 11, "php-fpm8.4", "php-fpm: pool shop", 120000, 70000, 1000, 60000, 5000)
	fakeProc(t, proc, 12, "php-fpm8.4", "php-fpm: pool shop", 60000, 20000, 0, 10000, 6000)
	fakeProc(t, proc, 20, "valkey-server", "/usr/bin/valkey-server", 9000, 9000, 0, 8000, 200)
	fakeProc(t, proc, 40, "sftp-server\x1b", "/usr/lib/openssh/sftp-server", 3000, 1000, 0, 800, 9000)
	// pid 30 belongs to the unit without accounting and has no /proc entry.

	units, err := ReadSliceMemory(slice)
	if err != nil {
		t.Fatal(err)
	}

	u, ok, err := ReadUnitMemory(user)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}

	units = append(units, u)

	now := time.Date(2026, 12, 3, 18, 0, 0, 0, time.UTC)
	got := SplitSiteMemory(units, &Procs{Root: proc}, now)

	if len(got.Units) != 3 {
		t.Fatalf("units %+v", got.Units)
	}

	php := got.Units[0]
	if php.Kind != agentapi.MemoryUnitPHP || php.InUse != 180*mib ||
		php.Processes != 100*mib || php.Shared != 30*mib || php.Cache != 40*mib || php.Kernel != 10*mib {
		t.Fatalf("php %+v", php)
	}

	if got.Units[1].Kind != agentapi.MemoryUnitCache || got.Units[2].Kind != agentapi.MemoryUnitSessions {
		t.Fatalf("kinds %+v", got.Units)
	}

	if got.InUse != 180*mib+10*mib+4*mib || got.Reclaimable != 20*mib {
		t.Fatalf("sum %d %d", got.InUse, got.Reclaimable)
	}

	if s := got.Processes + got.Shared + got.Cache + got.Kernel; s != got.InUse {
		t.Fatalf("parts add up to %d, not %d", s, got.InUse)
	}

	if len(got.ProcessList) != 5 {
		t.Fatalf("processes %+v", got.ProcessList)
	}

	w := got.ProcessList[0]
	if w.PID != 11 || w.Role != agentapi.MemoryRoleWorker || w.Private != 61000*1024 || w.Pss != 70000*1024 || w.Rss != 120000*1024 || w.Name != "php-fpm8.4" {
		t.Fatalf("largest %+v", w)
	}

	if want := time.Unix(1764000000, 0).Add(50 * time.Second).UTC(); !w.StartedAt.Equal(want) {
		t.Fatalf("started %s, want %s", w.StartedAt, want)
	}

	roles := map[int]agentapi.MemoryRole{}
	names := map[int]string{}

	for _, p := range got.ProcessList {
		roles[p.PID], names[p.PID] = p.Role, p.Name
	}

	if roles[10] != agentapi.MemoryRoleMaster || roles[20] != agentapi.MemoryRoleProcess || roles[40] != agentapi.MemoryRoleProcess {
		t.Fatalf("roles %v", roles)
	}

	if names[40] != "sftp-server?" {
		t.Fatalf("control character kept: %q", names[40])
	}
}

func TestSplitSiteMemoryTruncates(t *testing.T) {
	proc := t.TempDir()
	u := UnitMemory{Name: "hostashi-php-8.4@shop.service"}

	for pid := 1; pid <= agentapi.MaxMemoryProcesses+5; pid++ {
		fakeProc(t, proc, pid, "php-fpm8.4", "php-fpm: pool shop", 100, 100, 0, pid, 1)
		u.PIDs = append(u.PIDs, pid)
	}

	got := SplitSiteMemory([]UnitMemory{u}, &Procs{Root: proc}, time.Now())

	if !got.Truncated || len(got.ProcessList) != agentapi.MaxMemoryProcesses || got.ProcessList[0].PID != agentapi.MaxMemoryProcesses+5 {
		t.Fatalf("truncated %v, %d processes, first %d", got.Truncated, len(got.ProcessList), got.ProcessList[0].PID)
	}

	// Without btime the start stays unknown.
	if !got.ProcessList[0].StartedAt.IsZero() {
		t.Fatal("start without btime")
	}
}

func TestReadSliceMemoryMissing(t *testing.T) {
	units, err := ReadSliceMemory(filepath.Join(t.TempDir(), "gone.slice"))
	if err != nil || units != nil {
		t.Fatal(units, err)
	}

	if _, ok, err := ReadUnitMemory(filepath.Join(t.TempDir(), "gone.service")); ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestSplitMemoryClamps(t *testing.T) {
	// Counters read at slightly different moments may exceed the total.
	p := splitMemory(10, map[string]uint64{"anon": 8, "shmem": 5, "active_file": 5})
	if p.Processes != 8 || p.Shared != 2 || p.Cache != 0 || p.Kernel != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestKindOf(t *testing.T) {
	for unit, want := range map[string]agentapi.MemoryUnitKind{
		"hostashi-php-8.4@shop.service":     agentapi.MemoryUnitPHP,
		"hostashi-valkey@shop.service":      agentapi.MemoryUnitCache,
		"hostashi-node@shop.service":        agentapi.MemoryUnitApp,
		"hostashi-python@shop.service":      agentapi.MemoryUnitApp,
		"hostashi-app@shop.service":         agentapi.MemoryUnitApp,
		"hostashi-cron-shop-3.service":      agentapi.MemoryUnitCron,
		"hostashi-files@shop.service":       agentapi.MemoryUnitFiles,
		"hostashi-deploy@shop.service":      agentapi.MemoryUnitDeploy,
		"hostashi-build@shop.service":       agentapi.MemoryUnitDeploy,
		"user-1003.slice":                   agentapi.MemoryUnitSessions,
		"hostashi-wp-task@shop-1.service":   agentapi.MemoryUnitOther,
		"hostashi-python-venv@shop.service": agentapi.MemoryUnitOther,
		"hostashi-site-shop.slice":          agentapi.MemoryUnitEnded,
	} {
		if got := kindOf(unit); got != want {
			t.Errorf("%s: %s, want %s", unit, got, want)
		}
	}
}

func TestReadSliceMemoryLeftOver(t *testing.T) {
	slice := filepath.Join(t.TempDir(), "hostashi-site-shop.slice")

	// The slice counts 200 MiB, its only unit 14 MiB: ended units left
	// 170 MiB of file cache and 6 MiB of shared memory, as on web3.
	writeFiles(t, slice, map[string]string{
		"memory.current": strconv.Itoa(220 * mib),
		"memory.stat":    memStat(12*mib, 200*mib, 8*mib, 176*mib, 20*mib),
	})
	writeFiles(t, filepath.Join(slice, "hostashi-php-8.4@shop.service"), map[string]string{
		"memory.current": strconv.Itoa(14 * mib),
		"memory.stat":    memStat(11*mib, 3*mib, 2*mib, 0, 0),
		"cgroup.procs":   "10\n",
	})

	units, err := ReadSliceMemory(slice)
	if err != nil || len(units) != 2 {
		t.Fatal(units, err)
	}

	rest := units[1]
	if rest.Name != "hostashi-site-shop.slice" || len(rest.PIDs) != 0 || rest.Parts.Processes != 1*mib || rest.Parts.Shared != 6*mib ||
		rest.Parts.Cache != 176*mib || rest.Reclaimable != 20*mib {
		t.Fatalf("rest %+v", rest)
	}

	if units[0].InUse+rest.InUse != 200*mib {
		t.Fatalf("units add up to %d, the slice has %d", units[0].InUse+rest.InUse, 200*mib)
	}

	got := SplitSiteMemory(units, &Procs{Root: t.TempDir()}, time.Now())
	if got.InUse != 200*mib || got.Units[1].Kind != agentapi.MemoryUnitEnded {
		t.Fatalf("%+v", got)
	}

	// Nothing left over: no extra entry.
	writeFiles(t, slice, map[string]string{"memory.current": strconv.Itoa(14 * mib), "memory.stat": memStat(11*mib, 3*mib, 2*mib, 0, 0)})

	if units, err := ReadSliceMemory(slice); err != nil || len(units) != 1 {
		t.Fatal(units, err)
	}
}

func TestSiteMemoryOPcache(t *testing.T) {
	tmp := t.TempDir()
	slice := filepath.Join(tmp, "cg", "hostashi-site-shop.slice")
	proc := filepath.Join(tmp, "proc")

	writeFiles(t, slice, map[string]string{"memory.current": "1\n", "memory.stat": memStat(0, 0, 0, 0, 0)})
	writeFiles(t, filepath.Join(slice, "hostashi-php-8.4@shop.service"), map[string]string{
		"memory.current": strconv.Itoa(200 * mib),
		"memory.stat":    memStat(100*mib, 90*mib, 30*mib, 40*mib, 20*mib),
		"cgroup.procs":   "10\n11\n",
	})
	writeFiles(t, filepath.Join(slice, "hostashi-php-8.3@other.service"), map[string]string{
		"memory.current": strconv.Itoa(20 * mib),
		"memory.stat":    memStat(10*mib, 5*mib, 5*mib, 0, 0),
		"cgroup.procs":   "50\n",
	})

	fakeProc(t, proc, 10, "php-fpm8.4", "php-fpm: master process (/var/lib/hostashi-agent/php/shop.conf)", 40000, 15000, 4000, 4000, 100)
	fakeProc(t, proc, 11, "php-fpm8.4", "php-fpm: pool shop", 120000, 70000, 1000, 60000, 5000)
	fakeProc(t, proc, 50, "php-fpm8.3", "php-fpm: master process (/var/lib/hostashi-agent/php/other.conf)", 4000, 1500, 400, 400, 100)

	// 128 MiB cache segment, FPM's 4 KiB scoreboard, a private mapping of
	// /dev/zero (not shared), a library and a malformed range: only the
	// first counts.
	writeFiles(t, filepath.Join(proc, "10"), map[string]string{
		"maps": "" +
			"55d5ccc00000-55d5d4c00000 rw-s 00000000 00:01 2049                       /dev/zero (deleted)\n" +
			"7f317d8bf000-7f317d8c0000 rw-s 00000000 00:01 2050                       /dev/zero (deleted)\n" +
			"7f0000000000-7f0000100000 rw-p 00000000 00:01 2050                       /dev/zero (deleted)\n" +
			"7f1000000000-7f1000200000 r-xp 00000000 08:01 1234                       /usr/lib/php/20240924/opcache.so\n" +
			"zz-yy rw-s 00000000 00:01 2051 /dev/zero (deleted)\n",
	})
	// The other site's master: its segment holds more than its shared memory.
	writeFiles(t, filepath.Join(proc, "50"), map[string]string{"maps": "7f2000000000-7f2004000000 rw-s 00000000 00:01 9 /dev/zero (deleted)\n"})

	allocated := map[string]uint64{
		filepath.Join(proc, "10", "map_files", "55d5ccc00000-55d5d4c00000"): 24 * mib,
		filepath.Join(proc, "50", "map_files", "7f2000000000-7f2004000000"): 8 * mib,
	}
	procs := &Procs{Root: proc, Allocated: func(path string) (uint64, error) {
		n, ok := allocated[path]
		if !ok {
			return 0, fmt.Errorf("unexpected %s", path)
		}

		return n, nil
	}}

	units, err := ReadSliceMemory(slice)
	if err != nil {
		t.Fatal(err)
	}

	got := SplitSiteMemory(units, procs, time.Now())

	byUnit := map[string]agentapi.MemoryUnit{}
	for _, u := range got.Units {
		byUnit[u.Unit] = u
	}

	shop := byUnit["hostashi-php-8.4@shop.service"]
	if shop.OPcache != 24*mib || shop.Shared != 6*mib || shop.OPcacheMax != 128*mib || shop.OPcacheCapped {
		t.Fatalf("shop %+v", shop)
	}

	other := byUnit["hostashi-php-8.3@other.service"]
	if other.OPcache != 5*mib || other.Shared != 0 || other.OPcacheMax != 64*mib || !other.OPcacheCapped {
		t.Fatalf("other %+v", other)
	}

	if got.OPcache != 29*mib {
		t.Fatalf("sum opcache %d", got.OPcache)
	}

	if s := got.Processes + got.OPcache + got.Shared + got.Cache + got.Kernel; s != got.InUse {
		t.Fatalf("parts add up to %d, not %d", s, got.InUse)
	}
}

func TestOPcacheMissing(t *testing.T) {
	proc := t.TempDir()

	if _, ok := (&Procs{Root: proc}).OPcache(77); ok {
		t.Fatal("a gone process has an OPcache")
	}

	writeFiles(t, filepath.Join(proc, "78"), map[string]string{"maps": "7f1000000000-7f1000200000 r-xp 00000000 08:01 1234 /usr/lib/x.so\n"})

	if _, ok := (&Procs{Root: proc}).OPcache(78); ok {
		t.Fatal("no shared /dev/zero mapping but an OPcache")
	}

	// A segment whose blocks cannot be read still has a size.
	writeFiles(t, filepath.Join(proc, "79"), map[string]string{"maps": "7f2000000000-7f2000400000 rw-s 00000000 00:01 9 /dev/zero (deleted)\n"})

	oc, ok := (&Procs{Root: proc}).OPcache(79)
	if !ok || oc.Max != 4*mib || oc.Used != 0 {
		t.Fatalf("%+v %v", oc, ok)
	}
}
