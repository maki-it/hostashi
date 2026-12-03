// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/doctor"
	"github.com/maki-it/hostashi/internal/netaddrs"
)

// Files the host facts come from, relative to systemOps.root.
const (
	osRelease   = "/etc/os-release"
	procStat    = "/proc/stat"
	procCPUInfo = "/proc/cpuinfo"
	procMemInfo = "/proc/meminfo"
)

// maxHostFile bounds the files read for the host facts; /proc/cpuinfo
// grows by about 1 KiB per processor [E].
const maxHostFile = 4 << 20

// uname returns the kernel release and machine.
func uname() (release, machine string) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return "", ""
	}

	return unix.ByteSliceToString(u.Release[:]), unix.ByteSliceToString(u.Machine[:])
}

// host collects the machine's facts. Nothing here fails the answer: a
// value that cannot be read stays empty and the reason goes to the log.
func (o *systemOps) host(ctx context.Context) agentapi.SystemHost {
	var h agentapi.SystemHost

	if b, err := o.readHostFile(osRelease); err == nil {
		vals := doctor.ParseOSRelease(b)

		h.OS = vals["PRETTY_NAME"]
		if h.OS == "" {
			h.OS = strings.TrimSpace(vals["NAME"] + " " + vals["VERSION_ID"])
		}
	} else {
		o.log.WarnContext(ctx, "system: read os-release", "err", err)
	}

	un := o.uname
	if un == nil {
		un = uname
	}

	h.Kernel, h.Arch = un()

	if b, err := o.readHostFile(procStat); err == nil {
		h.CPUs = countCPUs(b)
	}

	if b, err := o.readHostFile(procCPUInfo); err == nil {
		h.CPUModel = cpuModel(b)
	}

	if b, err := o.readHostFile(procMemInfo); err == nil {
		h.MemoryBytes = memTotal(b)
	}

	addrs := o.ifAddrs
	if addrs == nil {
		addrs = net.InterfaceAddrs
	}

	ifs, err := addrs()
	if err != nil {
		o.log.WarnContext(ctx, "system: read the interface addresses", "err", err)

		return h
	}

	h.IPv4, h.IPv6, h.NAT = hostAddrs(ifs)

	return h
}

func (o *systemOps) readHostFile(p string) ([]byte, error) {
	f, err := os.Open(o.path(p))
	if err != nil {
		return nil, err
	}
	defer f.Close()

	return io.ReadAll(io.LimitReader(f, maxHostFile))
}

// countCPUs counts the "cpuN" lines of /proc/stat: one per online
// processor.
func countCPUs(b []byte) int {
	n := 0

	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		f, _, _ := strings.Cut(sc.Text(), " ")
		if rest, ok := strings.CutPrefix(f, "cpu"); ok && rest != "" {
			if _, err := strconv.Atoi(rest); err == nil {
				n++
			}
		}
	}

	return n
}

// cpuModel returns the first "model name" of /proc/cpuinfo, with runs of
// spaces collapsed; "" when there is none (most ARM kernels).
func cpuModel(b []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if ok && strings.TrimSpace(k) == "model name" {
			v = strings.Join(strings.Fields(v), " ")
			if len(v) > 128 {
				v = v[:128]
			}

			return v
		}
	}

	return ""
}

// memTotal returns MemTotal of /proc/meminfo in bytes.
func memTotal(b []byte) uint64 {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		rest, ok := strings.CutPrefix(sc.Text(), "MemTotal:")
		if !ok {
			continue
		}

		f := strings.Fields(rest)
		if len(f) == 0 {
			return 0
		}

		kb, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil || kb > 1<<50 {
			return 0
		}

		return kb * 1024
	}

	return 0
}

// hostAddrs splits the public addresses of ifs into IPv4 and IPv6 and
// reports NAT: a private IPv4 address and no public one.
func hostAddrs(ifs []net.Addr) (v4, v6 []string, nat bool) {
	v4, v6 = []string{}, []string{}

	for _, a := range netaddrs.Filter(ifs) {
		switch {
		case a.Is4() && len(v4) < agentapi.MaxHostAddrs:
			v4 = append(v4, a.String())
		case a.Is6() && len(v6) < agentapi.MaxHostAddrs:
			v6 = append(v6, a.String())
		}
	}

	if len(v4) > 0 {
		return v4, v6, false
	}

	for _, a := range ifs {
		n, ok := a.(*net.IPNet)
		if !ok {
			continue
		}

		if p, ok := netip.AddrFromSlice(n.IP); ok && p.Unmap().Is4() && p.Unmap().IsPrivate() {
			return v4, v6, true
		}
	}

	return v4, v6, false
}
