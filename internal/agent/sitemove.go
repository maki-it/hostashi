// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/sites"
)

// registerSiteMove serves the steps of a move to another storage pool
// (ADR-0082). The panel drives the move: it stops the site, calls the
// steps and writes the site's units again from the new home afterwards.
func (h *siteOps) registerSiteMove(s *agentrpc.Server) {
	agentrpc.Handle(s, agentapi.SiteMoveCopy, func(ctx context.Context, _ agentrpc.Caller, req agentapi.SiteMoveCopyRequest) (agentapi.SiteHomeCopyJob, error) {
		// The final pass runs on a stopped site: the panel has taken PHP,
		// the app, cron and SSH keys away (a disabled site); what still
		// runs of the site ends here.
		if req.Sync {
			if err := h.stopForMove(ctx, req.Site); err != nil {
				h.log.ErrorContext(ctx, "site move: stop the site", "site", req.Site, "err", err)

				return agentapi.SiteHomeCopyJob{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the processes of the site could not be stopped"}
			}
		}

		bytes, inodes := h.homeUsage(req.Site)

		job, err := h.m.StartMoveCopy(ctx, req, bytes, inodes, h.moveIntoQuota)
		if err != nil {
			return agentapi.SiteHomeCopyJob{}, mapMoveError(err)
		}

		h.log.InfoContext(ctx, "site move pass started", "job", job.ID, "site", req.Site, "pool", req.Pool, "sync", req.Sync)

		return job, nil
	})

	agentrpc.Handle(s, agentapi.SiteMoveCommit, func(ctx context.Context, _ agentrpc.Caller, req agentapi.SiteMoveRequest) (agentapi.SiteMoveCommitResponse, error) {
		h.mu.Lock()
		defer h.mu.Unlock()

		if h.m.MoveBusy(req.Site) {
			return agentapi.SiteMoveCommitResponse{}, mapMoveError(sites.ErrCopyBusy)
		}

		limits := h.diskLimits(req.Site)

		old, err := h.m.CommitMove(ctx, req.Site, req.Pool)
		if err != nil {
			return agentapi.SiteMoveCommitResponse{}, mapMoveError(err)
		}

		// The copy inherited the site's project; the limits follow onto
		// the new file system. A failure here leaves the commit to the
		// panel's revert.
		if err := h.applyDiskLimits(req.Site, limits); err != nil {
			h.log.ErrorContext(ctx, "site move: disk limits on the new pool", "site", req.Site, "err", err)

			return agentapi.SiteMoveCommitResponse{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the disk limits could not be set on the new pool"}
		}

		return agentapi.SiteMoveCommitResponse{OldPool: old}, nil
	})

	agentrpc.Handle(s, agentapi.SiteMoveRevert, func(ctx context.Context, _ agentrpc.Caller, req agentapi.SiteMoveRequest) (agentapi.SiteMoveResponse, error) {
		h.mu.Lock()
		defer h.mu.Unlock()

		if err := h.m.RevertMove(ctx, req.Site, req.Pool); err != nil {
			return agentapi.SiteMoveResponse{}, mapMoveError(err)
		}

		return agentapi.SiteMoveResponse{}, nil
	})

	agentrpc.Handle(s, agentapi.SiteMoveAbort, func(_ context.Context, _ agentrpc.Caller, req agentapi.SiteMoveRequest) (agentapi.SiteMoveResponse, error) {
		h.mu.Lock()
		defer h.mu.Unlock()

		if h.m.MoveBusy(req.Site) {
			return agentapi.SiteMoveResponse{}, mapMoveError(sites.ErrCopyBusy)
		}

		if err := h.m.AbortMove(req.Site, req.Pool); err != nil {
			return agentapi.SiteMoveResponse{}, mapMoveError(err)
		}

		return agentapi.SiteMoveResponse{}, nil
	})

	agentrpc.Handle(s, agentapi.SiteMoveRetire, func(ctx context.Context, _ agentrpc.Caller, req agentapi.SiteMoveRequest) (agentapi.SiteMoveRetireResponse, error) {
		h.mu.Lock()
		defer h.mu.Unlock()

		name, err := h.m.RetireHome(req.Site, req.Pool, time.Now())
		if err != nil {
			return agentapi.SiteMoveRetireResponse{}, mapMoveError(err)
		}

		// The old file system no longer limits the site.
		if site, ok := h.siteByName(req.Site); ok {
			for _, p := range h.m.Pools() {
				if p.Name == req.Pool {
					h.clearQuota(ctx, p.Path, site.UID)
				}
			}
		}

		return agentapi.SiteMoveRetireResponse{Name: name}, nil
	})

	agentrpc.Handle(s, agentapi.PoolMovedList, func(context.Context, agentrpc.Caller, agentapi.PoolMovedListRequest) (agentapi.PoolMovedListResponse, error) {
		list, err := h.m.MovedHomes()
		if err != nil {
			return agentapi.PoolMovedListResponse{}, err
		}

		out := agentapi.PoolMovedListResponse{Homes: []agentapi.MovedHome{}}
		for _, mh := range list[:min(len(list), agentapi.MaxMovedHomes)] {
			out.Homes = append(out.Homes, agentapi.MovedHome{Pool: mh.Pool, Name: mh.Name, Site: mh.Site, MovedAt: mh.MovedAt})
		}

		return out, nil
	})

	agentrpc.Handle(s, agentapi.PoolMovedDelete, func(ctx context.Context, _ agentrpc.Caller, req agentapi.PoolMovedDeleteRequest) (agentapi.SiteMoveResponse, error) {
		if err := h.m.RemoveMovedHome(req.Pool, req.Name); err != nil {
			return agentapi.SiteMoveResponse{}, mapMoveError(err)
		}

		h.log.InfoContext(ctx, "old home deleted", "pool", req.Pool, "name", req.Name)

		return agentapi.SiteMoveResponse{}, nil
	})
}

// stopForMove ends what of a site still runs before the final pass of a
// move: the file manager's socket and helper, then every process in the
// site's slice and its SSH and SFTP sessions. Opening the files again
// later writes the helper's drop-in for the new home.
func (h *siteOps) stopForMove(ctx context.Context, user string) error {
	site, ok := h.siteByName(user)
	if !ok {
		return nil // the copy answers "not found"
	}

	if h.files != nil {
		if err := h.files.Remove(ctx, user); err != nil {
			return err
		}
	}

	if h.slices != nil {
		if err := h.slices.Stop(ctx, user, site.UID); err != nil {
			return err
		}
	}

	return nil
}

// homeUsage is what the site's home uses by its disk quota; zero when the
// pool counts no quota, then the move checks no space up front [A: a full
// target fails the first pass, which removes its copy].
func (h *siteOps) homeUsage(user string) (bytes, inodes uint64) {
	if h.quota == nil {
		return 0, 0
	}

	site, home, err := h.site(user)
	if err != nil {
		return 0, 0
	}

	if ok, err := h.quota.Available(home); err != nil || !ok {
		return 0, 0
	}

	u, err := h.quota.Get(home, site.UID)
	if err != nil {
		return 0, 0
	}

	return u.Bytes, u.Inodes
}

// moveIntoQuota puts the empty copy into the site's project before the
// first pass, so everything copied into it inherits the project.
func (h *siteOps) moveIntoQuota(stage string, uid uint32) error {
	if h.quota == nil {
		return nil
	}

	ok, err := h.quota.Available(stage)
	if err != nil || !ok {
		return err
	}

	return h.quota.Assign(stage, uid, false)
}

type diskLimits struct{ bytes, inodes uint64 }

func (h *siteOps) diskLimits(user string) diskLimits {
	if h.quota == nil {
		return diskLimits{}
	}

	site, home, err := h.site(user)
	if err != nil {
		return diskLimits{}
	}

	if ok, err := h.quota.Available(home); err != nil || !ok {
		return diskLimits{}
	}

	u, err := h.quota.Get(home, site.UID)
	if err != nil {
		return diskLimits{}
	}

	return diskLimits{bytes: u.BytesLimit, inodes: u.InodesLimit}
}

func (h *siteOps) applyDiskLimits(user string, l diskLimits) error {
	if h.quota == nil || (l == diskLimits{}) {
		return nil
	}

	site, home, err := h.site(user)
	if err != nil {
		return err
	}

	ok, err := h.quota.Available(home)
	if err != nil {
		return err
	}

	if !ok {
		return nil // the panel asked before: the target has no quota
	}

	if err := h.quota.Enforce(poolOf(home)); err != nil {
		return err
	}

	if err := h.quota.Assign(home, site.UID, false); err != nil {
		return err
	}

	return h.quota.SetLimits(home, site.UID, l.bytes, l.inodes)
}

func (h *siteOps) siteByName(user string) (sites.Site, bool) {
	for _, s := range h.m.List() {
		if s.User == user {
			return s, true
		}
	}

	return sites.Site{}, false
}

func mapMoveError(err error) error {
	switch {
	case errors.Is(err, sites.ErrMoveSamePool):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "the site is on this pool already"}
	case errors.Is(err, sites.ErrMoveNoSpace):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "not enough free space on the target pool"}
	case errors.Is(err, sites.ErrMoveNoCopy):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "no copy of a first pass on the target pool"}
	default:
		return mapCopyError(err)
	}
}
