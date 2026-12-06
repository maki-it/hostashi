// SPDX-License-Identifier: AGPL-3.0-or-later

// Package transfer copies one site's files from the old CloudPanel server
// into a directory on this server (ADR-0026 Part 1 and Part 3).
//
// The old side is read over SFTP; the key there is locked to a read-only
// sftp-server. The tree that comes back is untrusted: names, types, modes,
// link targets and owners are checked here before anything is written, and
// every local path is opened beneath the target directory without following
// symlinks. The caller runs this as the site user (the import job drops its
// root rights first), so files land owned by that user without a chown.
//
// Directories are walked one after another; the files of a run are fetched
// by a few workers at once over the same SFTP session, so a tree of many
// small files does not wait one round trip after the other.
//
// A run mirrors the old tree: files with the same size and modification
// time are kept, changed files are replaced through a temporary name and a
// rename, and local entries the old tree no longer has are removed. The
// first copy and the final sync before the DNS switch are the same call.
package transfer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/sys/unix"
)

// Remote is the read side, an SFTP session in production.
type Remote interface {
	ReadDir(p string) ([]fs.FileInfo, error)
	Lstat(p string) (fs.FileInfo, error)
	ReadLink(p string) (string, error)
	Open(p string) (File, error)
}

// File is an open remote file. Stat reports the opened file, not the name.
type File interface {
	io.ReadCloser
	Stat() (fs.FileInfo, error)
}

// SFTP adapts an SFTP client to Remote.
func SFTP(c *sftp.Client) Remote { return sftpRemote{c} }

type sftpRemote struct{ c *sftp.Client }

func (r sftpRemote) ReadDir(p string) ([]fs.FileInfo, error) { return r.c.ReadDir(p) }
func (r sftpRemote) Lstat(p string) (fs.FileInfo, error)     { return r.c.Lstat(p) }
func (r sftpRemote) ReadLink(p string) (string, error)       { return r.c.ReadLink(p) }
func (r sftpRemote) Open(p string) (File, error)             { return r.c.Open(p) }

// Limits bound one run. Zero values take the defaults.
type Limits struct {
	MaxEntries int // files, directories and links together
	MaxDepth   int
	// Progress, if set, gets the counts so far about every ProgressEvery
	// (default 2 s) while the copy runs, from the copying goroutine.
	Progress      func(Stats)
	ProgressEvery time.Duration
	// Workers is how many files are fetched at the same time (default
	// DefaultWorkers).
	Workers int
	// Keep names entries directly below the target that the run leaves
	// alone on both sides: not copied from the old tree, not removed here.
	Keep []string
}

// Defaults. web2's largest site has a few hundred thousand files [E].
const (
	DefaultMaxEntries = 5_000_000
	DefaultMaxDepth   = 128
	// DefaultWorkers files in flight hide most of the round trips of small
	// files; a large file already keeps up to 64 reads in flight itself,
	// which bounds the buffers to about 8 × 64 × 32 KiB [E].
	DefaultWorkers   = 8
	maxName          = 255
	maxPath          = 4096
	maxSkippedListed = 100
	tmpPrefix        = ".hostashi-import-"
)

// Stats counts what one run did.
type Stats struct {
	Files     int64 `json:"files"`     // copied files
	Bytes     int64 `json:"bytes"`     // bytes of copied files
	Unchanged int64 `json:"unchanged"` // files kept because size and time match
	Dirs      int64 `json:"dirs"`
	Links     int64 `json:"links"`
	Deleted   int64 `json:"deleted"` // local entries the old tree no longer has
	Skipped   int64 `json:"skipped"`
	// SkippedPaths lists the first skipped entries with the reason.
	SkippedPaths []string `json:"skippedPaths"`
}

// ErrUnsafe marks a remote tree that cannot be copied safely at all.
var ErrUnsafe = errors.New("transfer: unsafe remote tree")

