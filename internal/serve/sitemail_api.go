// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/sitemail"
	"github.com/maki-it/hostashi/internal/store"
)

// siteMailEngineJSON is the state of Postfix on the server.
type siteMailEngineJSON struct {
	// State is off, installing, removing, on or failed; empty when the
	// agent did not answer.
	State    string `json:"state"`
	Firewall bool   `json:"firewall"`
	Running  bool   `json:"running"`
	Error    string `json:"error,omitempty"`
}

// siteMailJSON is a site's email (ADR-0097).
type siteMailJSON struct {
	Enabled bool   `json:"enabled"`
	Paused  bool   `json:"paused"`
	Sender  string `json:"sender"`
	PerHour int    `json:"perHour"`
	PerDay  int    `json:"perDay"`
	// Domains are the site's domains, the choices of the sender's domain.
	Domains  []string `json:"domains"`
	SentHour int      `json:"sentHour"`
	SentDay  int      `json:"sentDay"`
	// Records are the DKIM records of the sender's domain to publish.
	Records   []sitemail.Record  `json:"records"`
	Engine    siteMailEngineJSON `json:"engine"`
	UpdatedAt *time.Time         `json:"updatedAt,omitempty"`
}

// siteMailInJSON changes a site's email; a field left out stays. paused,
// perHour and perDay are for admins only.
type siteMailInJSON struct {
	Enabled *bool   `json:"enabled,omitempty"`
	Sender  *string `json:"sender,omitempty"`
	Paused  *bool   `json:"paused,omitempty"`
	PerHour *int    `json:"perHour,omitempty"`
	PerDay  *int    `json:"perDay,omitempty"`
}

// siteMailDNSJSON is the DNS check of a site's sender domain. Missing or
// wrong records only warn (ADR-0097 point 8).
type siteMailDNSJSON struct {
	Domain  string              `json:"domain"`
	Records []sitemail.DNSCheck `json:"records"`
}

// siteMailLogJSON is one message a site handed over.
type siteMailLogJSON struct {
	ID         int64     `json:"id"`
	At         time.Time `json:"at"`
	Sender     string    `json:"sender"`
	Recipients string    `json:"recipients"`
	Count      int       `json:"count"`
	Size       int       `json:"size"`
	MessageID  string    `json:"messageId"`
	// Result is sent, refused, limited or failed.
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
}

func toSiteMailJSON(v hosting.SiteMailView) siteMailJSON {
	out := siteMailJSON{
		Enabled: v.Settings.Enabled, Paused: v.Settings.Paused, Sender: v.Settings.Sender,
		PerHour: v.Settings.PerHour, PerDay: v.Settings.PerDay, Domains: v.Domains,
		SentHour: v.SentHour, SentDay: v.SentDay, Records: v.Records,
		Engine: siteMailEngineJSON{State: v.Engine.State, Firewall: v.Engine.Firewall, Running: v.Engine.Running, Error: v.Engine.Error},
	}

	if out.Records == nil {
		out.Records = []sitemail.Record{}
	}

	if out.Domains == nil {
		out.Domains = []string{}
	}

	if !v.Settings.UpdatedAt.IsZero() {
		t := v.Settings.UpdatedAt
		out.UpdatedAt = &t
	}

	return out
}

func siteMailFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	if errors.Is(err, hosting.ErrNoSiteMail) {
		writeError(w, http.StatusConflict, "mail_unavailable", "email from sites is not available on this panel")

		return
	}

	siteFail(log, w, err, what)
}

const maxMailLogPage = 200

func registerSiteMail(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/sites/{name}/mail", openapi.Operation{
		ID: "getSiteMail", Tag: "mail", Summary: "A site's email from PHP's mail()", Out: siteMailJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		v, err := svc.SiteMail(r.Context(), r.PathValue("name"))
		if err != nil {
			siteMailFail(log, w, err, "read site mail")

			return
		}

		writeJSON(w, http.StatusOK, toSiteMailJSON(v))
	}))

	mux.Op("PATCH /api/v1/sites/{name}/mail", openapi.Operation{
		ID: "setSiteMail", Tag: "mail", Summary: "Turn a site's email on or off, or change its sender or limits", In: siteMailInJSON{}, Out: siteMailJSON{},
	}, a.allow("sites.php:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in siteMailInJSON
		if !decodeJSON(w, r, &in) {
			return
		}

		if (in.Paused != nil || in.PerHour != nil || in.PerDay != nil) && authz.Role(p.User.Role) != authz.RoleAdmin {
			writeError(w, http.StatusForbidden, "forbidden", "only an admin pauses a site's email or changes its limits")

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		v, err := svc.SetSiteMail(ctx, p.User.ID, r.PathValue("name"), hosting.SiteMailChange{
			Enabled: in.Enabled, Sender: in.Sender, Paused: in.Paused, PerHour: in.PerHour, PerDay: in.PerDay,
		})
		if err != nil {
			siteMailFail(log, w, err, "set site mail")

			return
		}

		writeJSON(w, http.StatusOK, toSiteMailJSON(v))
	}))

	mux.Op("GET /api/v1/sites/{name}/mail/dns", openapi.Operation{
		ID: "checkSiteMailDNS", Tag: "mail", Summary: "Check the DKIM, SPF and DMARC records of a site's sender domain", Out: siteMailDNSJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		domain, checks, err := svc.SiteMailDNS(r.Context(), r.PathValue("name"))
		if err != nil {
			siteMailFail(log, w, err, "check site mail dns")

			return
		}

		writeJSON(w, http.StatusOK, siteMailDNSJSON{Domain: domain, Records: checks})
	}))

	mux.Op("GET /api/v1/sites/{name}/mail/log", openapi.Operation{
		ID: "listSiteMailLog", Tag: "mail", Summary: "The messages a site sent or that were refused, newest first, kept 14 days", Out: []siteMailLogJSON{},
		Query: []openapi.Param{
			{Name: "before", Description: "only entries with a smaller id, for the next page"},
			{Name: "limit", Description: "at most this many entries, 1 to 200 (default 50)"},
		},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)

		limit := 50

		if v := r.URL.Query().Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > maxMailLogPage {
				writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "limit must be 1 to 200")

				return
			}

			limit = n
		}

		entries, err := svc.SiteMailLog(r.Context(), r.PathValue("name"), before, limit)
		if err != nil {
			siteMailFail(log, w, err, "read site mail log")

			return
		}

		out := make([]siteMailLogJSON, 0, len(entries))
		for _, e := range entries {
			out = append(out, toSiteMailLogJSON(e))
		}

		writeJSON(w, http.StatusOK, out)
	}))
}

func toSiteMailLogJSON(e store.MailLogEntry) siteMailLogJSON {
	return siteMailLogJSON{
		ID: e.ID, At: e.At, Sender: e.Sender, Recipients: e.Recipients, Count: e.Count, Size: e.Size,
		MessageID: e.MessageID, Result: e.Result, Reason: e.Reason,
	}
}
