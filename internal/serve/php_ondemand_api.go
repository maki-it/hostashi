// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

// phpOnDemandJSON is the server's switch for PHP pools (ADR-0085).
type phpOnDemandJSON struct {
	// OnDemand starts each site's PHP on its first request and stops it
	// after 15 minutes without requests.
	OnDemand bool `json:"onDemand"`
}

// phpOnDemandTimeout bounds the switch: every PHP pool of the server
// changes [E: well under a second per pool].
const phpOnDemandTimeout = 15 * time.Minute

type phpOnDemandRequest struct {
	OnDemand *bool `json:"onDemand"`
}

// registerPHPOnDemand adds the server's switch, admins only in the
// browser like the other server settings, and the mode per site.
func registerPHPOnDemand(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/settings/php-on-demand", openapi.Operation{
		ID: "getPHPOnDemand", Tag: "settings", Summary: "Whether PHP starts on demand and stops when idle", Out: phpOnDemandJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.SettingsRead); !ok {
			return
		}

		on, err := svc.PHPOnDemand(r.Context())
		if err != nil {
			log.ErrorContext(r.Context(), "read the php on demand setting", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		writeJSON(w, http.StatusOK, phpOnDemandJSON{OnDemand: on})
	})

	mux.Op("PUT /api/v1/settings/php-on-demand", openapi.Operation{
		ID: "setPHPOnDemand", Tag: "settings", Summary: "Start PHP on demand and stop it when idle, or keep it running", In: phpOnDemandRequest{}, Out: phpOnDemandJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.SettingsWrite)
		if !ok {
			return
		}

		var in phpOnDemandRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.OnDemand == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `"onDemand" is required`)

			return
		}

		// Every PHP pool changes and the agent switches them one by one.
		ctx, cancel := context.WithTimeout(r.Context(), phpOnDemandTimeout)
		defer cancel()

		on, err := svc.SetPHPOnDemand(ctx, u.ID, *in.OnDemand)
		if err != nil {
			siteFail(log, w, err, "set php on demand")

			return
		}

		writeJSON(w, http.StatusOK, phpOnDemandJSON{OnDemand: on})
	})

	mux.Op("GET /api/v1/sites/{name}/php-mode", openapi.Operation{
		ID: "getSitePHPMode", Tag: "sites", Summary: "How the site's PHP runs, with the server's setting it may follow", Out: phpModeJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		site, err := svc.Get(r.Context(), r.PathValue("name"))
		if err != nil {
			siteFail(log, w, err, "read php mode")

			return
		}

		on, err := svc.PHPOnDemand(r.Context())
		if err != nil {
			log.ErrorContext(r.Context(), "read the php on demand setting", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		writeJSON(w, http.StatusOK, phpModeJSON{
			Mode: site.PHPMode, ServerOnDemand: on,
			OnDemand: site.PHPMode == store.PHPModeOnDemand || site.PHPMode == store.PHPModeServer && on,
		})
	}))

	mux.Op("PUT /api/v1/sites/{name}/php-mode", openapi.Operation{
		ID: "setSitePHPMode", Tag: "sites", Summary: "Set whether the site's PHP follows the server, starts on demand or keeps running", In: phpModeRequest{}, Out: siteJSON{},
	}, a.allow("sites.php.mode:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in phpModeRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Mode == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `"mode" is required`)

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		s, err := svc.SetPHPMode(ctx, p.User.ID, r.PathValue("name"), *in.Mode)
		if err != nil {
			siteFail(log, w, err, "set php mode")

			return
		}

		writeJSON(w, http.StatusOK, toSiteJSON(svc, s))
	}))
}

// phpModeJSON is how a site's PHP runs (ADR-0085).
type phpModeJSON struct {
	// Mode is the site's choice: "" follows the server, "on_demand" or
	// "always" override it.
	Mode string `json:"mode"`
	// ServerOnDemand is the server's setting, which Mode "" follows.
	ServerOnDemand bool `json:"serverOnDemand"`
	// OnDemand is what applies: PHP starts on demand and stops when idle.
	OnDemand bool `json:"onDemand"`
}

// phpModeRequest sets how a site's PHP runs (ADR-0085): "" follows the
// server's setting, "on_demand" or "always" override it.
type phpModeRequest struct {
	Mode *string `json:"mode"`
}