// Copy mirrors the remote directory src into the open directory dst. Every
// entry must belong to the owner of src on the old server, or carry the
// group of src and be readable by that group: CloudPanel gives a site's
// extra SSH users the site user's group, so what they upload belongs to
// them but stays the site's. Anything else (a file of another user, a
// symlink swapped in for a file, a device, a FIFO or a socket) is skipped
// and listed in Stats.
func Copy(ctx context.Context, r Remote, src string, dst int, lim Limits) (Stats, error) {
	if lim.MaxEntries <= 0 {
		lim.MaxEntries = DefaultMaxEntries
	}

	if lim.MaxDepth <= 0 {
		lim.MaxDepth = DefaultMaxDepth
	}

	if !path.IsAbs(src) || path.Clean(src) != src || len(src) > maxPath || strings.ContainsRune(src, 0) {
		return Stats{}, fmt.Errorf("%w: source %q", ErrUnsafe, src)
	}

	root, err := r.Lstat(src)
	if err != nil {
		return Stats{}, fmt.Errorf("transfer: %s: %w", src, err)
	}

	owner, ok := ownerOf(root)
	if !ok || !root.IsDir() {
		return Stats{}, fmt.Errorf("%w: %s is not a directory with a known owner", ErrUnsafe, src)
	}

	if lim.ProgressEvery <= 0 {
		lim.ProgressEvery = 2 * time.Second
	}

	if lim.Workers <= 0 {
		lim.Workers = DefaultWorkers
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	c := &copier{
		ctx: ctx, cancel: cancel, r: r, owner: owner, lim: lim,
		sem: make(chan struct{}, lim.Workers), st: Stats{SkippedPaths: []string{}}, last: time.Now(),
	}

	err = c.dir(src, "", dst, 0)

	// A worker's error stops the walk through the shared context; report
	// that error, not the cancel it caused.
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.failed != nil {
		err = c.failed
	}

	return c.st, err
}

type copier struct {
	ctx     context.Context //nolint:containedctx // one run, one context
	cancel  context.CancelFunc
	r       Remote
	owner   owner
	lim     Limits
	entries int           // walk only
	last    time.Time     // of the last progress report, walk only
	sem     chan struct{} // one slot per file in flight

	mu     sync.Mutex // guards st and failed, shared with the workers
	st     Stats
	failed error // the first error of a worker
}

// count changes the stats under the lock.
func (c *copier) count(f func(*Stats)) {
	c.mu.Lock()
	f(&c.st)
	c.mu.Unlock()
}

// fail keeps the first error of a worker and stops the run.
func (c *copier) fail(err error) {
	c.mu.Lock()
	if c.failed == nil {
		c.failed = err
	}
	c.mu.Unlock()
	c.cancel()
}

// tick reports the counts if a report is due.
func (c *copier) tick() {
	if c.lim.Progress == nil || time.Since(c.last) < c.lim.ProgressEvery {
		return
	}

	c.last = time.Now()

	c.mu.Lock()
	st := c.st
	c.mu.Unlock()

	st.SkippedPaths = nil
	c.lim.Progress(st)
}

// beneath resolves one name inside a directory fd, refusing symlinks,
// magic links and "..".
const beneath = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS

func (c *copier) skip(rel, why string) {
	c.count(func(st *Stats) {
		st.Skipped++
		if len(st.SkippedPaths) < maxSkippedListed {
			st.SkippedPaths = append(st.SkippedPaths, orDot(rel)+": "+why)
		}
	})
}

// dir mirrors the remote directory rpath (rel below src) into the open
// local directory fd.
func (c *copier) dir(rpath, rel string, fd, depth int) error {
	if depth > c.lim.MaxDepth {
		return fmt.Errorf("%w: deeper than %d directories at %s", ErrUnsafe, c.lim.MaxDepth, orDot(rel))
	}

	list, err := c.r.ReadDir(rpath)
	if err != nil {
		return fmt.Errorf("read %s: %w", rpath, err)
	}

	// The files of this directory may still be in flight: they write into
	// fd, which the caller closes, and prune must not see their temporary
	// names. Wait for them on every way out.
	var wg sync.WaitGroup
	defer wg.Wait()

	keep := make(map[string]bool, len(list))

	for _, fi := range list {
		if err := c.ctx.Err(); err != nil {
			return err
		}

		name := fi.Name()
		if name == "." || name == ".." {
			continue
		}

		if !validName(name) {
			return fmt.Errorf("%w: name %q in %s", ErrUnsafe, name, rpath)
		}

		child := path.Join(rel, name)
		if len(rpath)+1+len(name) > maxPath {
			return fmt.Errorf("%w: path longer than %d bytes at %s", ErrUnsafe, maxPath, child)
		}

		// A skipped entry keeps whatever is here locally under that name.
		keep[name] = true

		if rel == "" && slices.Contains(c.lim.Keep, name) {
			continue
		}

		c.entries++
		if c.entries > c.lim.MaxEntries {
			return fmt.Errorf("%w: more than %d entries", ErrUnsafe, c.lim.MaxEntries)
		}

		c.tick()

		if err := c.entry(path.Join(rpath, name), child, fd, fi, depth, &wg); err != nil {
			return err
		}
	}

	wg.Wait()
	c.tick() // the files of this directory have landed

	if rel == "" {
		for _, name := range c.lim.Keep {
			keep[name] = true
		}
	}

	if err := c.ctx.Err(); err != nil {
		return err
	}

	return c.prune(rel, fd, keep)
}

func (c *copier) entry(rpath, rel string, parent int, fi fs.FileInfo, depth int, wg *sync.WaitGroup) error {
	name := path.Base(rel)

	if !c.owner.allows(fi) {
		c.skip(rel, "not owned by the site user or readable by its group")

		return nil
	}

	// Only these three types are copied; every other one is skipped.
	//exhaustive:ignore
	switch fi.Mode().Type() {
	case fs.ModeDir:
		fd, err := c.mkdir(parent, name)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		defer unix.Close(fd)

		c.count(func(st *Stats) { st.Dirs++ })

		if err := c.dir(rpath, rel, fd, depth+1); err != nil {
			return err
		}

		// Set at the end, so a read-only directory can still be filled.
		return unix.Fchmod(fd, DirMode)
	case 0:
		return c.file(rpath, rel, parent, fi, wg)
	case fs.ModeSymlink:
		return c.link(rpath, rel, parent, fi)
	default:
		c.skip(rel, "not a file, directory or symlink")

		return nil
	}
}

// mkdir opens the directory name in parent, replacing anything else of
// that name.
func (c *copier) mkdir(parent int, name string) (int, error) {
	how := &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC, Resolve: beneath}

	var st unix.Stat_t

	err := unix.Fstatat(parent, name, &st, unix.AT_SYMLINK_NOFOLLOW)

	switch {
	case err == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR:
	case err == nil:
		if err := removeAll(parent, name, 0); err != nil {
			return -1, err
		}

		fallthrough
	case errors.Is(err, unix.ENOENT):
		if err := unix.Mkdirat(parent, name, 0o700); err != nil {
			return -1, err
		}
	default:
		return -1, err
	}

	return unix.Openat2(parent, name, how)
}

