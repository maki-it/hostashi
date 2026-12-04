// SPDX-License-Identifier: AGPL-3.0-or-later

package sitestats

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// MemoryParts split a working set (memory.current minus inactive_file) so
// that Processes + Shared + Cache + Kernel is the working set.
type MemoryParts struct {
	Processes uint64 // memory.stat anon: what the processes allocated
	Shared    uint64 // shmem: shared memory and tmpfs (OPcache, PrivateTmp)
	Cache     uint64 // active_file: file cache in use
	Kernel    uint64 // the rest: kernel memory and pages on no LRU list
}

// Add sums two splits.
func (p MemoryParts) Add(o MemoryParts) MemoryParts {
	return MemoryParts{p.Processes + o.Processes, p.Shared + o.Shared, p.Cache + o.Cache, p.Kernel + o.Kernel}
}

// UnitMemory is one cgroup below a site's slice, or the site user's slice
// of SSH and SFTP sessions.
type UnitMemory struct {
	Name        string // the unit or slice, for example hostashi-php-8.4@shop.service
	InUse       uint64
	Reclaimable uint64 // inactive_file, not in InUse
	Parts       MemoryParts
	PIDs        []int
}

// ProcMemory is what one process maps, from /proc/<pid>/smaps_rollup.
type ProcMemory struct {
	PID     int
	Name    string // comm, printable ASCII only
	Cmdline string // the first bytes of the command line, for the FPM role
	Rss     uint64
	Pss     uint64
	Private uint64 // Private_Clean + Private_Dirty
	Swap    uint64
	Started time.Time
}

// unitNameRe is the name of a cgroup directory the agent reports. systemd
// escapes characters in slice names as \xNN.
var unitNameRe = regexp.MustCompile(`^[A-Za-z0-9@._:\\-]{1,200}\.(?:service|scope|slice)$`)

// maxPIDs bounds the processes read of one cgroup tree.
const maxPIDs = 1000

// ReadUnitMemory reads one cgroup directory, including the processes of
// the cgroups below it. A missing directory is (zero, false, nil).
func ReadUnitMemory(dir string) (UnitMemory, bool, error) {
	u, ok, err := readMemory(dir)
	if err != nil || !ok {
		return u, ok, err
	}

	if err := collectPIDs(dir, &u.PIDs, 0); err != nil {
		return u, false, err
	}

	return u, true, nil
}

// readMemory reads the memory of one cgroup directory without its
// processes.
func readMemory(dir string) (UnitMemory, bool, error) {
	u := UnitMemory{Name: filepath.Base(dir)}

	cur, ok, err := readUint(filepath.Join(dir, "memory.current"))
	if err != nil || !ok {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}

		return u, false, err
	}

	kv, _, err := readKV(filepath.Join(dir, "memory.stat"))
	if err != nil {
		return u, false, err
	}

	u.Reclaimable = min(kv["inactive_file"], cur)
	u.InUse = cur - u.Reclaimable
	u.Parts = splitMemory(u.InUse, kv)

	return u, true, nil
}

// splitMemory splits a working set; Kernel takes what anon, shmem and
// active_file leave, so the parts always add up.
func splitMemory(inUse uint64, kv map[string]uint64) MemoryParts {
	var p MemoryParts

	left := inUse
	take := func(n uint64) uint64 {
		n = min(n, left)
		left -= n

		return n
	}

	p.Processes = take(kv["anon"])
	p.Shared = take(kv["shmem"])
	p.Cache = take(kv["active_file"])
	p.Kernel = left

	return p
}

