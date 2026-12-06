// SPDX-License-Identifier: AGPL-3.0-or-later

package instancemig

import "slices"

// Problem codes of the pre-flight check. The panel translates them; Detail
// names the value (a version, pool or PHP version).
const (
	ProblemVersion  = "version_mismatch"
	ProblemSchema   = "schema_mismatch"
	ProblemNotEmpty = "target_not_empty"
	ProblemPool     = "pool_missing"
	ProblemPHP      = "php_missing"
)

// Problem is one reason the new server cannot import the export yet.
type Problem struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Target is what the new server knows about itself.
type Target struct {
	Version string
	Schema  int
	// Sites is the number of sites that already exist here.
	Sites int
	// Pools and PHP are the storage pools and installed PHP versions here.
	Pools []string
	PHP   []string
}

// Preflight returns every problem at once, so the person can fix them in
// one go; none means the import may start. ADR-0094: same version, an empty
// instance, and every pool and PHP version the sites need. A missing pool
// can later be mapped to another and a missing PHP version installed; the
// check only reports them.
func Preflight(m Manifest, t Target) []Problem {
	var out []Problem

	if m.Version != t.Version {
		out = append(out, Problem{Code: ProblemVersion, Detail: m.Version})
	}

	if m.Schema != t.Schema {
		out = append(out, Problem{Code: ProblemSchema})
	}

	if t.Sites > 0 {
		out = append(out, Problem{Code: ProblemNotEmpty})
	}

	for _, p := range m.Pools {
		if !slices.Contains(t.Pools, p) {
			out = append(out, Problem{Code: ProblemPool, Detail: p})
		}
	}

	for _, v := range m.PHP {
		if !slices.Contains(t.PHP, v) {
			out = append(out, Problem{Code: ProblemPHP, Detail: v})
		}
	}

	return out
}
