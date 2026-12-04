// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// MaxSiteRunGap bounds BackupSiteRunRequest.NotWithin: a day.
const MaxSiteRunGap = 24 * time.Hour

// BackupSiteRunRequest starts a backup of one site now (ADR-0008
// addendum 1). NotWithin refuses the request while an earlier backup of
// the site on demand started less than that long ago; the panel sets it
// for every role but admin.
type BackupSiteRunRequest struct {
	Site      string        `json:"site"`
	NotWithin time.Duration `json:"notWithin,omitempty"`
}

// Validate checks the site name and the gap.
func (r BackupSiteRunRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	if r.NotWithin < 0 || r.NotWithin > MaxSiteRunGap {
		return errors.New("notWithin: must be between 0 and 24 hours")
	}

	return nil
}

// Fixed messages of backup.site.run that the panel tells apart: a
// conflict for an excluded site, and a failed precondition whose message
// is SiteRunTooSoonPrefix and the RFC 3339 time a new backup is possible.
const (
	SiteExcludedMessage  = "the site is left out of the backups"
	SiteRunTooSoonPrefix = "backed up on demand too recently; next possible at "
)

// BackupSiteRun is one backup of a site on demand and how it went. The
// states are those of a restore (RestoreQueued and so on).
type BackupSiteRun struct {
	ID       string    `json:"id"`
	Site     string    `json:"site"`
	State    string    `json:"state"`
	Created  time.Time `json:"created"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	// Items are the site's files and databases as the run saved them;
	// their errors can name the backup target.
	Items []BackupItemResult `json:"items"`
	// Error is a failure of the whole job; it can name the target too.
	Error string `json:"error,omitempty"`
}

// BackupSiteRunGetRequest asks for one backup of a site on demand.
type BackupSiteRunGetRequest struct {
	ID string `json:"id"`
}

// Validate checks the id's form.
func (r BackupSiteRunGetRequest) Validate() error {
	if !restoreIDRe.MatchString(r.ID) {
		return errors.New("id: must be 16 hex digits")
	}

	return nil
}

// Operations of backups of one site. The backup runs in
// hostashi-backup-site@<id>, because the agent has no network access.
var (
	BackupSiteRunStart = agentrpc.Op[BackupSiteRunRequest, BackupSiteRun]{Name: "backup.site.run"}
	BackupSiteRunGet   = agentrpc.Op[BackupSiteRunGetRequest, BackupSiteRun]{Name: "backup.site.run.get"}
)
