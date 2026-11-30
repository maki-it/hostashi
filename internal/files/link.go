// SPDX-License-Identifier: AGPL-3.0-or-later

package files

import (
	"errors"
	"strings"

	"golang.org/x/sys/unix"
)

// Where a symlink leads (LinkTarget.Status).
const (
	LinkInside  = "inside"  // the target exists inside the home
	LinkOutside = "outside" // the target lies outside the home
	LinkBroken  = "broken"  // the target does not exist or cannot be read
)

// maxLinkHops is the number of symlinks ResolveLink follows for one link,
// the kernel's limit as well (MAXSYMLINKS).
const maxLinkHops = 40

// LinkTarget is where a symlink leads.
type LinkTarget struct {
	Status string `json:"status"` // inside, outside or broken
	// Path is the target relative to the home ("" is the home itself), with
	// every symlink on the way resolved, so the panel can open it. Set only
	// when Status is inside.
	Path string `json:"path"`
	// Type is the target's type (file, dir or other), set only when Status
	// is inside.
	Type string `json:"type,omitempty"`
}

// errOutside ends a resolution that leaves the home.
var errOutside = errors.New("files: link leads outside the home")

// ResolveLink resolves the symlink at p (relative to the home) whose content
// is target. It never follows a symlink through the kernel: every step is a
// lookup of one name beneath the home (openat2 with RESOLVE_BENEATH and
// RESOLVE_NO_SYMLINKS), and the targets of symlinks on the way are read and
// resolved here, so a target is only ever reported inside when every step
// stayed inside. An absolute target counts as inside when it starts with
// the home's own path. ".." that would climb above the home, an absolute
// target elsewhere, or a loop end the resolution.
func (r *Root) ResolveLink(p, target string) *LinkTarget {
	parent, _ := split(p)

	res, typ, err := r.resolve(parent, target)

	switch {
	case errors.Is(err, errOutside):
		return &LinkTarget{Status: LinkOutside}
	case err != nil:
		return &LinkTarget{Status: LinkBroken}
	}

	return &LinkTarget{Status: LinkInside, Path: res, Type: typ}
}

// resolve resolves target as if it were read in the folder dir and returns
// the resulting path and its type.
func (r *Root) resolve(dir, target string) (string, string, error) {
	var cur []string // resolved components so far, none of them a symlink

	pending, err := r.start(dir, target, &cur)
	if err != nil {
		return "", "", err
	}

	typ := "dir" // the home, when nothing is left

	for hops := 0; len(pending) > 0; {
		name := pending[0]
		pending = pending[1:]

		switch name {
		case "", ".":
			continue
		case "..":
			if len(cur) == 0 {
				return "", "", errOutside
			}

			cur = cur[:len(cur)-1]
			typ = "dir"

			continue
		}

		if ValidName(name) != nil {
			return "", "", ErrInvalidPath
		}

		st, err := r.lstat(cur, name)
		if err != nil {
			return "", "", err
		}

		typ = typeOf(st.Mode)

		if typ == "symlink" {
			hops++
			if hops > maxLinkHops {
				return "", "", unix.ELOOP
			}

			next, err := r.readlinkIn(cur, name)
			if err != nil {
				return "", "", err
			}

			rest, err := r.start(strings.Join(cur, "/"), next, &cur)
			if err != nil {
				return "", "", err
			}

			pending = append(rest, pending...)
			typ = "dir" // the folder the link sits in, if its target is "."

			continue
		}

		if typ != "dir" && len(pending) > 0 {
			return "", "", unix.ENOTDIR
		}

		cur = append(cur, name)
	}

	return strings.Join(cur, "/"), typ, nil
}

// start sets *cur to where target begins (the folder dir, or the home for
// an absolute target inside it) and returns the components to walk.
func (r *Root) start(dir, target string, cur *[]string) ([]string, error) {
	if target == "" {
		return nil, ErrInvalidPath
	}

	if strings.HasPrefix(target, "/") {
		if !strings.HasPrefix(r.home, "/") {
			return nil, errOutside
		}

		rest, ok := strings.CutPrefix(target, r.home)
		if !ok || (rest != "" && !strings.HasPrefix(rest, "/")) || r.home == "/" {
			return nil, errOutside
		}

		*cur = (*cur)[:0]

		return strings.Split(rest, "/"), nil
	}

	*cur = (*cur)[:0]
	if dir != "" {
		*cur = append(*cur, strings.Split(dir, "/")...)
	}

	return strings.Split(target, "/"), nil
}

// lstat looks up name in the folder made of the components cur.
func (r *Root) lstat(cur []string, name string) (unix.Stat_t, error) {
	fd, err := r.openDir(strings.Join(cur, "/"))
	if err != nil {
		return unix.Stat_t{}, err
	}
	defer unix.Close(fd)

	return lstatAt(fd, name)
}

func (r *Root) readlinkIn(cur []string, name string) (string, error) {
	fd, err := r.openDir(strings.Join(cur, "/"))
	if err != nil {
		return "", err
	}
	defer unix.Close(fd)

	t := readlink(fd, name)
	if t == "" {
		return "", ErrNotFound
	}

	return t, nil
}
