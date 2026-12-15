// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

// siteDiskStore keeps the site disk warnings (ADR-0098).
type siteDiskStore interface {
	SiteDiskWarnings(ctx context.Context) (agentapi.SiteDiskWarnings, error)
	SetSiteDiskWarnings(ctx context.Context, w agentapi.SiteDiskWarnings) error
	AuditChange(ctx context.Context, userID *int64, action, target string, detail map[string]string, diff store.Diff) error
}

// siteDiskJSON is the setting as the API shows it. Defaults are today's
// thresholds, so the panel can offer a reset.
type siteDiskJSON struct {
	Enabled  bool                      `json:"enabled"`
	Warning  int                       `json:"warning"`  // percent of a site's limit
	Critical int                       `json:"critical"` // percent of a site's limit
	Mail     int                       `json:"mail"`     // percent from which an email goes out
	Defaults agentapi.SiteDiskWarnings `json:"defaults"`
}

type siteDiskRequest struct {
	Enabled  *bool `json:"enabled"`
	Warning  *int  `json:"warning"`
	Critical *int  `json:"critical"`
	Mail     *int  `json:"mail"`
}

func toSiteDiskJSON(w agentapi.SiteDiskWarnings) siteDiskJSON {
	return siteDiskJSON{Enabled: w.Enabled, Warning: w.Warning, Critical: w.Critical, Mail: w.Mail, Defaults: agentapi.DefaultSiteDiskWarnings()}
}

func siteDiskMap(w agentapi.SiteDiskWarnings) map[string]string {
	return map[string]string{
		"enabled": strconv.FormatBool(w.Enabled), "warning": strconv.Itoa(w.Warning),
		"critical": strconv.Itoa(w.Critical), "mail": strconv.Itoa(w.Mail),
	}
}

// registerSiteDiskWarnings adds GET and PUT /api/v1/settings/site-disk-warnings
// (ADR-0098): when the disk space, files and databases of sites warn and
// are emailed, or that they do not at all. Admins only.
func registerSiteDiskWarnings(mux *routeMux, a authn, st siteDiskStore, log *slog.Logger) {
	mux.Op("GET /api/v1/settings/site-disk-warnings", openapi.Operation{
		ID: "getSiteDiskWarnings", Tag: "settings", Summary: "When site disk warnings appear and are emailed", Out: siteDiskJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.SettingsRead); !ok {
			return
		}

		cur, err := st.SiteDiskWarnings(r.Context())
		if err != nil {
			log.ErrorContext(r.Context(), "read site disk warnings", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		writeJSON(w, http.StatusOK, toSiteDiskJSON(cur))
	})

	mux.Op("PUT /api/v1/settings/site-disk-warnings", openapi.Operation{
		// All four fields are required; percents are whole numbers from 1
		// to 100 of a site's limit, warning at or below critical. Off, no
		// site disk or database warning appears or is emailed; the limits
		// stay enforced.
		ID: "setSiteDiskWarnings", Tag: "settings", Summary: "Set or turn off the site disk warnings",
		In: siteDiskRequest{}, Out: siteDiskJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.SettingsWrite)
		if !ok {
			return
		}

		uid := u.ID

		var in siteDiskRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Enabled == nil || in.Warning == nil || in.Critical == nil || in.Mail == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "enabled, warning, critical and mail are required")

			return
		}

		next := agentapi.SiteDiskWarnings{Enabled: *in.Enabled, Warning: *in.Warning, Critical: *in.Critical, Mail: *in.Mail}
		if err := next.Validate(); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "percents must be whole numbers from 1 to 100, warning at or below critical")

			return
		}

		was, err := st.SiteDiskWarnings(r.Context())
		if err != nil {
			log.ErrorContext(r.Context(), "read site disk warnings", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		if err := st.SetSiteDiskWarnings(r.Context(), next); err != nil {
			log.ErrorContext(r.Context(), "store site disk warnings", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		detail := siteDiskMap(next)
		detail["ip"] = clientIP(r)
		_ = st.AuditChange(r.Context(), &uid, "settings.site_disk_warnings", "", detail, store.DiffOf(siteDiskMap(was), siteDiskMap(next)))

		writeJSON(w, http.StatusOK, toSiteDiskJSON(next))
	})
}
