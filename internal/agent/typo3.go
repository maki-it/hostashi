// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/typo3"
)

// registerTYPO3 serves site.typo3.* (ADR-0102).
func (h *siteOps) registerTYPO3(s *agentrpc.Server) {
	site := deploySite(h.m)

	agentrpc.Handle(s, agentapi.TYPO3StatusOp, func(_ context.Context, _ agentrpc.Caller, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error) {
		if err := req.Validate(); err != nil {
			return agentapi.TYPO3Status{}, err
		}

		acct, err := site(req.Site)
		if errors.Is(err, sites.ErrNotFound) {
			return agentapi.TYPO3Status{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
		}

		if err != nil {
			return agentapi.TYPO3Status{}, err
		}

		out := agentapi.TYPO3Status{Site: req.Site}
		if p, ok := typo3.Find(acct.Home, req.WebDir); ok {
			out.Installed, out.Mode, out.Version, out.Scheduler, out.Locked = true, p.Mode, p.Version, p.Scheduler, p.Locked
		}

		return out, nil
	})
}
