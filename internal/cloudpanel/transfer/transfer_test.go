// SPDX-License-Identifier: AGPL-3.0-or-later

package transfer

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/sys/unix"
)

// remote serves the real file system over an in-memory, read-only SFTP
// session, like sftp-server -R on the old server.
func remote(t *testing.T) Remote {
	t.Helper()

	cc, sc := net.Pipe()

	srv, err := sftp.NewServer(sc, sftp.ReadOnly())
	must(t, err)

	go func() { _ = srv.Serve() }()

	c, err := sftp.NewClientPipe(cc, cc)
	must(t, err)

	t.Cleanup(func() {
		_ = c.Close()
		_ = srv.Close()
	})

	return SFTP(c)
}

func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, p, body string, mode os.FileMode) {
	t.Helper()
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(body), 0o600))
	must(t, os.Chmod(p, mode))
}

func openDir(t *testing.T, p string) int {
	t.Helper()

	fd, err := unix.Open(p, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	must(t, err)
	t.Cleanup(func() { _ = unix.Close(fd) })

	return fd
}

func read(t *testing.T, p string) string {
	t.Helper()

	b, err := os.ReadFile(p)
	must(t, err)

	return string(b)
}

func run(t *testing.T, r Remote, src, dst string) Stats {
	t.Helper()

	st, err := Copy(context.Background(), r, src, openDir(t, dst), Limits{})
	must(t, err)

	return st
}

func TestCopyAndSync(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	r := remote(t)

	write(t, filepath.Join(src, "index.php"), "<?php echo 1;", 0o644)
	write(t, filepath.Join(src, "wp-content/uploads/a.jpg"), "jpeg", 0o640)
	write(t, filepath.Join(src, "bin/tool"), "#!", 0o4755) // setuid is dropped
	must(t, os.Symlink("/etc/passwd", filepath.Join(src, "link")))
	must(t, os.Chmod(filepath.Join(src, "wp-content"), 0o500))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(src, "wp-content"), 0o755) })

	old := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	must(t, os.Chtimes(filepath.Join(src, "index.php"), old, old))

	st := run(t, r, src, dst)
	if st.Files != 3 || st.Links != 1 || st.Dirs != 3 || st.Skipped != 0 || st.Bytes != int64(len("<?php echo 1;jpeg#!")) {
		t.Fatalf("first run %+v", st)
	}

	if got := read(t, filepath.Join(dst, "wp-content/uploads/a.jpg")); got != "jpeg" {
		t.Fatalf("content %q", got)
	}

	fi, err := os.Stat(filepath.Join(dst, "bin/tool"))
	must(t, err)

	if fi.Mode() != 0o755 {
		t.Fatalf("mode %v, want 0755 without setuid", fi.Mode())
	}

	fi, err = os.Stat(filepath.Join(dst, "index.php"))
	must(t, err)

	if !fi.ModTime().Equal(old) {
		t.Fatalf("mtime %v, want %v", fi.ModTime(), old)
	}

	fi, err = os.Stat(filepath.Join(dst, "wp-content"))
	must(t, err)

	if fi.Mode().Perm() != DirMode {
		t.Fatalf("directory mode %v, want 0755 whatever the old one was", fi.Mode().Perm())
	}

	// An 0640 upload becomes 0644, so nginx can read it (ADR-0067 modes).
	fi, err = os.Stat(filepath.Join(dst, "wp-content/uploads/a.jpg"))
	must(t, err)

	if fi.Mode() != FileMode {
		t.Fatalf("file mode %v, want 0644", fi.Mode())
	}

	// A copy from an earlier run with the old mode is fixed without copying.
	must(t, os.Chmod(filepath.Join(dst, "index.php"), 0o600))

	if target, err := os.Readlink(filepath.Join(dst, "link")); err != nil || target != "/etc/passwd" {
		t.Fatalf("link %q %v", target, err)
	}

	// Nothing changed: nothing is copied again.
	st = run(t, r, src, dst)
	if st.Files != 0 || st.Bytes != 0 || st.Unchanged != 4 || st.Deleted != 0 {
		t.Fatalf("second run %+v", st)
	}

	fi, err = os.Stat(filepath.Join(dst, "index.php"))
	must(t, err)

	if fi.Mode() != FileMode {
		t.Fatalf("unchanged file mode %v, want 0644", fi.Mode())
	}

	// The final sync: one file changed, one removed, one added, a file
	// became a directory.
	write(t, filepath.Join(src, "index.php"), "<?php echo 2;;", 0o644)
	must(t, os.Remove(filepath.Join(src, "link")))
	write(t, filepath.Join(src, "new.txt"), "n", 0o644)
	must(t, os.Remove(filepath.Join(src, "bin/tool")))
	write(t, filepath.Join(src, "bin/tool/inner"), "i", 0o644)
	write(t, filepath.Join(dst, "stale/x"), "x", 0o644) // only on the new side

	st = run(t, r, src, dst)
	if st.Files != 3 || st.Deleted != 2 || st.Unchanged != 1 {
		t.Fatalf("sync %+v", st)
	}

	if got := read(t, filepath.Join(dst, "index.php")); got != "<?php echo 2;;" {
		t.Fatalf("content after sync %q", got)
	}

	if got := read(t, filepath.Join(dst, "bin/tool/inner")); got != "i" {
		t.Fatalf("file became directory: %q", got)
	}

	for _, gone := range []string{"link", "stale"} {
		if _, err := os.Lstat(filepath.Join(dst, gone)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s still there: %v", gone, err)
		}
	}

	ents, err := os.ReadDir(dst)
	must(t, err)

	for _, e := range ents {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			t.Fatalf("temporary file left: %s", e.Name())
		}
	}
}

