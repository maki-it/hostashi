// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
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
)

// Task kinds.
const (
	// WPTaskInspect reads the overview (WPOverview).
	WPTaskInspect = "inspect"
)

// WPTaskKinds are the tasks the agent starts.
var WPTaskKinds = []string{WPTaskInspect}

// WPTaskRequest starts a task on a site's WordPress.
type WPTaskRequest struct {
	Site string `json:"site"`
	Kind string `json:"kind"`
	// PHP is the site's PHP version; its CLI runs WP-CLI.
	PHP string `json:"php"`
	// WebDir is the site's document root below htdocs (ValidateWebDir).
	WebDir string `json:"webDir,omitempty"`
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

	return ValidateWebDir(r.WebDir)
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
	// Overview is the result of a succeeded inspect task.
	Overview *WPOverview `json:"overview,omitempty"`
}
