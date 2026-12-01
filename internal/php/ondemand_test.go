// SPDX-License-Identifier: AGPL-3.0-or-later

package php

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	shopUnit   = "hostashi-php-8.4@shop.service"
	shopSocket = "hostashi-php-8.4@shop.socket"
)

func onDemandManager(t *testing.T) (*Manager, *fakeCtl) {
	t.Helper()

	m, ctl := newManager(t)
	m.Units, m.UnitDir, m.Slice = ctl, t.TempDir(), sliceOf
	m.Loaded = func(context.Context, string) (bool, error) { return false, nil }

	return m, ctl
}

func TestRenderOnDemand(t *testing.T) {
	m, _ := newManager(t)

	b, err := m.Render(Pool{User: "shop", Version: "8.4", Home: "/home/shop", OnDemand: true})
	if err != nil {
		t.Fatal(err)
	}

	// The key under which PHP-FPM takes the socket unit's socket; the
	// socket nginx connects to keeps its path.
	if !strings.Contains(string(b), "\nlisten = /run/hostashi-php/shop/fpm.sock\n") {
		t.Errorf("listen of a pool started on demand:\n%s", b)
	}

	if !strings.Contains(string(b), "\nlisten.owner = shop\n") {
		t.Errorf("listen.owner:\n%s", b)
	}
}

func TestOnDemandLifecycle(t *testing.T) {
	ctx := t.Context()
	m, ctl := onDemandManager(t)

	home := t.TempDir()
	p := Pool{User: "shop", Version: "8.4", Home: home, OnDemand: true}
	dropIn := filepath.Join(m.UnitDir, shopUnit+".d", DropInName)

	// A new pool: only its socket unit starts.
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; start "+shopSocket {
		t.Errorf("new pool: %s", calls)
	}

	before, err := os.ReadFile(dropIn)
	if err != nil {
		t.Fatal(err)
	}

	// The socket goes to PHP-FPM through the environment file the unit
	// reads at start, not through the drop-in: switching needs no
	// daemon-reload.
	if env, err := os.ReadFile(m.env("shop")); err != nil || string(env) != "FPM_SOCKETS=/run/hostashi-php/shop/fpm.sock=3\n" {
		t.Errorf("environment file %q %v", env, err)
	}

	if units, err := m.OnDemandUnits(); err != nil || !slices.Equal(units, []string{shopUnit}) {
		t.Errorf("on-demand units %v %v", units, err)
	}

	// A changed setting restarts a running master and leaves a sleeping
	// one asleep (try-restart).
	p.Workers = 7
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; start "+shopSocket+"; try-restart "+shopUnit {
		t.Errorf("changed pool: %s", calls)
	}

	// Back to always running: socket unit off, master on its own socket.
	p.OnDemand = false
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; stop "+shopSocket+"; stop "+shopUnit+"; start "+shopUnit {
		t.Errorf("to always running: %s", calls)
	}

	if _, err := os.Stat(m.env("shop")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("environment file of a pool always running: %v", err)
	}

	if after, _ := os.ReadFile(dropIn); string(after) != string(before) {
		t.Errorf("drop-in changed with the mode:\n%s\n%s", before, after)
	}

	if units, _ := m.OnDemandUnits(); len(units) != 0 {
		t.Errorf("on-demand units %v", units)
	}

	// And on demand again: the running master stops before the socket
	// unit takes its socket.
	p.OnDemand = true
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; stop "+shopUnit+"; start "+shopSocket {
		t.Errorf("to on demand: %s", calls)
	}

	// Another PHP version: the old socket unit and master stop.
	p.Version = "8.3"
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "test 8.3 shop.next.conf; stop "+shopSocket+"; stop "+shopUnit+"; start hostashi-php-8.3@shop.socket" {
		t.Errorf("version switch: %s", calls)
	}

	// Removing the site stops both of its units.
	if err := m.Prune(ctx, map[string]bool{}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "stop hostashi-php-8.3@shop.socket; stop hostashi-php-8.3@shop.service" {
		t.Errorf("prune: %s", calls)
	}

	if _, err := os.Stat(m.env("shop")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("environment file after prune: %v", err)
	}
}

func TestOnDemandFailedStartRestores(t *testing.T) {
	ctx := t.Context()
	m, ctl := onDemandManager(t)

	p := Pool{User: "shop", Version: "8.4", Home: t.TempDir()}
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	ctl.take()

	ctl.startErr[shopSocket] = errors.New("boom")
	p.OnDemand = true

	if err := m.Ensure(ctx, []Pool{p}); !errors.Is(err, ErrStartFailed) {
		t.Fatalf("got %v", err)
	}

	// The failed socket unit and the master stop, the old pool starts.
	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; stop "+shopUnit+"; start "+shopSocket+"; stop "+shopSocket+"; stop "+shopUnit+"; start "+shopUnit {
		t.Errorf("failed start: %s", calls)
	}

	if st, _ := m.Current(); st["shop"].OnDemand {
		t.Error("state still on demand")
	}

	b, err := os.ReadFile(m.conf("shop"))
	if err != nil || !strings.Contains(string(b), "listen = /run/hostashi-php/shop/php-fpm.sock\n") {
		t.Errorf("pool file not restored: %v\n%s", err, b)
	}

	if _, err := os.Stat(m.env("shop")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("environment file not removed: %v", err)
	}
}

func TestOnDemandRecover(t *testing.T) {
	ctx := t.Context()
	m, ctl := onDemandManager(t)

	running := map[string]bool{}
	m.Running = func(_ context.Context, units []string) (map[string]bool, error) {
		if !slices.Equal(units, []string{"hostashi-php-8.4@blog.service", shopSocket}) {
			t.Errorf("asked for %v", units)
		}

		return running, nil
	}

	if err := m.Ensure(ctx, []Pool{
		{User: "shop", Version: "8.4", Home: t.TempDir(), OnDemand: true},
		{User: "blog", Version: "8.4", Home: t.TempDir()},
	}); err != nil {
		t.Fatal(err)
	}

	ctl.take()

	// Nothing runs: the socket unit starts, not the master.
	if err := m.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	calls := strings.Split(ctl.take(), "; ")
	slices.Sort(calls)

	if want := []string{"start hostashi-php-8.4@blog.service", "start " + shopSocket}; !slices.Equal(calls, want) {
		t.Errorf("recover: %v", calls)
	}

	// Everything runs: nothing to do.
	running["hostashi-php-8.4@blog.service"], running[shopSocket] = true, true

	if err := m.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "" {
		t.Errorf("recover with running units: %s", calls)
	}
}

func TestSleep(t *testing.T) {
	ctx := t.Context()
	m, ctl := onDemandManager(t)

	if err := m.Ensure(ctx, []Pool{
		{User: "shop", Version: "8.4", Home: t.TempDir(), OnDemand: true},
		{User: "blog", Version: "8.4", Home: t.TempDir()},
	}); err != nil {
		t.Fatal(err)
	}

	ctl.take()

	for _, u := range []string{"hostashi-php-8.4@blog.service", "hostashi-php-8.3@shop.service", "hostashi-php-8.4@gone.service", shopUnit} {
		if err := m.Sleep(ctx, u); err != nil {
			t.Fatal(err)
		}
	}

	// Only the master of the pool started on demand.
	if calls := ctl.take(); calls != "sleep "+shopUnit {
		t.Errorf("sleep: %s", calls)
	}
}
