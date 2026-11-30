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
	"github.com/maki-it/hostashi/internal/store"
)

// moveIn starts moving a site's home to another storage pool (ADR-0082).
type moveIn struct {
	// Pool is the target storage pool.
	Pool string `json:"pool"`
	// AllowNoQuota moves a site with a disk limit to a pool that cannot
	// enforce it; the limit no longer applies there.
	AllowNoQuota bool `json:"allowNoQuota,omitempty"`
}

// movePassJSON is the progress of the running pass.
type movePassJSON struct {
	// Final is true for the final pass, which runs on the stopped site.
	Final   bool  `json:"final"`
	Dirs    int64 `json:"dirs"`
	Files   int64 `json:"files"`
	Links   int64 `json:"links"`
	Bytes   int64 `json:"bytes"`
	Skipped int64 `json:"skipped"`
}

// moveJSON is the last move of a site.
type moveJSON struct {
	FromPool string `json:"fromPool"`
	ToPool   string `json:"toPool"`
	// Phase is copying (first pass, the site runs), stopping, syncing
	// (final pass, the site shows its maintenance page), switching,
	// starting, retiring, aborting, reverting, resuming, or one of the
	// end states done, failed and canceled.
	Phase string `json:"phase"`
	// Running is false once the move ended.
	Running bool `json:"running"`
	// Stopped is true while the site is down for the move.
	Stopped bool `json:"stopped"`
	// CancelRequested: an admin asked to cancel; honored before the
	// switch.
	CancelRequested bool   `json:"cancelRequested"`
	Error           string `json:"error,omitempty"`
	// OldCopy is the name of the old home kept below the old pool's
	// .hostashi-moved directory, once the move is done.
	OldCopy    string        `json:"oldCopy,omitempty"`
	Pass       *movePassJSON `json:"pass,omitempty"`
	StartedAt  time.Time     `json:"startedAt"`
	FinishedAt *time.Time    `json:"finishedAt,omitempty"`
}

func toMoveJSON(v hosting.MoveView) moveJSON {
	out := moveJSON{
		FromPool: v.FromPool, ToPool: v.ToPool, Phase: v.Phase, Running: v.Running(), Stopped: v.Stopped(),
		CancelRequested: v.Cancel, Error: v.Error, OldCopy: v.OldCopy, StartedAt: v.StartedAt,
	}

	if !v.FinishedAt.IsZero() {
		t := v.FinishedAt
		out.FinishedAt = &t
	}

	if p := v.Pass; p != nil {
		out.Pass = &movePassJSON{Final: p.Sync, Dirs: p.Dirs, Files: p.Files, Links: p.Links, Bytes: p.Bytes, Skipped: p.Skipped}
	}

	return out
}

func moveFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, hosting.ErrNoMove):
		writeError(w, http.StatusConflict, "move_unavailable", "moving sites is not available on this panel")
	case errors.Is(err, hosting.ErrMoveRunning):
		writeError(w, http.StatusConflict, "move_running", "a move runs already; one site moves at a time")
	case errors.Is(err, hosting.ErrMoveSamePool):
		writeError(w, http.StatusConflict, "same_pool", "the site is on this pool already")
	case errors.Is(err, hosting.ErrMoveNoQuota):
		writeError(w, http.StatusConflict, "no_quota", "the target pool cannot enforce the site's disk limit; confirm with allowNoQuota")
	case errors.Is(err, hosting.ErrMovePast):
		writeError(w, http.StatusConflict, "move_past_switch", "the move is past its switch and cannot be canceled any more")
	case errors.Is(err, hosting.ErrNoMoveRunning), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no_move", "the site has no move to show or cancel")
	default:
		siteFail(log, w, err, what)
	}
}

func registerMoves(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	// A move takes space on another volume and stops the site for its
	// final pass: admins only (ADR-0082 item 10).
	mux.Op("POST /api/v1/sites/{name}/move", openapi.Operation{
		ID: "moveSite", Tag: "sites", Summary: "Move the site's files to another storage pool",
		In: moveIn{}, Out: moveJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites:move", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in moveIn
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		name := r.PathValue("name")

		if _, err := svc.MoveSite(ctx, p.User.ID, name, hosting.MoveInput{Pool: in.Pool, AllowNoQuota: in.AllowNoQuota}); err != nil {
			moveFail(log, w, err, "move site")

			return
		}

		writeMove(ctx, w, svc, log, name, http.StatusAccepted)
	}))

	mux.Op("GET /api/v1/sites/{name}/move", openapi.Operation{
		ID: "getSiteMove", Tag: "sites", Summary: "The last move of the site to another storage pool and how far it is", Out: moveJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		writeMove(ctx, w, svc, log, r.PathValue("name"), http.StatusOK)
	}))

	mux.Op("POST /api/v1/sites/{name}/move/cancel", openapi.Operation{
		ID: "cancelSiteMove", Tag: "sites", Summary: "Cancel the running move before its switch; the site stays on its pool",
		Out: moveJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites:move", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		name := r.PathValue("name")

		if err := svc.CancelMove(ctx, p.User.ID, name); err != nil {
			moveFail(log, w, err, "cancel move")

			return
		}

		writeMove(ctx, w, svc, log, name, http.StatusAccepted)
	}))
}

func writeMove(ctx context.Context, w http.ResponseWriter, svc *hosting.Service, log *slog.Logger, name string, status int) {
	v, err := svc.Move(ctx, name)
	if err != nil {
		moveFail(log, w, err, "read move")

		return
	}

	writeJSON(w, status, toMoveJSON(v))
}
