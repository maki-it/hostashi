// SPDX-License-Identifier: AGPL-3.0-or-later

package sitestats

import (
	"bufio"
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

// maxOPcacheMappings bounds the shared mappings counted as OPcache in one
// master: one for the cache, one more if JIT keeps its own buffer.
const maxOPcacheMappings = 8

// minOPcacheMapping is the smallest shared mapping counted as OPcache.
// PHP-FPM keeps its scoreboard in a shared /dev/zero mapping too, a few
// KiB; OPcache needs at least 8 MiB (opcache.memory_consumption).
const minOPcacheMapping = 1 << 20

// maxMapsLines bounds the lines of /proc/<pid>/maps read: an FPM master
// with its extensions has a few hundred to a few thousand.
const maxMapsLines = 100000

// opcacheRangeRe is the address range of a line of /proc/<pid>/maps, which
// is also the name of its entry in map_files.
var opcacheRangeRe = regexp.MustCompile(`^[0-9a-f]{1,16}-[0-9a-f]{1,16}$`)

// OPcache is the OPcache of one PHP-FPM master (ADR-0090).
type OPcache struct {
	Used uint64 // bytes of the shared segment held in RAM
	Max  uint64 // size of the segment, opcache.memory_consumption
}

// OPcache reads the OPcache of the PHP-FPM master pid: its shared,
// anonymous mappings ("/dev/zero (deleted)" with the shared flag). The size
// comes from maps; the memory in use is the allocated blocks of the shared
// object behind the mapping, read through map_files, because the workers,
// not the master, write to it. ok is false when the master is gone or has
// no such mapping.
func (p *Procs) OPcache(pid int) (OPcache, bool) {
	id := strconv.Itoa(pid)

	file, err := os.Open(p.path(id, "maps"))
	if err != nil {
		return OPcache{}, false
	}

	defer file.Close()

	var (
		out   OPcache
		found int
	)

	sc := bufio.NewScanner(file)

	for lines := 0; lines < maxMapsLines && sc.Scan(); lines++ {
		f := strings.Fields(sc.Text())
		// range perms offset dev inode path..., the path being "/dev/zero (deleted)".
		if len(f) != 7 || f[5] != "/dev/zero" || f[6] != "(deleted)" || len(f[1]) != 4 || f[1][3] != 's' {
			continue
		}

		if !opcacheRangeRe.MatchString(f[0]) {
			continue
		}

		lo, hi, _ := strings.Cut(f[0], "-")

		start, err1 := strconv.ParseUint(lo, 16, 64)
		end, err2 := strconv.ParseUint(hi, 16, 64)

		if err1 != nil || err2 != nil || end <= start || end-start < minOPcacheMapping {
			continue
		}

		if found >= maxOPcacheMappings {
			break
		}

		found++

		out.Max += end - start

		if n, err := p.allocated(p.path(id, "map_files", f[0])); err == nil {
			out.Used += min(n, end-start)
		}
	}

	return out, found > 0
}

// allocated returns the bytes allocated to the file behind path, following
// the link: for a shared memory object these are the pages it holds.
func (p *Procs) allocated(path string) (uint64, error) {
	if p.Allocated != nil {
		return p.Allocated(path)
	}

	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}

	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("sitestats: no stat_t")
	}

	// st_blocks counts 512-byte units, whatever the file system's block size.
	return uint64(st.Blocks) * 512, nil //nolint:gosec // st_blocks is never negative
}
