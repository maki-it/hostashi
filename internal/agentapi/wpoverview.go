// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// WordPress overview (ADR-0080 part 1): the core version, plugins and
// themes of a site and the updates WordPress offers for them, read by
// WP-CLI as the site user. Everything here comes from the site's own
// WordPress and wordpress.org, so it is untrusted: ParseWPOverview keeps
// only well-formed values within fixed bounds.

// Bounds of an overview.
const (
	MaxWPPlugins = 500
	MaxWPThemes  = 200
	maxWPItem    = 100 // characters of a plugin or theme title
)

// WPOverview is what WordPress reports about itself.
type WPOverview struct {
	// Version is the installed WordPress version.
	Version string `json:"version"`
	// CoreUpdate is the newest offered WordPress version, empty when none.
	CoreUpdate string     `json:"coreUpdate,omitempty"`
	Plugins    []WPPlugin `json:"plugins"`
	Themes     []WPPlugin `json:"themes"`
	// Skipped counts entries dropped because they were malformed or over
	// the bounds.
	Skipped int `json:"skipped,omitempty"`
}

// WPPlugin is one plugin or theme.
type WPPlugin struct {
	// Name is the slug (the folder or file name), which WP-CLI takes as
	// the argument of an update.
	Name  string `json:"name"`
	Title string `json:"title,omitempty"`
	// Status is one of WPPluginStatuses or WPThemeStatuses.
	Status  string `json:"status"`
	Version string `json:"version,omitempty"`
	// Update is the offered version, empty when none.
	Update string `json:"update,omitempty"`
	// AutoUpdate: WordPress updates it in the background by itself.
	AutoUpdate bool `json:"autoUpdate,omitempty"`
}

// Statuses WP-CLI reports.
var (
	WPPluginStatuses = []string{"active", "active-network", "inactive", "must-use", "dropin"}
	WPThemeStatuses  = []string{"active", "parent", "inactive"}
)

var (
	// wpSlugRe: plugin and theme folders; also single-file plugins
	// (hello.php is listed as "hello").
	wpSlugRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
	wpVersionRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+_-]{0,39}$`)
)

// ValidWPVersion reports whether s looks like a version WP-CLI reports.
func ValidWPVersion(s string) bool {
	return wpVersionRe.MatchString(s)
}

// ValidateWPSlug checks a plugin or theme name that goes to WP-CLI as one
// argument.
func ValidateWPSlug(s string) error {
	if !wpSlugRe.MatchString(s) || strings.Contains(s, "..") {
		return fmt.Errorf("wordpress: invalid plugin or theme name %q", s)
	}

	return nil
}

// cliItem is one row of `wp plugin list` or `wp theme list` in JSON.
// WP-CLI writes false instead of a string for some fields of drop-ins and
// must-use plugins (update: false), so every field takes any value.
type cliItem struct {
	Name          cliString `json:"name"`
	Title         cliString `json:"title"`
	Status        cliString `json:"status"`
	Version       cliString `json:"version"`
	Update        cliString `json:"update"`
	UpdateVersion cliString `json:"update_version"`
	AutoUpdate    cliString `json:"auto_update"`
}

// cliString is a JSON string; any other value reads as "".
type cliString string

// UnmarshalJSON reads a string, and anything else as "".
func (c *cliString) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = ""
	}

	*c = cliString(s)

	return nil
}

// cliCoreUpdate is one row of `wp core check-update --format=json`.
type cliCoreUpdate struct {
	Version string `json:"version"`
}

// ParseWPOverview builds an overview from the raw output of `wp core
// version`, `wp core check-update --format=json`, `wp plugin list
// --format=json` and `wp theme list --format=json`. A malformed core
// version or list is an error; a malformed row is skipped and counted.
func ParseWPOverview(version, coreUpdate, plugins, themes []byte) (WPOverview, error) {
	var o WPOverview

	o.Version = strings.TrimSpace(string(version))
	if !wpVersionRe.MatchString(o.Version) {
		return WPOverview{}, errors.New("wordpress: WP-CLI reported no WordPress version")
	}

	if b := jsonPart(coreUpdate); len(b) > 0 {
		var ups []cliCoreUpdate
		if err := json.Unmarshal(b, &ups); err != nil {
			return WPOverview{}, fmt.Errorf("wordpress: core updates: %w", err)
		}

		for _, u := range ups {
			if wpVersionRe.MatchString(u.Version) && o.CoreUpdate == "" {
				o.CoreUpdate = u.Version
			}
		}
	}

	var err error

	if o.Plugins, err = parseItems(plugins, WPPluginStatuses, MaxWPPlugins, &o.Skipped); err != nil {
		return WPOverview{}, fmt.Errorf("wordpress: plugins: %w", err)
	}

	if o.Themes, err = parseItems(themes, WPThemeStatuses, MaxWPThemes, &o.Skipped); err != nil {
		return WPOverview{}, fmt.Errorf("wordpress: themes: %w", err)
	}

	return o, nil
}

