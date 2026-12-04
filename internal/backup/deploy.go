// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"errors"
	"fmt"

	"github.com/maki-it/hostashi/internal/deployunit"
	"github.com/maki-it/hostashi/internal/resticctl"
)

// DeploySkips fills Site.Skips for the sites with Git deploy (ADR-0062
// Addendum 1): their Git cache, and the releases that are neither live nor
// the initial one, since a deploy brings them back. The deploy directories
// come from the agent's state in stateDir. Without them only the cache is
// left out; a site whose home cannot be read keeps everything. Every
// problem is returned joined, after all sites were tried.
func DeploySkips(sites []Site, stateDir string, ownerUID uint32) error {
	var errs []error

	dirs, err := deployunit.ReadDirs(stateDir, ownerUID)
	if err != nil {
		errs = append(errs, err)
	}

	// The PHP session directory takes one of restic's excludes.
	const room = resticctl.MaxExcludes - 1

	for i := range sites {
		skips, err := deployunit.BackupSkips(sites[i].Home, dirs[sites[i].Name], room)
		if err != nil {
			errs = append(errs, fmt.Errorf("site %s: %w", sites[i].Name, err))

			continue
		}

		sites[i].Skips = skips
	}

	return errors.Join(errs...)
}
