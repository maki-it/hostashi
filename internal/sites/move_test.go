// SPDX-License-Identifier: AGPL-3.0-or-later

package sites

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// newMoveEnv makes the site "live" and an empty folder on the same file
// system that stands for the copy on the target pool. Root only, as the
// copy tests: the files belong to the site's uid.
func newMoveEnv(t *testing.T) (e *env, src, dst string, dfd int, site Site) {
	t.Helper()

	if os.Getuid() != 0 {
		t.Skip("needs root to give files to the site's uid")
	}

	e = newEnv(t)
	e.acc.distinct = true

	_, err := e.mgr.Create(context.Background(), "live", "")
	must(t, err)

	site, ok := e.mgr.reg.Site("live")
	if !ok {
		t.Fatal("site live not registered")
	}

	dst = filepath.Join(filepath.Dir(e.pool), "target")
	must(t, os.Mkdir(dst, 0o700))

	dfd, err = unix.Open(dst, dirFlags, 0)
	must(t, err)
	t.Cleanup(func() { unix.Close(dfd) })

	return e, filepath.Join(e.pool, "live"), dst, dfd, site
}

// acl encodes a POSIX access ACL with one named user, as the kernel
// stores it in system.posix_acl_access.
func acl(uid uint32) []byte {
	const undefined = 0xffffffff

	var b bytes.Buffer

	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }

	le(uint32(2)) // version

	for _, e := range []struct {
		tag, perm uint16
		id        uint32
	}{{0x01, 6, undefined}, {0x02, 4, uid}, {0x04, 4, undefined}, {0x10, 4, undefined}, {0x20, 0, undefined}} {
		le(e.tag)
		le(e.perm)
		le(e.id)
	}

	return b.Bytes()
}

func getX(t *testing.T, p, name string) []byte {
	t.Helper()

	buf := make([]byte, 4096)

	n, err := unix.Lgetxattr(p, name, buf)
	if err != nil {
		t.Fatalf("%s: get %s: %v", p, name, err)
	}

	return buf[:n]
}

