// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/openapi"
)

// SiteRunGap is how long every role but admin waits between two backups
// of the same site on demand (ADR-0008 addendum 1, question 1).
const SiteRunGap = 30 * time.Minute

// siteRunFailed is what a role that may not read the server's backup
// state learns of a failure: the real text can name the backup target.
const siteRunFailed = "the backup failed; an administrator sees the details"

// registerSiteRuns adds the backup of one site on demand.
func registerSiteRuns(mux *routeMux, a authn, b Backups, aud auditor, log *slog.Logger) {
	runSite := func(r *http.Request) (string, bool) {
		id := r.PathValue("id")
		if (agentapi.BackupSiteRunGetRequest{ID: id}).Validate() != nil {
			return "", false
		}

		run, err := b.GetSiteRun(r.Context(), id)
		if err != nil {
			return "", false
		}

		return run.Site, true
	}

	mux.Op("POST /api/v1/sites/{name}/backups/run", openapi.Operation{
		ID: "runSiteBackup", Tag: "backups", Summary: "Back up one site now: its files and databases",
		Out: agentapi.BackupSiteRun{}, Status: http.StatusAccepted,
	}, a.allow("sites.backups:run", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		name := r.PathValue("name")
		if agentapi.ValidateSiteUser(name) != nil {
			writeError(w, http.StatusNotFound, "not_found", "no such site")

			return
		}

		req := agentapi.BackupSiteRunRequest{Site: name}
		if authz.Role(p.User.Role) != authz.RoleAdmin {
			req.NotWithin = SiteRunGap
		}

		run, err := b.SiteRun(r.Context(), req)
		if err != nil {
			siteRunFail(log, w, err)

			return
		}

		if aud != nil {
			uid := p.User.ID
			if err := aud.Audit(r.Context(), &uid, "backup.site.run", name, map[string]string{"job": run.ID}); err != nil {
				log.ErrorContext(r.Context(), "audit log", "action", "backup.site.run", "err", err)
			}
		}

		log.InfoContext(r.Context(), "site backup started", "site", name, "job", run.ID)
		writeJSON(w, http.StatusAccepted, siteRunFor(p, run))
	}))

	mux.Op("GET /api/v1/backups/site-runs/{id}", openapi.Operation{
		ID: "getSiteBackupRun", Tag: "backups", Summary: "State of a backup of one site", Out: agentapi.BackupSiteRun{},
	}, a.allowSite("backups:read", runSite, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		run, err := b.GetSiteRun(r.Context(), r.PathValue("id"))
		if err != nil {
			siteRunFail(log, w, err)

			return
		}

		writeJSON(w, http.StatusOK, siteRunFor(p, run))
	}))
}

// siteRunFor leaves the error texts out for every role that may not read
// the server's backup state.
func siteRunFor(p auth.Principal, run agentapi.BackupSiteRun) agentapi.BackupSiteRun {
	if authz.Allowed(authz.Role(p.User.Role), "backups.server:read") {
		return run
	}

	if run.Error != "" {
		run.Error = siteRunFailed
	}

	items := make([]agentapi.BackupItemResult, len(run.Items))

	for i, it := range run.Items {
		if it.Error != "" {
			it.Error = siteRunFailed
		}

		items[i] = it
	}

	run.Items = items

	return run
}

func siteRunFail(log *slog.Logger, w http.ResponseWriter, err error) {
	var (
		ae *agentrpc.Error
		ts *backup.TooSoonError
	)

	next := time.Time{}

	switch {
	case errors.As(err, &ts):
		next = ts.Next
	case errors.As(err, &ae) && ae.Code == agentrpc.CodePrecondition && strings.HasPrefix(ae.Message, agentapi.SiteRunTooSoonPrefix):
		next, _ = time.Parse(time.RFC3339, strings.TrimPrefix(ae.Message, agentapi.SiteRunTooSoonPrefix))
	}

	switch {
	case !next.IsZero():
		wait := max(int(time.Until(next).Seconds())+1, 1)
		w.Header().Set("Retry-After", strconv.Itoa(wait))
		writeJSON(w, http.StatusTooManyRequests, apiError{apiErrorBody{Code: "backup_too_soon", Message: "this site was backed up on demand less than 30 minutes ago", RequestID: w.Header().Get(RequestIDHeader)}})
	case errors.Is(err, backup.ErrSiteExcluded), errors.As(err, &ae) && ae.Code == agentrpc.CodeConflict && ae.Message == agentapi.SiteExcludedMessage:
		writeError(w, http.StatusConflict, "site_excluded", "the site is left out of the backups")
	case errors.Is(err, backup.ErrSiteRunBusy), errors.Is(err, backup.ErrRunning), errors.As(err, &ae) && ae.Code == agentrpc.CodeConflict:
		writeError(w, http.StatusConflict, "backup_busy", "a backup is in progress; try again when it has finished")
	case errors.Is(err, backup.ErrSiteNotFound), errors.Is(err, backup.ErrSiteRunNotFound), errors.As(err, &ae) && ae.Code == agentrpc.CodeNotFound:
		writeError(w, http.StatusNotFound, "not_found", "no such site or backup")
	default:
		backupFail(log, w, err, "site backup")
	}
}
