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

// SitePHPRequestsReader reads the request log of a site's PHP pool (agent
// op sites.php.requests, ADR-0096).
type SitePHPRequestsReader interface {
	SitePHPRequests(ctx context.Context, site string, windowSeconds int64) (agentapi.PHPRequestsResponse, error)
}

// SitePHPRequests implements SitePHPRequestsReader.
func (a RPCServerAgent) SitePHPRequests(ctx context.Context, site string, windowSeconds int64) (agentapi.PHPRequestsResponse, error) {
	return agentapi.SitePHPRequests.Call(ctx, a.C, agentapi.PHPRequestsRequest{Site: site, WindowSeconds: windowSeconds})
}

type sitePHPRequestsJSON struct {
	agentapi.PHPRequestsResponse

	Site string `json:"site"`
	// MemoryLimit is the site's memory_limit from the panel (ADR-0049) in
	// bytes. A .user.ini of the site may set another one.
	MemoryLimit uint64 `json:"memoryLimit"`
}

// phpRequestWindows maps the window parameter to seconds.
var phpRequestWindows = map[string]int64{"1h": 3600, "24h": 86400}

// sitePHPMemoryLimit returns the memory_limit the panel sets for a site,
// and false for a site that is not in the store.
type sitePHPMemoryLimit func(ctx context.Context, name string) (limit uint64, ok bool, err error)

// hostingSitePHPMemoryLimit is sitePHPMemoryLimit over the hosting service.
func hostingSitePHPMemoryLimit(svc *hosting.Service) sitePHPMemoryLimit {
	return func(ctx context.Context, name string) (uint64, bool, error) {
		ps, err := svc.PHPSettings(ctx, name)
		if errors.Is(err, hosting.ErrNotFound) {
			return 0, false, nil
		}

		if err != nil {
			return 0, false, err
		}

		return ps.Settings.Effective().MemoryLimit, true, nil
	}
}

// registerSitePHPRequests adds the route that lists the PHP requests of a
// site with the most memory: for everyone who may see the site's usage.
func registerSitePHPRequests(mux *routeMux, a authn, rd SitePHPRequestsReader, limitOf sitePHPMemoryLimit, log *slog.Logger) {
	mux.Op("GET /api/v1/sites/{name}/php-requests", openapi.Operation{
		ID: "getSitePHPRequests", Tag: "sites",
		Summary: "The PHP requests of a site with the highest peak memory in the last hour or day",
		Query:   []openapi.Param{{Name: "window", Description: "1h (default) or 24h"}},
		Out:     sitePHPRequestsJSON{},
	}, a.allow("sites.usage:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		site := r.PathValue("name")

		window := r.URL.Query().Get("window")
		if window == "" {
			window = "1h"
		}

		secs, known := phpRequestWindows[window]
		if !known {
			writeError(w, http.StatusBadRequest, "invalid", "window must be 1h or 24h")

			return
		}

		limit, ok, err := limitOf(r.Context(), site)
		if err != nil {
			log.ErrorContext(r.Context(), "php requests: look up site", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		if !ok {
			writeError(w, http.StatusNotFound, "not_found", "no such site")

			return
		}

		res, err := rd.SitePHPRequests(r.Context(), site, secs)

		var ae *agentrpc.Error

		switch {
		case errors.As(err, &ae) && ae.Code == agentrpc.CodeNotFound:
			writeError(w, http.StatusNotFound, "not_found", "the site has no account on the server yet")

			return
		case err != nil:
			log.ErrorContext(r.Context(), "php requests", "site", site, "err", err)
			writeError(w, http.StatusServiceUnavailable, "php_requests_unavailable", "the PHP requests could not be read, try again")

			return
		}

		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, sitePHPRequestsJSON{PHPRequestsResponse: res, Site: site, MemoryLimit: limit})
	}))
}
