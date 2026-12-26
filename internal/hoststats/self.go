// SPDX-License-Identifier: AGPL-3.0-or-later

package hoststats

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/sitestats"
)

// siteWorkloads are the templates of units that run a site's own code
// (ADR-0015, ADR-0045, ADR-0054, ADR-0062, ADR-0069,
// ADR-0102). They normally live
// in the site's slice, which is never read here; before a unit has moved
// there it is in system.slice and must not count as Hostashi's.
var siteWorkloads = map[string]bool{
	"hostashi-valkey":      true,
	"hostashi-node":        true,
	"hostashi-python":      true,
	"hostashi-python-venv": true,
	"hostashi-app":         true,
	"hostashi-files":       true,
	"hostashi-wp":          true,
	"hostashi-wp-task":     true,
	"hostashi-typo3-task":  true,
	"hostashi-deploy":      true,
	"hostashi-build":       true,
}

// phpPool matches the template of a site's PHP-FPM master,
// hostashi-php-<version>@<site>, and not the jobs hostashi-php-install@
// or hostashi-php-remove@.
var phpPool = regexp.MustCompile(`^hostashi-php-[0-9]+\.[0-9]+$`)

// SelfPart tells which part of Hostashi a unit belongs to (ADR-0052
// addendum 4). ok is false for a unit that is not Hostashi's own: one of
// another package, or one that runs a site's code.
func SelfPart(unit string) (part string, ok bool) {
	name, found := strings.CutSuffix(unit, ".service")
	if !found {
		return "", false
	}

	switch name {
	case "hostashi":
		return agentapi.SelfPanel, true
	case "hostashi-agent":
		return agentapi.SelfAgent, true
	case "hostashi-adminer":
		return agentapi.SelfAdminer, true
	}

	base, _, _ := strings.Cut(name, "@")
	if !strings.HasPrefix(base, "hostashi-") || siteWorkloads[base] || phpPool.MatchString(base) ||
		strings.HasPrefix(base, "hostashi-cron-") {
		return "", false
	}

	return agentapi.SelfJobs, true
}

// selfDirs lists the cgroup directories of Hostashi's own units, keyed by
// unit name: the units in system.slice (directly or in the slice systemd
// makes for a template) and in the slices below hostashi.slice except the
// sites' (hostashi-site.slice).
func selfDirs(root string) (map[string]string, error) {
	out := map[string]string{}

	add := func(dir string) error {
		entries, err := os.ReadDir(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}

		if err != nil {
			return err
		}

		for _, e := range entries {
			if e.IsDir() && strings.HasSuffix(e.Name(), ".service") {
				out[e.Name()] = filepath.Join(dir, e.Name())
			}
		}

		return nil
	}

	sys := filepath.Join(root, "system.slice")
	if err := add(sys); err != nil {
		return nil, err
	}

	templates, err := filepath.Glob(filepath.Join(sys, `system-hostashi*.slice`))
	if err != nil {
		return nil, err
	}

	own := filepath.Join(root, "hostashi.slice")
	if err := add(own); err != nil {
		return nil, err
	}

	slices, err := filepath.Glob(filepath.Join(own, "*.slice"))
	if err != nil {
		return nil, err
	}

	for _, dir := range append(templates, slices...) {
		if filepath.Base(dir) == "hostashi-site.slice" {
			continue
		}

		if err := add(dir); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// ReadSelf reads the counters of Hostashi's own units below the cgroup
// root, sorted by part and unit, at most agentapi.MaxSelfUnits. A unit
// whose cgroup vanishes while it is read is left out.
func ReadSelf(root string) ([]agentapi.SelfUnit, error) {
	dirs, err := selfDirs(root)
	if err != nil {
		return nil, err
	}

	out := []agentapi.SelfUnit{}

	var errs []error

	for unit, dir := range dirs {
		part, ok := SelfPart(unit)
		if !ok {
			continue
		}

		u, err := sitestats.ReadUsage(dir)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}

			continue
		}

		out = append(out, agentapi.SelfUnit{
			Part: part, Unit: unit, CPUUsec: u.CPUUsec, MemoryBytes: u.MemoryBytes, MemoryKnown: u.MemoryKnown,
		})
	}

	order := map[string]int{agentapi.SelfPanel: 0, agentapi.SelfAgent: 1, agentapi.SelfAdminer: 2, agentapi.SelfJobs: 3}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Part != out[j].Part {
			return order[out[i].Part] < order[out[j].Part]
		}

		return out[i].Unit < out[j].Unit
	})

	if len(out) > agentapi.MaxSelfUnits {
		out = out[:agentapi.MaxSelfUnits]
	}

	return out, errors.Join(errs...)
}
