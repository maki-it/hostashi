// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// WordPress management tasks in the agent (ADR-0080): they run in
// hostashi-wp-task@<site> as the site user, never while the site's quick
// install or clone configuration (hostashi-wp@<site>) runs.
var (
	WPTaskStart  = agentrpc.Op[WPTaskRequest, WPTaskStatus]{Name: "site.wordpress.task.start"}
	WPTaskStatOp = agentrpc.Op[WPTaskStatusRequest, WPTaskStatus]{Name: "site.wordpress.task.status"}
	// WPDumpsOp lists the dumps the updates of a site wrote (ADR-0080
	// part 2), newest first.
	WPDumpsOp = agentrpc.Op[WPTaskStatusRequest, WPDumpList]{Name: "site.wordpress.dumps"}
)

// Task kinds.
const (
	// WPTaskInspect reads the overview (WPOverview).
	WPTaskInspect = "inspect"
	// WPTaskUpdate dumps the database and updates what the request
	// names (WPUpdateResult), then reads the overview.
	WPTaskUpdate = "update"
	// WPTaskRestore reads a dump back into the database, then reads the
	// overview.
	WPTaskRestore = "restore"
	// WPTaskAutoUpdates turns WordPress's own auto-updates of plugins
	// or themes on or off, then reads the overview again.
	WPTaskAutoUpdates = "auto-updates"
	// WPTaskCronOn and WPTaskCronOff set or delete DISABLE_WP_CRON in
	// wp-config.php (ADR-0080 part 3).
	WPTaskCronOn  = "cron-on"
	WPTaskCronOff = "cron-off"
	// WPTaskPurgeOn and WPTaskPurgeOff put Hostashi's must-use plugin,
	// which signals page cache purges, into the site or remove it.
	WPTaskPurgeOn  = "purge-on"
	WPTaskPurgeOff = "purge-off"
	// WPTaskObjectCacheOn and WPTaskObjectCacheOff connect WordPress to
	// the site's object cache through "Redis Object Cache", or disconnect
	// it (ADR-0080 part 5).
	WPTaskObjectCacheOn  = "objectcache-on"
	WPTaskObjectCacheOff = "objectcache-off"
	// WPTaskRewrite dumps the database and rewrites the addresses of the
	// old primary domain From to URL after a domain change (ADR-0080
	// part 6), then reads the overview.
	WPTaskRewrite = "rewrite"
)

// WPTaskKinds are the tasks the agent starts.
var WPTaskKinds = []string{WPTaskInspect, WPTaskUpdate, WPTaskRestore, WPTaskAutoUpdates, WPTaskCronOn, WPTaskCronOff, WPTaskPurgeOn, WPTaskPurgeOff, WPTaskObjectCacheOn, WPTaskObjectCacheOff, WPTaskRewrite}

// WPTaskRequest starts a task on a site's WordPress.
type WPTaskRequest struct {
	Site string `json:"site"`
	Kind string `json:"kind"`
	// PHP is the site's PHP version; its CLI runs WP-CLI.
	PHP string `json:"php"`
	// WebDir is the site's document root below htdocs (ValidateWebDir).
	WebDir string `json:"webDir,omitempty"`
	// Core, Plugins and Themes are what an update updates; Plugins and
	// Themes hold slugs or WPUpdateAll alone.
	Core    bool     `json:"core,omitempty"`
	Plugins []string `json:"plugins,omitempty"`
	Themes  []string `json:"themes,omitempty"`
	// Dump is the dump a restore reads (ValidateWPDumpName).
	Dump string `json:"dump,omitempty"`
	// Enable turns the auto-updates of Plugins and Themes on, else off
	// (WPTaskAutoUpdates).
	Enable bool `json:"enable,omitempty"`
	// From and URL are the old primary domain and the site's new address,
	// http(s)://domain (WPTaskRewrite).
	From string `json:"from,omitempty"`
	URL  string `json:"url,omitempty"`
}

// Validate checks every field.
func (r WPTaskRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	if !slices.Contains(WPTaskKinds, r.Kind) {
		return fmt.Errorf("wordpress: unknown task %q", r.Kind)
	}

	if err := ValidatePHPVersion(r.PHP); err != nil {
		return err
	}

	switch r.Kind {
	case WPTaskUpdate:
		if !r.Core && len(r.Plugins) == 0 && len(r.Themes) == 0 {
			return errors.New("wordpress: the update names nothing to update")
		}

		for _, l := range [][]string{r.Plugins, r.Themes} {
			if err := ValidateWPUpdateList(l); err != nil {
				return err
			}
		}
	case WPTaskRestore:
		if err := ValidateWPDumpName(r.Dump); err != nil {
			return err
		}
	case WPTaskRewrite:
		if err := ValidateWPRewrite(r.From, r.URL); err != nil {
			return err
		}
	case WPTaskAutoUpdates:
		if r.Core || len(r.Plugins)+len(r.Themes) == 0 {
			return errors.New("wordpress: auto-updates name plugins or themes")
		}

		for _, l := range [][]string{r.Plugins, r.Themes} {
			if err := ValidateWPSlugList(l); err != nil {
				return err
			}
		}
	}

	if r.Kind != WPTaskUpdate && r.Kind != WPTaskAutoUpdates && (r.Core || len(r.Plugins) > 0 || len(r.Themes) > 0) {
		return errors.New("wordpress: only an update names what to update")
	}

	if r.Kind != WPTaskAutoUpdates && r.Enable {
		return errors.New("wordpress: only an auto-update change turns something on")
	}

	if r.Kind != WPTaskRestore && r.Dump != "" {
		return errors.New("wordpress: only a restore names a dump")
	}

	if r.Kind != WPTaskRewrite && (r.From != "" || r.URL != "") {
		return errors.New("wordpress: only a rewrite names addresses")
	}

	return ValidateWebDir(r.WebDir)
}

// ValidateWPRewrite checks the addresses of a rewrite: a domain, and
// http(s)://domain with another domain.
func ValidateWPRewrite(from, to string) error {
	if err := ValidateDomain(from); err != nil {
		return fmt.Errorf("wordpress: rewrite from: %w", err)
	}

	_, host, err := ParseWPCloneURL(to)
	if err != nil {
		return err
	}

	if host == from {
		return errors.New("wordpress: a rewrite needs another domain")
	}

	return nil
}

// WPTaskStatusRequest asks for a site's last task.
type WPTaskStatusRequest struct {
	Site string `json:"site"`
}

// Validate checks the site name.
func (r WPTaskStatusRequest) Validate() error { return ValidateSiteUser(r.Site) }

// WPTaskStatus is the state of a site's last task: WPNone when there was
// none, else a deploy state (DeployRunning, ...).
type WPTaskStatus struct {
	Site    string    `json:"site"`
	Kind    string    `json:"kind,omitempty"`
	State   string    `json:"state"`
	Started time.Time `json:"started,omitzero"`
	Error   string    `json:"error,omitempty"`
	Log     string    `json:"log,omitempty"`
	// Overview is what the task read at its end: always for a succeeded
	// inspect, after an update or a restore when it got that far.
	Overview *WPOverview `json:"overview,omitempty"`
	// Update is the result of an update that got past its dump; for a
	// rewrite it names only the dump.
	Update *WPUpdateResult `json:"update,omitempty"`
}

// WPDumpList holds the dumps of a site, newest first.
type WPDumpList struct {
	Dumps []WPDump `json:"dumps"`
}
