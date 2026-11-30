// SPDX-License-Identifier: AGPL-3.0-or-later

package sites

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Folders below a pool root for moves (ADR-0082), both root-owned 0700,
// so neither the site nor any other site user can enter them.
const (
	// MoveDir holds the copy of a home while it is moved onto the pool.
	MoveDir = ".hostashi-move"
	// MovedDir holds the old homes of sites moved away from the pool.
	MovedDir = ".hostashi-moved"
)

// moveMargin is the share of the home's usage the target needs on top
// (ADR-0082: writes during the first pass).
const moveMargin = 10

// Errors of moves.
var (
	ErrMoveSamePool = errors.New("sites: the site is on this pool already")
	ErrMoveNoSpace  = errors.New("sites: not enough free space on the target pool")
	ErrMoveNoCopy   = errors.New("sites: no copy of an earlier pass on the target pool")
)

// MoveTarget is the empty home a move copies into.
type MoveTarget struct {
	// FD is the open copy, below <pool>/.hostashi-move; the caller closes it.
	FD int
	// Home is the path the home has once the move is done.
	Home string
	// Pool is the target pool.
	Pool string
	// Stage is the path of the copy while the move runs.
	Stage string
}

// PrepareMove checks a move of site user to pool and makes the empty
// home it is copied into, <pool>/.hostashi-move/<user>, owned like a new
// home. A copy left by an earlier, broken move is removed first.
// needBytes and needInodes are what the home uses; the pool must have
// them plus a margin free.
func (m *Manager) PrepareMove(user, pool string, needBytes, needInodes uint64) (MoveTarget, error) {
	if err := agentapi.ValidateSiteUser(user); err != nil {
		return MoveTarget{}, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	site, ok := m.reg.Site(user)
	if !ok {
		return MoveTarget{}, ErrNotFound
	}

	if site.Pool == pool {
		return MoveTarget{}, ErrMoveSamePool
	}

	p, ok := m.reg.Pool(pool)
	if !ok {
		return MoveTarget{}, fmt.Errorf("%w: unknown pool %q", ErrNotFound, pool)
	}

	pfd, err := openPool(p, m.opt.OwnerUID)
	if err != nil {
		return MoveTarget{}, err
	}

	defer unix.Close(pfd)

	if err := fits(pfd, needBytes, needInodes); err != nil {
		return MoveTarget{}, err
	}

	sfd, err := openOwnDir(pfd, MoveDir, m.opt.OwnerUID)
	if err != nil {
		return MoveTarget{}, err
	}

	defer unix.Close(sfd)

	homeGID := m.homeGID(site.GID)

	if err := removeHome(sfd, user, site.UID, homeGID); err != nil {
		return MoveTarget{}, fmt.Errorf("remove the copy of an earlier move: %w", err)
	}

	if err := createHome(sfd, user, site.UID, site.GID, homeGID); err != nil {
		return MoveTarget{}, err
	}

	fd, err := unix.Openat2(sfd, user, &unix.OpenHow{Flags: dirFlags, Resolve: noEscape})
	if err != nil {
		return MoveTarget{}, fmt.Errorf("%w: open the copy: %w", ErrHomeUnsafe, err)
	}

	return MoveTarget{FD: fd, Home: p.Path + "/" + user, Pool: pool, Stage: p.Path + "/" + MoveDir + "/" + user}, nil
}

// openMoveCopy opens the copy of an earlier pass of a move of site user to
// pool, for the final pass.
func (m *Manager) openMoveCopy(user, pool string) (MoveTarget, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	site, p, err := m.sitePool(user, pool)
	if err != nil {
		return MoveTarget{}, err
	}

	if site.Pool == pool {
		return MoveTarget{}, ErrMoveSamePool
	}

	pfd, err := openPool(p, m.opt.OwnerUID)
	if err != nil {
		return MoveTarget{}, err
	}

	defer unix.Close(pfd)

	sfd, err := openOwnDir(pfd, MoveDir, m.opt.OwnerUID)
	if err != nil {
		return MoveTarget{}, err
	}

	defer unix.Close(sfd)

	fd, err := unix.Openat2(sfd, user, &unix.OpenHow{Flags: dirFlags, Resolve: noEscape})
	if err != nil {
		if errors.Is(err, unix.ENOENT) {
			return MoveTarget{}, ErrMoveNoCopy
		}

		return MoveTarget{}, fmt.Errorf("%w: open the copy: %w", ErrHomeUnsafe, err)
	}

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Uid != site.UID {
		unix.Close(fd)

		return MoveTarget{}, fmt.Errorf("%w: the copy is not the site's", ErrHomeUnsafe)
	}

	return MoveTarget{FD: fd, Home: p.Path + "/" + user, Pool: pool, Stage: p.Path + "/" + MoveDir + "/" + user}, nil
}

// AbortMove removes the copy of a move of site user to pool that has not
// been committed. A missing copy counts as done.
func (m *Manager) AbortMove(user, pool string) error {
	if err := agentapi.ValidateSiteUser(user); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	site, p, err := m.sitePool(user, pool)
	if err != nil {
		return err
	}

	pfd, err := openPool(p, m.opt.OwnerUID)
	if err != nil {
		return err
	}

	defer unix.Close(pfd)

	sfd, err := openOwnDir(pfd, MoveDir, m.opt.OwnerUID)
	if err != nil {
		return err
	}

	defer unix.Close(sfd)

	return removeHome(sfd, user, site.UID, m.homeGID(site.GID))
}

// CommitMove puts the copy of site user in place on pool and writes the
// registry with the new pool: from here on the site lives there
// (ADR-0082 commit point). It returns the old pool. The old home stays
// as it is until RetireHome.
func (m *Manager) CommitMove(ctx context.Context, user, pool string) (string, error) {
	if err := agentapi.ValidateSiteUser(user); err != nil {
		return "", err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	site, p, err := m.sitePool(user, pool)
	if err != nil {
		return "", err
	}

	if site.Pool == pool {
		return "", ErrMoveSamePool
	}

	pfd, err := openPool(p, m.opt.OwnerUID)
	if err != nil {
		return "", err
	}

	defer unix.Close(pfd)

	sfd, err := openOwnDir(pfd, MoveDir, m.opt.OwnerUID)
	if err != nil {
		return "", err
	}

	defer unix.Close(sfd)

	if err := unix.Renameat2(sfd, user, pfd, user, unix.RENAME_NOREPLACE); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return "", fmt.Errorf("%w: %s on pool %s", ErrHomeExists, user, pool)
		}

		return "", fmt.Errorf("put the copy in place: %w", err)
	}

	putBack := func() {
		if rerr := unix.Renameat2(pfd, user, sfd, user, unix.RENAME_NOREPLACE); rerr != nil {
			m.opt.Log.ErrorContext(ctx, "move: put the copy back failed", "user", user, "pool", pool, "err", rerr)
		}
	}

	if err := m.reg.setPool(user, pool); err != nil {
		putBack()

		return "", err
	}

	if err := m.acc.SetHome(ctx, user, p.Path+"/"+user); err != nil {
		if rerr := m.reg.setPool(user, site.Pool); rerr != nil {
			// The registry names the new pool, where the home is; the
			// account still names the old one. A retry of the commit
			// finds the site on the pool and fails; revert repairs it.
			m.opt.Log.ErrorContext(ctx, "move: registry back failed", "user", user, "err", rerr)

			return "", err
		}

		putBack()

		return "", fmt.Errorf("set the home of %s: %w", user, err)
	}

	m.opt.Log.InfoContext(ctx, "site moved", "user", user, "from", site.Pool, "to", pool)

	return site.Pool, nil
}

