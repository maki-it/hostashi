// SPDX-License-Identifier: AGPL-3.0-or-later

package php

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// siteHome returns a home owned by a user other than root: the test's own
// user, or nobody when the test runs as root.
func siteHome(t *testing.T) (home string, uid, gid uint32) {
	t.Helper()

	home = filepath.Join(t.TempDir(), "blog")
	if err := os.Mkdir(home, 0o750); err != nil {
		t.Fatal(err)
	}

	if os.Getuid() == 0 {
		if err := os.Chown(home, 65534, 65534); err != nil {
			t.Fatal(err)
		}
	}

	fi, err := os.Stat(home)
	if err != nil {
		t.Fatal(err)
	}

	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("no stat")
	}

	return home, st.Uid, st.Gid
}

func checkSessionDir(t *testing.T, home string, uid, gid uint32) {
	t.Helper()

	fi, err := os.Lstat(filepath.Join(home, SessionDirName))
	if err != nil {
		t.Fatal(err)
	}

	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("no stat")
	}

	if !fi.IsDir() || fi.Mode().Perm() != 0o700 || st.Uid != uid || st.Gid != gid {
		t.Fatalf("session directory: %v uid %d gid %d, want dir 0700 %d:%d", fi.Mode(), st.Uid, st.Gid, uid, gid)
	}
}

func TestEnsureSessionDir(t *testing.T) {
	home, uid, gid := siteHome(t)

	if err := ensureSessionDir(home, int(uid), int(gid)); err != nil {
		t.Fatal(err)
	}

	checkSessionDir(t, home, uid, gid)

	// Again: nothing to do.
	if err := ensureSessionDir(home, int(uid), int(gid)); err != nil {
		t.Fatal(err)
	}

	// A mode the site user changed is set back.
	if err := os.Chmod(filepath.Join(home, SessionDirName), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := ensureSessionDir(home, int(uid), int(gid)); err != nil {
		t.Fatal(err)
	}

	checkSessionDir(t, home, uid, gid)
}

func TestEnsureSessionDirRefuses(t *testing.T) {
	t.Run("symlink", func(t *testing.T) {
		home, uid, gid := siteHome(t)

		target := t.TempDir()
		if err := os.Chmod(target, 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.Symlink(target, filepath.Join(home, SessionDirName)); err != nil {
			t.Fatal(err)
		}

		if err := ensureSessionDir(home, int(uid), int(gid)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v, want ErrInvalid", err)
		}

		// The target is untouched.
		if fi, err := os.Stat(target); err != nil || fi.Mode().Perm() != 0o755 {
			t.Fatalf("target changed: %v %v", fi.Mode(), err)
		}
	})

	t.Run("file", func(t *testing.T) {
		home, uid, gid := siteHome(t)

		if err := os.WriteFile(filepath.Join(home, SessionDirName), nil, 0o600); err != nil {
			t.Fatal(err)
		}

		if err := ensureSessionDir(home, int(uid), int(gid)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v, want ErrInvalid", err)
		}
	})

	t.Run("home is a symlink", func(t *testing.T) {
		home, uid, gid := siteHome(t)

		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(home, link); err != nil {
			t.Fatal(err)
		}

		if err := ensureSessionDir(link, int(uid), int(gid)); err == nil {
			t.Fatal("followed a symlinked home")
		}

		if _, err := os.Lstat(filepath.Join(home, SessionDirName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("created through the link: %v", err)
		}
	})

	t.Run("missing home", func(t *testing.T) {
		if err := ensureSessionDir(filepath.Join(t.TempDir(), "gone"), 1000, 1000); err == nil {
			t.Fatal("no error")
		}
	})

	t.Run("home of another user", func(t *testing.T) {
		home, uid, gid := siteHome(t)

		if err := ensureSessionDir(home, int(uid)+1, int(gid)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v, want ErrInvalid", err)
		}
	})

	t.Run("root", func(t *testing.T) {
		home, _, gid := siteHome(t)

		if err := ensureSessionDir(home, 0, int(gid)); !errors.Is(err, ErrInvalid) {
			t.Fatalf("got %v, want ErrInvalid", err)
		}
	})
}

func TestEnsureCreatesSessionDir(t *testing.T) {
	m, _ := newManager(t)

	home, uid, gid := siteHome(t)

	m.Account = func(user string) (int, int, error) {
		if user != "blog" {
			return 0, 0, errors.New("unknown user")
		}

		return int(uid), int(gid), nil
	}

	if err := m.Ensure(t.Context(), []Pool{{User: "blog", Version: "8.4", Home: home}}); err != nil {
		t.Fatal(err)
	}

	checkSessionDir(t, home, uid, gid)

	// Recover brings back a directory the site user removed.
	if err := os.Remove(filepath.Join(home, SessionDirName)); err != nil {
		t.Fatal(err)
	}

	if err := m.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}

	checkSessionDir(t, home, uid, gid)

	// An unknown account fails the pool before it changes.
	if err := m.Ensure(t.Context(), []Pool{{User: "shop", Version: "8.4", Home: home}}); err == nil {
		t.Fatal("no error for an unknown account")
	}
}
