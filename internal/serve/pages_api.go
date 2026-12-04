// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/statuspage"
	"github.com/maki-it/hostashi/internal/store"
)

type pageFileJSON struct {
	Path string `json:"path"`
	Size int    `json:"size"`
}

type pageJSON struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Kind      string         `json:"kind"`
	Builtin   bool           `json:"builtin"`
	Default   bool           `json:"default"` // preselected for its kind; an empty page in a request means this one
	SHA256    string         `json:"sha256"`
	Files     []pageFileJSON `json:"files"`
	Sites     []string       `json:"sites"`  // sites that name the page
	Parked    []string       `json:"parked"` // parked domains that show it
	CreatedAt *time.Time     `json:"createdAt"`
	UpdatedAt *time.Time     `json:"updatedAt"`
}

type pageListJSON struct {
	Pages []pageJSON `json:"pages"`
}

// pageFormRequest is the multipart form of a page upload (pageForm).
type pageFormRequest struct {
	Name string       `json:"name"`
	Kind string       `json:"kind"` // on update: only for a page nothing uses
	File openapi.File `json:"file"`
}

type parkedListJSON struct {
	ParkedDomains []parkedJSON `json:"parkedDomains"`
}

type maintenanceRequest struct {
	Enabled  *bool    `json:"enabled"`
	Page     string   `json:"page"` // empty: the default maintenance page
	AllowIPs []string `json:"allowIps"`
}

type parkRequest struct {
	Page string `json:"page"` // empty: the default parking page
	TLS  *bool  `json:"tls"`
}

func toPageJSON(p hosting.Page) pageJSON {
	files := make([]pageFileJSON, 0, len(p.Files))
	for _, f := range p.Files {
		files = append(files, pageFileJSON{Path: f.Path, Size: f.Size})
	}

	sites := p.Sites
	if sites == nil {
		sites = []string{}
	}

	parked := p.Parked
	if parked == nil {
		parked = []string{}
	}

	return pageJSON{
		Parked: parked,
		ID:     p.ID, Name: p.Name, Kind: p.Kind, Builtin: p.Builtin, Default: p.Default, SHA256: p.Digest, Files: files, Sites: sites,
		CreatedAt: timeOrNil(p.CreatedAt), UpdatedAt: timeOrNil(p.UpdatedAt),
	}
}

type maintenanceJSON struct {
	Enabled  bool     `json:"enabled"`
	Page     string   `json:"page"`
	AllowIPs []string `json:"allowIps"`
}

func toMaintenanceJSON(s store.Site) maintenanceJSON {
	allow := s.MaintenanceAllow
	if allow == nil {
		allow = []string{}
	}

	return maintenanceJSON{Enabled: s.Maintenance, Page: hosting.MaintenancePageID(s), AllowIPs: allow}
}

func pageFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, hosting.ErrPageNotFound):
		writeError(w, http.StatusNotFound, "page_not_found", "no such page")
	case errors.Is(err, hosting.ErrPageBuiltin):
		writeError(w, http.StatusConflict, "page_builtin", "built-in pages cannot be changed or deleted")
	case errors.Is(err, hosting.ErrPageInUse):
		writeError(w, http.StatusConflict, "page_in_use", "a site or parked domain uses this page, choose another page there first")
	case errors.Is(err, hosting.ErrParkedNotFound):
		writeError(w, http.StatusNotFound, "parked_not_found", "the domain is not parked")
	default:
		siteFail(log, w, err, what)
	}
}

// maxPageForm is the largest multipart body: the file plus the small fields.
const maxPageForm = statuspage.MaxUploadBytes + 64<<10

// pageForm reads a multipart/form-data body with the fields name, kind and
// file. The file stays in memory; nothing is written to disk.
func pageForm(w http.ResponseWriter, r *http.Request) (name, kind string, upload *hosting.PageUpload, ok bool) {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/form-data" {
		writeError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "send multipart/form-data with the fields name, kind and file")

		return "", "", nil, false
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxPageForm)

	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid multipart body")

		return "", "", nil, false
	}

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return name, kind, upload, true
		}

		if err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the upload is larger than 2 MiB or not valid multipart")

			return "", "", nil, false
		}

		data, err := readPart(part)
		if err != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "the upload is larger than 2 MiB")

			return "", "", nil, false
		}

		switch part.FormName() {
		case "name":
			name = string(data)
		case "kind":
			kind = string(data)
		case "file":
			upload = &hosting.PageUpload{Filename: part.FileName(), Data: data}
		}
	}
}

