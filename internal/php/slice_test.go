// SPDX-License-Identifier: AGPL-3.0-or-later

package php

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (f *fakeCtl) DaemonReload(context.Context) error {
	f.log("daemon-reload")

	return nil
}

func (f *fakeCtl) Restart(_ context.Context, unit string) error {
	f.log("restart " + unit)
	f.running[unit] = true

	return nil
}

func sliceOf(user string) string { return "hostashi-site-" + user + ".slice" }

func TestSliceDropIn(t *testing.T) {
	ctx := context.Background()
	m, ctl := newManager(t)
	m.Units, m.UnitDir, m.Slice = ctl, t.TempDir(), sliceOf

	home := t.TempDir()
	p := Pool{User: "shop", Version: "8.4", Home: home}
	dropIn := filepath.Join(m.UnitDir, "hostashi-php-8.4@shop.service.d", DropInName)

	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(dropIn)
	if err != nil {
		t.Fatal(err)
	}

	if want := "[Service]\nSlice=hostashi-site-shop.slice\nBindPaths=" + home + "\nReadWritePaths=" + home + "\n"; !strings.HasSuffix(string(got), want) {
		t.Errorf("drop-in:\n%s", got)
	}

	if !strings.Contains(string(got), "[Unit]\nRequiresMountsFor="+home+"\n[Service]\n") {
		t.Errorf("drop-in does not require the home's mount:\n%s", got)
	}

	if strings.Contains(string(got), "TemporaryFileSystem=") {
		t.Errorf("nothing to hide, drop-in:\n%s", got)
	}

	if st, _ := os.Stat(dropIn); st.Mode().Perm() != 0o644 {
		t.Errorf("drop-in mode %v", st.Mode().Perm())
	}

	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; daemon-reload; start hostashi-php-8.4@shop.service" {
		t.Errorf("new pool: %s", calls)
	}

	// Unchanged: nothing to do.
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "" {
		t.Errorf("unchanged pool: %s", calls)
	}

	// A pool from before ADR-0015 (no drop-in) moves into its slice.
	if err := os.Remove(dropIn); err != nil {
		t.Fatal(err)
	}

	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "daemon-reload; restart hostashi-php-8.4@shop.service" {
		t.Errorf("old pool: %s", calls)
	}

	// Version switch: the old unit's drop-in goes, the new one gets one.
	p.Version = "8.3"
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Dir(dropIn)); !os.IsNotExist(err) {
		t.Errorf("old drop-in directory left: %v", err)
	}

	newDropIn := filepath.Join(m.UnitDir, "hostashi-php-8.3@shop.service.d", DropInName)
	if _, err := os.Stat(newDropIn); err != nil {
		t.Errorf("no drop-in for 8.3: %v", err)
	}

	if calls := ctl.take(); calls != "test 8.3 shop.next.conf; stop hostashi-php-8.4@shop.service; daemon-reload; start hostashi-php-8.3@shop.service" {
		t.Errorf("switch: %s", calls)
	}

	// Recover writes a missing drop-in and restarts that unit only.
	if err := os.Remove(newDropIn); err != nil {
		t.Fatal(err)
	}

	if err := m.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "daemon-reload; restart hostashi-php-8.3@shop.service" {
		t.Errorf("recover: %s", calls)
	}

	// Prune removes the drop-in with the pool.
	if err := m.Prune(ctx, map[string]bool{}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Dir(newDropIn)); !os.IsNotExist(err) {
		t.Errorf("drop-in directory left after prune: %v", err)
	}
}

func TestSliceDropInHidesOtherPools(t *testing.T) {
	ctx := context.Background()
	m, ctl := newManager(t)
	m.Units, m.UnitDir, m.Slice = ctl, t.TempDir(), sliceOf
	m.Hidden = func() []string { return []string{"/srv/vol1", "/mnt/b"} }

	home := t.TempDir()
	if err := m.Ensure(ctx, []Pool{{User: "shop", Version: "8.4", Home: home}}); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(m.UnitDir, "hostashi-php-8.4@shop.service.d", DropInName))
	if err != nil {
		t.Fatal(err)
	}

	if want := "BindPaths=" + home + "\nReadWritePaths=" + home + "\nTemporaryFileSystem=/srv/vol1:ro\nTemporaryFileSystem=/mnt/b:ro\n"; !strings.HasSuffix(string(got), want) {
		t.Errorf("drop-in:\n%s", got)
	}
}

