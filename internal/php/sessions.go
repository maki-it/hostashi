// SPDX-License-Identifier: AGPL-3.0-or-later

package php

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"
)

// SessionDirName is the directory in a site's home that holds its PHP
// sessions (ADR-0085). Unlike the unit's private /tmp it survives a stop
// and a restart of the pool, so these no longer log the site's users out.
const SessionDirName = ".sessions"

// sessionDir returns the session directory of a pool with the given home.
func sessionDir(home string) string { return home + "/" + SessionDirName }

// ensureSessionDir creates <home>/.sessions, owned by uid:gid (the site
// user and its group) with mode 0700, and repairs owner and mode of an
// existing one. The site user owns the home and could put a symlink there,
// so every step works on file descriptors and never follows one: a symlink
// or any other non-directory is refused, and so is a home that uid does not
// own or a uid of root.
func ensureSessionDir(home string, uid, gid int) error {
	if uid <= 0 || gid <= 0 {
		return fmt.Errorf("%w: session directory of %s for %d:%d", ErrInvalid, home, uid, gid)
	}

	hfd, err := unix.Open(home, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("php: session directory: open %s: %w", home, err)
	}
	defer unix.Close(hfd)

	var hs unix.Stat_t
	if err := unix.Fstat(hfd, &hs); err != nil {
		return fmt.Errorf("php: session directory: %w", err)
	}

	if int(hs.Uid) != uid {
		return fmt.Errorf("%w: home %s is owned by uid %d, not %d", ErrInvalid, home, hs.Uid, uid)
	}

	if err := unix.Mkdirat(hfd, SessionDirName, 0o700); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("php: session directory: %w", err)
	}

	sfd, err := unix.Openat(hfd, SessionDirName, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("%w: session directory of %s: %w", ErrInvalid, home, err)
	}
	defer unix.Close(sfd)

	var ss unix.Stat_t
	if err := unix.Fstat(sfd, &ss); err != nil {
		return fmt.Errorf("php: session directory: %w", err)
	}

	if int(ss.Uid) != uid || int(ss.Gid) != gid {
		if err := unix.Fchown(sfd, uid, gid); err != nil {
			return fmt.Errorf("php: session directory: %w", err)
		}
	}

	if ss.Mode&0o7777 != 0o700 {
		if err := unix.Fchmod(sfd, 0o700); err != nil {
			return fmt.Errorf("php: session directory: %w", err)
		}
	}

	return nil
}
