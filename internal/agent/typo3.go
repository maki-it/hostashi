// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/typo3"
	"github.com/maki-it/hostashi/internal/typo3unit"
)

// typo3Site looks up the account of a site for its TYPO3 tasks.
func typo3Site(m *sites.Manager) func(string) (typo3unit.Site, error) {
	deploy := deploySite(m)

	return func(user string) (typo3unit.Site, error) {
		s, err := deploy(user)

		return typo3unit.Site{Home: s.Home, UID: s.UID, Slice: s.Slice}, err
	}
}

// registerTYPO3 serves site.typo3.* (ADR-0102).
// Start holds h.mu like site.deploy.start, so a site cannot be deleted
// meanwhile; the task goes on in its unit.
func (h *siteOps) registerTYPO3(s *agentrpc.Server) {
	site := deploySite(h.m)

	agentrpc.Handle(s, agentapi.TYPO3StatusOp, func(ctx context.Context, _ agentrpc.Caller, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error) {
		if err := req.Validate(); err != nil {
			return agentapi.TYPO3Status{}, err
		}

		acct, err := site(req.Site)
		if err != nil {
			return agentapi.TYPO3Status{}, mapTYPO3Error(err)
		}

		out := agentapi.TYPO3Status{Site: req.Site}
		if p, ok := typo3.Find(acct.Home, req.WebDir); ok {
			out = agentapi.TYPO3Status{
				Site: req.Site, Installed: true, Mode: p.Mode, Dir: p.Dir, Version: p.Version, Scheduler: p.Scheduler, Locked: p.Locked,
			}
		}

		if h.typo3 != nil {
			if out.Task, err = h.typo3.Last(ctx, req.Site); err != nil {
				return agentapi.TYPO3Status{}, err
			}
		}

		return out, nil
	})

	agentrpc.Handle(s, agentapi.TYPO3TaskOp, func(ctx context.Context, _ agentrpc.Caller, req agentapi.TYPO3TaskRequest) (agentapi.TYPO3Task, error) {
		if h.typo3 == nil {
			return agentapi.TYPO3Task{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the TYPO3 tasks are not available on this server"}
		}

		h.mu.Lock()
		defer h.mu.Unlock()

		t, err := h.typo3.Start(ctx, req)

		return t, mapTYPO3Error(err)
	})
}

func mapTYPO3Error(err error) error {
	switch {
	case errors.Is(err, sites.ErrNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	case errors.Is(err, typo3unit.ErrBusy):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: err.Error()}
	case errors.Is(err, typo3unit.ErrNoTYPO3):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: err.Error()}
	}

	return err
}
