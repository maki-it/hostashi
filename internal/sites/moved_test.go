// SPDX-License-Identifier: AGPL-3.0-or-later

package sites

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestMovedHomes(t *testing.T) {
	t.Parallel()

	e, _ := moveEnv(t)
	ctx := context.Background()

	// No move yet: nothing, and no folder is made for the listing.
	list, err := e.mgr.MovedHomes()
	if err != nil || len(list) != 0 {
		t.Fatalf("before a move: %+v %v", list, err)
	}

	wantMissing(t, filepath.Join(e.pool, MovedDir))

	tg, err := e.mgr.PrepareMove("blog", "vol1", 1, 1)
	must(t, err)

	_, err = e.mgr.copyForMove(ctx, "blog", tg.FD, tg.Home)
	must(t, err)
	unix.Close(tg.FD)

	_, err = e.mgr.CommitMove(ctx, "blog", "vol1")
	must(t, err)

	at := time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)

	name, err := e.mgr.RetireHome("blog", "default", at)
	must(t, err)

	// Entries that are no old home's name are left out.
	moved := filepath.Join(e.pool, MovedDir)
	must(t, os.Mkdir(filepath.Join(moved, "stray"), 0o700))
	must(t, os.Symlink("/etc", filepath.Join(moved, "evil-20261130T080000Z")))

	list, err = e.mgr.MovedHomes()
	if err != nil || len(list) != 2 {
		t.Fatalf("after a move: %+v %v", list, err)
	}

	got := list[0]
	if got.Name == "evil-20261130T080000Z" {
		got = list[1]
	}

	if got.Pool != "default" || got.Name != name || got.Site != "blog" || !got.MovedAt.Equal(at) {
		t.Fatalf("old home %+v", got)
	}

	for _, bad := range []string{"stray", "../blog", "blog-x", ""} {
		if err := e.mgr.RemoveMovedHome("default", bad); !errors.Is(err, ErrMovedName) {
			t.Errorf("remove %q: %v", bad, err)
		}
	}

	if err := e.mgr.RemoveMovedHome("default", "evil-20261130T080000Z"); !errors.Is(err, ErrHomeUnsafe) {
		t.Fatalf("remove a link: %v", err)
	}

	if _, err := os.Stat("/etc/passwd"); err != nil {
		t.Fatal("the link's target was touched")
	}

	if err := e.mgr.RemoveMovedHome("nope", name); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown pool: %v", err)
	}

	must(t, e.mgr.RemoveMovedHome("default", name))
	wantMissing(t, filepath.Join(moved, name))

	// Gone already counts as removed, also on a pool without old homes.
	must(t, e.mgr.RemoveMovedHome("default", name))
	must(t, e.mgr.RemoveMovedHome("vol1", name))

	// The site itself is untouched on its new pool.
	if home, _ := e.mgr.Home("blog"); readFile(t, filepath.Join(home, "htdocs/index.html")) != "hello" {
		t.Fatal("the moved site lost its files")
	}
}
