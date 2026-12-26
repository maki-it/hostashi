// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
)

// typo3JSON is the TYPO3 of a site (ADR-0102).
type typo3JSON struct {
	Installed bool `json:"installed"`
	// Mode is "composer" or "classic".
	Mode string `json:"mode,omitempty"`
	// Version is missing when it could not be read.
	Version string `json:"version,omitempty"`
	// SchedulerInstalled: the scheduler extension is installed.
	SchedulerInstalled bool `json:"schedulerInstalled"`
	// BackendLocked: the backend is locked for everyone.
	BackendLocked bool `json:"backendLocked"`
	// Release is missing when the version is unknown or TYPO3's release
	// service did not answer.
	Release *typo3ReleaseJSON `json:"release,omitempty"`
}

// typo3ReleaseJSON is what get.typo3.org says about the installed line.
type typo3ReleaseJSON struct {
	// Latest is the newest release of the line the site can get.
	Latest string `json:"latest"`
	// Security: a release after the installed one fixes security problems.
	Security bool `json:"security"`
	// Ended: the line gets no free updates any more.
	Ended bool `json:"ended"`
	// FreeUntil and PaidUntil are the ends of free and of paid (ELTS)
	// updates.
	FreeUntil time.Time  `json:"freeUntil"`
	PaidUntil *time.Time `json:"paidUntil,omitempty"`
	CheckedAt time.Time  `json:"checkedAt"`
}

func toTYPO3JSON(t hosting.TYPO3) typo3JSON {
	out := typo3JSON{Installed: t.Installed, Mode: t.Mode, Version: t.Version, SchedulerInstalled: t.Scheduler, BackendLocked: t.Locked}

	if r := t.Release; r != nil {
		out.Release = &typo3ReleaseJSON{
			Latest: r.Latest, Security: r.Security, Ended: t.Ended, FreeUntil: r.FreeUntil, PaidUntil: timeOrNil(r.PaidUntil), CheckedAt: r.Checked,
		}
	}

	return out
}

func typo3Fail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	if errors.Is(err, hosting.ErrNoTYPO3) {
		writeError(w, http.StatusConflict, "typo3_unavailable", "the TYPO3 management is not available on this panel")

		return
	}

	siteFail(log, w, err, what)
}

func registerTYPO3(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/sites/{name}/typo3", openapi.Operation{
		ID: "getSiteTYPO3", Tag: "sites", Summary: "The TYPO3 of a PHP site: version, newest release and end of support", Out: typo3JSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		t, err := svc.TYPO3(ctx, r.PathValue("name"))
		if err != nil {
			typo3Fail(log, w, err, "read TYPO3")

			return
		}

		writeJSON(w, http.StatusOK, toTYPO3JSON(t))
	}))
}
