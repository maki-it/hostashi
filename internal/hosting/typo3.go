// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/typo3rel"
)

// ErrNoTYPO3: the panel has no agent for the TYPO3 operations.
var ErrNoTYPO3 = errors.New("hosting: the TYPO3 management is not available")

// TYPO3Agent is the part of the agent the TYPO3 tab uses (ADR-0102).
type TYPO3Agent interface {
	TYPO3Status(ctx context.Context, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error)
}

// TYPO3Releases knows the releases of TYPO3 (typo3rel.Source).
type TYPO3Releases interface {
	Info(ctx context.Context, installed string) (typo3rel.Info, error)
}

// TYPO3Status calls site.typo3.status.
func (a RPCAgent) TYPO3Status(ctx context.Context, req agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error) {
	return agentapi.TYPO3StatusOp.Call(ctx, a.C, req)
}

// EnableTYPO3 sets the agent and the source of releases. Without them the
// tab answers ErrNoTYPO3.
func (s *Service) EnableTYPO3(a TYPO3Agent, r TYPO3Releases) { s.typo3, s.typo3rel = a, r }

// TYPO3 is what the panel shows about a site's TYPO3.
type TYPO3 struct {
	agentapi.TYPO3Status
	// Release is nil when the version is unknown or its line could not be
	// looked up.
	Release *typo3rel.Info
	// Ended: the line gets no free updates any more.
	Ended bool
}

// TYPO3 returns the TYPO3 of a PHP site. A release service that does not
// answer is logged and leaves Release empty: the rest still counts.
func (s *Service) TYPO3(ctx context.Context, name string) (TYPO3, error) {
	if s.typo3 == nil {
		return TYPO3{}, ErrNoTYPO3
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return TYPO3{}, err
	}

	if site.Type != store.SiteTypePHP || site.PHP == "" {
		return TYPO3{}, ErrSiteType
	}

	st, err := s.typo3.TYPO3Status(ctx, agentapi.TYPO3StatusRequest{Site: site.Name, WebDir: site.WebDir})
	if err != nil {
		return TYPO3{}, err
	}

	out := TYPO3{TYPO3Status: st}
	if !st.Installed || st.Version == "" || s.typo3rel == nil {
		return out, nil
	}

	info, err := s.typo3rel.Info(ctx, st.Version)
	if err != nil {
		s.log.WarnContext(ctx, "TYPO3 releases could not be looked up", "version", st.Version, "err", err)

		return out, nil
	}

	out.Release, out.Ended = &info, s.now().After(info.FreeUntil)

	return out, nil
}