// A local symlink where the old tree has a directory is replaced, never
// followed out of the target.
func TestLocalSymlinkNotFollowed(t *testing.T) {
	src, dst, outside := t.TempDir(), t.TempDir(), t.TempDir()

	write(t, filepath.Join(src, "uploads/a"), "a", 0o644)
	write(t, filepath.Join(src, "f"), "f", 0o644)
	must(t, os.Symlink(outside, filepath.Join(dst, "uploads")))
	must(t, os.Symlink(filepath.Join(outside, "f"), filepath.Join(dst, "f")))

	run(t, remote(t), src, dst)

	ents, err := os.ReadDir(outside)
	must(t, err)

	if len(ents) != 0 {
		t.Fatalf("wrote outside the target: %v", ents)
	}

	if fi, err := os.Lstat(filepath.Join(dst, "uploads")); err != nil || !fi.IsDir() {
		t.Fatalf("uploads is not a directory now: %v", err)
	}
}

func TestSpecialFilesSkipped(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()

	must(t, unix.Mkfifo(filepath.Join(src, "fifo"), 0o644))
	write(t, filepath.Join(src, "ok"), "ok", 0o644)

	st := run(t, remote(t), src, dst)
	if st.Files != 1 || st.Skipped != 1 || len(st.SkippedPaths) != 1 || !strings.HasPrefix(st.SkippedPaths[0], "fifo:") {
		t.Fatalf("%+v", st)
	}

	if _, err := os.Lstat(filepath.Join(dst, "fifo")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("fifo copied: %v", err)
	}
}

// foreign reports a different owner for some names, as the old server does
// for a file of another site user or root.
type foreign struct {
	Remote

	names map[string]bool // reported as another user's in listings
	open  map[string]bool // reported as another user's once opened
}

type ownerInfo struct {
	fs.FileInfo

	st *sftp.FileStat
}

func (o ownerInfo) Sys() any { return o.st }

func other(fi fs.FileInfo) fs.FileInfo {
	st, ok := fi.Sys().(*sftp.FileStat)
	if !ok {
		panic("no sftp attributes")
	}

	st2 := *st
	st2.UID++
	st2.GID++

	return ownerInfo{fi, &st2}
}

// siteGID stands in for the site's group, so the test does not depend on
// the group it runs in (group 0 never counts).
const siteGID = 4242

