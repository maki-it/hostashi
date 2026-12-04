// SPDX-License-Identifier: AGPL-3.0-or-later

package purgeunit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type fakeCtl struct {
	calls []string
	fail  error
}

func (f *fakeCtl) DaemonReload(context.Context) error {
	f.calls = append(f.calls, "reload")

	return nil
}

func (f *fakeCtl) Start(_ context.Context, u string) error {
	f.calls = append(f.calls, "start "+u)

	return f.fail
}

func (f *fakeCtl) Stop(_ context.Context, u string) error {
	f.calls = append(f.calls, "stop "+u)

	return nil
}

func TestSync(t *testing.T) {
	dir := t.TempDir()
	ctl := &fakeCtl{}
	m := &Manager{UnitDir: dir, Ctl: ctl}
	ctx := t.Context()

	if err := m.Sync(ctx, map[string]string{"blog": "/home/blog"}); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(filepath.Join(dir, "hostashi-pagecache-purge@blog.path.d", DropIn))
	if err != nil || !strings.Contains(string(got), "\nPathChanged=/home/blog/.hostashi/purge\n") {
		t.Fatalf("path drop-in %q %v", got, err)
	}

	// The agent checks the signal file for the service; it has no drop-in.
	if _, err := os.Stat(filepath.Join(dir, "hostashi-pagecache-purge@blog.service.d")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("service drop-in: %v", err)
	}

	if !slices.Equal(ctl.calls, []string{"reload", "start hostashi-pagecache-purge@blog.path"}) {
		t.Fatalf("first sync %v", ctl.calls)
	}

	// Nothing changed: systemd is left alone.
	ctl.calls = nil
	if err := m.Sync(ctx, map[string]string{"blog": "/home/blog"}); err != nil || len(ctl.calls) != 0 {
		t.Fatalf("same state %v %v", ctl.calls, err)
	}

	// A service drop-in from an older Hostashi goes, and the unit restarts.
	if err := os.MkdirAll(filepath.Join(dir, "hostashi-pagecache-purge@blog.service.d"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := m.Sync(ctx, map[string]string{"blog": "/home/blog"}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(dir, "hostashi-pagecache-purge@blog.service.d")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("old service drop-in left: %v", err)
	}

	if !slices.Equal(ctl.calls, []string{"reload", "stop hostashi-pagecache-purge@blog.path", "start hostashi-pagecache-purge@blog.path"}) {
		t.Fatalf("old service drop-in %v", ctl.calls)
	}

	ctl.calls = nil

	// A moved home restarts the unit.
	if err := m.Sync(ctx, map[string]string{"blog": "/srv/vol1/blog"}); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(ctl.calls, []string{"reload", "stop hostashi-pagecache-purge@blog.path", "start hostashi-pagecache-purge@blog.path"}) {
		t.Fatalf("moved home %v", ctl.calls)
	}

	// A site that is gone loses its unit and drop-ins; a bad entry is
	// refused, the rest goes on.
	ctl.calls = nil

	err = m.Sync(ctx, map[string]string{"Bad": "/home/x", "shop": "/home/shop dir"})
	if err == nil {
		t.Fatal("bad entries")
	}

	if !slices.Contains(ctl.calls, "stop hostashi-pagecache-purge@blog.path") {
		t.Fatalf("removal %v", ctl.calls)
	}

	if _, err := os.Stat(filepath.Join(dir, "hostashi-pagecache-purge@blog.path.d")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("drop-in left: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "hostashi-pagecache-purge@blog.service.d")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("service drop-in left: %v", err)
	}
}

func TestValidate(t *testing.T) {
	for _, h := range []string{"", "home/blog", "/home/blog/", "/home/../etc", "/home/a b", "/home/a%i", "/home/a\nb", `/home/a\b`} {
		if Validate("blog", h) == nil {
			t.Errorf("home %q accepted", h)
		}
	}

	for _, s := range []string{"", "B", "a", "../x", "blog.path"} {
		if Validate(s, "/home/blog") == nil {
			t.Errorf("site %q accepted", s)
		}
	}

	if err := Validate("blog", "/srv/vol1/blog"); err != nil {
		t.Fatal(err)
	}
}
