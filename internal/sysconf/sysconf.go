// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sysconf changes the server's time zone and hostname and reboots
// it through systemd's own services on the system bus (ADR-0060):
// systemd-timedated, systemd-hostnamed and systemd-logind. It also lists
// the failed units for hostashi doctor (ADR-0083) and reads the state of
// service units for the services page (ADR-0052) and whether a unit is
// loaded; all are reads of systemd's manager that change nothing.
//
// It is the only importer of the D-Bus library (depguard). A bus
// connection could reach any method of any service, so every bus name,
// object path, interface and method is a constant in this file and no
// function takes one as an argument. The agent runs as root, so polkit
// lets the calls through without a prompt; interactive is always false.
//
// The connection goes to the fixed system bus socket, not to an address
// from the environment, and lives for one call.
package sysconf

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"
)

// busAddress is the system bus of Debian and Ubuntu (dbus-daemon and
// dbus-broker listen there).
const busAddress = "unix:path=/run/dbus/system_bus_socket"

const (
	timedateDest  = "org.freedesktop.timedate1"
	timedatePath  = "/org/freedesktop/timedate1"
	timedateIface = "org.freedesktop.timedate1"

	hostnameDest  = "org.freedesktop.hostname1"
	hostnamePath  = "/org/freedesktop/hostname1"
	hostnameIface = "org.freedesktop.hostname1"

	loginDest  = "org.freedesktop.login1"
	loginPath  = "/org/freedesktop/login1"
	loginIface = "org.freedesktop.login1.Manager"

	systemdDest  = "org.freedesktop.systemd1"
	systemdPath  = "/org/freedesktop/systemd1"
	systemdIface = "org.freedesktop.systemd1.Manager"

	propertiesGet = "org.freedesktop.DBus.Properties.Get"
)

// ErrNoBus means the system bus cannot be reached: dbus is not installed
// or not running.
var ErrNoBus = errors.New("sysconf: the D-Bus system bus is not available")

// caller is the part of a bus connection this package uses.
type caller interface {
	call(ctx context.Context, dest, path, method string, args []any, out ...any) error
	// callMany sends all calls to dest without waiting for each answer
	// (at most maxInFlight at a time) and stores every answer in its out.
	// The error of each call is in its err.
	callMany(ctx context.Context, dest string, calls []multiCall) error
	close() error
}

// multiCall is one call of callMany whose answer is one variant (a
// property read).
type multiCall struct {
	path, method string
	args         []any
	out          dbus.Variant
	err          error
}

// maxInFlight bounds the calls callMany has sent but not seen answered.
// dbus-daemon's system bus allows 128 pending replies per connection.
const maxInFlight = 64

// Client talks to the three services. The zero value is not usable; use
// New.
type Client struct {
	dial func() (caller, error)
}

// New returns a client for the system bus.
func New() *Client { return &Client{dial: dialSystemBus} }

// State is what the services report now.
type State struct {
	Hostname        string // transient, the kernel's
	StaticHostname  string // /etc/hostname
	Timezone        string
	NTPSynchronized bool
}

func (c *Client) with(ctx context.Context, f func(caller) error) error {
	conn, err := c.dial()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoBus, err)
	}

	defer func() { _ = conn.close() }()

	if err := ctx.Err(); err != nil {
		return err
	}

	return f(conn)
}

func getProp[T any](ctx context.Context, conn caller, dest, path, iface, name string) (T, error) {
	var (
		v   dbus.Variant
		out T
	)

	if err := conn.call(ctx, dest, path, propertiesGet, []any{iface, name}, &v); err != nil {
		return out, fmt.Errorf("sysconf: read %s.%s: %w", iface, name, err)
	}

	out, ok := v.Value().(T)
	if !ok {
		return out, fmt.Errorf("sysconf: %s.%s has type %s", iface, name, v.Signature())
	}

	return out, nil
}

