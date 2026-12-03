// SPDX-License-Identifier: AGPL-3.0-or-later

package cpimport

import (
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sites"
)

const (
	dirOpen = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	beneath = unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS | unix.RESOLVE_NO_XDEV
	// maxWalkDepth and maxWalkEntries bound counting a leftover; a tree
	// beyond them is reported with what was counted so far.
	maxWalkDepth   = 128
	maxWalkEntries = 2_000_000
)

// Leftovers lists what imports left in the site's home: the import
// directory, the dumps, web roots kept by activations and the copies of
// wp-config.php. Only entries of the site's user count.
func (a *Agent) Leftovers(site string) ([]agentapi.CloudPanelLeftover, error) {
	if err := (agentapi.CloudPanelLeftoversRequest{Site: site}).Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	home, err := siteHome(a.StateDir, site, owner())
	if err != nil {
		return nil, err
	}

	hfd, err := openHome(home)
	if err != nil {
		return nil, err
	}
	defer unix.Close(hfd)

	return leftovers(hfd, home.UID)
}

// RemoveLeftovers removes the named leftovers of the site. It is refused
// while an import of any site runs, so an import never loses its target.
func (a *Agent) RemoveLeftovers(site string, paths []string) ([]string, error) {
	if err := (agentapi.CloudPanelLeftoversRemoveRequest{Site: site, Paths: paths}).Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	home, err := siteHome(a.StateDir, site, owner())
	if err != nil {
		return nil, err
	}

	if err := ensureDir(a.Dir); err != nil {
		return nil, err
	}

	unlock, err := lock(a.lockPath())
	if err != nil {
		return nil, err
	}
	defer unlock()

	all, err := a.imports()
	if err != nil {
		return nil, err
	}

	for _, r := range all {
		if r.State == agentapi.ImportQueued && time.Since(r.Created) < time.Minute {
			return nil, ErrBusy
		}
	}

	hfd, err := openHome(home)
	if err != nil {
		return nil, err
	}
	defer unix.Close(hfd)

	removed := make([]string, 0, len(paths))

	for _, p := range paths {
		if err := removeLeftover(hfd, p, home.UID); err != nil {
			return removed, fmt.Errorf("cpimport: remove %s: %w", p, err)
		}

		removed = append(removed, p)
	}

	return removed, nil
}

func (a *Agent) lockPath() string { return a.Dir + "/" + lockFile }

// openHome opens the site's home without symlinks; it must be the site
// user's directory.
func openHome(home sites.Home) (int, error) {
	hfd, err := unix.Openat2(unix.AT_FDCWD, home.Path, &unix.OpenHow{
		Flags:   dirOpen,
		Resolve: unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS,
	})
	if err != nil {
		return -1, fmt.Errorf("open home %s: %w", home.Path, err)
	}

	if !ownedDir(hfd, ".", home.UID) {
		_ = unix.Close(hfd)

		return -1, fmt.Errorf("home %s is not the site user's", home.Path)
	}

	return hfd, nil
}

func leftovers(hfd int, uid uint32) ([]agentapi.CloudPanelLeftover, error) {
	names, err := readDirNames(hfd, ".")
	if err != nil {
		return nil, err
	}

	out := []agentapi.CloudPanelLeftover{}

	for _, n := range names {
		kind := agentapi.LeftoverKind(n)
		if kind == "" || kind == agentapi.LeftoverWPConfig {
			continue
		}

		var st unix.Stat_t
		if unix.Fstatat(hfd, n, &st, unix.AT_SYMLINK_NOFOLLOW) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Uid != uid {
			continue
		}

		l := agentapi.CloudPanelLeftover{Path: n, Kind: kind, Modified: mtime(st)}

		fd, err := unix.Openat2(hfd, n, &unix.OpenHow{Flags: dirOpen, Resolve: beneath})
		if err != nil {
			continue
		}

		entries := 0
		count(fd, 0, &entries, &l)
		_ = unix.Close(fd)

		out = append(out, l)
	}

	// The copies of wp-config.php: regular files of the site's user.
	dir := agentapi.CloudPanelWPConfigBackupDir

	if dfd, err := unix.Openat2(hfd, dir, &unix.OpenHow{Flags: dirOpen, Resolve: beneath}); err == nil {
		files, _ := readDirNames(dfd, ".")

		for _, n := range files {
			p := path.Join(dir, n)
			if agentapi.LeftoverKind(p) != agentapi.LeftoverWPConfig {
				continue
			}

			var st unix.Stat_t
			if unix.Fstatat(dfd, n, &st, unix.AT_SYMLINK_NOFOLLOW) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uid {
				continue
			}

			out = append(out, agentapi.CloudPanelLeftover{Path: p, Kind: agentapi.LeftoverWPConfig, Bytes: st.Size, Files: 1, Modified: mtime(st)})
		}

		_ = unix.Close(dfd)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })

	return out, nil
}

// count adds the regular files below the directory fd to l.
func count(fd, depth int, entries *int, l *agentapi.CloudPanelLeftover) {
	if depth > maxWalkDepth {
		return
	}

	names, err := readDirNames(fd, ".")
	if err != nil {
		return
	}

	for _, n := range names {
		*entries++
		if *entries > maxWalkEntries {
			return
		}

		var st unix.Stat_t
		if unix.Fstatat(fd, n, &st, unix.AT_SYMLINK_NOFOLLOW) != nil {
			continue
		}

		switch st.Mode & unix.S_IFMT {
		case unix.S_IFREG:
			l.Files++
			l.Bytes += st.Size
		case unix.S_IFDIR:
			sub, err := unix.Openat2(fd, n, &unix.OpenHow{Flags: dirOpen, Resolve: beneath})
			if err != nil {
				continue
			}

			count(sub, depth+1, entries, l)
			_ = unix.Close(sub)
		}
	}
}

// removeLeftover removes one leftover below the home. A directory must be
// the site user's; a missing one counts as removed.
func removeLeftover(hfd int, p string, uid uint32) error {
	if agentapi.LeftoverKind(p) == agentapi.LeftoverWPConfig {
		dfd, err := unix.Openat2(hfd, path.Dir(p), &unix.OpenHow{Flags: dirOpen, Resolve: beneath})
		if errors.Is(err, unix.ENOENT) {
			return nil
		}

		if err != nil {
			return err
		}

		defer unix.Close(dfd)

		name := path.Base(p)

		var st unix.Stat_t
		if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			if errors.Is(err, unix.ENOENT) {
				return nil
			}

			return err
		}

		if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uid {
			return errors.New("not a file of the site's user")
		}

		if err := unix.Unlinkat(dfd, name, 0); err != nil && !errors.Is(err, unix.ENOENT) {
			return err
		}

		return nil
	}

	var st unix.Stat_t
	if err := unix.Fstatat(hfd, p, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return nil
		}

		return err
	}

	if st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Uid != uid {
		return errors.New("not a directory of the site's user")
	}

	return sites.RemoveTree(hfd, p)
}

func readDirNames(dirfd int, name string) ([]string, error) {
	fd, err := unix.Openat2(dirfd, name, &unix.OpenHow{Flags: dirOpen, Resolve: beneath})
	if err != nil {
		return nil, err
	}

	f := os.NewFile(uintptr(fd), "dir")
	defer f.Close()

	return f.Readdirnames(-1)
}

func mtime(st unix.Stat_t) time.Time {
	return time.Unix(st.Mtim.Sec, st.Mtim.Nsec).UTC()
}