// RevertMove undoes CommitMove: the registry names oldPool again and the
// new home goes back below the target's move folder, so a later attempt
// syncs it again. The old home must still be in place.
func (m *Manager) RevertMove(ctx context.Context, user, oldPool string) error {
	if err := agentapi.ValidateSiteUser(user); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	site, old, err := m.sitePool(user, oldPool)
	if err != nil {
		return err
	}

	if site.Pool == oldPool {
		// Reverted already; the account may still name the new home.
		return m.acc.SetHome(ctx, user, old.Path+"/"+user)
	}

	cur, ok := m.reg.Pool(site.Pool)
	if !ok {
		return fmt.Errorf("%w: pool %q is not registered", ErrPoolUnavailable, site.Pool)
	}

	if err := m.acc.SetHome(ctx, user, old.Path+"/"+user); err != nil {
		return fmt.Errorf("set the home of %s back: %w", user, err)
	}

	if err := m.reg.setPool(user, oldPool); err != nil {
		return err
	}

	pfd, err := openPool(cur, m.opt.OwnerUID)
	if err != nil {
		return err
	}

	defer unix.Close(pfd)

	sfd, err := openOwnDir(pfd, MoveDir, m.opt.OwnerUID)
	if err != nil {
		return err
	}

	defer unix.Close(sfd)

	if err := unix.Renameat2(pfd, user, sfd, user, unix.RENAME_NOREPLACE); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("put the new home back: %w", err)
	}

	m.opt.Log.InfoContext(ctx, "site move reverted", "user", user, "pool", oldPool)

	return nil
}