func readPart(p *multipart.Part) ([]byte, error) {
	defer p.Close()

	b, err := io.ReadAll(io.LimitReader(p, statuspage.MaxUploadBytes+1))
	if err != nil {
		return nil, err
	}

	if len(b) > statuspage.MaxUploadBytes {
		return nil, errors.New("part too large")
	}

	return b, nil
}

// pageUsers returns a filter for the sites and parked domains a page lists:
// only those the principal reaches, so a page does not name other
// accounts' sites or parked domains (ADR-0088 addendum 1).
func (a authn) pageUsers(r *http.Request, p auth.Principal, svc *hosting.Service) (func(pageJSON) pageJSON, error) {
	sees, err := a.siteFilter(r, p)
	if err != nil {
		return nil, err
	}

	var parked func(string) bool

	switch owner := parkOwner(p); {
	case p.SiteLimited():
		// Parked domains belong to no site.
		parked = func(string) bool { return false }
	case owner != 0:
		own, err := svc.ParkedDomainsOf(r.Context(), owner)
		if err != nil {
			return nil, err
		}

		mine := make(map[string]bool, len(own))
		for _, x := range own {
			mine[x.Domain] = true
		}

		parked = func(d string) bool { return mine[d] }
	}

	if sees == nil && parked == nil {
		return func(j pageJSON) pageJSON { return j }, nil
	}

	keep := func(in []string, ok func(string) bool) []string {
		if ok == nil {
			return in
		}

		out := []string{}

		for _, x := range in {
			if ok(x) {
				out = append(out, x)
			}
		}

		return out
	}

	return func(j pageJSON) pageJSON {
		j.Sites, j.Parked = keep(j.Sites, sees), keep(j.Parked, parked)

		return j
	}, nil
}

// registerPages adds the routes of the maintenance and parking pages and
// of a site's maintenance (ADR-0027).
func registerPages(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/status-pages", openapi.Operation{
		ID: "listStatusPages", Tag: "pages", Summary: "List the maintenance and parking pages", Out: pageListJSON{},
	}, a.allow("pages:read", func(w http.ResponseWriter, r *http.Request, pr auth.Principal) {
		pages, err := svc.Pages(r.Context())
		if err != nil {
			pageFail(log, w, err, "list pages")

			return
		}

		only, err := a.pageUsers(r, pr, svc)
		if err != nil {
			a.fail(w, err, "list pages")

			return
		}

		out := make([]pageJSON, 0, len(pages))
		for _, p := range pages {
			out = append(out, only(toPageJSON(p)))
		}

		writeJSON(w, http.StatusOK, pageListJSON{Pages: out})
	}))

	mux.Op("GET /api/v1/status-pages/{id}", openapi.Operation{
		ID: "getStatusPage", Tag: "pages", Summary: "Get a maintenance or parking page", Out: pageJSON{},
	}, a.allow("pages:read", func(w http.ResponseWriter, r *http.Request, pr auth.Principal) {
		p, err := svc.Page(r.Context(), r.PathValue("id"))
		if err != nil {
			pageFail(log, w, err, "get page")

			return
		}

		only, err := a.pageUsers(r, pr, svc)
		if err != nil {
			a.fail(w, err, "get page")

			return
		}

		writeJSON(w, http.StatusOK, only(toPageJSON(p)))
	}))

	mux.Op("POST /api/v1/status-pages", openapi.Operation{
		ID: "createStatusPage", Tag: "pages", Summary: "Upload a new maintenance or parking page", In: pageFormRequest{}, InContentType: "multipart/form-data", Out: pageJSON{}, Status: http.StatusCreated,
	}, a.allow("pages:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		name, kind, upload, ok := pageForm(w, r)
		if !ok {
			return
		}

		if upload == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `"file" is required: an .html or .zip file`)

			return
		}

		page, err := svc.CreatePage(r.Context(), p.User.ID, name, kind, *upload)
		if err != nil {
			pageFail(log, w, err, "create page")

			return
		}

		writeJSON(w, http.StatusCreated, toPageJSON(page))
	}))

	// Renames a page (field name), changes its kind (field kind, only while
	// no site or parked domain uses it) and/or replaces its files (field
	// file).
	mux.Op("PUT /api/v1/status-pages/{id}", openapi.Operation{
		ID: "updateStatusPage", Tag: "pages", Summary: "Rename a page, change its kind or replace its file", In: pageFormRequest{}, InContentType: "multipart/form-data", Out: pageJSON{},
	}, a.allow("pages:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		name, kind, upload, ok := pageForm(w, r)
		if !ok {
			return
		}

		if name == "" && kind == "" && upload == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `send "name", "kind", "file" or several`)

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		page, err := svc.UpdatePage(ctx, p.User.ID, r.PathValue("id"), name, kind, upload)
		if err != nil {
			pageFail(log, w, err, "update page")

			return
		}

		writeJSON(w, http.StatusOK, toPageJSON(page))
	}))

	mux.Op("DELETE /api/v1/status-pages/{id}", openapi.Operation{
		ID: "deleteStatusPage", Tag: "pages", Summary: "Delete an unused page",
	}, a.allow("pages:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		if err := svc.DeletePage(ctx, p.User.ID, r.PathValue("id")); err != nil {
			pageFail(log, w, err, "delete page")

			return
		}

		w.WriteHeader(http.StatusNoContent)
	}))

	// Makes the page the default of its kind; a built-in page drops the own
	// default. Sites and parked domains keep the page they show.
	mux.Op("PUT /api/v1/status-pages/{id}/default", openapi.Operation{
		ID: "setDefaultStatusPage", Tag: "pages", Summary: "Make a page the default maintenance or parking page", Out: pageJSON{},
	}, a.allow("pages:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		page, err := svc.SetDefaultPage(r.Context(), p.User.ID, r.PathValue("id"))
		if err != nil {
			pageFail(log, w, err, "set default page")

			return
		}

		writeJSON(w, http.StatusOK, toPageJSON(page))
	}))

	mux.Op("PUT /api/v1/sites/{name}/maintenance", openapi.Operation{
		ID: "setSiteMaintenance", Tag: "sites", Summary: "Turn the site's maintenance page on or off", In: maintenanceRequest{}, Out: siteJSON{},
	}, a.allow("sites.maintenance:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in maintenanceRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Enabled == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `"enabled" is required`)

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		s, err := svc.SetMaintenance(ctx, p.User.ID, r.PathValue("name"), hosting.Maintenance{Enabled: *in.Enabled, Page: in.Page, AllowIPs: in.AllowIPs})
		if err != nil {
			pageFail(log, w, err, "set maintenance")

			return
		}

		writeJSON(w, http.StatusOK, toSiteJSON(svc, s))
	}))
}