// State reads the hostnames, the time zone and the NTP state.
func (c *Client) State(ctx context.Context) (State, error) {
	var st State

	err := c.with(ctx, func(conn caller) error {
		var err error

		if st.Hostname, err = getProp[string](ctx, conn, hostnameDest, hostnamePath, hostnameIface, "Hostname"); err != nil {
			return err
		}

		if st.StaticHostname, err = getProp[string](ctx, conn, hostnameDest, hostnamePath, hostnameIface, "StaticHostname"); err != nil {
			return err
		}

		if st.Timezone, err = getProp[string](ctx, conn, timedateDest, timedatePath, timedateIface, "Timezone"); err != nil {
			return err
		}

		st.NTPSynchronized, err = getProp[bool](ctx, conn, timedateDest, timedatePath, timedateIface, "NTPSynchronized")

		return err
	})

	return st, err
}

// Timezones lists the zones timedated accepts (from tzdata), sorted.
func (c *Client) Timezones(ctx context.Context) ([]string, error) {
	var zones []string

	err := c.with(ctx, func(conn caller) error {
		if err := conn.call(ctx, timedateDest, timedatePath, timedateIface+".ListTimezones", nil, &zones); err != nil {
			return fmt.Errorf("sysconf: list time zones: %w", err)
		}

		return nil
	})

	slices.Sort(zones)

	return zones, err
}

// SetTimezone sets the zone. timedated replaces /etc/localtime and
// /etc/timezone and tells systemd. The caller validates zone.
func (c *Client) SetTimezone(ctx context.Context, zone string) error {
	return c.with(ctx, func(conn caller) error {
		if err := conn.call(ctx, timedateDest, timedatePath, timedateIface+".SetTimezone", []any{zone, false}); err != nil {
			return fmt.Errorf("sysconf: set time zone: %w", err)
		}

		return nil
	})
}

// SetHostname sets the static hostname (/etc/hostname) and then the
// transient one, so the change holds now and after a reboot. The caller
// validates name.
func (c *Client) SetHostname(ctx context.Context, name string) error {
	return c.with(ctx, func(conn caller) error {
		if err := conn.call(ctx, hostnameDest, hostnamePath, hostnameIface+".SetStaticHostname", []any{name, false}); err != nil {
			return fmt.Errorf("sysconf: set static hostname: %w", err)
		}

		if err := conn.call(ctx, hostnameDest, hostnamePath, hostnameIface+".SetHostname", []any{name, false}); err != nil {
			return fmt.Errorf("sysconf: set hostname: %w", err)
		}

		return nil
	})
}

// Reboot asks logind to reboot the server. It returns once logind has
// queued the job.
func (c *Client) Reboot(ctx context.Context) error {
	return c.with(ctx, func(conn caller) error {
		if err := conn.call(ctx, loginDest, loginPath, loginIface+".Reboot", []any{false}); err != nil {
			return fmt.Errorf("sysconf: reboot: %w", err)
		}

		return nil
	})
}

// unitStatus is one entry of the manager's ListUnitsFiltered, signature
// (ssssssouso).
type unitStatus struct {
	Name        string
	Description string
	LoadState   string
	ActiveState string
	SubState    string
	Following   string
	Path        dbus.ObjectPath
	JobID       uint32
	JobType     string
	JobPath     dbus.ObjectPath
}

// FailedUnits lists the names of the units systemd shows as failed
// (systemctl --failed), sorted as systemd returns them.
func (c *Client) FailedUnits(ctx context.Context) ([]string, error) {
	var names []string

	err := c.with(ctx, func(conn caller) error {
		var units []unitStatus

		if err := conn.call(ctx, systemdDest, systemdPath, systemdIface+".ListUnitsFiltered", []any{[]string{"failed"}}, &units); err != nil {
			return fmt.Errorf("sysconf: list failed units: %w", err)
		}

		names = make([]string, 0, len(units))
		for _, u := range units {
			names = append(names, u.Name)
		}

		return nil
	})

	return names, err
}