// file keeps an unchanged file on the walk and hands a changed one to a
// worker, waiting for a free slot first.
func (c *copier) file(rpath, rel string, parent int, fi fs.FileInfo, wg *sync.WaitGroup) error {
	name := path.Base(rel)
	mtime := fi.ModTime()

	var st unix.Stat_t
	if err := unix.Fstatat(parent, name, &st, unix.AT_SYMLINK_NOFOLLOW); err == nil &&
		st.Mode&unix.S_IFMT == unix.S_IFREG && st.Size == fi.Size() && st.Mtim.Sec == mtime.Unix() {
		c.count(func(st *Stats) { st.Unchanged++ })

		// A copy of an earlier run may still carry the old server's mode.
		// The job runs as the site user, so this reaches its own files only.
		if want := fileMode(fi); st.Mode&0o7777 != want {
			if err := unix.Fchmodat(parent, name, want, 0); err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
		}

		return nil
	}

	select {
	case c.sem <- struct{}{}:
	case <-c.ctx.Done():
		return c.ctx.Err()
	}

	wg.Add(1)

	go func() {
		defer wg.Done()
		defer func() { <-c.sem }()

		if err := c.fetch(rpath, rel, parent, fi); err != nil {
			c.fail(err)
		}
	}()

	return nil
}

// fetch copies one remote file into parent. It runs on a worker.
func (c *copier) fetch(rpath, rel string, parent int, fi fs.FileInfo) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}

	name := path.Base(rel)
	mtime := fi.ModTime()

	f, err := c.r.Open(rpath)
	if err != nil {
		return fmt.Errorf("open %s: %w", rpath, err)
	}
	defer f.Close()

	// The name may have been swapped for a symlink to another user's file
	// since it was listed: the opened file must still be the site user's
	// regular file.
	ofi, err := f.Stat()
	if err != nil {
		return fmt.Errorf("stat %s: %w", rpath, err)
	}

	if !c.owner.allows(ofi) || !ofi.Mode().IsRegular() {
		c.skip(rel, "changed into another user's file or a non-file while it was read")

		return nil
	}

	n, err := c.replace(parent, name, func(tmp int) (int64, error) {
		// The fd stays owned by replace, which closes it.
		n, err := c.copyFile(fdWriter(tmp), f)
		if err == nil {
			err = unix.Fchmod(tmp, fileMode(fi))
		}

		return n, err
	}, mtime)
	if err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}

	c.count(func(st *Stats) {
		st.Files++
		st.Bytes += n
	})

	return nil
}

