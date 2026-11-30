// SPDX-License-Identifier: AGPL-3.0-or-later

package sites

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// inodeKey names a source file across its hard links.
type inodeKey struct{ dev, ino uint64 }

// keptXattrPrefixes are the extended attributes a move copies: the
// user's own and the POSIX ACLs. security.* and trusted.* belong to the
// system and are left out (ADR-0082).
var keptXattrPrefixes = []string{"user.", "system.posix_acl_access", "system.posix_acl_default"}

func keepXattr(name string) bool {
	for _, p := range keptXattrPrefixes {
		if strings.HasPrefix(name, p) {
			return name == p || strings.HasSuffix(p, ".")
		}
	}

	return false
}

// copyForMove copies the home of site user into the open, empty folder
// dfd for a move to another pool (ADR-0082). dstHome is the path the copy
// will have once the move is done; absolute links into the old home are
// rewritten to it. The folder itself (owner, mode) is the caller's; its
// extended attributes are copied from the home. It returns the walk, also
// on error, so the caller can report its counters.
func (m *Manager) copyForMove(ctx context.Context, user string, dfd int, dstHome string) (*copyWalk, error) {
	w := &copyWalk{ctx: ctx, move: true, dstRoot: dfd, inodes: map[inodeKey]string{}}

	if !strings.HasPrefix(dstHome, "/") || path.Clean(dstHome) != dstHome || dstHome == "/" {
		return w, fmt.Errorf("sites: target home %q must be a clean absolute path", dstHome)
	}

	sfd, site, _, err := m.openHomeForReset(user)
	if err != nil {
		return w, fmt.Errorf("source: %w", err)
	}

	defer unix.Close(sfd)

	srcHome, _ := m.Home(user)

	var st unix.Stat_t
	if err := unix.Fstat(sfd, &st); err != nil {
		return w, fmt.Errorf("stat source home: %w", err)
	}

	w.srcUID, w.uid, w.gid, w.dev = site.UID, site.UID, site.GID, st.Dev
	w.srcHome, w.dstHome = srcHome, dstHome

	if err := w.dir(sfd, dfd, "", 1); err != nil {
		return w, err
	}

	if err := w.copyXattrs(sfd, dfd, "."); err != nil {
		return w, err
	}

	m.opt.Log.InfoContext(ctx, "site home copied for a move", "site", user, "target", dstHome, "files", w.files.Load(), "bytes", w.bytes.Load(), "skipped", w.skipped.Load())

	return w, nil
}

// owner is the owner of the copy of an entry. A clone gives everything to
// the target site; a move keeps the group of the site's own entries and
// gives entries of other owners to the site, as a clone does.
func (w *copyWalk) owner(st *unix.Stat_t) (uid, gid int) {
	if w.move && st.Uid == w.srcUID {
		return int(st.Uid), int(st.Gid)
	}

	return int(w.uid), int(w.gid)
}

// copyHardLinked copies a file with several links once and links its
// other names to that copy. Only the site's own files get here; hard
// links to files of other owners are skipped before.
func (w *copyWalk) copyHardLinked(sparent, dparent int, name, rel string, st *unix.Stat_t) error {
	key := inodeKey{dev: st.Dev, ino: st.Ino}

	if first, ok := w.inodes[key]; ok {
		// The target tree is the agent's own (root only, ADR-0082), so the
		// path of the first copy holds no link of the site user.
		if err := unix.Linkat(w.dstRoot, first, dparent, name, 0); err != nil {
			return w.createErr(rel, err)
		}

		w.files.Add(1)

		return nil
	}

	if err := w.copyFile(sparent, dparent, name, rel, st); err != nil {
		return err
	}

	// A file removed meanwhile was not copied, so it is no link target.
	var got unix.Stat_t
	if err := unix.Fstatat(dparent, name, &got, unix.AT_SYMLINK_NOFOLLOW); err == nil && got.Mode&unix.S_IFMT == unix.S_IFREG {
		w.inodes[key] = rel
	}

	return nil
}

