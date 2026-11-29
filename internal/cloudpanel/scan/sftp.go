// SPDX-License-Identifier: AGPL-3.0-or-later

package scan

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/pkg/sftp"
)

// RunSFTP scans the old server through an SFTP session (ADR-0026
// Addendum 1). On the old server the session is a read-only sftp-server
// running as root, so it sees the same files as a local scan there.
// o.Root is the remote directory that stands for "/" ("/" in real use, a
// fixture tree in tests). A time limit is up to the caller: closing the
// client makes every pending request fail.
func RunSFTP(c *sftp.Client, o Options) (*Report, error) {
	root := o.Root
	if root == "" {
		root = "/"
	}

	if !strings.HasPrefix(root, "/") || strings.ContainsRune(root, 0) {
		return nil, fmt.Errorf("root %q is not an absolute path", root)
	}

	r := &sftpReader{c: c, root: path.Clean(root), requireRootOwned: o.RequireRootOwned}

	return run(r, o)
}

// sftpReader is the reader of the scanner over SFTP. SFTP has neither
// O_NOFOLLOW nor openat2, so every read checks the path with stat or lstat
// first, which keeps FIFOs and devices from being opened at all, and then
// checks the open handle with fstat (SSH_FXP_FSTAT) before reading, so a
// file swapped in between is refused, not read. Ownership comes from the
// uid in the SFTP attributes.
type sftpReader struct {
	c                *sftp.Client
	root             string
	requireRootOwned bool
}

// remote maps an absolute path of the old system to the remote path.
func (r *sftpReader) remote(abs string) (string, error) {
	p, err := rel(abs)
	if err != nil {
		return "", err
	}

	return path.Join(r.root, p), nil
}

func sftpUID(st fs.FileInfo) (uint32, bool) {
	fst, ok := st.Sys().(*sftp.FileStat)
	if !ok {
		return 0, false
	}

	return fst.UID, true
}

// readRegular reads a regular file of at most limit bytes. nofollow
// refuses a symlink as the last component. check runs on the attributes
// of the open handle.
func (r *sftpReader) readRegular(abs string, limit int64, nofollow bool, check func(fs.FileInfo) error) ([]byte, error) {
	p, err := r.remote(abs)
	if err != nil {
		return nil, err
	}

	var pre fs.FileInfo
	if nofollow {
		pre, err = r.c.Lstat(p)
	} else {
		pre, err = r.c.Stat(p)
	}

	if err != nil {
		return nil, &fs.PathError{Op: "stat", Path: abs, Err: err}
	}

	if !pre.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", abs)
	}

	f, err := r.c.Open(p)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: abs, Err: err}
	}
	defer f.Close()

	st, err := f.Stat() // SSH_FXP_FSTAT on the handle
	if err != nil {
		return nil, err
	}

	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", abs)
	}

	if err := check(st); err != nil {
		return nil, err
	}

	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}

	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s: larger than %d bytes", abs, limit)
	}

	return b, nil
}

func (r *sftpReader) ReadFile(abs string, limit int64) ([]byte, error) {
	return r.readRegular(abs, limit, false, func(st fs.FileInfo) error {
		if !r.requireRootOwned {
			return nil
		}

		uid, ok := sftpUID(st)
		if !ok {
			return fmt.Errorf("%s: cannot determine owner", abs)
		}

		if uid != 0 || st.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("%s: %w", abs, ErrUntrusted)
		}

		return nil
	})
}

func (r *sftpReader) Exists(abs string) bool {
	_, err := r.Mode(abs)
	return err == nil
}

func (r *sftpReader) Mode(abs string) (fs.FileMode, error) {
	p, err := r.remote(abs)
	if err != nil {
		return 0, err
	}

	st, err := r.c.Lstat(p)
	if err != nil {
		return 0, &fs.PathError{Op: "lstat", Path: abs, Err: err}
	}

	return st.Mode(), nil
}

func (r *sftpReader) ReadDir(abs string, limit int) ([]string, error) {
	p, err := r.remote(abs)
	if err != nil {
		return nil, err
	}

	ents, err := r.c.ReadDir(p)
	if err != nil {
		return nil, &fs.PathError{Op: "readdir", Path: abs, Err: err}
	}

	if len(ents) > limit {
		return nil, fmt.Errorf("%s: more than %d entries", abs, limit)
	}

	names := make([]string, 0, len(ents))
	for _, e := range ents {
		names = append(names, e.Name())
	}

	sort.Strings(names)

	return names, nil
}

func (r *sftpReader) ReadOwned(abs string, uid int, limit int64) ([]byte, error) {
	return r.readOwned(abs, uid, limit, false)
}

func (r *sftpReader) ReadUserFile(abs string, uid int, limit int64) ([]byte, error) {
	return r.readOwned(abs, uid, limit, true)
}

func (r *sftpReader) readOwned(abs string, uid int, limit int64, nofollow bool) ([]byte, error) {
	return r.readRegular(abs, limit, nofollow, func(st fs.FileInfo) error {
		if !r.requireRootOwned && !nofollow {
			return nil
		}

		got, ok := sftpUID(st)
		if !ok || int64(got) != int64(uid) {
			return fmt.Errorf("%s: not owned by uid %d", abs, uid)
		}

		return nil
	})
}

// Usage sums the sizes below abs from the attributes READDIR returns,
// without following symlinks (sftp-server reports lstat attributes for
// directory entries). SFTP has no link count, block count or device, so
// hard links count once per name, the bytes are file sizes rather than
// allocated blocks, and other file systems mounted below the home are
// counted too: the result is an estimate (Usage.Apparent).
func (r *sftpReader) Usage(abs string, tick func(Usage)) (Usage, error) {
	p, err := r.remote(abs)
	if err != nil {
		return Usage{}, err
	}

	st, err := r.c.Lstat(p)
	if err != nil {
		return Usage{}, &fs.PathError{Op: "lstat", Path: abs, Err: err}
	}

	if !st.IsDir() {
		return Usage{}, fmt.Errorf("%s: not a directory", abs)
	}

	w := sftpUsageWalk{c: r.c, tick: tick}
	w.add(st)

	err = w.dir(p, 0)

	u := Usage{Bytes: w.bytes, Inodes: w.inodes, Apparent: true}
	if errors.Is(err, errUsageLimit) {
		u.Partial = true
		err = nil
	}

	return u, err
}

type sftpUsageWalk struct {
	c             *sftp.Client
	bytes, inodes int64
	tick          func(Usage)
}

func (w *sftpUsageWalk) add(st fs.FileInfo) {
	w.inodes++

	if sz := st.Size(); sz > 0 {
		w.bytes += sz
	}
}

func (w *sftpUsageWalk) dir(p string, depth int) error {
	if depth >= maxUsageDepth {
		return errUsageLimit
	}

	ents, err := w.c.ReadDir(p)
	if err != nil {
		if depth == 0 {
			return err
		}

		return nil // removed or unreadable while we walk, as in the local walk
	}

	for _, e := range ents {
		if w.inodes >= maxUsageEntries {
			return errUsageLimit
		}

		w.add(e)

		if !e.IsDir() {
			continue
		}

		if err := w.dir(path.Join(p, e.Name()), depth+1); err != nil {
			return err
		}
	}

	if w.tick != nil {
		w.tick(Usage{Bytes: w.bytes, Inodes: w.inodes, Apparent: true})
	}

	return nil
}
