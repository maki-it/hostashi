// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// TYPO3StatusOp looks for a TYPO3 in a site's project folder (ADR-0102).
// It reads files only and runs nothing of the site.
var TYPO3StatusOp = agentrpc.Op[TYPO3StatusRequest, TYPO3Status]{Name: "site.typo3.status"}

// TYPO3TaskOp starts a task on a site's TYPO3 in hostashi-typo3-task@<site>
// as the site user. site.typo3.status reports it.
var TYPO3TaskOp = agentrpc.Op[TYPO3TaskRequest, TYPO3Task]{Name: "site.typo3.task.start"}

// Task kinds; each is one fixed command of TYPO3's CLI (typo3cli).
const (
	TYPO3CacheFlush    = "cache-flush"
	TYPO3BackendLock   = "backend-lock"
	TYPO3BackendUnlock = "backend-unlock"
)

// TYPO3TaskKinds are the tasks the agent starts.
var TYPO3TaskKinds = []string{TYPO3CacheFlush, TYPO3BackendLock, TYPO3BackendUnlock}

// MaxTYPO3Log bounds the log tail of a status.
const MaxTYPO3Log = 16 << 10

// TYPO3TaskRequest starts a task.
type TYPO3TaskRequest struct {
	Site string `json:"site"`
	Kind string `json:"kind"`
	// PHP is the site's PHP version; its CLI runs TYPO3.
	PHP string `json:"php"`
	// WebDir is the site's document root below htdocs (ValidateWebDir).
	WebDir string `json:"webDir,omitempty"`
}

// Validate checks every field.
func (r TYPO3TaskRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	if !slices.Contains(TYPO3TaskKinds, r.Kind) {
		return fmt.Errorf("typo3: unknown task %q", r.Kind)
	}

	if err := ValidatePHPVersion(r.PHP); err != nil {
		return err
	}

	return ValidateWebDir(r.WebDir)
}

// TYPO3Task is the last task of a site.
type TYPO3Task struct {
	Kind string `json:"kind"`
	// State is DeployRunning, DeploySucceeded or DeployFailed.
	State string `json:"state"`
	// Error is one of the codes below, only for a failed task.
	Error   string    `json:"error,omitempty"`
	Started time.Time `json:"started"`
	// Log is the end of the task's output. The site's code writes it.
	Log string `json:"log,omitempty"`
}

// How a TYPO3 is installed.
const (
	// TYPO3Composer is a Composer project with the core in vendor/.
	TYPO3Composer = "composer"
	// TYPO3Classic has the core in typo3/sysext/.
	TYPO3Classic = "classic"
)

// TYPO3Scripts are TYPO3's command line tools by mode, below the project
// folder.
var TYPO3Scripts = map[string]string{
	TYPO3Composer: "vendor/bin/typo3",
	TYPO3Classic:  "typo3/sysext/core/bin/typo3",
}

// TYPO3StatusRequest names the site and its document root.
type TYPO3StatusRequest struct {
	Site string `json:"site"`
	// WebDir is the site's document root below htdocs (ValidateWebDir).
	WebDir string `json:"webDir,omitempty"`
}

// Validate checks the site name and the document root.
func (r TYPO3StatusRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	return ValidateWebDir(r.WebDir)
}

// TYPO3Status is what the files of a site say about its TYPO3.
type TYPO3Status struct {
	Site      string `json:"site"`
	Installed bool   `json:"installed"`
	// Mode is TYPO3Composer or TYPO3Classic.
	Mode string `json:"mode,omitempty"`
	// Dir is the project folder, relative to the site's home.
	Dir string `json:"dir,omitempty"`
	// Version is the core's version, "" when it could not be read (TYPO3
	// 9 and older keep it elsewhere).
	Version string `json:"version,omitempty"`
	// Scheduler: the scheduler extension is installed.
	Scheduler bool `json:"scheduler,omitempty"`
	// Locked: the backend is locked.
	Locked bool `json:"locked,omitempty"`
	// Task is the last task, nil when none ran.
	Task *TYPO3Task `json:"task,omitempty"`
}

var typo3VersionRe = regexp.MustCompile(`^[1-9][0-9]?\.[0-9]{1,3}\.[0-9]{1,3}$`)

// ValidTYPO3Version reports whether v is a released version, major.minor.patch.
func ValidTYPO3Version(v string) bool { return typo3VersionRe.MatchString(v) }

// Why a TYPO3 task failed.
const (
	TYPO3CommandFailed = "command_failed" // see the log
	TYPO3Timeout       = "timeout"
	TYPO3Killed        = "killed"
	TYPO3OutOfMemory   = "out_of_memory"
	TYPO3NotStarted    = "not_started" // or the server restarted since
)