func TestRootCopyForMove(t *testing.T) {
	t.Parallel()

	e, src, dst, dfd, site := newMoveEnv(t)
	j := func(p string) string { return filepath.Join(src, p) }
	d := func(p string) string { return filepath.Join(dst, p) }
	uid, gid := int(site.UID), int(site.GID)

	write(t, j("htdocs/index.php"), "<?php echo 1;", 0o644)
	write(t, j(".ssh/authorized_keys"), "ssh-ed25519 AAAA", 0o600)
	write(t, j(".deploy/repo/HEAD"), "ref", 0o644)
	write(t, j(".deploy/results/r1.json"), "{}", 0o644)
	write(t, j(".deploy/shared/.env"), "SHARED=1", 0o600)
	write(t, j("a"), "linked", 0o640)
	must(t, os.MkdirAll(j("sub"), 0o750))
	must(t, os.Link(j("a"), j("sub/b")))
	must(t, os.Symlink(filepath.Join(src, ".deploy/shared/.env"), j("htdocs/.env")))
	write(t, j("root-owned"), "x", 0o644)

	// A file with a hole: 4 bytes of data at 8 MiB, 16 MiB long.
	f, err := os.Create(j("sparse"))
	must(t, err)
	_, err = f.WriteAt([]byte("data"), 8<<20)
	must(t, err)
	must(t, f.Truncate(16<<20))
	must(t, f.Close())

	for _, p := range []string{"htdocs", "htdocs/index.php", ".ssh", ".ssh/authorized_keys", ".deploy", ".deploy/repo", ".deploy/repo/HEAD", ".deploy/results", ".deploy/results/r1.json", ".deploy/shared", ".deploy/shared/.env", "a", "sub", "sparse"} {
		must(t, os.Lchown(j(p), uid, gid))
	}

	must(t, os.Lchown(j("htdocs/.env"), uid, gid))
	// The site's own file with another group keeps it.
	must(t, os.Chown(j("htdocs/index.php"), uid, 4242))

	must(t, unix.Setxattr(j("htdocs/index.php"), "user.note", []byte("kept"), 0))
	must(t, unix.Setxattr(j("htdocs/index.php"), "trusted.secret", []byte("dropped"), 0))
	must(t, unix.Setxattr(j("sub"), "user.dir", []byte("d"), 0))
	must(t, unix.Setxattr(j("a"), "system.posix_acl_access", acl(4343), 0))

	w, err := e.mgr.copyForMove(context.Background(), "live", dfd, "/srv/vol2/live")
	must(t, err)

	for p, want := range map[string]string{"htdocs/index.php": "<?php echo 1;", ".ssh/authorized_keys": "ssh-ed25519 AAAA", ".deploy/repo/HEAD": "ref", ".deploy/results/r1.json": "{}", "sub/b": "linked"} {
		if got := readFile(t, d(p)); got != want {
			t.Errorf("%s = %q, want %q", p, got, want)
		}
	}

	// A link into the old home points to the new home.
	wantLink(t, d("htdocs/.env"), "/srv/vol2/live/.deploy/shared/.env")
	wantMode(t, d("sub"), 0o750)

	var sa, sb unix.Stat_t
	must(t, unix.Lstat(d("a"), &sa))
	must(t, unix.Lstat(d("sub/b"), &sb))

	if sa.Ino != sb.Ino || sa.Nlink != 2 {
		t.Errorf("a and sub/b: inodes %d and %d, %d links; want one inode with 2 links", sa.Ino, sb.Ino, sa.Nlink)
	}

	var st unix.Stat_t
	must(t, unix.Lstat(d("htdocs/index.php"), &st))

	if int(st.Uid) != uid || st.Gid != 4242 {
		t.Errorf("index.php: owner %d:%d, want %d:4242", st.Uid, st.Gid, uid)
	}

	must(t, unix.Lstat(d("root-owned"), &st))

	if int(st.Uid) != uid || int(st.Gid) != gid {
		t.Errorf("root-owned: owner %d:%d, want the site %d:%d", st.Uid, st.Gid, uid, gid)
	}

	must(t, unix.Lstat(d("sparse"), &st))

	if st.Size != 16<<20 || st.Blocks*512 >= 1<<20 {
		t.Errorf("sparse: size %d, %d blocks; want 16 MiB with the hole kept", st.Size, st.Blocks)
	}

	b, err := os.ReadFile(d("sparse"))
	must(t, err)

	if string(b[8<<20:8<<20+4]) != "data" || b[0] != 0 {
		t.Error("sparse: data not at its offset")
	}

	if got := string(getX(t, d("htdocs/index.php"), "user.note")); got != "kept" {
		t.Errorf("user.note = %q", got)
	}

	if _, err := unix.Lgetxattr(d("htdocs/index.php"), "trusted.secret", make([]byte, 64)); !errors.Is(err, unix.ENODATA) {
		t.Errorf("trusted.secret copied (err %v)", err)
	}

	if got := string(getX(t, d("sub"), "user.dir")); got != "d" {
		t.Errorf("user.dir = %q", got)
	}

	if got := getX(t, d("a"), "system.posix_acl_access"); !bytes.Equal(got, acl(4343)) {
		t.Errorf("ACL of a = %x, want %x", got, acl(4343))
	}

	j2 := w.job()
	if j2.Skipped != 0 || j2.Links != 1 {
		t.Errorf("job %+v", j2)
	}

	// The source is unchanged.
	if got := readFile(t, j("a")); got != "linked" {
		t.Errorf("source a = %q", got)
	}
}

func TestRootCopyForMoveRefusesBadTarget(t *testing.T) {
	t.Parallel()

	e, _, _, dfd, _ := newMoveEnv(t)

	for _, h := range []string{"", "relative", "/", "/srv/../etc", "/srv/vol2/"} {
		if _, err := e.mgr.copyForMove(context.Background(), "live", dfd, h); err == nil {
			t.Errorf("target home %q accepted", h)
		}
	}

	if _, err := e.mgr.copyForMove(context.Background(), "nobody", dfd, "/srv/vol2/nobody"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown site: err %v, want ErrNotFound", err)
	}
}

