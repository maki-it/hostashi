// SPDX-License-Identifier: AGPL-3.0-or-later

package sysconf

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

type call struct {
	dest, path, method string
	args               []any
}

type fakeBus struct {
	calls []call
	props map[string]any // "iface.name" -> value
	// units is the answer of ListUnitsByNames; unitProps holds the
	// properties of a unit object by path, then "iface.name".
	units     []unitStatus
	unitProps map[string]map[string]any
	batches   int // callMany calls
	zones     []string
	failed    []string // names ListUnitsFiltered returns
	loaded    []string // names GetUnit finds
	fail      string   // method that fails
	closed    int
}

func (f *fakeBus) call(_ context.Context, dest, path, method string, args []any, out ...any) error {
	f.calls = append(f.calls, call{dest, path, method, args})

	if method == f.fail {
		return dbus.Error{Name: "org.freedesktop.DBus.Error.AccessDenied"}
	}

	switch method {
	case propertiesGet:
		key := fmt.Sprint(args[0], ".", args[1])

		props := f.props
		if strings.HasPrefix(path, unitPathPrefix) {
			props = f.unitProps[path]
		}

		v, ok := props[key]
		if !ok {
			return fmt.Errorf("no property %s", key)
		}

		dst, ok := out[0].(*dbus.Variant)
		if !ok {
			return errors.New("out is not a variant")
		}

		*dst = dbus.MakeVariant(v)
	case timedateIface + ".ListTimezones":
		dst, ok := out[0].(*[]string)
		if !ok {
			return errors.New("out is not a string slice")
		}

		*dst = slices.Clone(f.zones)
	case systemdIface + ".ListUnitsByNames":
		dst, ok := out[0].(*[]unitStatus)
		if !ok {
			return errors.New("out is not a unit list")
		}

		*dst = slices.Clone(f.units)
	case systemdIface + ".GetUnit":
		if name, ok := args[0].(string); !ok || !slices.Contains(f.loaded, name) {
			return dbus.Error{Name: noSuchUnit}
		}

		dst, ok := out[0].(*dbus.ObjectPath)
		if !ok {
			return errors.New("out is not an object path")
		}

		*dst = dbus.ObjectPath(unitPathPrefix + "x")
	case systemdIface + ".ListUnitsFiltered":
		dst, ok := out[0].(*[]unitStatus)
		if !ok {
			return errors.New("out is not a unit list")
		}

		for _, n := range f.failed {
			*dst = append(*dst, unitStatus{Name: n, LoadState: "loaded", ActiveState: "failed", SubState: "failed", Path: "/org/freedesktop/systemd1/unit/x"})
		}
	default:
		if len(out) != 0 {
			return errors.New("unexpected out values")
		}
	}

	return nil
}

func (f *fakeBus) callMany(ctx context.Context, dest string, calls []multiCall) error {
	f.batches++

	for i := range calls {
		calls[i].err = f.call(ctx, dest, calls[i].path, calls[i].method, calls[i].args, &calls[i].out)
	}

	return nil
}

func (f *fakeBus) close() error { f.closed++; return nil }

func client(f *fakeBus) *Client {
	return &Client{dial: func() (caller, error) { return f, nil }}
}