// collectPIDs adds the processes of dir and the cgroups below it.
func collectPIDs(dir string, out *[]int, depth int) error {
	b, _, err := readFile(filepath.Join(dir, "cgroup.procs"))
	if err != nil {
		return err
	}

	for f := range strings.FieldsSeq(string(b)) {
		if len(*out) >= maxPIDs {
			return nil
		}

		if pid, err := strconv.Atoi(f); err == nil && pid > 0 {
			*out = append(*out, pid)
		}
	}

	if depth >= 4 {
		return nil
	}

	ents, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	for _, e := range ents {
		if e.IsDir() && unitNameRe.MatchString(e.Name()) {
			if err := collectPIDs(filepath.Join(dir, e.Name()), out, depth+1); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}

	return nil
}

// ReadSliceMemory reads the units directly below a site's slice, sorted by
// name. Directories with other names are skipped.
func ReadSliceMemory(slice string) ([]UnitMemory, error) {
	ents, err := os.ReadDir(slice)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var out []UnitMemory

	for _, e := range ents {
		if !e.IsDir() || !unitNameRe.MatchString(e.Name()) {
			continue
		}

		u, ok, err := ReadUnitMemory(filepath.Join(slice, e.Name()))
		if err != nil {
			return nil, err
		}

		if ok {
			out = append(out, u)
		}
	}

	slices.SortFunc(out, func(a, b UnitMemory) int { return strings.Compare(a.Name, b.Name) })

	// The slice also holds what units that ended left behind: when a
	// cgroup goes away the kernel moves its file cache and shared memory
	// to the parent. Cron jobs, deploys, an import or a PHP pool stopped
	// by on-demand mode leave it there, so the slice's own numbers count
	// more than its units. That rest is one more entry, named after the
	// slice, so the sum matches the usage chart.
	if total, ok, err := readMemory(slice); err != nil {
		return nil, err
	} else if ok {
		if rest := leftOver(total, out); rest.InUse > 0 || rest.Reclaimable > 0 {
			out = append(out, rest)
		}
	}

	return out, nil
}

// leftOver is total minus its units, each part at least zero.
func leftOver(total UnitMemory, units []UnitMemory) UnitMemory {
	var sum UnitMemory

	for _, u := range units {
		sum.Parts = sum.Parts.Add(u.Parts)
		sum.Reclaimable += u.Reclaimable
	}

	sub := func(a, b uint64) uint64 {
		if a > b {
			return a - b
		}

		return 0
	}

	rest := UnitMemory{Name: total.Name, Reclaimable: sub(total.Reclaimable, sum.Reclaimable)}
	rest.Parts = MemoryParts{
		Processes: sub(total.Parts.Processes, sum.Parts.Processes),
		Shared:    sub(total.Parts.Shared, sum.Parts.Shared),
		Cache:     sub(total.Parts.Cache, sum.Parts.Cache),
		Kernel:    sub(total.Parts.Kernel, sum.Parts.Kernel),
	}
	rest.InUse = rest.Parts.Processes + rest.Parts.Shared + rest.Parts.Cache + rest.Parts.Kernel

	return rest
}

// Procs reads processes below procRoot (/proc). A process that is gone or
// cannot be read is skipped: workers come and go while the list is read.
type Procs struct {
	Root string // default /proc
	HZ   int64  // clock ticks of /proc/<pid>/stat, default 100

	// Allocated returns the bytes allocated to a file; nil stats it. Tests
	// set it because the blocks of a file depend on the file system.
	Allocated func(path string) (uint64, error)

	boot time.Time
}

func (p *Procs) path(parts ...string) string {
	root := p.Root
	if root == "" {
		root = "/proc"
	}

	return filepath.Join(append([]string{root}, parts...)...)
}

// Read returns the memory of a process; ok is false when it is gone.
func (p *Procs) Read(pid int) (ProcMemory, bool) {
	id := strconv.Itoa(pid)
	out := ProcMemory{PID: pid}

	b, ok, err := readFile(p.path(id, "smaps_rollup"))
	if err != nil || !ok {
		return out, false
	}

	for line := range strings.SplitSeq(string(b), "\n") {
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}

		f := strings.Fields(v)
		if len(f) != 2 || f[1] != "kB" {
			continue
		}

		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}

		n *= 1024

		switch k {
		case "Rss":
			out.Rss = n
		case "Pss":
			out.Pss = n
		case "Private_Clean", "Private_Dirty":
			out.Private += n
		case "Swap":
			out.Swap = n
		}
	}

	if c, ok, _ := readFile(p.path(id, "comm")); ok {
		out.Name = printable(strings.TrimSpace(string(c)), 15)
	}

	if c, ok, _ := readFile(p.path(id, "cmdline")); ok {
		out.Cmdline = printable(string(bytes.ReplaceAll(c, []byte{0}, []byte{' '})), 64)
	}

	out.Started = p.started(id)

	return out, true
}

// started is field 22 of /proc/<pid>/stat after boot; zero when unknown.
func (p *Procs) started(id string) time.Time {
	if p.boot.IsZero() {
		b, ok, _ := readFile(p.path("stat"))
		if ok {
			for line := range strings.SplitSeq(string(b), "\n") {
				if v, ok := strings.CutPrefix(line, "btime "); ok {
					if n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
						p.boot = time.Unix(n, 0).UTC()
					}
				}
			}
		}
	}

	if p.boot.IsZero() {
		return time.Time{}
	}

	b, ok, _ := readFile(p.path(id, "stat"))
	if !ok {
		return time.Time{}
	}

	// The name in brackets may hold spaces and brackets itself.
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return time.Time{}
	}

	f := strings.Fields(string(b[i+1:]))
	// f[0] is field 3 (state), so field 22 is f[19].
	if len(f) < 20 {
		return time.Time{}
	}

	ticks, err := strconv.ParseInt(f[19], 10, 64)
	if err != nil {
		return time.Time{}
	}

	hz := p.HZ
	if hz <= 0 {
		hz = 100
	}

	return p.boot.Add(time.Duration(ticks) * time.Second / time.Duration(hz))
}

// printable keeps printable ASCII and cuts s to n bytes.
func printable(s string, n int) string {
	b := make([]byte, 0, min(len(s), n))

	for i := 0; i < len(s) && len(b) < n; i++ {
		c := s[i]
		if c < 0x20 || c > 0x7e {
			c = '?'
		}

		b = append(b, c)
	}

	return strings.TrimSpace(string(b))
}

