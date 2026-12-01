// SPDX-License-Identifier: AGPL-3.0-or-later

package phpctl

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sysconf"
)

func TestServicesRefuseOddUnitsAndActions(t *testing.T) {
	var s Services

	for _, u := range []string{
		"", "sshd.service", "systemd-journald.service", "nginx", "nginx.service --now", "-H host",
		"hostashi-valkey@.service", "hostashi-valkey@Blog.service", "hostashi-valkey@../x.service",
		"hostashi-php-8.4@.service", "hostashi-backup.service", "hostashi-files@blog.service",
	} {
		if err := s.Action(t.Context(), u, agentapi.ServiceRestart); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("unit %q: %v", u, err)
		}

		if _, err := s.Show(t.Context(), []string{"nginx.service", u}); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("show %q: %v", u, err)
		}
	}

	for _, a := range []string{"", "enable", "disable", "mask", "kill", "Start", "reload-or-restart"} {
		if err := s.Action(t.Context(), "nginx.service", a); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("action %q: %v", a, err)
		}
	}

	many := make([]string, MaxShowUnits+1)
	for i := range many {
		many[i] = "nginx.service"
	}

	if _, err := s.Show(t.Context(), many); err == nil {
		t.Error("too many units accepted")
	}

	if st, err := s.Show(t.Context(), nil); err != nil || len(st) != 0 {
		t.Errorf("empty show: %v %v", st, err)
	}
}

func TestServiceCatalogUnitsAllowed(t *testing.T) {
	for _, svc := range agentapi.Services {
		if svc.Unit != "" && !serviceUnitAllowed(svc.Unit) {
			t.Errorf("catalog unit %s refused", svc.Unit)
		}
	}

	for _, u := range []string{"hostashi-php-8.4@blog.service", "hostashi-valkey@shop.service"} {
		if !serviceUnitAllowed(u) {
			t.Errorf("%s refused", u)
		}
	}
}

func TestParseShow(t *testing.T) {
	out := `Id=nginx.service
LoadState=loaded
ActiveState=active
SubState=running
UnitFileState=enabled
Result=success
NRestarts=3
MainPID=812
MemoryCurrent=12582912
ActiveEnterTimestamp=@1763737445
ExecMainStartTimestamp=@1763737444

Id=fail2ban.service
LoadState=not-found
ActiveState=inactive
SubState=dead
UnitFileState=
Result=success
NRestarts=0
MainPID=0
MemoryCurrent=[not set]
ActiveEnterTimestamp=
ExecMainStartTimestamp=

Id=mariadb.service
LoadState=loaded
ActiveState=failed
SubState=failed
UnitFileState=enabled
Result=exit-code
NRestarts=x
MainPID=-1
MemoryCurrent=18446744073709551615
ActiveEnterTimestamp=n/a
ExecMainStartTimestamp=Fri 2026-11-21 15:04:04 CET
Evil=1
`

	st, err := ParseShow(out, []string{"nginx.service", "fail2ban.service", "mariadb.service"})
	if err != nil {
		t.Fatal(err)
	}

	want0 := agentapi.ServiceState{
		Unit: "nginx.service", Installed: true, Load: "loaded", Active: "active", Sub: "running", UnitFile: "enabled",
		Result: "success", NRestarts: 3, MainPID: 812, MemoryBytes: 12582912, MemoryKnown: true,
		ActiveSince: time.Unix(1763737445, 0).UTC(), StartedAt: time.Unix(1763737444, 0).UTC(),
	}

	if st[0] != want0 {
		t.Errorf("nginx: %+v", st[0])
	}

	if st[1] != (agentapi.ServiceState{Unit: "fail2ban.service"}) {
		t.Errorf("missing unit: %+v", st[1])
	}

	want2 := agentapi.ServiceState{Unit: "mariadb.service", Installed: true, Load: "loaded", Active: "failed", Sub: "failed", UnitFile: "enabled", Result: "exit-code"}
	if st[2] != want2 {
		t.Errorf("odd values: %+v", st[2])
	}

	// Odd values in enum fields are dropped.
	st, err = ParseShow("Id=nginx.service\nLoadState=loaded\nActiveState=hacked\nSubState=Run ning\nUnitFileState=weird\nResult=a=b\n", []string{"nginx.service"})
	if err != nil || st[0].Active != "" || st[0].Sub != "" || st[0].UnitFile != "" || st[0].Result != "" || !st[0].Installed {
		t.Errorf("%+v %v", st, err)
	}

	if _, err := ParseShow(out, []string{"nginx.service"}); err == nil {
		t.Error("block count mismatch accepted")
	}

	if _, err := ParseShow("Id=ssh.service\nLoadState=loaded\n", []string{"nginx.service"}); err == nil {
		t.Error("block of another unit accepted")
	}
}