// regroup reports an entry in the site's group, owned by the site user or,
// with mate, by another user: a file a site's extra SSH user uploaded on
// CloudPanel.
func regroup(fi fs.FileInfo, mate bool) fs.FileInfo {
	st, ok := fi.Sys().(*sftp.FileStat)
	if !ok {
		panic("no sftp attributes")
	}

	st2 := *st
	st2.GID = siteGID

	if mate {
		st2.UID++
	}

	return ownerInfo{fi, &st2}
}

// mates serves the root in the site's group and every entry below it as a
// group mate's.
type mates struct{ Remote }

func (m mates) Lstat(p string) (fs.FileInfo, error) {
	fi, err := m.Remote.Lstat(p)
	if err != nil {
		return nil, err
	}

	return regroup(fi, false), nil
}

func (m mates) ReadDir(p string) ([]fs.FileInfo, error) {
	list, err := m.Remote.ReadDir(p)
	for i, fi := range list {
		list[i] = regroup(fi, true)
	}

	return list, err
}

type mateFile struct{ File }

func (f mateFile) Stat() (fs.FileInfo, error) {
	fi, err := f.File.Stat()
	if err != nil {
		return nil, err
	}

	return regroup(fi, true), nil
}

func (m mates) Open(p string) (File, error) {
	file, err := m.Remote.Open(p)
	if err != nil {
		return file, err
	}

	return mateFile{file}, nil
}

func TestGroupMateFilesCopied(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()

	write(t, filepath.Join(src, "index.html"), "i", 0o660)
	write(t, filepath.Join(src, "assets/app.css"), "a", 0o640)
	write(t, filepath.Join(src, "private"), "p", 0o600) // the group cannot read it
	write(t, filepath.Join(src, "closed/x"), "x", 0o644)
	write(t, filepath.Join(src, "listonly/y"), "y", 0o644)
	must(t, os.Chmod(filepath.Join(src, "assets"), 0o770))
	must(t, os.Chmod(filepath.Join(src, "closed"), 0o700))   // the group cannot enter it
	must(t, os.Chmod(filepath.Join(src, "listonly"), 0o740)) // read but no search
	t.Cleanup(func() {
		_ = os.Chmod(filepath.Join(src, "closed"), 0o755)
		_ = os.Chmod(filepath.Join(src, "listonly"), 0o755)
	})

	st := run(t, mates{remote(t)}, src, dst)
	if st.Files != 2 || st.Dirs != 1 || st.Skipped != 3 {
		t.Fatalf("%+v", st)
	}

	if got := read(t, filepath.Join(dst, "index.html")); got != "i" {
		t.Fatalf("index.html = %q", got)
	}

	if got := read(t, filepath.Join(dst, "assets/app.css")); got != "a" {
		t.Fatalf("assets/app.css = %q", got)
	}

	for _, n := range []string{"private", "closed", "listonly"} {
		if _, err := os.Lstat(filepath.Join(dst, n)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s copied: %v", n, err)
		}
	}
}

// statInfo is a bare entry with a mode and, unless nil, SFTP attributes.
type statInfo struct {
	mode fs.FileMode
	st   *sftp.FileStat
}

func (s statInfo) Name() string       { return "x" }
func (s statInfo) Size() int64        { return 0 }
func (s statInfo) Mode() fs.FileMode  { return s.mode }
func (s statInfo) ModTime() time.Time { return time.Time{} }
func (s statInfo) IsDir() bool        { return s.mode.IsDir() }

func (s statInfo) Sys() any {
	if s.st == nil {
		return nil
	}

	return s.st
}