func (c *copier) link(rpath, rel string, parent int, fi fs.FileInfo) error {
	name := path.Base(rel)

	target, err := c.r.ReadLink(rpath)
	if err != nil {
		return fmt.Errorf("readlink %s: %w", rpath, err)
	}

	if target == "" || len(target) > maxPath || strings.ContainsRune(target, 0) {
		c.skip(rel, "symlink target is empty or too long")

		return nil
	}

	buf := make([]byte, maxPath+1)
	if n, err := unix.Readlinkat(parent, name, buf); err == nil && string(buf[:n]) == target {
		c.count(func(st *Stats) { st.Unchanged++ })

		return nil
	}

	// The link is created, never followed: it points where it pointed on
	// the old server.
	tmp := tmpName()
	if err := unix.Symlinkat(target, parent, tmp); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}

	ts := times(fi.ModTime())
	if err := unix.UtimesNanoAt(parent, tmp, ts, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		_ = unix.Unlinkat(parent, tmp, 0)

		return fmt.Errorf("%s: %w", rel, err)
	}

	if err := c.put(parent, tmp, name); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}

	c.count(func(st *Stats) { st.Links++ })

	return nil
}

// replace writes a new file under a temporary name and renames it over
// name, so a reader of the live web root sees the old or the new file.
func (c *copier) replace(parent int, name string, write func(fd int) (int64, error), mtime time.Time) (int64, error) {
	tmp := tmpName()

	fd, err := unix.Openat(parent, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return 0, err
	}

	n, err := write(fd)
	if err == nil {
		err = unix.UtimesNanoAt(parent, tmp, times(mtime), unix.AT_SYMLINK_NOFOLLOW)
	}

	if cerr := unix.Close(fd); err == nil {
		err = cerr
	}

	if err == nil {
		err = c.put(parent, tmp, name)
	}

	if err != nil {
		_ = unix.Unlinkat(parent, tmp, 0)

		return n, err
	}

	return n, nil
}

// put renames tmp over name. A directory of that name is removed first,
// since a rename cannot replace a directory with a file.
func (c *copier) put(parent int, tmp, name string) error {
	var st unix.Stat_t
	if err := unix.Fstatat(parent, name, &st, unix.AT_SYMLINK_NOFOLLOW); err == nil && st.Mode&unix.S_IFMT == unix.S_IFDIR {
		if err := removeAll(parent, name, 0); err != nil {
			return err
		}
	}

	return unix.Renameat(parent, tmp, parent, name)
}

// prune removes the local entries of fd that keep does not list.
func (c *copier) prune(rel string, fd int, keep map[string]bool) error {
	names, err := readNames(fd)
	if err != nil {
		return fmt.Errorf("list %s: %w", orDot(rel), err)
	}

	for _, name := range names {
		if keep[name] {
			continue
		}

		if err := removeAll(fd, name, 0); err != nil {
			return fmt.Errorf("remove %s: %w", path.Join(rel, name), err)
		}

		c.count(func(st *Stats) { st.Deleted++ })
	}

	return nil
}

// removeAll removes name in parent and everything below it, without
// following symlinks.
func removeAll(parent int, name string, depth int) error {
	if depth > DefaultMaxDepth*2 {
		return errors.New("tree too deep to remove")
	}

	var st unix.Stat_t
	if err := unix.Fstatat(parent, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}

		return err
	}

	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return unix.Unlinkat(parent, name, 0)
	}

	fd, err := unix.Openat2(parent, name, &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC, Resolve: beneath})
	if err != nil {
		return err
	}

	// A directory without write permission (copied from a read-only one)
	// must become writable before its entries can go.
	_ = unix.Fchmod(fd, 0o700)

	names, err := readNames(fd)
	if err == nil {
		for _, n := range names {
			if err = removeAll(fd, n, depth+1); err != nil {
				break
			}
		}
	}

	_ = unix.Close(fd)

	if err != nil {
		return err
	}

	return unix.Unlinkat(parent, name, unix.AT_REMOVEDIR)
}