type fakeServiceBus struct {
	states []sysconf.UnitState
	err    error
	asked  []string
}

func (f *fakeServiceBus) ServiceStates(_ context.Context, names []string) ([]sysconf.UnitState, error) {
	f.asked = names

	return f.states, f.err
}

func TestBusServicesShow(t *testing.T) {
	bus := &fakeServiceBus{states: []sysconf.UnitState{
		{
			Name: "nginx.service", Load: "loaded", Active: "active", Sub: "running", UnitFile: "enabled",
			Result: "success", NRestarts: 1, MainPID: 812, MemoryCurrent: 12 << 20,
			ActiveEnter: 1_763_737_445_123_456, ExecMainStart: 1_763_737_440_000_000,
		},
		{Name: "hostashi-php-8.4@blog.service", Load: "loaded", Active: "inactive", Sub: "dead", UnitFile: "enabled", MemoryCurrent: ^uint64(0)},
		{Name: "clamav-daemon.service", Load: "not-found", Active: "inactive", Sub: "dead", MemoryCurrent: ^uint64(0)},
		// Values ParseShow does not accept are dropped, newlines too.
		{Name: "fail2ban.service", Load: "loaded", Active: "exploded", Sub: "a\nActiveState=active", Result: "x y", MemoryCurrent: ^uint64(0)},
	}}

	units := []string{"nginx.service", "hostashi-php-8.4@blog.service", "clamav-daemon.service", "fail2ban.service"}

	got, err := BusServices{Bus: bus}.Show(t.Context(), units)
	if err != nil {
		t.Fatal(err)
	}

	want := []agentapi.ServiceState{
		{
			Unit: "nginx.service", Installed: true, Load: "loaded", Active: "active", Sub: "running", UnitFile: "enabled",
			Result: "success", NRestarts: 1, MainPID: 812, MemoryBytes: 12 << 20, MemoryKnown: true,
			ActiveSince: time.Unix(1_763_737_445, 0).UTC(), StartedAt: time.Unix(1_763_737_440, 0).UTC(),
		},
		{Unit: "hostashi-php-8.4@blog.service", Installed: true, Load: "loaded", Active: "inactive", Sub: "dead", UnitFile: "enabled"},
		{Unit: "clamav-daemon.service"},
		{Unit: "fail2ban.service", Installed: true, Load: "loaded"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	if !slices.Equal(bus.asked, units) {
		t.Fatalf("asked %v", bus.asked)
	}
}

func TestBusServicesShowRefuses(t *testing.T) {
	bus := &fakeServiceBus{}
	s := BusServices{Bus: bus}

	if _, err := s.Show(t.Context(), []string{"nginx.service", "sshd.service"}); err == nil || bus.asked != nil {
		t.Fatalf("odd unit: %v, asked %v", err, bus.asked)
	}

	if _, err := s.Show(t.Context(), make([]string, MaxShowUnits+1)); err == nil || bus.asked != nil {
		t.Fatalf("too many: %v", err)
	}

	got, err := s.Show(t.Context(), nil)
	if err != nil || got == nil || len(got) != 0 || bus.asked != nil {
		t.Fatalf("none: %v, %v", got, err)
	}
}

func TestBusServicesShowBadAnswer(t *testing.T) {
	for name, bus := range map[string]*fakeServiceBus{
		"error":       {err: errors.New("access denied")},
		"short":       {states: []sysconf.UnitState{}},
		"other unit":  {states: []sysconf.UnitState{{Name: "mariadb.service", Load: "loaded"}}},
		"empty names": {states: []sysconf.UnitState{{Load: "loaded"}}},
	} {
		if _, err := (BusServices{Bus: bus}).Show(t.Context(), []string{"nginx.service"}); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
