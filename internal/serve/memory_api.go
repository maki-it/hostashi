// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
)

// SiteMemoryReader splits one site's memory right now (agent op
// sites.memory).
type SiteMemoryReader interface {
	SiteMemory(ctx context.Context, site string) (agentapi.SiteMemoryResponse, error)
}

// SiteMemory implements SiteMemoryReader.
func (a RPCServerAgent) SiteMemory(ctx context.Context, site string) (agentapi.SiteMemoryResponse, error) {
	return agentapi.SiteMemory.Call(ctx, a.C, agentapi.SiteMemoryRequest{Site: site})
}

type siteMemoryJSON struct {
	agentapi.SiteMemoryResponse

	Site  string `json:"site"`
	Limit int64  `json:"limit"` // the site's memory limit in bytes, 0 for none
}

// siteMemoryLimit returns a site's memory limit (0: none), and false for a
// site that is not in the store.
type siteMemoryLimit func(ctx context.Context, name string) (limit int64, ok bool, err error)

// hostingSiteMemoryLimit is siteMemoryLimit over the hosting service.
func hostingSiteMemoryLimit(svc *hosting.Service) siteMemoryLimit {
	return func(ctx context.Context, name string) (int64, bool, error) {
		l, err := svc.SiteLimits(ctx, name)
		if errors.Is(err, hosting.ErrNotFound) {
			return 0, false, nil
		}

		if err != nil {
			return 0, false, err
		}

		return l.Limits.MemoryBytes, true, nil
	}
}

// registerSiteMemory adds the route that splits a site's memory right now:
// for everyone who may see the site's usage.
func registerSiteMemory(mux *routeMux, a authn, mem SiteMemoryReader, limitOf siteMemoryLimit, log *slog.Logger) {
	mux.Op("GET /api/v1/sites/{name}/memory", openapi.Operation{
		ID: "getSiteMemory", Tag: "sites", Summary: "What a site's memory is made of right now, by part, service and process", Out: siteMemoryJSON{},
	}, a.allow("sites.usage:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		site := r.PathValue("name")

		limit, ok, err := limitOf(r.Context(), site)
		if err != nil {
			log.ErrorContext(r.Context(), "site memory: look up site", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		if !ok {
			writeError(w, http.StatusNotFound, "not_found", "no such site")

			return
		}

		res, err := mem.SiteMemory(r.Context(), site)

		var ae *agentrpc.Error

		switch {
		case errors.As(err, &ae) && ae.Code == agentrpc.CodeNotFound:
			writeError(w, http.StatusNotFound, "not_found", "the site has no account on the server yet")

			return
		case err != nil:
			log.ErrorContext(r.Context(), "site memory", "site", site, "err", err)
			writeError(w, http.StatusServiceUnavailable, "memory_unavailable", "the memory could not be read, try again")

			return
		}

		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, siteMemoryJSON{SiteMemoryResponse: res, Site: site, Limit: limit})
	}))
}
