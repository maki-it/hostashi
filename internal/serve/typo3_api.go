// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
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
	Version   string             `json:"version,omitempty"`
	Scheduler typo3SchedulerJSON `json:"scheduler"`
	// BackendLocked: the backend is locked for everyone.
	BackendLocked bool `json:"backendLocked"`
	// Release is missing when the version is unknown or TYPO3's release
	// service did not answer.
	Release *typo3ReleaseJSON `json:"release,omitempty"`
	// Task is the last task of the site, missing when none ran.
	Task *typo3TaskJSON `json:"task,omitempty"`
}

// typo3SchedulerJSON is TYPO3's scheduler. Enabled: the panel's cron job
// JobID runs it every five minutes; it can only be paused. OwnJobID is a
// cron job of the person that runs the scheduler already.
type typo3SchedulerJSON struct {
	// Installed: the scheduler extension is installed.
	Installed bool  `json:"installed"`
	Enabled   bool  `json:"enabled"`
	JobID     int64 `json:"jobId,omitempty"`
	Paused    bool  `json:"paused,omitempty"`
	OwnJobID  int64 `json:"ownJobId,omitempty"`
}

// typo3SchedulerIn turns the scheduler's cron job on or off.
type typo3SchedulerIn struct {
	Enabled bool `json:"enabled"`
}

// typo3TaskJSON is a task on a TYPO3. Kind is "cache-flush",
// "backend-lock" or "backend-unlock", State "running", "succeeded" or
// "failed". Log is the end of its output, which the site's code writes.
type typo3TaskJSON struct {
	Kind      string    `json:"kind"`
	State     string    `json:"state"`
	Error     string    `json:"error,omitempty"`
	StartedAt time.Time `json:"startedAt"`
	Log       string    `json:"log,omitempty"`
}

func toTYPO3TaskJSON(t agentapi.TYPO3Task) typo3TaskJSON {
	return typo3TaskJSON{Kind: t.Kind, State: t.State, Error: t.Error, StartedAt: t.Started, Log: t.Log}
}

// typo3LockIn locks or unlocks the backend.
type typo3LockIn struct {
	Locked bool `json:"locked"`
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
	out := typo3JSON{Installed: t.Installed, Mode: t.Mode, Version: t.Version, Scheduler: typo3SchedulerJSON{Installed: t.Scheduler}, BackendLocked: t.Locked}

	if t.Cron != nil {
		out.Scheduler.Enabled, out.Scheduler.JobID, out.Scheduler.Paused = true, t.Cron.ID, t.Cron.Paused
	}

	if t.OwnCron != nil {
		out.Scheduler.OwnJobID = t.OwnCron.ID
	}

	if r := t.Release; r != nil {
		out.Release = &typo3ReleaseJSON{
			Latest: r.Latest, Security: r.Security, Ended: t.Ended, FreeUntil: r.FreeUntil, PaidUntil: timeOrNil(r.PaidUntil), CheckedAt: r.Checked,
		}
	}

	if t.Task != nil {
		task := toTYPO3TaskJSON(*t.Task)
		out.Task = &task
	}

	return out
}

func typo3Fail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, hosting.ErrNoTYPO3):
		writeError(w, http.StatusConflict, "typo3_unavailable", "the TYPO3 management is not available on this panel")

		return
	case errors.Is(err, hosting.ErrNoTYPO3Scheduler):
		writeError(w, http.StatusConflict, "typo3_no_scheduler", "the scheduler extension of TYPO3 is not installed")

		return
	case errors.Is(err, hosting.ErrTYPO3SchedulerRuns):
		writeError(w, http.StatusConflict, "typo3_scheduler_runs", "another cron job of the site runs the scheduler already")

		return
	case errors.Is(err, hosting.ErrNoCron), errors.Is(err, hosting.ErrCronLimit):
		cronFail(log, w, err, what)

		return
	}

	var rpc *agentrpc.Error
	if errors.As(err, &rpc) {
		switch rpc.Code {
		case agentrpc.CodeConflict:
			writeError(w, http.StatusConflict, "typo3_busy", "another TYPO3 task of this site is running")

			return
		case agentrpc.CodePrecondition:
			writeError(w, http.StatusConflict, "typo3_missing", rpc.Message)

			return
		}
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

	task := func(w http.ResponseWriter, r *http.Request, what string, start func(context.Context) (agentapi.TYPO3Task, error)) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		t, err := start(ctx)
		if err != nil {
			typo3Fail(log, w, err, what)

			return
		}

		writeJSON(w, http.StatusAccepted, toTYPO3TaskJSON(t))
	}

	mux.Op("POST /api/v1/sites/{name}/typo3/cache/flush", openapi.Operation{
		ID: "flushSiteTYPO3Caches", Tag: "sites", Summary: "Flush all caches of a site's TYPO3 and its page cache", Out: typo3TaskJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.typo3:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		task(w, r, "flush TYPO3 caches", func(ctx context.Context) (agentapi.TYPO3Task, error) {
			return svc.FlushTYPO3Caches(ctx, p.User.ID, r.PathValue("name"))
		})
	}))

	mux.Op("PUT /api/v1/sites/{name}/typo3/scheduler", openapi.Operation{
		ID: "setSiteTYPO3Scheduler", Tag: "sites", Summary: "Run the scheduler of a site's TYPO3 every five minutes from a cron job", In: typo3SchedulerIn{}, Out: typo3JSON{},
	}, a.allow("sites.typo3:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in typo3SchedulerIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		if err := svc.SetTYPO3Scheduler(ctx, p.User.ID, r.PathValue("name"), in.Enabled); err != nil {
			typo3Fail(log, w, err, "set TYPO3 scheduler")

			return
		}

		t, err := svc.TYPO3(ctx, r.PathValue("name"))
		if err != nil {
			typo3Fail(log, w, err, "read TYPO3")

			return
		}

		writeJSON(w, http.StatusOK, toTYPO3JSON(t))
	}))

	mux.Op("PUT /api/v1/sites/{name}/typo3/backend-lock", openapi.Operation{
		ID: "setSiteTYPO3BackendLock", Tag: "sites", Summary: "Lock or unlock the backend of a site's TYPO3 for everyone", In: typo3LockIn{}, Out: typo3TaskJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.typo3:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in typo3LockIn
		if !decodeJSON(w, r, &in) {
			return
		}

		task(w, r, "lock TYPO3 backend", func(ctx context.Context) (agentapi.TYPO3Task, error) {
			return svc.LockTYPO3Backend(ctx, p.User.ID, r.PathValue("name"), in.Locked)
		})
	}))
}