func TestOwnerAllows(t *testing.T) {
	site := owner{uid: 1001, gid: 1001}
	info := func(uid, gid uint32, mode fs.FileMode) fs.FileInfo {
		return statInfo{mode, &sftp.FileStat{UID: uid, GID: gid}}
	}

	cases := []struct {
		name string
		o    owner
		fi   fs.FileInfo
		want bool
	}{
		{"site user, private", site, info(1001, 1001, 0o600), true},
		{"site user, other group", site, info(1001, 0, 0o600), true},
		{"group mate, group read", site, info(1002, 1001, 0o640), true},
		{"group mate, no group read", site, info(1002, 1001, 0o604), false},
		{"group mate dir, read and search", site, info(1002, 1001, fs.ModeDir|0o750), true},
		{"group mate dir, no search", site, info(1002, 1001, fs.ModeDir|0o740), false},
		{"other user and group", site, info(1002, 1002, 0o644), false},
		{"root file, other group", site, info(0, 0, 0o644), false},
		{"root file, site group", site, info(0, 1001, 0o640), true},
		{"site in group 0", owner{uid: 1001, gid: 0}, info(1002, 0, 0o644), false},
		{"no attributes", site, statInfo{0o644, nil}, false},
	}

	for _, tc := range cases {
		if got := tc.o.allows(tc.fi); got != tc.want {
			t.Errorf("%s: allows = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func (f foreign) ReadDir(p string) ([]fs.FileInfo, error) {
	list, err := f.Remote.ReadDir(p)
	for i, fi := range list {
		if f.names[fi.Name()] {
			list[i] = other(fi)
		}
	}

	return list, err
}

type foreignFile struct{ File }

func (f foreignFile) Stat() (fs.FileInfo, error) {
	fi, err := f.File.Stat()
	if err != nil {
		return nil, err
	}

	return other(fi), nil
}

func (f foreign) Open(p string) (File, error) {
	file, err := f.Remote.Open(p)
	if err != nil || !f.open[filepath.Base(p)] {
		return file, err
	}

	return foreignFile{file}, nil
}

func TestForeignOwnerSkipped(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()

	write(t, filepath.Join(src, "mine"), "m", 0o644)
	write(t, filepath.Join(src, "root-file"), "r", 0o644)
	write(t, filepath.Join(src, "swapped"), "s", 0o644)
	write(t, filepath.Join(src, "rootdir/x"), "x", 0o644)
	write(t, filepath.Join(dst, "rootdir/keep"), "k", 0o644) // a skipped name keeps the local copy

	r := foreign{
		Remote: remote(t),
		names:  map[string]bool{"root-file": true, "rootdir": true},
		open:   map[string]bool{"swapped": true},
	}

	st := run(t, r, src, dst)
	if st.Files != 1 || st.Skipped != 3 || st.Deleted != 0 {
		t.Fatalf("%+v", st)
	}

	for _, n := range []string{"root-file", "swapped", "rootdir/x"} {
		if _, err := os.Lstat(filepath.Join(dst, n)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s copied: %v", n, err)
		}
	}

	if got := read(t, filepath.Join(dst, "rootdir/keep")); got != "k" {
		t.Fatalf("local file of a skipped directory removed: %q", got)
	}
}

// names returns fixed listings, as a hostile server could.
type names struct {
	Remote

	list []string
}

func (n names) ReadDir(p string) ([]fs.FileInfo, error) {
	list, err := n.Remote.ReadDir(p)
	if err != nil || len(list) == 0 {
		return list, err
	}

	out := make([]fs.FileInfo, 0, len(n.list))
	for _, name := range n.list {
		out = append(out, renamed{list[0], name})
	}

	return out, nil
}

type renamed struct {
	fs.FileInfo

	name string
}

func (r renamed) Name() string { return r.name }

func TestHostileNames(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "a"), "a", 0o644)

	for _, n := range []string{"../escape", "a/b", "x\x00y", strings.Repeat("n", 256), ""} {
		_, err := Copy(context.Background(), names{remote(t), []string{n}}, src, openDir(t, t.TempDir()), Limits{})
		if !errors.Is(err, ErrUnsafe) {
			t.Errorf("name %q: %v, want ErrUnsafe", n, err)
		}
	}

	// "." and ".." in a listing are ignored, not followed.
	dst := t.TempDir()

	st, err := Copy(context.Background(), names{remote(t), []string{".", ".."}}, src, openDir(t, dst), Limits{})
	if err != nil || st.Files != 0 || st.Dirs != 0 {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestLimits(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "a/b/c/d"), "d", 0o644)
	write(t, filepath.Join(src, "e"), "e", 0o644)

	r := remote(t)

	if _, err := Copy(context.Background(), r, src, openDir(t, t.TempDir()), Limits{MaxDepth: 2}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("depth: %v", err)
	}

	if _, err := Copy(context.Background(), r, src, openDir(t, t.TempDir()), Limits{MaxEntries: 3}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("entries: %v", err)
	}

	for _, bad := range []string{"relative", src + "/../x", src + "/"} {
		if _, err := Copy(context.Background(), r, bad, openDir(t, t.TempDir()), Limits{}); !errors.Is(err, ErrUnsafe) {
			t.Errorf("source %q: %v", bad, err)
		}
	}

	// The source itself must be a directory, not a symlink to one.
	link := filepath.Join(t.TempDir(), "link")
	must(t, os.Symlink(src, link))

	if _, err := Copy(context.Background(), r, link, openDir(t, t.TempDir()), Limits{}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("symlinked source: %v", err)
	}
}

func TestCancel(t *testing.T) {
	src := t.TempDir()
	write(t, filepath.Join(src, "a"), "a", 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := Copy(ctx, remote(t), src, openDir(t, t.TempDir()), Limits{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}
}

func TestProgress(t *testing.T) {
	src := t.TempDir()
	for _, n := range []string{"a", "b", "c", "d/e"} {
		write(t, filepath.Join(src, n), "12345", 0o644)
	}

	var got []Stats

	lim := Limits{ProgressEvery: time.Nanosecond, Progress: func(st Stats) { got = append(got, st) }}

	st, err := Copy(context.Background(), remote(t), src, openDir(t, t.TempDir()), lim)
	must(t, err)

	if len(got) == 0 {
		t.Fatal("no progress reported")
	}

	for i, p := range got {
		if p.SkippedPaths != nil || p.Files > st.Files || (i > 0 && p.Files < got[i-1].Files) {
			t.Fatalf("report %d: %+v (final %+v)", i, p, st)
		}
	}

	if last := got[len(got)-1]; last.Files == 0 || last.Bytes == 0 {
		t.Fatalf("counts never moved: %+v", got)
	}
}

func TestRemoveAllReadOnlyDir(t *testing.T) {
	dst := t.TempDir()
	write(t, filepath.Join(dst, "ro/f"), "f", 0o644)
	must(t, os.Chmod(filepath.Join(dst, "ro"), 0o500))

	must(t, removeAll(openDir(t, dst), "ro", 0))

	if _, err := os.Lstat(filepath.Join(dst, "ro")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("still there: %v", err)
	}
}

func TestLargeFile(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()

	// Many SFTP packets and an odd tail, so the concurrent read must put
	// every chunk at its place.
	body := make([]byte, 3<<20+7)
	_, err := rand.Read(body)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(src, "big"), body, 0o644))

	st := run(t, remote(t), src, dst)
	if st.Files != 1 || st.Bytes != int64(len(body)) {
		t.Fatalf("stats %+v", st)
	}

	got, err := os.ReadFile(filepath.Join(dst, "big"))
	must(t, err)

	if !bytes.Equal(got, body) {
		t.Fatal("copy differs from the source")
	}
}

// writerTo is a remote file that records whether it wrote itself.
type writerTo struct {
	File
	used *bool
}

func (f writerTo) WriteTo(w io.Writer) (int64, error) {
	*f.used = true

	return io.Copy(w, f.File)
}

type writerToRemote struct {
	Remote
	used *bool
	// cancel, if set, runs before the file writes itself.
	cancel func()
}

func (r writerToRemote) Open(p string) (File, error) {
	f, err := r.Remote.Open(p)
	if err != nil {
		return nil, err
	}

	if r.cancel != nil {
		r.cancel()
	}

	return writerTo{f, r.used}, nil
}

func TestWriterToUsed(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a"), "hello", 0o644)

	var used bool

	run(t, writerToRemote{Remote: remote(t), used: &used}, src, dst)

	if !used || read(t, filepath.Join(dst, "a")) != "hello" {
		t.Fatalf("used %v", used)
	}
}

func TestCancelWhileWriting(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a"), "hello", 0o644)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var used bool

	_, err := Copy(ctx, writerToRemote{Remote: remote(t), used: &used, cancel: cancel}, src, openDir(t, dst), Limits{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("%v", err)
	}

	// The half-written temporary file is gone and nothing took the name.
	names, err := os.ReadDir(dst)
	must(t, err)

	if len(names) != 0 {
		t.Fatalf("left behind: %v", names)
	}
}

// slowRemote holds every open for a moment and records how many files
// were open at the same time.
type slowRemote struct {
	Remote
	mu        *sync.Mutex
	open, max *int
	fail      string // a file name whose open fails
}

var errOpen = errors.New("open refused")

func (r slowRemote) Open(p string) (File, error) {
	if filepath.Base(p) == r.fail {
		return nil, errOpen
	}

	r.mu.Lock()
	*r.open++
	*r.max = max(*r.max, *r.open)
	r.mu.Unlock()

	time.Sleep(5 * time.Millisecond)

	r.mu.Lock()
	*r.open--
	r.mu.Unlock()

	return r.Remote.Open(p)
}

func newSlow(t *testing.T) (slowRemote, *int) {
	t.Helper()

	m := new(int)

	return slowRemote{Remote: remote(t), mu: new(sync.Mutex), open: new(int), max: m}, m
}

func TestManyFilesInParallel(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()

	for i := range 120 {
		write(t, filepath.Join(src, fmt.Sprintf("d%d/s%d/f%d", i%3, i%5, i)), strconv.Itoa(i), 0o644)
	}

	r, most := newSlow(t)

	st, err := Copy(context.Background(), r, src, openDir(t, dst), Limits{Workers: 4})
	must(t, err)

	if st.Files != 120 || *most < 2 || *most > 4 {
		t.Fatalf("files %d, at most %d open at once", st.Files, *most)
	}

	for i := range 120 {
		if got := read(t, filepath.Join(dst, fmt.Sprintf("d%d/s%d/f%d", i%3, i%5, i))); got != strconv.Itoa(i) {
			t.Fatalf("f%d: %q", i, got)
		}
	}

	// A second run with one file gone keeps the rest and removes it.
	must(t, os.Remove(filepath.Join(src, "d0/s0/f0")))

	st = run(t, r, src, dst)
	if st.Files != 0 || st.Unchanged != 119 || st.Deleted != 1 {
		t.Fatalf("sync %+v", st)
	}
}

func TestWorkerErrorStopsRun(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()

	for i := range 40 {
		write(t, filepath.Join(src, fmt.Sprintf("f%02d", i)), "x", 0o644)
	}

	r, _ := newSlow(t)
	r.fail = "f07"

	_, err := Copy(context.Background(), r, src, openDir(t, dst), Limits{Workers: 4})
	if !errors.Is(err, errOpen) {
		t.Fatalf("got %v, want the worker's error", err)
	}

	// No temporary file of an aborted copy stays behind.
	names, err := os.ReadDir(dst)
	must(t, err)

	for _, n := range names {
		if strings.HasPrefix(n.Name(), tmpPrefix) {
			t.Fatalf("left behind: %s", n.Name())
		}
	}
}

func TestKeep(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	r := remote(t)

	write(t, filepath.Join(src, ".ssh/authorized_keys"), "old keys", 0o600)
	write(t, filepath.Join(src, "htdocs/index.php"), "x", 0o644)
	write(t, filepath.Join(src, "deep/.ssh/kept"), "copied", 0o644)
	write(t, filepath.Join(dst, ".ssh/authorized_keys"), "new keys", 0o600)
	write(t, filepath.Join(dst, "stale"), "gone", 0o644)

	st, err := Copy(context.Background(), r, src, openDir(t, dst), Limits{Keep: []string{".ssh"}})
	must(t, err)

	if got := read(t, filepath.Join(dst, ".ssh/authorized_keys")); got != "new keys" {
		t.Fatalf("kept entry changed: %q", got)
	}

	// Keep applies directly below the target only.
	if got := read(t, filepath.Join(dst, "deep/.ssh/kept")); got != "copied" {
		t.Fatalf("nested entry %q", got)
	}

	if _, err := os.Stat(filepath.Join(dst, "stale")); !os.IsNotExist(err) || st.Deleted != 1 || st.Files != 2 {
		t.Fatalf("stale %v, stats %+v", err, st)
	}
}
