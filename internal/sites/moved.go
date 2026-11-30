// SPDX-License-Identifier: AGPL-3.0-or-later

package sites

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"time"

	"golang.org/x/sys/unix"
)

// MovedHome is an old home kept below a pool's .hostashi-moved after a
// move (ADR-0082 item 7).
type MovedHome struct {
	Pool string
	// Name is the entry below .hostashi-moved: <site>-<UTC time>.
	Name    string
	Site    string
	MovedAt time.Time
}

// movedTimeLayout is the time in an old home's name, as RetireHome
// writes it.
const movedTimeLayout = "20060102T150405Z"

// movedNameRe is an old home's name: the site, then the time of the move.
var movedNameRe = regexp.MustCompile(`^([a-z][a-z0-9_-]{1,31})-([0-9]{8}T[0-9]{6}Z)$`)

// ErrMovedName: the name is no old home's name.
var ErrMovedName = errors.New("sites: not the name of an old home")

func parseMovedName(name string) (site string, at time.Time, ok bool) {
	m := movedNameRe.FindStringSubmatch(name)
	if m == nil {
		return "", time.Time{}, false
	}

	at, err := time.Parse(movedTimeLayout, m[2])
	if err != nil {
		return "", time.Time{}, false
	}

	return m[1], at, true
}

// MovedHomes lists the old homes on every available pool, oldest first.
// A pool that is not available is left out; its old homes show again
// when it is back.
func (m *Manager) MovedHomes() ([]MovedHome, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	out := []MovedHome{}

	for _, p := range m.reg.Pools() {
		names, err := m.movedNames(p)
		if err != nil {
			m.opt.Log.Warn("list old homes", "pool", p.Name, "err", err)

			continue
		}

		for _, n := range names {
			if site, at, ok := parseMovedName(n); ok {
				out = append(out, MovedHome{Pool: p.Name, Name: n, Site: site, MovedAt: at})
			}
		}
	}

	slices.SortFunc(out, func(a, b MovedHome) int { return a.MovedAt.Compare(b.MovedAt) })

	return out, nil
}

func (m *Manager) movedNames(p Pool) ([]string, error) {
	pfd, err := openPool(p, m.opt.OwnerUID)
	if err != nil {
		return nil, err
	}

	defer unix.Close(pfd)

	dfd, err := openMovedDir(pfd, m.opt.OwnerUID)
	if errors.Is(err, unix.ENOENT) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	f := os.NewFile(uintptr(dfd), MovedDir) // closes dfd
	defer f.Close()

	return f.Readdirnames(-1)
}

// RemoveMovedHome deletes an old home below pool's .hostashi-moved. One
// that is gone already counts as removed.
func (m *Manager) RemoveMovedHome(pool, name string) error {
	if _, _, ok := parseMovedName(name); !ok {
		return fmt.Errorf("%w: %q", ErrMovedName, name)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	p, ok := m.reg.Pool(pool)
	if !ok {
		return fmt.Errorf("%w: unknown pool %q", ErrNotFound, pool)
	}

	pfd, err := openPool(p, m.opt.OwnerUID)
	if err != nil {
		return err
	}

	defer unix.Close(pfd)

	dfd, err := openMovedDir(pfd, m.opt.OwnerUID)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}

	if err != nil {
		return err
	}

	defer unix.Close(dfd)

	var st unix.Stat_t
	if err := unix.Fstatat(dfd, name, &st, unix.AT_SYMLINK_NOFOLLOW); errors.Is(err, unix.ENOENT) {
		return nil
	} else if err != nil {
		return fmt.Errorf("stat old home: %w", err)
	}

	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		return fmt.Errorf("%w: old home %s is not a folder", ErrHomeUnsafe, name)
	}

	// The old home keeps the owner it had; its site may be gone since.
	if err := removeHome(dfd, name, st.Uid, st.Gid); err != nil {
		return err
	}

	m.opt.Log.Info("old home removed", "pool", pool, "name", name)

	return nil
}

// openMovedDir opens .hostashi-moved below the pool fd without making it;
// it must be the agent's own (root, 0700).
func openMovedDir(pfd int, ownerUID uint32) (int, error) {
	fd, err := unix.Openat2(pfd, MovedDir, &unix.OpenHow{Flags: dirFlags, Resolve: noEscape})
	if errors.Is(err, unix.ENOENT) {
		return -1, err
	}

	if err != nil {
		return -1, fmt.Errorf("%w: open %s: %w", ErrHomeUnsafe, MovedDir, err)
	}

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Uid != ownerUID || st.Mode&0o777 != 0o700 {
		unix.Close(fd)

		return -1, fmt.Errorf("%w: %s is not owned by uid %d with mode 0700", ErrHomeUnsafe, MovedDir, ownerUID)
	}

	return fd, nil
}
