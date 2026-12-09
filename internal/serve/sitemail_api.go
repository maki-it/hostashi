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
	// Domains are the domains the site sends from: its own and the
	// verified sender domains; the choices of the sender's domain.
	Domains []string `json:"domains"`
	// SenderDomains are further domains the site may send from once
	// their DKIM record is found.
	SenderDomains []senderDomainJSON `json:"senderDomains"`
	SentHour      int                `json:"sentHour"`
	SentDay       int                `json:"sentDay"`
	// Records are the DKIM records of the sender's domain to publish.
	Records   []sitemail.Record  `json:"records"`
	Engine    siteMailEngineJSON `json:"engine"`
	UpdatedAt *time.Time         `json:"updatedAt,omitempty"`
}

// senderDomainJSON is a further sender domain of a site.
type senderDomainJSON struct {
	Domain string `json:"domain"`
	// Verified: its DKIM record was found, the site may send from it.
	Verified   bool       `json:"verified"`
	VerifiedAt *time.Time `json:"verifiedAt,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	// Record is the DKIM record to publish in the domain's DNS.
	Record sitemail.Record `json:"record"`
}

// senderDomainInJSON adds a sender domain.
type senderDomainInJSON struct {
	Domain string `json:"domain"`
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

	out.SenderDomains = make([]senderDomainJSON, 0, len(v.SenderDomains))
	for _, d := range v.SenderDomains {
		j := senderDomainJSON{Domain: d.Domain, Verified: !d.VerifiedAt.IsZero(), CreatedAt: d.CreatedAt, Record: d.Record}
		if j.Verified {
			t := d.VerifiedAt
			j.VerifiedAt = &t
		}

		out.SenderDomains = append(out.SenderDomains, j)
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

	if errors.Is(err, hosting.ErrNoSenderDomain) {
		writeError(w, http.StatusNotFound, "not_found", "no such sender domain")

		return
	}

	siteFail(log, w, err, what)
}

const maxMailLogPage = 200

func registerSiteMail(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/sites/{name}/mail", openapi.Operation{
		ID: "getSiteMail", Tag: "php", Summary: "A site's email from PHP's mail()", Out: siteMailJSON{},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		v, err := svc.SiteMail(r.Context(), r.PathValue("name"))
		if err != nil {
			siteMailFail(log, w, err, "read site mail")

			return
		}

		writeJSON(w, http.StatusOK, toSiteMailJSON(v))
	}))

	mux.Op("PATCH /api/v1/sites/{name}/mail", openapi.Operation{
		ID: "setSiteMail", Tag: "php", Summary: "Turn a site's email on or off, or change its sender or limits", In: siteMailInJSON{}, Out: siteMailJSON{},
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
		ID: "checkSiteMailDNS", Tag: "php", Summary: "Check the DKIM, SPF and DMARC records of a domain a site sends from", Out: siteMailDNSJSON{},
		Query: []openapi.Param{
			{Name: "domain", Description: "a domain of the site or one of its sender domains; default the sender's domain"},
		},
	}, a.allow("sites:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		domain, checks, err := svc.SiteMailDNS(r.Context(), r.PathValue("name"), r.URL.Query().Get("domain"))
		if err != nil {
			siteMailFail(log, w, err, "check site mail dns")

			return
		}

		writeJSON(w, http.StatusOK, siteMailDNSJSON{Domain: domain, Records: checks})
	}))

	mux.Op("POST /api/v1/sites/{name}/mail/domains", openapi.Operation{
		ID: "addSiteMailDomain", Tag: "php", Summary: "Add a further sender domain to a site; usable once its DKIM record is verified",
		In: senderDomainInJSON{}, Out: siteMailJSON{},
	}, a.allow("sites.php:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in senderDomainInJSON
		if !decodeJSON(w, r, &in) {
			return
		}

		v, err := svc.AddSenderDomain(r.Context(), p.User.ID, r.PathValue("name"), in.Domain)
		if err != nil {
			siteMailFail(log, w, err, "add sender domain")

			return
		}

		writeJSON(w, http.StatusOK, toSiteMailJSON(v))
	}))

	mux.Op("POST /api/v1/sites/{name}/mail/domains/{domain}/verify", openapi.Operation{
		ID: "verifySiteMailDomain", Tag: "php", Summary: "Look up a sender domain's DKIM record and make the domain usable when it matches",
		Out: siteMailJSON{},
	}, a.allow("sites.php:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		v, err := svc.VerifySenderDomain(r.Context(), p.User.ID, r.PathValue("name"), r.PathValue("domain"))
		if err != nil {
			siteMailFail(log, w, err, "verify sender domain")

			return
		}

		writeJSON(w, http.StatusOK, toSiteMailJSON(v))
	}))

	mux.Op("DELETE /api/v1/sites/{name}/mail/domains/{domain}", openapi.Operation{
		ID: "removeSiteMailDomain", Tag: "php", Summary: "Remove a further sender domain and its DKIM key", Out: siteMailJSON{},
	}, a.allow("sites.php:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		v, err := svc.RemoveSenderDomain(r.Context(), p.User.ID, r.PathValue("name"), r.PathValue("domain"))
		if err != nil {
			siteMailFail(log, w, err, "remove sender domain")

			return
		}

		writeJSON(w, http.StatusOK, toSiteMailJSON(v))
	}))

	mux.Op("GET /api/v1/sites/{name}/mail/log", openapi.Operation{
		ID: "listSiteMailLog", Tag: "php", Summary: "The messages a site sent or that were refused, newest first, kept 14 days", Out: []siteMailLogJSON{},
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
