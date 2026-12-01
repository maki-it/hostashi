// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestLazyReload(t *testing.T) {
	var reloads atomic.Int32

	done := make(chan struct{}, 4)

	loaded := map[string]bool{"old.service": true}

	var loadErr error

	l := &lazyReload{
		loaded: func(_ context.Context, unit string) (bool, error) { return loaded[unit], loadErr },
		reload: func(context.Context) error {
			reloads.Add(1)

			done <- struct{}{}

			return nil
		},
		delay: 50 * time.Millisecond,
	}

	// A loaded unit is reloaded at once by the caller; nothing deferred.
	if ok, err := l.Loaded(t.Context(), "old.service"); !ok || err != nil {
		t.Fatalf("loaded unit: %v %v", ok, err)
	}

	// Several new units in a row: one deferred reload after the last.
	for _, u := range []string{"a.service", "b.service", "c.service"} {
		if ok, err := l.Loaded(t.Context(), u); ok || err != nil {
			t.Fatalf("%s: %v %v", u, ok, err)
		}

		time.Sleep(10 * time.Millisecond)
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no deferred reload")
	}

	time.Sleep(150 * time.Millisecond)

	if n := reloads.Load(); n != 1 {
		t.Fatalf("%d reloads, want 1", n)
	}

	// An error is passed on and defers nothing: the caller reloads.
	loadErr = errors.New("no bus")

	if _, err := l.Loaded(t.Context(), "d.service"); err == nil {
		t.Fatal("error lost")
	}

	time.Sleep(150 * time.Millisecond)

	if n := reloads.Load(); n != 1 {
		t.Fatalf("%d reloads after an error, want 1", n)
	}
}

func TestLazyCtlSchedulesReload(t *testing.T) {
	done := make(chan struct{}, 2)

	l := &lazyReload{
		loaded: func(context.Context, string) (bool, error) { return true, nil },
		reload: func(context.Context) error {
			done <- struct{}{}

			return nil
		},
		delay: 10 * time.Millisecond,
	}
	c := lazyCtl{lazy: l}

	// The unit name is refused before systemctl runs; the reload is
	// scheduled anyway, as after any enable or disable.
	if err := c.Stop(t.Context(), "nginx.service"); err == nil {
		t.Fatal("no error")
	}

	if err := c.Start(t.Context(), "nginx.service"); err == nil {
		t.Fatal("no error")
	}

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("no deferred reload")
	}
}