// unitPathPrefix is where systemd puts its unit objects.
const unitPathPrefix = "/org/freedesktop/systemd1/unit/"

const (
	unitIface    = "org.freedesktop.systemd1.Unit"
	serviceIface = "org.freedesktop.systemd1.Service"
)

// MaxServiceUnits bounds one ServiceStates call.
const MaxServiceUnits = 4096

// UnitState is what ServiceStates reads of one service unit, as systemd
// reports it; the caller checks the values.
type UnitState struct {
	Name     string
	Load     string // LoadState; "not-found" for a unit systemd does not know
	Active   string // ActiveState
	Sub      string // SubState
	UnitFile string // UnitFileState
	Result   string
	// NRestarts and MainPID come from the service.
	NRestarts uint32
	MainPID   uint32
	// MemoryCurrent is ^uint64(0) when systemd has no number.
	MemoryCurrent uint64
	// ActiveEnter and ExecMainStart are microseconds since the epoch, 0
	// for never.
	ActiveEnter   uint64
	ExecMainStart uint64
	// TasksCurrent and CPUUsageNSec are ^uint64(0) when systemd has no
	// number (accounting off); the agent reads them to find idle PHP pools
	// (ADR-0085).
	TasksCurrent uint64
	CPUUsageNSec uint64
}