// jsonPart drops what WP-CLI may print before its JSON (PHP notices of a
// plugin, for example): the output starts at the first '['.
func jsonPart(b []byte) []byte {
	s := strings.TrimSpace(string(b))
	if s == "" {
		return nil
	}

	if i := strings.IndexByte(s, '['); i > 0 {
		s = s[i:]
	}

	return []byte(s)
}

func parseItems(raw []byte, statuses []string, maxItems int, skipped *int) ([]WPPlugin, error) {
	out := []WPPlugin{}

	b := jsonPart(raw)
	if len(b) == 0 {
		return out, nil
	}

	var rows []cliItem
	if err := json.Unmarshal(b, &rows); err != nil {
		return nil, err
	}

	for _, r := range rows {
		if len(out) >= maxItems || ValidateWPSlug(string(r.Name)) != nil || !slices.Contains(statuses, string(r.Status)) {
			*skipped++

			continue
		}

		p := WPPlugin{Name: string(r.Name), Title: cleanTitle(string(r.Title)), Status: string(r.Status), AutoUpdate: r.AutoUpdate == "on"}
		if wpVersionRe.MatchString(string(r.Version)) {
			p.Version = string(r.Version)
		}

		if r.Update == "available" && wpVersionRe.MatchString(string(r.UpdateVersion)) {
			p.Update = string(r.UpdateVersion)
		}

		out = append(out, p)
	}

	return out, nil
}

// cleanTitle keeps printable text, at most maxWPItem characters.
func cleanTitle(s string) string {
	return cleanText(s, maxWPItem)
}

// cleanText keeps printable text, at most n characters.
func cleanText(s string, n int) string {
	kept := []rune{}

	for _, r := range strings.TrimSpace(strings.ToValidUTF8(s, "")) {
		if !unicode.IsControl(r) && !unicode.Is(unicode.Cf, r) {
			kept = append(kept, r)
		}
	}

	if len(kept) > n {
		kept = append(kept[:n], '…')
	}

	return string(kept)
}

// Updates counts the offered updates: core, plugins and themes.
func (o WPOverview) Updates() int {
	n := 0
	if o.CoreUpdate != "" {
		n++
	}

	for _, l := range [][]WPPlugin{o.Plugins, o.Themes} {
		for _, p := range l {
			if p.Update != "" {
				n++
			}
		}
	}

	return n
}

// Checked returns the overview with every value that breaks the bounds of
// ParseWPOverview removed, for an overview read back from a log.
func (o WPOverview) Checked() WPOverview {
	out := WPOverview{Skipped: max(o.Skipped, 0), Plugins: []WPPlugin{}, Themes: []WPPlugin{}}
	if wpVersionRe.MatchString(o.Version) {
		out.Version = o.Version
	}

	if wpVersionRe.MatchString(o.CoreUpdate) {
		out.CoreUpdate = o.CoreUpdate
	}

	check := func(in []WPPlugin, statuses []string, maxItems int) []WPPlugin {
		l := []WPPlugin{}

		for _, p := range in {
			if len(l) >= maxItems || ValidateWPSlug(p.Name) != nil || !slices.Contains(statuses, p.Status) {
				out.Skipped++

				continue
			}

			p.Title = cleanTitle(p.Title)
			if !wpVersionRe.MatchString(p.Version) {
				p.Version = ""
			}

			if !wpVersionRe.MatchString(p.Update) {
				p.Update = ""
			}

			l = append(l, p)
		}

		return l
	}

	out.Plugins = check(o.Plugins, WPPluginStatuses, MaxWPPlugins)
	out.Themes = check(o.Themes, WPThemeStatuses, MaxWPThemes)

	return out
}
