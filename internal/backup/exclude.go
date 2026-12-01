// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"errors"
	"fmt"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sites"
)

// ErrSiteNotFound: a site to exclude does not exist.
var ErrSiteNotFound = errors.New("backup: no such site")

// Exclusions returns the sites left out of the backups (ADR-0084).
func (a *Agent) Exclusions() ([]agentapi.BackupExclusion, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	return a.exclusions()
}

// exclusions reads the list and drops the entries of sites that no longer
// exist, so that a new site that takes the name is backed up again.
func (a *Agent) exclusions() ([]agentapi.BackupExclusion, error) {
	all, err := ReadExclusions(a.configDir(), owner())
	if err != nil || len(all) == 0 {
		return all, err
	}

	homes, err := sites.ReadHomes(a.stateDir(), owner())
	if err != nil {
		return nil, fmt.Errorf("site registry: %w", err)
	}

	keep := Live(all, homes)
	if len(keep) != len(all) {
		if err := WriteExclusions(a.configDir(), keep); err != nil {
			return nil, err
		}
	}

	return keep, nil
}

// Live returns the exclusions of sites that exist.
func Live[T any](x []agentapi.BackupExclusion, existing map[string]T) []agentapi.BackupExclusion {
	out := []agentapi.BackupExclusion{}

	for _, e := range x {
		if _, ok := existing[e.Site]; ok {
			out = append(out, e)
		}
	}

	return out
}

// Exclude excludes a site from the backups or includes it again
// (ADR-0084). Excluding an excluded site keeps its time; including a site
// that is not excluded changes nothing.
func (a *Agent) Exclude(req agentapi.BackupExcludeRequest) ([]agentapi.BackupExclusion, error) {
	if err := req.Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	cur, err := a.exclusions()
	if err != nil {
		return nil, err
	}

	out := []agentapi.BackupExclusion{}
	found := false

	for _, e := range cur {
		if e.Site != req.Site {
			out = append(out, e)

			continue
		}

		found = true

		if req.Excluded {
			out = append(out, e)
		}
	}

	if req.Excluded == found {
		return cur, nil
	}

	if req.Excluded {
		homes, err := sites.ReadHomes(a.stateDir(), owner())
		if err != nil {
			return nil, fmt.Errorf("site registry: %w", err)
		}

		if _, ok := homes[req.Site]; !ok {
			return nil, ErrSiteNotFound
		}

		out = append(out, agentapi.BackupExclusion{Site: req.Site, Since: time.Now().UTC().Truncate(time.Second)})
	}

	if err := ensureDir(a.configDir()); err != nil {
		return nil, err
	}

	if err := WriteExclusions(a.configDir(), out); err != nil {
		return nil, err
	}

	return ReadExclusions(a.configDir(), owner())
}

// Forgotten drops a deleted site from the list; site.delete calls it, so
// that a new site of that name is backed up.
func (a *Agent) Forgotten(site string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	cur, err := ReadExclusions(a.configDir(), owner())
	if err != nil {
		return err
	}

	out := []agentapi.BackupExclusion{}

	for _, e := range cur {
		if e.Site != site {
			out = append(out, e)
		}
	}

	if len(out) == len(cur) {
		return nil
	}

	return WriteExclusions(a.configDir(), out)
}

// Skip removes the excluded sites from the sites of a run and returns
// the rest and the names it removed, sorted.
func Skip(all []Site, x []agentapi.BackupExclusion) ([]Site, []string) {
	ex := map[string]bool{}
	for _, e := range x {
		ex[e.Site] = true
	}

	out := make([]Site, 0, len(all))

	var skipped []string

	for _, s := range all {
		if ex[s.Name] {
			skipped = append(skipped, s.Name)

			continue
		}

		out = append(out, s)
	}

	return out, skipped
}