func TestState(t *testing.T) {
	f := &fakeBus{props: map[string]any{
		hostnameIface + ".Hostname":        "web2",
		hostnameIface + ".StaticHostname":  "web2.example.org",
		timedateIface + ".Timezone":        "Europe/Berlin",
		timedateIface + ".NTPSynchronized": true,
	}}

	st, err := client(f).State(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	want := State{Hostname: "web2", StaticHostname: "web2.example.org", Timezone: "Europe/Berlin", NTPSynchronized: true}
	if st != want {
		t.Fatalf("got %+v", st)
	}

	if f.closed != 1 {
		t.Fatalf("closed %d times", f.closed)
	}

	for _, c := range f.calls {
		if c.method != propertiesGet {
			t.Fatalf("State called %s", c.method)
		}
	}
}

func TestStateWrongType(t *testing.T) {
	f := &fakeBus{props: map[string]any{hostnameIface + ".Hostname": uint32(1)}}
	if _, err := client(f).State(t.Context()); err == nil {
		t.Fatal("no error for a wrong type")
	}
}

func TestSetters(t *testing.T) {
	cases := []struct {
		name string
		run  func(*Client) error
		want []call
	}{
		{"timezone", func(c *Client) error { return c.SetTimezone(t.Context(), "Europe/Berlin") }, []call{
			{timedateDest, timedatePath, "org.freedesktop.timedate1.SetTimezone", []any{"Europe/Berlin", false}},
		}},
		{"hostname", func(c *Client) error { return c.SetHostname(t.Context(), "web3") }, []call{
			{hostnameDest, hostnamePath, "org.freedesktop.hostname1.SetStaticHostname", []any{"web3", false}},
			{hostnameDest, hostnamePath, "org.freedesktop.hostname1.SetHostname", []any{"web3", false}},
		}},
		{"reboot", func(c *Client) error { return c.Reboot(t.Context()) }, []call{
			{loginDest, loginPath, "org.freedesktop.login1.Manager.Reboot", []any{false}},
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBus{}
			if err := tc.run(client(f)); err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(f.calls, tc.want) {
				t.Fatalf("calls %+v, want %+v", f.calls, tc.want)
			}

			if f.closed != 1 {
				t.Fatalf("closed %d times", f.closed)
			}
		})
	}
}

func TestSetHostnameStopsAfterStaticFails(t *testing.T) {
	f := &fakeBus{fail: hostnameIface + ".SetStaticHostname"}
	if err := client(f).SetHostname(t.Context(), "web3"); err == nil {
		t.Fatal("no error")
	}

	if len(f.calls) != 1 {
		t.Fatalf("calls after the failure: %+v", f.calls)
	}
}

func TestTimezonesSorted(t *testing.T) {
	f := &fakeBus{zones: []string{"UTC", "Europe/Berlin", "America/New_York"}}

	zones, err := client(f).Timezones(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(zones, []string{"America/New_York", "Europe/Berlin", "UTC"}) {
		t.Fatalf("got %v", zones)
	}
}

func TestNoBus(t *testing.T) {
	c := &Client{dial: func() (caller, error) { return nil, errors.New("connection refused") }}
	if err := c.Reboot(t.Context()); !errors.Is(err, ErrNoBus) {
		t.Fatalf("got %v", err)
	}
}

func TestCanceledContextCallsNothing(t *testing.T) {
	f := &fakeBus{}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	if err := client(f).Reboot(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}

	if len(f.calls) != 0 {
		t.Fatalf("calls: %+v", f.calls)
	}
}

func TestFailedUnits(t *testing.T) {
	f := &fakeBus{failed: []string{"freshclam-once.service", "hostashi-cpscan@1.service"}}

	got, err := client(f).FailedUnits(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, f.failed) {
		t.Fatalf("got %v", got)
	}

	want := []call{{systemdDest, systemdPath, "org.freedesktop.systemd1.Manager.ListUnitsFiltered", []any{[]string{"failed"}}}}
	if !reflect.DeepEqual(f.calls, want) {
		t.Fatalf("calls %+v", f.calls)
	}

	if f.closed != 1 {
		t.Fatalf("closed %d times", f.closed)
	}
}

func TestFailedUnitsNone(t *testing.T) {
	got, err := client(&fakeBus{}).FailedUnits(t.Context())
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestFailedUnitsError(t *testing.T) {
	f := &fakeBus{fail: systemdIface + ".ListUnitsFiltered"}
	if _, err := client(f).FailedUnits(t.Context()); err == nil {
		t.Fatal("no error")
	}
}

// The real bus decodes the manager's answer into unitStatus.
func TestUnitStatusSignature(t *testing.T) {
	sig := dbus.SignatureOf([]unitStatus{})
	if sig.String() != "a(ssssssouso)" {
		t.Fatalf("signature %s", sig)
	}
}

func TestServiceStates(t *testing.T) {
	const nginx = unitPathPrefix + "nginx_2eservice"

	f := &fakeBus{
		units: []unitStatus{
			{Name: "nginx.service", LoadState: "loaded", ActiveState: "active", SubState: "running", Path: nginx},
			{Name: "gone.service", LoadState: "not-found", ActiveState: "inactive", SubState: "dead", Path: unitPathPrefix + "gone_2eservice"},
			// A path outside systemd's units is never read.
			{Name: "odd.service", LoadState: "loaded", ActiveState: "active", SubState: "running", Path: "/org/freedesktop/other"},
		},
		unitProps: map[string]map[string]any{nginx: {
			unitIface + ".UnitFileState":             "enabled",
			unitIface + ".ActiveEnterTimestamp":      uint64(1_763_737_445_000_000),
			serviceIface + ".Result":                 "success",
			serviceIface + ".NRestarts":              uint32(2),
			serviceIface + ".MainPID":                uint32(812),
			serviceIface + ".MemoryCurrent":          uint64(10 << 20),
			serviceIface + ".ExecMainStartTimestamp": "wrong type", // dropped
			serviceIface + ".TasksCurrent":           uint64(3),
			serviceIface + ".CPUUsageNSec":           uint64(1_500_000_000),
		}},
	}

	got, err := client(f).ServiceStates(t.Context(), []string{"gone.service", "nginx.service", "missing.service", "odd.service"})
	if err != nil {
		t.Fatal(err)
	}

	none := ^uint64(0)

	want := []UnitState{
		{Name: "gone.service", Load: "not-found", Active: "inactive", Sub: "dead", MemoryCurrent: none, TasksCurrent: none, CPUUsageNSec: none},
		{
			Name: "nginx.service", Load: "loaded", Active: "active", Sub: "running", UnitFile: "enabled", Result: "success",
			NRestarts: 2, MainPID: 812, MemoryCurrent: 10 << 20, ActiveEnter: 1_763_737_445_000_000,
			TasksCurrent: 3, CPUUsageNSec: 1_500_000_000,
		},
		{Name: "missing.service", Load: "not-found", MemoryCurrent: none, TasksCurrent: none, CPUUsageNSec: none},
		{Name: "odd.service", Load: "loaded", Active: "active", Sub: "running", MemoryCurrent: none, TasksCurrent: none, CPUUsageNSec: none},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	if f.calls[0].method != systemdIface+".ListUnitsByNames" || f.calls[0].path != systemdPath {
		t.Fatalf("first call %+v", f.calls[0])
	}

	// One list, then the nine properties of nginx in one batch.
	if len(f.calls) != 10 || f.batches != 1 || f.closed != 1 {
		t.Fatalf("%d calls, %d batches, closed %d", len(f.calls), f.batches, f.closed)
	}

	for _, c := range f.calls[1:] {
		if c.path != nginx || c.method != propertiesGet {
			t.Fatalf("call %+v", c)
		}
	}
}

func TestServiceStatesEmpty(t *testing.T) {
	f := &fakeBus{}

	got, err := client(f).ServiceStates(t.Context(), nil)
	if err != nil || got == nil || len(got) != 0 || len(f.calls) != 0 {
		t.Fatalf("got %v, %v, %d calls", got, err, len(f.calls))
	}
}

func TestServiceStatesTooMany(t *testing.T) {
	f := &fakeBus{}
	if _, err := client(f).ServiceStates(t.Context(), make([]string, MaxServiceUnits+1)); err == nil || len(f.calls) != 0 {
		t.Fatalf("err %v, %d calls", err, len(f.calls))
	}
}

func TestServiceStatesListFails(t *testing.T) {
	f := &fakeBus{fail: systemdIface + ".ListUnitsByNames"}
	if _, err := client(f).ServiceStates(t.Context(), []string{"nginx.service"}); err == nil {
		t.Fatal("no error")
	}
}

func TestServiceStatesNoBus(t *testing.T) {
	c := &Client{dial: func() (caller, error) { return nil, errors.New("no socket") }}
	if _, err := c.ServiceStates(t.Context(), []string{"nginx.service"}); !errors.Is(err, ErrNoBus) {
		t.Fatalf("err %v", err)
	}
}

func TestUnitLoaded(t *testing.T) {
	f := &fakeBus{loaded: []string{"hostashi-site-s0001.slice"}}

	got, err := client(f).UnitLoaded(t.Context(), "hostashi-site-s0001.slice")
	if err != nil || !got {
		t.Fatalf("loaded unit: %v, %v", got, err)
	}

	got, err = client(f).UnitLoaded(t.Context(), "hostashi-site-s0002.slice")
	if err != nil || got {
		t.Fatalf("unit systemd has not loaded: %v, %v", got, err)
	}

	if c := f.calls[0]; c.method != systemdIface+".GetUnit" || c.path != systemdPath || c.dest != systemdDest {
		t.Fatalf("call %+v", c)
	}

	if f.closed != 2 {
		t.Fatalf("closed %d connections, want 2", f.closed)
	}
}

func TestUnitLoadedErrors(t *testing.T) {
	f := &fakeBus{fail: systemdIface + ".GetUnit"}
	if _, err := client(f).UnitLoaded(t.Context(), "nginx.service"); err == nil {
		t.Fatal("a bus error must not read as not loaded")
	}

	for _, n := range []string{"", "a/b.service", "a\x00.service", strings.Repeat("a", 257)} {
		f := &fakeBus{}
		if _, err := client(f).UnitLoaded(t.Context(), n); err == nil || len(f.calls) != 0 {
			t.Errorf("%q: err %v, %d calls", n, err, len(f.calls))
		}
	}

	if _, err := (&Client{dial: func() (caller, error) { return nil, errors.New("no socket") }}).UnitLoaded(t.Context(), "nginx.service"); !errors.Is(err, ErrNoBus) {
		t.Fatalf("no bus: %v", err)
	}
}
