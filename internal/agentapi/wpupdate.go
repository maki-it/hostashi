// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// WordPress updates and their database dumps (ADR-0080 part 2). An update
// first writes a dump of the site's database into the site's home and
// keeps the newest KeepWPDumps; a restore reads one of them back. Like the
// overview, the result comes from the site's own WordPress and is checked
// before it is used.

// Bounds of an update.
const (
	// KeepWPDumps is how many dumps an update keeps.
	KeepWPDumps = 3
	// MaxWPUpdateItems bounds the plugins or themes of one request and
	// the items of a result.
	MaxWPUpdateItems = 200
	// WPUpdateAll in place of a list updates every plugin or theme.
	WPUpdateAll = "all"
	// WPDumpDir is the folder of the dumps, relative to the site's home.
	WPDumpDir = ".hostashi/wordpress/dumps"
)

// WPDumpSuffix ends the name of every dump an update writes.
const WPDumpSuffix = "-before-update.sql"

// wpDumpTime is the UTC time a dump's name starts with.
const wpDumpTime = "20060102T150405Z"

var wpDumpNameRe = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z-before-update\.sql$`)

// WPDumpName returns the name of a dump written at t.
func WPDumpName(t time.Time) string {
	return t.UTC().Format(wpDumpTime) + WPDumpSuffix
}

// ValidateWPDumpName checks the name of a dump, which names a file in
// WPDumpDir and nothing else.
func ValidateWPDumpName(s string) error {
	if !wpDumpNameRe.MatchString(s) {
		return fmt.Errorf("wordpress: invalid dump name %q", s)
	}

	if _, err := time.Parse(wpDumpTime, strings.TrimSuffix(s, WPDumpSuffix)); err != nil {
		return fmt.Errorf("wordpress: invalid dump name %q", s)
	}

	return nil
}

// WPDumpTime returns the time in a valid dump name.
func WPDumpTime(s string) time.Time {
	t, _ := time.Parse(wpDumpTime, strings.TrimSuffix(s, WPDumpSuffix))

	return t
}

// ValidateWPUpdateList checks the plugins or themes of an update: slugs,
// or WPUpdateAll alone.
func ValidateWPUpdateList(l []string) error {
	if len(l) > MaxWPUpdateItems {
		return fmt.Errorf("wordpress: at most %d plugins or themes", MaxWPUpdateItems)
	}

	if slices.Contains(l, WPUpdateAll) {
		if len(l) != 1 {
			return fmt.Errorf("wordpress: %q goes alone", WPUpdateAll)
		}

		return nil
	}

	for _, s := range l {
		if err := ValidateWPSlug(s); err != nil {
			return err
		}
	}

	return nil
}

// ValidateWPSlugList checks the plugins or themes of an auto-update
// change: slugs only, not WPUpdateAll, at most MaxWPUpdateItems.
func ValidateWPSlugList(l []string) error {
	if len(l) > MaxWPUpdateItems {
		return fmt.Errorf("wordpress: at most %d plugins or themes", MaxWPUpdateItems)
	}

	for _, s := range l {
		if s == WPUpdateAll {
			return fmt.Errorf("wordpress: name the plugins or themes, not %q", WPUpdateAll)
		}

		if err := ValidateWPSlug(s); err != nil {
			return err
		}
	}

	return nil
}

// Kinds of an updated item.
const (
	WPItemCore   = "core"
	WPItemPlugin = "plugin"
	WPItemTheme  = "theme"
)

// WPUpdateItem is what happened to one item.
type WPUpdateItem struct {
	Kind string `json:"kind"`
	// Name is the slug, "wordpress" for core.
	Name       string `json:"name"`
	OldVersion string `json:"oldVersion,omitempty"`
	NewVersion string `json:"newVersion,omitempty"`
	// Error is WP-CLI's message when the item was not updated.
	Error string `json:"error,omitempty"`
}

// WPUpdateResult is the result of an update run.
type WPUpdateResult struct {
	// Dump is the name of the dump written before the update.
	Dump  string         `json:"dump"`
	Items []WPUpdateItem `json:"items"`
}

// Failed counts the items that were not updated.
func (r WPUpdateResult) Failed() int {
	n := 0

	for _, it := range r.Items {
		if it.Error != "" {
			n++
		}
	}

	return n
}

// Checked returns the result with every value that is not well-formed
// removed, for a result read back from a log the site user can write.
func (r WPUpdateResult) Checked() WPUpdateResult {
	out := WPUpdateResult{Items: []WPUpdateItem{}}
	if ValidateWPDumpName(r.Dump) == nil {
		out.Dump = r.Dump
	}

	for _, it := range r.Items {
		if len(out.Items) >= 2*MaxWPUpdateItems+1 {
			break
		}

		if !slices.Contains([]string{WPItemCore, WPItemPlugin, WPItemTheme}, it.Kind) {
			continue
		}

		if it.Kind == WPItemCore {
			it.Name = "wordpress"
		} else if ValidateWPSlug(it.Name) != nil {
			continue
		}

		if !wpVersionRe.MatchString(it.OldVersion) {
			it.OldVersion = ""
		}

		if !wpVersionRe.MatchString(it.NewVersion) {
			it.NewVersion = ""
		}

		it.Error = cleanLine(it.Error)
		out.Items = append(out.Items, it)
	}

	return out
}

// cliUpdateRow is one row of `wp plugin update --format=json`.
type cliUpdateRow struct {
	Name       string `json:"name"`
	OldVersion string `json:"old_version"`
	NewVersion string `json:"new_version"`
	Status     string `json:"status"`
}

// ErrNoUpdateRows means WP-CLI printed no table of updated items.
var ErrNoUpdateRows = errors.New("wordpress: WP-CLI reported no updates")

// ParseWPUpdateRows reads the output of `wp plugin update --format=json`
// or `wp theme update --format=json`: the line that holds the JSON array,
// between notices and the "Success:" or "Error:" lines. An item whose
// status is not "Updated" gets the status as its error.
func ParseWPUpdateRows(kind string, out []byte) ([]WPUpdateItem, error) {
	for line := range strings.SplitSeq(string(out), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}

		var rows []cliUpdateRow
		if json.Unmarshal([]byte(line), &rows) != nil {
			continue
		}

		items := []WPUpdateItem{}

		for _, r := range rows {
			if len(items) >= MaxWPUpdateItems || ValidateWPSlug(r.Name) != nil {
				continue
			}

			it := WPUpdateItem{Kind: kind, Name: r.Name}
			if wpVersionRe.MatchString(r.OldVersion) {
				it.OldVersion = r.OldVersion
			}

			if wpVersionRe.MatchString(r.NewVersion) {
				it.NewVersion = r.NewVersion
			}

			if r.Status != "Updated" {
				it.Error = cleanLine(r.Status)
				if it.Error == "" {
					it.Error = "not updated"
				}
			}

			items = append(items, it)
		}

		return items, nil
	}

	return nil, ErrNoUpdateRows
}

// LastWPCLIError returns the last "Error:" line of WP-CLI's output, or
// its last line, cleaned for display.
func LastWPCLIError(out []byte) string {
	last := ""

	for line := range strings.SplitSeq(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		if strings.HasPrefix(line, "Error:") {
			return cleanLine(strings.TrimSpace(strings.TrimPrefix(line, "Error:")))
		}

		last = line
	}

	return cleanLine(last)
}

// cleanLine keeps printable text of one line, at most 200 characters.
func cleanLine(s string) string {
	return cleanText(s, 2*maxWPItem)
}

// WPDump is one dump in WPDumpDir.
type WPDump struct {
	Name string    `json:"name"`
	Time time.Time `json:"time"`
	Size int64     `json:"size"`
}