// ServiceStates reads the state of the named service units: one
// ListUnitsByNames for all of them, then the other properties of the
// loaded ones with the calls sent back to back. systemctl show asks one
// unit after the other, which took about 4 ms per unit; this takes a
// fraction of a millisecond (docs/performance-baseline.md). The result
// has one entry per name, in the order of names.
func (c *Client) ServiceStates(ctx context.Context, names []string) ([]UnitState, error) {
	if len(names) == 0 {
		return []UnitState{}, nil
	}

	if len(names) > MaxServiceUnits {
		return nil, fmt.Errorf("sysconf: more than %d units", MaxServiceUnits)
	}

	res := make([]UnitState, len(names))

	err := c.with(ctx, func(conn caller) error {
		var units []unitStatus

		if err := conn.call(ctx, systemdDest, systemdPath, systemdIface+".ListUnitsByNames", []any{names}, &units); err != nil {
			return fmt.Errorf("sysconf: list units: %w", err)
		}

		byName := make(map[string]unitStatus, len(units))
		for _, u := range units {
			byName[u.Name] = u
		}

		var (
			calls []multiCall
			props []unitProp // props[k] is what calls[k] reads
		)

		for i, n := range names {
			res[i] = UnitState{Name: n, Load: "not-found", MemoryCurrent: ^uint64(0), TasksCurrent: ^uint64(0), CPUUsageNSec: ^uint64(0)}

			u, ok := byName[n]
			if !ok {
				continue
			}

			res[i].Load, res[i].Active, res[i].Sub = u.LoadState, u.ActiveState, u.SubState

			if u.LoadState == "not-found" || !strings.HasPrefix(string(u.Path), unitPathPrefix) {
				continue
			}

			for _, p := range [...]struct{ iface, name string }{
				{unitIface, "UnitFileState"},
				{unitIface, "ActiveEnterTimestamp"},
				{serviceIface, "Result"},
				{serviceIface, "NRestarts"},
				{serviceIface, "MainPID"},
				{serviceIface, "MemoryCurrent"},
				{serviceIface, "ExecMainStartTimestamp"},
				{serviceIface, "TasksCurrent"},
				{serviceIface, "CPUUsageNSec"},
			} {
				calls = append(calls, multiCall{path: string(u.Path), method: propertiesGet, args: []any{p.iface, p.name}})
				props = append(props, unitProp{unit: i, name: p.name})
			}
		}

		if err := conn.callMany(ctx, systemdDest, calls); err != nil {
			return fmt.Errorf("sysconf: read units: %w", err)
		}

		// A property that cannot be read stays empty, like systemctl
		// show leaves out what it cannot read.
		for k, mc := range calls {
			if mc.err == nil {
				props[k].store(&res[props[k].unit], mc.out)
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return res, nil
}

// noSuchUnit is systemd's answer to GetUnit for a unit it has not loaded.
const noSuchUnit = "org.freedesktop.systemd1.NoSuchUnit"

// UnitLoaded reports whether systemd has the named unit loaded. GetUnit,
// unlike ListUnitsByNames, does not load it. A unit systemd has not
// loaded is read from its files, with their drop-ins, when it is first
// used, so writing those files needs no daemon-reload; a reload re-reads
// every unit and takes about 3 s with 1000 sites
// (docs/performance-baseline.md).
func (c *Client) UnitLoaded(ctx context.Context, name string) (bool, error) {
	if name == "" || len(name) > 256 || strings.ContainsAny(name, "/\x00") {
		return false, fmt.Errorf("sysconf: invalid unit name %q", name)
	}

	loaded := false

	err := c.with(ctx, func(conn caller) error {
		var path dbus.ObjectPath

		err := conn.call(ctx, systemdDest, systemdPath, systemdIface+".GetUnit", []any{name}, &path)

		var de dbus.Error

		switch {
		case err == nil:
			loaded = true
		case errors.As(err, &de) && de.Name == noSuchUnit:
		default:
			return fmt.Errorf("sysconf: get unit %s: %w", name, err)
		}

		return nil
	})

	return loaded, err
}

// unitProp names the unit and property of one read.
type unitProp struct {
	unit int
	name string
}

// store puts v into st when it has the type systemd documents for the
// property; anything else is dropped.
func (p unitProp) store(st *UnitState, v dbus.Variant) {
	switch v := v.Value().(type) {
	case string:
		switch p.name {
		case "UnitFileState":
			st.UnitFile = v
		case "Result":
			st.Result = v
		}
	case uint32:
		switch p.name {
		case "NRestarts":
			st.NRestarts = v
		case "MainPID":
			st.MainPID = v
		}
	case uint64:
		switch p.name {
		case "MemoryCurrent":
			st.MemoryCurrent = v
		case "ActiveEnterTimestamp":
			st.ActiveEnter = v
		case "ExecMainStartTimestamp":
			st.ExecMainStart = v
		case "TasksCurrent":
			st.TasksCurrent = v
		case "CPUUsageNSec":
			st.CPUUsageNSec = v
		}
	}
}

// busConn is a real connection.
type busConn struct{ c *dbus.Conn }

func dialSystemBus() (caller, error) {
	c, err := dbus.Connect(busAddress)
	if err != nil {
		return nil, err
	}

	return busConn{c}, nil
}

func (b busConn) call(ctx context.Context, dest, path, method string, args []any, out ...any) error {
	return b.c.Object(dest, dbus.ObjectPath(path)).CallWithContext(ctx, method, 0, args...).Store(out...)
}

func (b busConn) callMany(ctx context.Context, dest string, calls []multiCall) error {
	done := make(chan *dbus.Call, maxInFlight)
	index := make(map[*dbus.Call]int, maxInFlight)
	sent, answered := 0, 0

	for answered < len(calls) {
		for sent < len(calls) && sent-answered < maxInFlight {
			mc := &calls[sent]
			index[b.c.Object(dest, dbus.ObjectPath(mc.path)).GoWithContext(ctx, mc.method, 0, done, mc.args...)] = sent
			sent++
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case call := <-done:
			i, ok := index[call]
			if !ok {
				continue
			}

			delete(index, call)

			answered++
			mc := &calls[i]

			mc.err = call.Err
			if mc.err == nil {
				mc.err = call.Store(&mc.out)
			}
		}
	}

	return nil
}

func (b busConn) close() error { return b.c.Close() }
