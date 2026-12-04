// SPDX-License-Identifier: AGPL-3.0-or-later

package deployunit

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/statefile"
)

// The backup of a site with Git deploy (ADR-0062 Addendum 1) leaves out
// what a deploy brings back: the Git cache and the releases that are not
// live. To tell which release is live the backup run needs the deploy
// directory, which only the panel's settings hold; the agent keeps the one
// of the last switch or prune in a state file of its own.

// StateSubdir is the directory below the agent's state directory that
// holds the deploy state; Manager.Dir is StateDir/StateSubdir.
const StateSubdir = "deploy"

const (
	dirsFile    = "dirs.json"
	maxDirsSize = 1 << 20
)

// readDirs returns the recorded deploy directory of each site. A missing
// file or directory means none.
func readDirs(dir string, ownerUID uint32) (map[string]string, error) {
	raw, err := statefile.Read(dir, dirsFile, ownerUID, maxDirsSize)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}

	if err != nil {
		return nil, fmt.Errorf("deployunit: deploy directories: %w", err)
	}

	out := map[string]string{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("deployunit: deploy directories: %w", err)
	}

	for site, d := range out {
		if agentapi.ValidateSiteUser(site) != nil || agentapi.ValidateGitDeployDir(d) != nil {
			delete(out, site)
		}
	}

	return out, nil
}

// ReadDirs is readDirs for readers outside the agent such as the backup
// run: stateDir is the agent's state directory.
func ReadDirs(stateDir string, ownerUID uint32) (map[string]string, error) {
	return readDirs(filepath.Join(stateDir, StateSubdir), ownerUID)
}

// recordDir remembers the deploy directory of a site, or forgets it when
// dir is empty; m.mu is held. It writes only on a change.
func (m *Manager) recordDir(site, dir string) error {
	cur, err := readDirs(m.Dir, uint32(os.Geteuid())) //nolint:gosec // uids fit
	if err != nil {
		return err
	}

	next := maps.Clone(cur)
	if dir == "" {
		delete(next, site)
	} else {
		next[site] = dir
	}

	if maps.Equal(cur, next) {
		return nil
	}

	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("deployunit: deploy directories: %w", err)
	}

	if err := os.MkdirAll(m.Dir, 0o700); err != nil {
		return fmt.Errorf("deployunit: %w", err)
	}

	if err := statefile.Write(m.Dir, dirsFile, append(b, '\n')); err != nil {
		return fmt.Errorf("deployunit: %w", err)
	}

	return nil
}

// BackupSkips returns the paths below home, absolute, that a backup of the
// site can leave out: the Git cache, and with the deploy directory dir
// every release that is neither live nor InitialRelease. At most max
// paths: when the releases do not fit, they are all kept. Whatever cannot
// be told keeps the releases, since saving too much is the safer mistake;
// an unreadable home returns an error.
func BackupSkips(home, dir string, maxPaths int) ([]string, error) {
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, fmt.Errorf("deployunit: %w", err)
	}
	defer root.Close()

	if _, err := root.Lstat(agentapi.DeployReleasesDir); errors.Is(err, fs.ErrNotExist) {
		if _, err := root.Lstat(agentapi.DeployCacheDir); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
	}

	out := []string{home + "/" + agentapi.DeployCacheDir}

	if dir == "" || agentapi.ValidateGitDeployDir(dir) != nil {
		return out, nil
	}

	live := liveRelease(root, dir)
	if live == "" {
		return out, nil
	}

	all, err := releases(root)
	if err != nil {
		return out, nil //nolint:nilerr // keep the releases, see above
	}

	var skip []string

	for _, r := range all {
		if r != live && r != agentapi.InitialRelease {
			skip = append(skip, home+"/"+agentapi.DeployReleasesDir+"/"+r)
		}
	}

	if len(out)+len(skip) > maxPaths {
		return out, nil
	}

	return append(out, skip...), nil
}