// kindOf tells what a unit of a site is by its name.
func kindOf(unit string) agentapi.MemoryUnitKind {
	switch {
	case strings.HasPrefix(unit, unitPrefix):
		return agentapi.MemoryUnitPHP
	case strings.HasPrefix(unit, "hostashi-valkey@"):
		return agentapi.MemoryUnitCache
	case strings.HasPrefix(unit, "hostashi-node@"), strings.HasPrefix(unit, "hostashi-python@"), strings.HasPrefix(unit, "hostashi-app@"):
		return agentapi.MemoryUnitApp
	case strings.HasPrefix(unit, "hostashi-cron-"):
		return agentapi.MemoryUnitCron
	case strings.HasPrefix(unit, "hostashi-files@"):
		return agentapi.MemoryUnitFiles
	case strings.HasPrefix(unit, "hostashi-deploy@"), strings.HasPrefix(unit, "hostashi-build@"):
		return agentapi.MemoryUnitDeploy
	case strings.HasPrefix(unit, "hostashi-site-") && strings.HasSuffix(unit, ".slice"):
		return agentapi.MemoryUnitEnded
	case strings.HasPrefix(unit, "user-") && strings.HasSuffix(unit, ".slice"):
		return agentapi.MemoryUnitSessions
	default:
		return agentapi.MemoryUnitOther
	}
}

// roleOf tells an FPM master from its workers by the title FPM gives them.
func roleOf(kind agentapi.MemoryUnitKind, cmdline string) agentapi.MemoryRole {
	if kind == agentapi.MemoryUnitPHP {
		switch {
		case strings.HasPrefix(cmdline, "php-fpm: master"):
			return agentapi.MemoryRoleMaster
		case strings.HasPrefix(cmdline, "php-fpm: pool"):
			return agentapi.MemoryRoleWorker
		}
	}

	return agentapi.MemoryRoleProcess
}

func partsOf(p MemoryParts) agentapi.MemoryParts {
	return agentapi.MemoryParts{Processes: p.Processes, Shared: p.Shared, Cache: p.Cache, Kernel: p.Kernel}
}

// addParts sums two splits of the answer.
func addParts(a, b agentapi.MemoryParts) agentapi.MemoryParts {
	return agentapi.MemoryParts{
		Processes: a.Processes + b.Processes, OPcache: a.OPcache + b.OPcache, Shared: a.Shared + b.Shared,
		Cache: a.Cache + b.Cache, Kernel: a.Kernel + b.Kernel,
	}
}

// withOPcache takes the OPcache of a PHP unit's master out of the unit's
// shared memory (ADR-0090). The OPcache pages are charged to the cgroup of
// the worker that wrote them first, so they normally are part of the unit's
// shmem; if not, only the unit's shmem moves and the unit says so.
func withOPcache(u *agentapi.MemoryUnit, oc OPcache) {
	u.OPcacheMax = oc.Max

	used := oc.Used
	if used > u.Shared {
		used, u.OPcacheCapped = u.Shared, true
	}

	u.OPcache = used
	u.Shared -= used
}

// SplitSiteMemory turns the units of a site into the agent's answer: the
// sum, the units and the processes, the largest private memory first and
// at most agentapi.MaxMemoryProcesses of them.
func SplitSiteMemory(units []UnitMemory, procs *Procs, now time.Time) agentapi.SiteMemoryResponse {
	out := agentapi.SiteMemoryResponse{At: now.UTC(), Units: make([]agentapi.MemoryUnit, 0, len(units)), ProcessList: []agentapi.MemoryProcess{}}

	var sum agentapi.MemoryParts

	for _, u := range units {
		kind := kindOf(u.Name)
		out.InUse += u.InUse
		out.Reclaimable += u.Reclaimable
		unit := agentapi.MemoryUnit{MemoryParts: partsOf(u.Parts), Kind: kind, Unit: u.Name, InUse: u.InUse}
		opcacheRead := false

		for _, pid := range u.PIDs {
			p, ok := procs.Read(pid)
			if !ok {
				continue
			}

			role := roleOf(kind, p.Cmdline)

			if role == agentapi.MemoryRoleMaster && !opcacheRead {
				if oc, ok := procs.OPcache(pid); ok {
					withOPcache(&unit, oc)

					opcacheRead = true
				}
			}

			out.ProcessList = append(out.ProcessList, agentapi.MemoryProcess{
				PID: p.PID, Kind: kind, Role: role, Name: p.Name,
				Private: p.Private, Pss: p.Pss, Rss: p.Rss, Swap: p.Swap, StartedAt: p.Started,
			})
		}

		sum = addParts(sum, unit.MemoryParts)
		out.Units = append(out.Units, unit)
	}

	out.MemoryParts = sum

	slices.SortStableFunc(out.ProcessList, func(a, b agentapi.MemoryProcess) int {
		if a.Private != b.Private {
			if a.Private > b.Private {
				return -1
			}

			return 1
		}

		return a.PID - b.PID
	})

	if len(out.ProcessList) > agentapi.MaxMemoryProcesses {
		out.ProcessList, out.Truncated = out.ProcessList[:agentapi.MaxMemoryProcesses], true
	}

	return out
}
