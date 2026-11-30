// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"fmt"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// Moving a site to another storage pool (ADR-0082). The panel drives the
// move and calls these steps in order: copy (live), copy with Sync (site
// stopped), commit, then retire the old home. Revert undoes a commit;
// abort drops an uncommitted copy. Only names cross the socket.
var (
	// SiteMoveCopy starts copying the site's home onto the pool in the
	// background; with Sync it makes the existing copy equal to the home
	// again. SiteHomeCopyStatus reports the job.
	SiteMoveCopy = agentrpc.Op[SiteMoveCopyRequest, SiteHomeCopyJob]{Name: "site.move.copy"}
	// SiteMoveCommit puts the copy in place, makes the pool the site's and
	// sets the account's home. From here on the site lives on the pool.
	SiteMoveCommit = agentrpc.Op[SiteMoveRequest, SiteMoveCommitResponse]{Name: "site.move.commit"}
	// SiteMoveRevert undoes a commit while the old home is still in place;
	// Pool names the old pool.
	SiteMoveRevert = agentrpc.Op[SiteMoveRequest, SiteMoveResponse]{Name: "site.move.revert"}
	// SiteMoveAbort removes an uncommitted copy on Pool.
	SiteMoveAbort = agentrpc.Op[SiteMoveRequest, SiteMoveResponse]{Name: "site.move.abort"}
	// SiteMoveRetire keeps the old home on Pool, the old pool, below its
	// .hostashi-moved folder.
	SiteMoveRetire = agentrpc.Op[SiteMoveRequest, SiteMoveRetireResponse]{Name: "site.move.retire"}
)

// SiteMoveRequest names a site and a pool.
type SiteMoveRequest struct {
	Site string `json:"site"`
	Pool string `json:"pool"`
}

// Validate checks the names.
func (r SiteMoveRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return fmt.Errorf("site: %w", err)
	}

	if err := ValidatePoolName(r.Pool); err != nil {
		return fmt.Errorf("pool: %w", err)
	}

	return nil
}

// SiteMoveCopyRequest starts a pass of a move.
type SiteMoveCopyRequest struct {
	Site string `json:"site"`
	Pool string `json:"pool"`
	// Sync makes the copy of an earlier pass equal to the home again;
	// Since is when that first pass started.
	Sync  bool      `json:"sync,omitempty"`
	Since time.Time `json:"since,omitzero"`
}

// Validate checks the names and that a sync knows its start.
func (r SiteMoveCopyRequest) Validate() error {
	if err := (SiteMoveRequest{Site: r.Site, Pool: r.Pool}).Validate(); err != nil {
		return err
	}

	switch {
	case r.Sync && r.Since.IsZero():
		return errors.New("since: required for a sync")
	case !r.Sync && !r.Since.IsZero():
		return errors.New("since: only for a sync")
	case r.Since.After(time.Now().Add(time.Minute)):
		return errors.New("since: in the future")
	}

	return nil
}

// SiteMoveResponse is empty.
type SiteMoveResponse struct{}

// SiteMoveCommitResponse names the pool the site left.
type SiteMoveCommitResponse struct {
	OldPool string `json:"oldPool"`
}

// SiteMoveRetireResponse names the kept old home below .hostashi-moved,
// "" if there was none.
type SiteMoveRetireResponse struct {
	Name string `json:"name,omitempty"`
}
