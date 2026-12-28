// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// What a run did about WordPress or a plugin (CompareItem.State). The
// first ones are the results of the comparison itself.
const (
	CompareDone    = agentapi.CompareDone
	CompareDiffers = agentapi.CompareDiffers
	CompareChanged = agentapi.CompareChanged
	// CompareUnknown: WordPress.org has no such plugin or version.
	CompareUnknown = "unknown"
	// CompareElsewhere: the plugin is updated from somewhere else.
	CompareElsewhere = "elsewhere"
	// CompareNoVersion: the files do not say which version this is.
	CompareNoVersion = "noversion"
	// CompareUnreachable: WordPress.org did not answer.
	CompareUnreachable = "unreachable"
	// CompareFailed: the comparison did not finish. It is also the state
	// of a running one.
	CompareFailed = "failed"
)

// ScanCompare is what a run compared with the originals (ADR-0103).
type ScanCompare struct {
	// Dir is WordPress's folder in the home; "" when the site had none.
	Dir string `json:"dir"`
	// Only: ClamAV was off, so the run looked at nothing else.
	Only bool `json:"only,omitempty"`
	// Skipped counts files that could not be read.
	Skipped int           `json:"skipped,omitempty"`
	Items   []CompareItem `json:"items"`
}

// CompareItem is WordPress itself (Slug "") or a plugin.
type CompareItem struct {
	Slug    string `json:"slug,omitempty"`
	Version string `json:"version,omitempty"`
	State   string `json:"state"`
}

const wpPlugins = "/wp-content/plugins/"

// item is the part of WordPress a file belongs to; ok is false for a file
// of a plugin that is not there (any more).
func (c *ScanCompare) item(p string) (CompareItem, bool) {
	slug := ""

	if rest, ok := strings.CutPrefix(p, c.Dir+wpPlugins); ok {
		// hello.php next to the plugins' folders belongs to WordPress.
		if name, _, ok := strings.Cut(rest, "/"); ok {
			slug = name
		}
	}

	i := slices.IndexFunc(c.Items, func(it CompareItem) bool { return it.Slug == slug })
	if i < 0 {
		return CompareItem{}, false
	}

	return c.Items[i], true
}

// Sees reports whether the run would have reported the finding again, had
// it still been there: only then its absence means that it is gone. A run
// without ClamAV does not see ClamAV's findings, and one that could not
// compare a plugin does not see the changed files in it.
func (r ScanRun) Sees(path, signature string) bool {
	if !Covers(r.Paths, path) {
		return false
	}

	switch signature {
	case agentapi.SignatureUploadPHP:
		// Nothing looks for it any more, so a file that was put back from
		// the quarantine is settled with the next scan.
		return true
	case agentapi.SignatureModified, agentapi.SignatureAdded:
		if r.Compare == nil {
			return false
		}

		it, ok := r.Compare.item(path)

		return !ok || it.State == CompareDone
	}

	return r.Compare == nil || !r.Compare.Only
}

func encodeCompare(c *ScanCompare) (string, error) {
	if c == nil {
		return "", nil
	}

	if c.Items == nil {
		c.Items = []CompareItem{}
	}

	b, err := json.Marshal(c)
	if err != nil {
		return "", fmt.Errorf("store: %w", err)
	}

	return string(b), nil
}

// ReplaceScanFinding records that the published content, with the SHA-256
// original, took the place of the changed file, which is in the
// quarantine.
func (s *Store) ReplaceScanFinding(ctx context.Context, siteID, id int64, from, quarantineID, original string, by int64, now time.Time) error {
	var actor any
	if by != 0 {
		actor = by
	}

	return s.execOne(ctx, `UPDATE scan_findings SET state = 'quarantined', quarantine_id = ?, original_sha256 = ?, decided_by = ?, decided_at = ?
WHERE site_id = ? AND id = ? AND state = ?`, quarantineID, original, actor, now.Unix(), siteID, id, from)
}