func TestRootCopyForMoveCanceled(t *testing.T) {
	t.Parallel()

	e, src, _, dfd, _ := newMoveEnv(t)
	write(t, filepath.Join(src, "htdocs/index.php"), "x", 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := e.mgr.copyForMove(ctx, "live", dfd, "/srv/vol2/live"); !errors.Is(err, context.Canceled) {
		t.Errorf("err %v, want context.Canceled", err)
	}
}

func TestKeepXattr(t *testing.T) {
	t.Parallel()

	for n, want := range map[string]bool{
		"user.note": true, "user.": true, "system.posix_acl_access": true, "system.posix_acl_default": true,
		"system.posix_acl_accessx": false, "security.selinux": false, "security.capability": false, "trusted.x": false, "system.other": false,
	} {
		if got := keepXattr(n); got != want {
			t.Errorf("keepXattr(%q) = %v, want %v", n, got, want)
		}
	}
}

func TestRootSyncForMove(t *testing.T) {
	t.Parallel()

	e, src, dst, dfd, site := newMoveEnv(t)
	j := func(p string) string { return filepath.Join(src, p) }
	d := func(p string) string { return filepath.Join(dst, p) }
	uid, gid := int(site.UID), int(site.GID)

	write(t, j("same.txt"), "unchanged", 0o644)
	write(t, j("edit.txt"), "old", 0o644)
	write(t, j("mode.txt"), "m", 0o644)
	write(t, j("gone.txt"), "bye", 0o644)
	write(t, j("tree/deep/file"), "x", 0o644)
	write(t, j("becomes-dir"), "file", 0o644)
	write(t, j("attr.txt"), "a", 0o644)
	write(t, j("linked"), "l", 0o644)

	for _, p := range []string{"same.txt", "edit.txt", "mode.txt", "gone.txt", "tree", "tree/deep", "tree/deep/file", "becomes-dir", "attr.txt", "linked"} {
		must(t, os.Lchown(j(p), uid, gid))
	}

	must(t, unix.Setxattr(j("attr.txt"), "user.old", []byte("1"), 0))

	// Older than the slack, so same.txt counts as unchanged.
	time.Sleep(syncSlack + 100*time.Millisecond)

	since := time.Now()

	_, err := e.mgr.copyForMove(context.Background(), "live", dfd, "/srv/vol2/live")
	must(t, err)

	var before unix.Stat_t
	must(t, unix.Lstat(d("same.txt"), &before))

	// Changes while the site runs.
	write(t, j("edit.txt"), "new", 0o644)
	must(t, os.Chmod(j("mode.txt"), 0o600))
	must(t, os.Remove(j("gone.txt")))
	must(t, os.RemoveAll(j("tree")))
	must(t, os.Remove(j("becomes-dir")))
	must(t, os.Mkdir(j("becomes-dir"), 0o755))
	write(t, j("becomes-dir/inner"), "in", 0o644)
	write(t, j("added.txt"), "added", 0o644)
	must(t, unix.Removexattr(j("attr.txt"), "user.old"))
	must(t, unix.Setxattr(j("attr.txt"), "user.new", []byte("2"), 0))
	must(t, os.Link(j("linked"), j("linked2")))

	for _, p := range []string{"edit.txt", "becomes-dir", "becomes-dir/inner", "added.txt"} {
		must(t, os.Lchown(j(p), uid, gid))
	}

	w, err := e.mgr.syncForMove(context.Background(), "live", dfd, "/srv/vol2/live", since)
	must(t, err)

	for p, want := range map[string]string{"same.txt": "unchanged", "edit.txt": "new", "becomes-dir/inner": "in", "added.txt": "added", "linked2": "l"} {
		if got := readFile(t, d(p)); got != want {
			t.Errorf("%s = %q, want %q", p, got, want)
		}
	}

	wantMode(t, d("mode.txt"), 0o600)
	wantMissing(t, d("gone.txt"))
	wantMissing(t, d("tree"))

	var after unix.Stat_t
	must(t, unix.Lstat(d("same.txt"), &after))

	if after.Ino != before.Ino {
		t.Error("same.txt was copied again although it did not change")
	}

	if got := string(getX(t, d("attr.txt"), "user.new")); got != "2" {
		t.Errorf("user.new = %q", got)
	}

	if _, err := unix.Lgetxattr(d("attr.txt"), "user.old", make([]byte, 8)); !errors.Is(err, unix.ENODATA) {
		t.Errorf("user.old still on the copy (err %v)", err)
	}

	var a, b unix.Stat_t
	must(t, unix.Lstat(d("linked"), &a))
	must(t, unix.Lstat(d("linked2"), &b))

	if a.Ino != b.Ino {
		t.Error("linked and linked2 are not one file")
	}

	if w.job().Files == 0 {
		t.Error("sync copied nothing")
	}

	// A second sync with nothing changed keeps everything.
	must(t, unix.Lstat(d("edit.txt"), &before))

	time.Sleep(syncSlack + 100*time.Millisecond)

	_, err = e.mgr.syncForMove(context.Background(), "live", dfd, "/srv/vol2/live", time.Now())
	must(t, err)
	must(t, unix.Lstat(d("edit.txt"), &after))

	if after.Ino != before.Ino {
		t.Error("edit.txt was copied again by a sync without changes")
	}
}
