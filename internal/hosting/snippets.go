// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cloudpanel/snippetdraft"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/web"
)

// SnippetCheck calls site.snippets.check.
func (a RPCAgent) SnippetCheck(ctx context.Context, req agentapi.SnippetCheckRequest) (agentapi.SnippetCheckResponse, error) {
	return agentapi.SnippetCheck.Call(ctx, a.C, req)
}

// SnippetError means the agent rejected a snippet; Problems names every
// rejected line per slot (ADR-0029).
type SnippetError struct {
	Problems agentapi.SnippetCheckResponse
}

func (e *SnippetError) Error() string {
	return fmt.Sprintf("hosting: snippets rejected (%d problems in the server snippet, %d in the location / snippet)", len(e.Problems.Server), len(e.Problems.Root))
}

// Unwrap makes a SnippetError an ErrInvalid.
func (e *SnippetError) Unwrap() error { return ErrInvalid }

// Snippets returns the custom snippets of a site.
func (s *Service) Snippets(ctx context.Context, name string) (store.SiteSnippets, error) {
	site, err := s.Get(ctx, name)
	if err != nil {
		return store.SiteSnippets{}, err
	}

	return s.st.SiteSnippets(ctx, site.ID)
}

// SetSnippets checks the snippets of an active site with the agent, stores
// them and applies the web state. On any failure the old snippets stay. The
// audit log records sizes only: snippets may hold credentials, for example
// in a proxy header.
func (s *Service) SetSnippets(ctx context.Context, actor int64, name, server, root string) (store.SiteSnippets, error) {
	if len(server) > agentapi.MaxSnippetBytes || len(root) > agentapi.MaxSnippetBytes {
		return store.SiteSnippets{}, fmt.Errorf("%w: a snippet is larger than %d bytes", ErrInvalid, agentapi.MaxSnippetBytes)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	site, err := s.Get(ctx, name)
	if err != nil {
		return store.SiteSnippets{}, err
	}

	if site.State != store.SiteActive {
		return store.SiteSnippets{}, ErrState
	}

	// Redirect sites have no snippets; reverse proxy sites have since
	// ADR-0086.
	if site.Type == store.SiteTypeRedirect {
		return store.SiteSnippets{}, ErrSiteType
	}

	res, err := s.ag.SnippetCheck(ctx, snippetCheckRequest(site, server, root))
	if err != nil {
		return store.SiteSnippets{}, err
	}

	if !res.OK() {
		return store.SiteSnippets{}, &SnippetError{Problems: res}
	}

	// A header that is switched on must not come twice (ADR-0056).
	hs, err := s.st.SiteHeaders(ctx, site.ID)
	if err != nil {
		return store.SiteSnippets{}, err
	}

	if err := hs.Headers.Conflict(server, root); err != nil {
		return store.SiteSnippets{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	// Access directives belong to the site's access protection (ADR-0066).
	ac, err := s.st.SiteAccess(ctx, site.ID)
	if err != nil {
		return store.SiteSnippets{}, err
	}

	if err := webAccessOf(ac.Settings, nil).Conflict(server, root); err != nil {
		return store.SiteSnippets{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	now := s.now()

	old, err := s.st.SetSiteSnippets(ctx, store.SiteSnippets{SiteID: site.ID, Server: server, Root: root, UpdatedBy: actor}, now)
	if err != nil {
		return store.SiteSnippets{}, err
	}

	if err := s.applyWeb(ctx); err != nil {
		if _, rerr := s.st.SetSiteSnippets(context.WithoutCancel(ctx), old, old.UpdatedAt); rerr != nil {
			s.log.ErrorContext(ctx, "restore snippets after failed change", "site", name, "err", rerr)
		}

		return store.SiteSnippets{}, err
	}

	// The snippets can be long; the diff names their hashes.
	s.auditChange(ctx, actor, "site.snippets.set", name, map[string]string{
		"serverBytes": strconv.Itoa(len(server)), "rootBytes": strconv.Itoa(len(root)),
	}, snippetFields(old.Server, old.Root), snippetFields(server, root))

	return s.st.SiteSnippets(ctx, site.ID)
}

// SnippetTarget returns what snippets of an active site on this server may
// use: home, document root and own PHP socket (ADR-0029), and the own target
// of a reverse proxy or app site, which has no home on a proxy site
// (ADR-0086).
func (s *Service) SnippetTarget(ctx context.Context, name string) (snippetdraft.Target, error) {
	site, err := s.Get(ctx, name)
	if err != nil {
		return snippetdraft.Target{}, err
	}

	if site.State != store.SiteActive {
		return snippetdraft.Target{}, ErrState
	}

	if site.Type == store.SiteTypeRedirect {
		return snippetdraft.Target{}, ErrSiteType
	}

	req := snippetCheckRequest(site, "", "")

	res, err := s.ag.SnippetCheck(ctx, req)
	if err != nil {
		return snippetdraft.Target{}, err
	}

	ss, err := web.SnippetSite(res.Home, res.PHPSocket, req.Proxy, req.Domains, req.App)
	if err != nil {
		return snippetdraft.Target{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return snippetdraft.Target{Home: res.Home, WebRoot: res.WebRoot, PHPSocket: res.PHPSocket, NoFiles: ss.NoFiles, Upstream: ss.Upstream}, nil
}

// snippetCheckRequest is the agent's check of a site's snippets: a
// reverse proxy site sends its target, an app site its port, both being
// the snippets' own target (ADR-0086).
func snippetCheckRequest(site store.Site, server, root string) agentapi.SnippetCheckRequest {
	req := agentapi.SnippetCheckRequest{User: site.Name, Snippets: agentapi.WebSnippets{Server: server, Root: root}}

	switch {
	case site.Type == store.SiteTypeProxy && site.Proxy != nil:
		p := site.Proxy
		req.Proxy = &agentapi.WebProxy{Target: p.Target, TargetHost: p.TargetHost, Insecure: p.Insecure}
		req.Domains = site.AllDomains()
	case hasApp(site):
		req.App = &agentapi.WebApp{Port: site.App.Port}
	default:
		req.PHP = site.PHP != ""
	}

	return req
}

// webSnippets returns the snippets of a site for web.apply, nil for none.
func webSnippets(all map[int64]store.SiteSnippets, site store.Site) *agentapi.WebSnippets {
	sn, ok := all[site.ID]
	if !ok || sn.Empty() {
		return nil
	}

	return &agentapi.WebSnippets{Server: sn.Server, Root: sn.Root}
}

// snippetFields describes the snippets for a diff by their SHA-256.
func snippetFields(server, root string) map[string]string {
	h := func(s string) string {
		if s == "" {
			return ""
		}

		sum := sha256.Sum256([]byte(s))

		return "sha256:" + hex.EncodeToString(sum[:])
	}

	return map[string]string{"server": h(server), "root": h(root)}
}
