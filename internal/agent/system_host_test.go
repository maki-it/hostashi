// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"errors"
	"net"
	"path/filepath"
	"slices"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sysconf"
)

func ipNet(t *testing.T, s string) net.Addr {
	t.Helper()

	ip, n, err := net.ParseCIDR(s)
	if err != nil {
		t.Fatal(err)
	}

	n.IP = ip

	return n
}

func TestSystemHost(t *testing.T) {
	t.Parallel()

	o, root := newSystemOps(t, &fakeSystem{st: sysconf.State{Hostname: "web3", Timezone: "UTC"}})
	o.uname = func() (string, string) { return "6.12.48+deb13-amd64", "x86_64" }
	o.ifAddrs = func() ([]net.Addr, error) {
		return []net.Addr{
			ipNet(t, "127.0.0.1/8"), ipNet(t, "203.0.113.7/24"), ipNet(t, "10.0.0.2/24"),
			ipNet(t, "::1/128"), ipNet(t, "fe80::1/64"), ipNet(t, "2001:db8::10/64"), ipNet(t, "2001:db8::2/64"),
		}, nil
	}

	writeTestFile(t, filepath.Join(root, osRelease), "PRETTY_NAME=\"Debian GNU/Linux 13 (trixie)\"\nNAME=\"Debian GNU/Linux\"\nVERSION_ID=\"13\"\n")
	writeTestFile(t, filepath.Join(root, procStat), "cpu  1 2 3 4\ncpu0 1 2 3 4\ncpu1 1 2 3 4\ncpu2 1 2 3 4\ncpu3 1 2 3 4\nintr 1\ncpufoo 1\n")
	writeTestFile(t, filepath.Join(root, procCPUInfo), "processor\t: 0\nmodel name\t: AMD EPYC   9454P 48-Core Processor\n\nprocessor\t: 1\nmodel name\t: other\n")
	writeTestFile(t, filepath.Join(root, procMemInfo), "MemTotal:        8131232 kB\nMemFree:  100 kB\n")

	info, err := o.info(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := agentapi.SystemHost{
		OS: "Debian GNU/Linux 13 (trixie)", Kernel: "6.12.48+deb13-amd64", Arch: "x86_64",
		CPUs: 4, CPUModel: "AMD EPYC 9454P 48-Core Processor", MemoryBytes: 8131232 * 1024,
		IPv4: []string{"203.0.113.7"}, IPv6: []string{"2001:db8::2", "2001:db8::10"},
	}

	h := info.Host
	if h.OS != want.OS || h.Kernel != want.Kernel || h.Arch != want.Arch || h.CPUs != want.CPUs ||
		h.CPUModel != want.CPUModel || h.MemoryBytes != want.MemoryBytes || h.NAT ||
		!slices.Equal(h.IPv4, want.IPv4) || !slices.Equal(h.IPv6, want.IPv6) {
		t.Fatalf("got %+v\nwant %+v", h, want)
	}
}

func TestSystemHostMissing(t *testing.T) {
	t.Parallel()

	o, _ := newSystemOps(t, &fakeSystem{})
	o.uname = func() (string, string) { return "", "" }
	o.ifAddrs = func() ([]net.Addr, error) { return nil, errors.New("netlink refused") }

	info, err := o.info(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if h := info.Host; h.OS != "" || h.CPUs != 0 || h.MemoryBytes != 0 || h.CPUModel != "" || h.IPv4 != nil || h.NAT {
		t.Fatalf("got %+v", h)
	}
}

func TestSystemHostOSFallback(t *testing.T) {
	t.Parallel()

	o, root := newSystemOps(t, &fakeSystem{})
	o.uname = func() (string, string) { return "", "" }
	o.ifAddrs = func() ([]net.Addr, error) { return nil, nil }

	writeTestFile(t, filepath.Join(root, osRelease), "NAME=Ubuntu\nVERSION_ID='26.04'\n")

	if h := o.host(t.Context()); h.OS != "Ubuntu 26.04" {
		t.Fatalf("os %q", h.OS)
	}
}

func TestHostAddrs(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		in     []string
		v4, v6 []string
		nat    bool
	}{
		{"public", []string{"198.51.100.1/24", "10.0.0.1/8"}, []string{"198.51.100.1"}, []string{}, false},
		{"behind NAT", []string{"192.168.1.20/24", "2001:db8::1/64"}, []string{}, []string{"2001:db8::1"}, true},
		{"IPv6 only", []string{"127.0.0.1/8", "2001:db8::1/64"}, []string{}, []string{"2001:db8::1"}, false},
		{"nothing", nil, []string{}, []string{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var in []net.Addr
			for _, s := range tc.in {
				in = append(in, ipNet(t, s))
			}

			v4, v6, nat := hostAddrs(in)
			if !slices.Equal(v4, tc.v4) || !slices.Equal(v6, tc.v6) || nat != tc.nat {
				t.Fatalf("got %v %v %v", v4, v6, nat)
			}
		})
	}
}

func TestHostParsers(t *testing.T) {
	t.Parallel()

	if n := countCPUs([]byte("cpu 1\n")); n != 0 {
		t.Errorf("cpus %d", n)
	}

	if m := memTotal([]byte("MemTotal: x kB\n")); m != 0 {
		t.Errorf("mem %d", m)
	}

	if m := memTotal([]byte("MemTotal:\n")); m != 0 {
		t.Errorf("mem %d", m)
	}

	if m := cpuModel([]byte("processor : 0\nHardware : BCM2835\n")); m != "" {
		t.Errorf("model %q", m)
	}
}
