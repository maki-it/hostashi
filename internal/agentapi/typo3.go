// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"regexp"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// TYPO3StatusOp looks for a TYPO3 in a site's project folder (ADR-0102).
// It reads files only and runs nothing of the site.
var TYPO3StatusOp = agentrpc.Op[TYPO3StatusRequest, TYPO3Status]{Name: "site.typo3.status"}

// How a TYPO3 is installed.
const (
	// TYPO3Composer is a Composer project with the core in vendor/.
	TYPO3Composer = "composer"
	// TYPO3Classic has the core in typo3/sysext/.
	TYPO3Classic = "classic"
)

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
	// Version is the core's version, "" when it could not be read (TYPO3
	// 9 and older keep it elsewhere).
	Version string `json:"version,omitempty"`
	// Scheduler: the scheduler extension is installed.
	Scheduler bool `json:"scheduler,omitempty"`
	// Locked: the backend is locked.
	Locked bool `json:"locked,omitempty"`
}

var typo3VersionRe = regexp.MustCompile(`^[1-9][0-9]?\.[0-9]{1,3}\.[0-9]{1,3}$`)

// ValidTYPO3Version reports whether v is a released version, major.minor.patch.
func ValidTYPO3Version(v string) bool { return typo3VersionRe.MatchString(v) }