// readNames lists a directory fd without moving its offset for others.
func readNames(fd int) ([]string, error) {
	dfd, err := unix.Openat2(fd, ".", &unix.OpenHow{Flags: unix.O_RDONLY | unix.O_DIRECTORY | unix.O_CLOEXEC, Resolve: beneath})
	if err != nil {
		return nil, err
	}

	f := os.NewFile(uintptr(dfd), ".")
	defer f.Close()

	return f.Readdirnames(-1)
}

// owner is the site's user and group on the old server: the owner and
// group of the source directory.
type owner struct{ uid, gid uint32 }

// ownerOf returns the owner of a remote entry. SFTP attributes carry the
// numeric uid and gid; a server that does not send them gives no owner.
func ownerOf(fi fs.FileInfo) (owner, bool) {
	st, ok := fi.Sys().(*sftp.FileStat)
	if !ok {
		return owner{}, false
	}

	return owner{st.UID, st.GID}, true
}

// allows reports whether an entry is the site's: owned by the site user,
// or owned by someone else with the site's group and readable by that
// group (a directory also searchable). The second case is what a site's
// extra SSH user uploads on CloudPanel.
//
// The group rule cannot reach another user's private file: only root or a
// member of the site's group can give a file that group, and a file the
// group cannot read is still skipped, so nothing is copied that the site's
// group could not read on the old server already. Group 0 never counts.
func (o owner) allows(fi fs.FileInfo) bool {
	e, ok := ownerOf(fi)
	if !ok {
		return false
	}

	if e.uid == o.uid {
		return true
	}

	if o.gid == 0 || e.gid != o.gid {
		return false
	}

	need := fs.FileMode(0o040)
	if fi.IsDir() {
		need |= 0o010
	}

	return fi.Mode().Perm()&need == need
}

// perm keeps the permission bits only: setuid, setgid and sticky are
// dropped.
// Modes of the copies: those of a permissions reset (ADR-0067), not the old
// server's. CloudPanel's trees often have modes such as 0770 and 0660 for
// its own group, which nginx here cannot read.
const (
	DirMode  = 0o755
	FileMode = 0o644
	ExecMode = 0o755
)

// fileMode keeps a file executable if any execute bit was set; setuid,
// setgid, sticky and write for others never come along.
func fileMode(fi fs.FileInfo) uint32 {
	if fi.Mode().Perm()&0o111 != 0 {
		return ExecMode
	}

	return FileMode
}

func validName(n string) bool {
	return n != "" && len(n) <= maxName && !strings.ContainsAny(n, "/\x00")
}

func tmpName() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)

	return tmpPrefix + hex.EncodeToString(b)
}

func times(t time.Time) []unix.Timespec {
	ts := unix.NsecToTimespec(t.UnixNano())

	return []unix.Timespec{ts, ts}
}

func orDot(rel string) string {
	if rel == "" {
		return "."
	}

	return rel
}

// copyFile copies an open remote file to w. An SFTP file writes itself
// with many read requests in flight (pkg/sftp File.WriteTo), so a large
// file is bound by the bandwidth and not by one round trip per 32 KiB
// read; the cancel check then sits on the writing side.
func (c *copier) copyFile(w io.Writer, f File) (int64, error) {
	if wt, ok := f.(io.WriterTo); ok {
		n, err := wt.WriteTo(ctxWriter{c.ctx, w})
		if err == nil {
			err = c.ctx.Err()
		}

		return n, err
	}

	return io.Copy(w, ctxReader{c.ctx, f})
}

// ctxWriter stops a long copy when the run is canceled.
type ctxWriter struct {
	ctx context.Context //nolint:containedctx // per write
	w   io.Writer
}

func (w ctxWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}

	return w.w.Write(p)
}

// ctxReader stops a long copy when the run is canceled.
type ctxReader struct {
	ctx context.Context //nolint:containedctx // per read
	r   io.Reader
}

func (r ctxReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}

	return r.r.Read(p)
}

// fdWriter writes to a file descriptor it does not own.
type fdWriter int

func (w fdWriter) Write(p []byte) (int, error) {
	n := 0

	for n < len(p) {
		m, err := unix.Write(int(w), p[n:])
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}

			return n, err
		}

		n += m
	}

	return n, nil
}