type parkedJSON struct {
	Domain string  `json:"domain"`
	Page   string  `json:"page"`
	TLS    parkTLS `json:"tls"`
	// Mine: the domain belongs to the requesting agency (ADR-0088
	// addendum 1); false for server-wide ones.
	Mine bool `json:"mine"`
	// Owner is the account name of the agency the domain belongs to, ""
	// for the server; filled for admins only, who assign it.
	Owner     string    `json:"owner,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type parkedOwnerRequest struct {
	// Owner is the id of an agency account, 0 for the server.
	Owner *int64 `json:"owner"`
}

type parkTLS struct {
	Enabled  bool       `json:"enabled"`
	Active   bool       `json:"active"`
	NotAfter *time.Time `json:"notAfter"`
	Error    string     `json:"error,omitempty"`
	FailedAt *time.Time `json:"failedAt,omitempty"`
	// As for sites (ADR-0039).
	Source       string     `json:"source"`
	CertSource   string     `json:"certSource"`
	Trusted      bool       `json:"trusted"`
	RenewAt      *time.Time `json:"renewAt,omitempty"`
	RenewPending bool       `json:"renewPending"`
}

// parkOwner is the owner an account parks for and acts on (ADR-0088
// addendum 1): 0 for admins and managers, who reach every parked domain,
// the account itself for an agency.
func parkOwner(p auth.Principal) int64 {
	if authz.SeesAllSites(authz.Role(p.User.Role)) {
		return 0
	}

	return p.User.ID
}

// allowParked is allow for a route of one parked domain: an agency reaches
// only its own, any other answers 404 like a missing one.
func (a authn) allowParked(action authz.Action, svc *hosting.Service, log *slog.Logger, h func(http.ResponseWriter, *http.Request, auth.Principal)) http.HandlerFunc {
	return a.allow(action, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if owner := parkOwner(p); owner != 0 {
			x, err := svc.ParkedDomain(r.Context(), r.PathValue("domain"))
			if err == nil && x.Owner != owner {
				err = hosting.ErrParkedNotFound
			}

			if err != nil {
				pageFail(log, w, err, "find parked domain")

				return
			}
		}

		h(w, r, p)
	})
}

// withOwner adds the owner's name for an admin (ADR-0088 addendum 1).
func withOwner(ctx context.Context, svc *hosting.Service, j parkedJSON, p store.Parked, viewer auth.Principal) parkedJSON {
	if authz.Role(viewer.User.Role) == authz.RoleAdmin {
		j.Owner = svc.ParkedOwnerName(ctx, p)
	}

	return j
}

// toParkedJSON is the JSON of a parked domain for the account viewer.
func toParkedJSON(svc *hosting.Service, p store.Parked, viewer int64) parkedJSON {
	return parkedJSON{
		Domain: p.Domain, Page: hosting.ParkedPageID(p), CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		Mine: p.Owner != 0 && p.Owner == viewer,
		TLS: parkTLS{
			Enabled: p.TLS, Active: svc.ParkedTLSActive(p), NotAfter: timeOrNil(p.TLSNotAfter),
			Error: p.TLSError, FailedAt: timeOrNil(p.TLSFailedAt),
			Source: p.TLSSource, CertSource: p.TLSCertSource, Trusted: p.TLSTrusted,
			RenewAt: timeOrNil(p.TLSRenewAt), RenewPending: p.TLSRenewForced,
		},
	}
}

// registerParked adds the routes of parked domains (ADR-0027).
func registerParked(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/parked-domains", openapi.Operation{
		ID: "listParkedDomains", Tag: "parked", Summary: "List the parked domains", Out: parkedListJSON{},
	}, a.allow("parked:read", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var (
			list []store.Parked
			err  error
		)

		// An agency sees its own parked domains only (ADR-0088
		// addendum 1).
		if owner := parkOwner(p); owner != 0 {
			list, err = svc.ParkedDomainsOf(r.Context(), owner)
		} else {
			list, err = svc.ParkedDomains(r.Context())
		}

		if err != nil {
			pageFail(log, w, err, "list parked domains")

			return
		}

		out := make([]parkedJSON, 0, len(list))
		for _, x := range list {
			out = append(out, withOwner(r.Context(), svc, toParkedJSON(svc, x, p.User.ID), x, p))
		}

		writeJSON(w, http.StatusOK, parkedListJSON{ParkedDomains: out})
	}))

	mux.Op("GET /api/v1/parked-domains/{domain}", openapi.Operation{
		ID: "getParkedDomain", Tag: "parked", Summary: "Get a parked domain", Out: parkedJSON{},
	}, a.allowParked("parked:read", svc, log, func(w http.ResponseWriter, r *http.Request, pr auth.Principal) {
		p, err := svc.ParkedDomain(r.Context(), r.PathValue("domain"))
		if err != nil {
			pageFail(log, w, err, "get parked domain")

			return
		}

		writeJSON(w, http.StatusOK, withOwner(r.Context(), svc, toParkedJSON(svc, p, pr.User.ID), p, pr))
	}))

	// Parks a domain or changes its page and HTTPS ("tls" defaults to on).
	mux.Op("PUT /api/v1/parked-domains/{domain}", openapi.Operation{
		ID: "parkDomain", Tag: "parked", Summary: "Park a domain or change its page", In: parkRequest{}, Out: parkedJSON{},
	}, a.allow("parked:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in parkRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		tls := in.TLS == nil || *in.TLS

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		parked, err := svc.SetParked(ctx, p.User.ID, parkOwner(p), r.PathValue("domain"), in.Page, tls)
		if err != nil {
			pageFail(log, w, err, "park domain")

			return
		}

		writeJSON(w, http.StatusOK, withOwner(r.Context(), svc, toParkedJSON(svc, parked, p.User.ID), parked, p))
	}))

	// Hands a parked domain to an agency or back to the server (ADR-0088
	// addendum 1). Like the grants of sites it is account management:
	// admins, browser session only.
	mux.Op("PUT /api/v1/parked-domains/{domain}/owner", openapi.Operation{
		ID: "setParkedDomainOwner", Tag: "parked", Summary: "Hand a parked domain to an agency or back to the server", In: parkedOwnerRequest{}, Out: parkedJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		var in parkedOwnerRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Owner == nil || *in.Owner < 0 {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `"owner" is required: the id of an agency account, or 0 for the server`)

			return
		}

		parked, err := svc.SetParkedOwner(r.Context(), u.ID, r.PathValue("domain"), *in.Owner)
		if err != nil {
			pageFail(log, w, err, "set parked domain owner")

			return
		}

		writeJSON(w, http.StatusOK, withOwner(r.Context(), svc, toParkedJSON(svc, parked, u.ID), parked, auth.Principal{User: u}))
	})

	mux.Op("DELETE /api/v1/parked-domains/{domain}", openapi.Operation{
		ID: "deleteParkedDomain", Tag: "parked", Summary: "Remove a parked domain",
	}, a.allow("parked:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		if err := svc.DeleteParked(ctx, p.User.ID, parkOwner(p), r.PathValue("domain")); err != nil {
			pageFail(log, w, err, "unpark domain")

			return
		}

		w.WriteHeader(http.StatusNoContent)
	}))
}