// RetireHome moves the old home of site user on pool, after a committed
// move, to <pool>/.hostashi-moved/<user>-<UTC time> and returns that
// name. A missing old home counts as done ("").
func (m *Manager) RetireHome(user, pool string, now time.Time) (string, error) {
	if err := agentapi.ValidateSiteUser(user); err != nil {
		return "", err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	site, p, err := m.sitePool(user, pool)
	if err != nil {
		return "", err
	}

	if site.Pool == pool {
		return "", fmt.Errorf("sites: %s still lives on pool %s", user, pool)
	}

	pfd, err := openPool(p, m.opt.OwnerUID)
	if err != nil {
		return "", err
	}

	defer unix.Close(pfd)

	var st unix.Stat_t
	if err := unix.Fstatat(pfd, user, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return "", nil
		}

		return "", fmt.Errorf("stat old home: %w", err)
	}

	if st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Uid != site.UID {
		return "", fmt.Errorf("%w: old home of %s is not the site's folder", ErrHomeUnsafe, user)
	}

	dfd, err := openOwnDir(pfd, MovedDir, m.opt.OwnerUID)
	if err != nil {
		return "", err
	}

	defer unix.Close(dfd)

	name := user + "-" + now.UTC().Format("20060102T150405Z")
	if err := unix.Renameat2(pfd, user, dfd, name, unix.RENAME_NOREPLACE); err != nil {
		return "", fmt.Errorf("retire old home: %w", err)
	}

	m.opt.Log.Info("old home kept after a move", "user", user, "pool", pool, "name", name)

	return name, nil
}

func (m *Manager) sitePool(user, pool string) (Site, Pool, error) {
	site, ok := m.reg.Site(user)
	if !ok {
		return Site{}, Pool{}, ErrNotFound
	}

	p, ok := m.reg.Pool(pool)
	if !ok {
		return Site{}, Pool{}, fmt.Errorf("%w: unknown pool %q", ErrNotFound, pool)
	}

	return site, p, nil
}

// openOwnDir opens (and first makes) the folder name below the pool fd,
// which must be the agent's own: owned by ownerUID, mode 0700.
func openOwnDir(pfd int, name string, ownerUID uint32) (int, error) {
	if err := unix.Mkdirat(pfd, name, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
		return -1, fmt.Errorf("mkdir %s: %w", name, err)
	}

	fd, err := unix.Openat2(pfd, name, &unix.OpenHow{Flags: dirFlags, Resolve: noEscape})
	if err != nil {
		return -1, fmt.Errorf("%w: open %s: %w", ErrHomeUnsafe, name, err)
	}

	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil || st.Uid != ownerUID || st.Mode&0o777 != 0o700 {
		unix.Close(fd)

		return -1, fmt.Errorf("%w: %s is not owned by uid %d with mode 0700", ErrHomeUnsafe, name, ownerUID)
	}

	return fd, nil
}

// fits checks that the file system of fd has need plus the margin free.
func fits(fd int, needBytes, needInodes uint64) error {
	var st unix.Statfs_t
	if err := unix.Fstatfs(fd, &st); err != nil {
		return fmt.Errorf("free space of the target pool: %w", err)
	}

	bsize := uint64(st.Bsize) //nolint:gosec // the block size is positive
	freeBytes := st.Bavail * bsize
	wantBytes := needBytes + needBytes/moveMargin
	wantInodes := needInodes + needInodes/moveMargin

	if freeBytes < wantBytes || (st.Files > 0 && st.Ffree < wantInodes) {
		return fmt.Errorf("%w: %d bytes and %d inodes free, %d bytes and %d inodes needed", ErrMoveNoSpace, freeBytes, st.Ffree, wantBytes, wantInodes)
	}

	return nil
}