// copyData copies the rest of in to out. ReadFrom uses copy_file_range
// where the file systems allow it; the chunks let a canceled job stop
// inside a large file.
func (w *copyWalk) copyData(in, out *os.File) error {
	for {
		if err := w.ctx.Err(); err != nil {
			return err
		}

		n, err := out.ReadFrom(&io.LimitedReader{R: in, N: copyChunk})
		w.bytes.Add(n)

		if err != nil {
			return err
		}

		if n < copyChunk {
			return nil
		}
	}
}

// copySparse copies only the data of a file with holes, so the copy has
// the same holes, and gives it the source's size.
func (w *copyWalk) copySparse(sfd int, in, out *os.File, size int64) error {
	for off := int64(0); off < size; {
		data, err := unix.Seek(sfd, off, unix.SEEK_DATA)
		if errors.Is(err, unix.ENXIO) {
			break // only a hole is left
		}

		if err != nil {
			return fmt.Errorf("seek data: %w", err)
		}

		hole, err := unix.Seek(sfd, data, unix.SEEK_HOLE)
		if err != nil {
			return fmt.Errorf("seek hole: %w", err)
		}

		if hole > size {
			hole = size // the file grew meanwhile
		}

		if err := w.copyRange(in, out, data, hole-data); err != nil {
			return err
		}

		off = hole
	}

	return out.Truncate(size)
}

func (w *copyWalk) copyRange(in, out *os.File, off, n int64) error {
	for n > 0 {
		if err := w.ctx.Err(); err != nil {
			return err
		}

		c := min(n, copyChunk)

		got, err := io.Copy(io.NewOffsetWriter(out, off), io.NewSectionReader(in, off, c))
		w.bytes.Add(got)

		if err != nil {
			return err
		}

		if got < c {
			return nil // the file shrank meanwhile
		}

		off, n = off+c, n-c
	}

	return nil
}

// copyXattrs copies the kept extended attributes of the open source sfd
// to the open copy dfd; only for a move.
func (w *copyWalk) copyXattrs(sfd, dfd int, rel string) error {
	if !w.move {
		return nil
	}

	names, err := listXattrs(sfd)
	if err != nil {
		return fmt.Errorf("list attributes of %q: %w", rel, err)
	}

	for _, n := range names {
		if !keepXattr(n) {
			continue
		}

		v, err := getXattr(sfd, n)
		if errors.Is(err, unix.ENODATA) {
			continue // removed meanwhile
		}

		if err != nil {
			return fmt.Errorf("read attribute %s of %q: %w", n, rel, err)
		}

		if err := unix.Fsetxattr(dfd, n, v, 0); err != nil {
			return fmt.Errorf("write attribute %s of %q: %w", n, rel, err)
		}
	}

	return nil
}

// xattrTries bounds the retries when an attribute grows between the size
// query and the read.
const xattrTries = 3

func listXattrs(fd int) ([]string, error) {
	for range xattrTries {
		sz, err := unix.Flistxattr(fd, nil)
		if errors.Is(err, unix.ENOTSUP) {
			return nil, nil
		}

		if err != nil || sz == 0 {
			return nil, err
		}

		buf := make([]byte, sz)

		sz, err = unix.Flistxattr(fd, buf)
		if errors.Is(err, unix.ERANGE) {
			continue
		}

		if err != nil {
			return nil, err
		}

		var out []string

		for _, n := range strings.Split(string(buf[:sz]), "\x00") {
			if n != "" {
				out = append(out, n)
			}
		}

		return out, nil
	}

	return nil, unix.ERANGE
}

func getXattr(fd int, name string) ([]byte, error) {
	for range xattrTries {
		sz, err := unix.Fgetxattr(fd, name, nil)
		if err != nil {
			return nil, err
		}

		buf := make([]byte, sz)

		sz, err = unix.Fgetxattr(fd, name, buf)
		if errors.Is(err, unix.ERANGE) {
			continue
		}

		if err != nil {
			return nil, err
		}

		return buf[:sz], nil
	}

	return nil, unix.ERANGE
}

// job returns the counters of the walk.
func (w *copyWalk) job() agentapi.SiteHomeCopyJob {
	var j agentapi.SiteHomeCopyJob
	w.fill(&j)

	return j
}