// TestRefreshHidesANewPool: a pool added later reaches the drop-ins of the
// running sites, and their units restart.
func TestRefreshHidesANewPool(t *testing.T) {
	ctx := context.Background()
	m, ctl := newManager(t)
	m.Units, m.UnitDir, m.Slice = ctl, t.TempDir(), sliceOf

	if err := m.Ensure(ctx, []Pool{{User: "shop", Version: "8.4", Home: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}

	_ = ctl.take()
	m.Hidden = func() []string { return []string{"/srv/vol1"} }

	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(m.UnitDir, "hostashi-php-8.4@shop.service.d", DropInName))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasSuffix(string(got), "TemporaryFileSystem=/srv/vol1:ro\n") {
		t.Errorf("drop-in:\n%s", got)
	}

	if calls := ctl.take(); calls != "daemon-reload; restart hostashi-php-8.4@shop.service" {
		t.Errorf("calls: %s", calls)
	}

	// Nothing changed: nothing restarts.
	if err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "" {
		t.Errorf("second refresh: %s", calls)
	}
}

// A unit systemd has not loaded reads its drop-in when it starts: no
// daemon-reload. A loaded one, or an unknown state, still reloads.
func TestSliceDropInSkipsReloadForUnloadedUnit(t *testing.T) {
	ctx := context.Background()
	m, ctl := newManager(t)
	m.Units, m.UnitDir, m.Slice = ctl, t.TempDir(), sliceOf

	loaded := map[string]bool{}

	var asked []string

	var loadErr error

	m.Loaded = func(_ context.Context, unit string) (bool, error) {
		asked = append(asked, unit)

		return loaded[unit], loadErr
	}

	p := Pool{User: "shop", Version: "8.4", Home: t.TempDir()}
	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; start hostashi-php-8.4@shop.service" {
		t.Errorf("new pool, unit not loaded: %s", calls)
	}

	if strings.Join(asked, " ") != "hostashi-php-8.4@shop.service" {
		t.Errorf("asked about %q", asked)
	}

	// Loaded: the changed drop-in needs the reload.
	loaded["hostashi-php-8.4@shop.service"] = true
	p.Home = t.TempDir()

	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "test 8.4 shop.next.conf; daemon-reload; restart hostashi-php-8.4@shop.service" {
		t.Errorf("changed pool, unit loaded: %s", calls)
	}

	// The bus cannot answer: reload to be safe.
	loaded = map[string]bool{}
	loadErr = errors.New("no bus")
	p.Home = t.TempDir()

	if err := m.Ensure(ctx, []Pool{p}); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); !strings.Contains(calls, "daemon-reload") {
		t.Errorf("unknown state did not reload: %s", calls)
	}
}

// Recover starts only the units that are not enabled and active.
func TestRecoverStartsOnlyStoppedUnits(t *testing.T) {
	ctx := context.Background()
	m, ctl := newManager(t)
	m.Units, m.UnitDir, m.Slice = ctl, t.TempDir(), sliceOf

	pools := []Pool{
		{User: "aa", Version: "8.4", Home: t.TempDir()},
		{User: "bb", Version: "8.4", Home: t.TempDir()},
		{User: "cc", Version: "8.3", Home: t.TempDir()},
	}
	if err := m.Ensure(ctx, pools); err != nil {
		t.Fatal(err)
	}

	ctl.take()

	var asked []string

	m.Running = func(_ context.Context, units []string) (map[string]bool, error) {
		asked = units

		return map[string]bool{"hostashi-php-8.4@aa.service": true, "hostashi-php-8.3@cc.service": true}, nil
	}

	if err := m.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); calls != "start hostashi-php-8.4@bb.service" {
		t.Errorf("recover: %s", calls)
	}

	if strings.Join(asked, " ") != "hostashi-php-8.3@cc.service hostashi-php-8.4@aa.service hostashi-php-8.4@bb.service" {
		t.Errorf("asked about %q", asked)
	}

	// Without an answer every unit is started, as before.
	m.Running = func(context.Context, []string) (map[string]bool, error) { return nil, errors.New("no bus") }

	if err := m.Recover(ctx); err != nil {
		t.Fatal(err)
	}

	if calls := ctl.take(); strings.Count(calls, "start ") != 3 {
		t.Errorf("recover without states: %s", calls)
	}
}
