// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

// authn turns a request into a principal. It is what every API handler uses:
// scoped for endpoints an API token may call, session for the ones it may not.
type authn struct {
	svc  *auth.Service
	fail failFunc
}

// bearer returns the token of an "Authorization: Bearer" header. present is
// true if the header exists at all, so a malformed header never falls back to
// the cookie.
func bearer(r *http.Request) (token string, present bool) {
	h := r.Header.Get("Authorization")
	if h == "" {
		return "", false
	}

	scheme, rest, found := strings.Cut(h, " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", true
	}

	return strings.TrimSpace(rest), true
}

// principal accepts an API token or a browser session, token first. It
// writes the error answer itself.
func (a authn) principal(w http.ResponseWriter, r *http.Request) (auth.Principal, bool) {
	var (
		p   auth.Principal
		err error
	)

	if tok, present := bearer(r); present {
		p, err = a.svc.AuthenticateToken(r.Context(), tok, clientIP(r))
	} else {
		p, err = a.svc.SessionPrincipal(r.Context(), sessionToken(r))
	}

	if err != nil {
		a.fail(w, err, "authenticate")

		return auth.Principal{}, false
	}

	return p, true
}

// session accepts only a browser session. A token, even one with every
// scope, cannot manage tokens, change the allowlist or touch account security.
func (a authn) session(w http.ResponseWriter, r *http.Request) (store.User, bool) {
	if _, present := bearer(r); present {
		writeError(w, http.StatusForbidden, "session_required", "this action needs a browser session, not an API token")

		return store.User{}, false
	}

	p, err := a.svc.SessionPrincipal(r.Context(), sessionToken(r))
	if err != nil {
		a.fail(w, err, "authenticate")

		return store.User{}, false
	}

	return p.User, true
}

// scoped wraps a handler that an API token with the given scope may call. A
// session passes as well (the handler still checks the owner's role).
func (a authn) scoped(scope string, h func(http.ResponseWriter, *http.Request, auth.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := a.principal(w, r)
		if !ok || !a.secondFactorOK(w, r, p.User) {
			return
		}

		if !p.Allows(scope) {
			writeError(w, http.StatusForbidden, "insufficient_scope", "the token lacks the scope "+scope)

			return
		}

		// The audit log tells a token's actions from the panel's.
		if p.IsToken() {
			r = r.WithContext(store.WithAPIToken(r.Context(), p.TokenID, p.TokenName))
		}

		h(w, r, p)
	}
}

// secondFactorOK refuses an account that must have a second factor and has
// none (ADR-0035), with 403 second_factor_required. Such an account can
// still log in and out, read /auth/me and set up TOTP or a passkey, and
// nothing else; this holds for its API tokens as well. It writes the error
// answer itself.
func (a authn) secondFactorOK(w http.ResponseWriter, r *http.Request, u store.User) bool {
	missing, err := a.svc.SecondFactorMissing(r.Context(), u)
	if err != nil {
		a.fail(w, err, "check second factor")

		return false
	}

	if missing {
		writeError(w, http.StatusForbidden, "second_factor_required", "set up a second factor (TOTP or a passkey) first")

		return false
	}

	return true
}

// siteOfFunc names the site a request concerns, for a site action. ok is
// false if the request names no valid site; the request then gets 404.
type siteOfFunc func(r *http.Request) (site string, ok bool)

// siteFromPath takes the site from the {name} path value.
func siteFromPath(r *http.Request) (string, bool) {
	n := r.PathValue("name")

	return n, n != ""
}

// allow wraps a handler for action (ADR-0035). An API token must carry the
// action's scope, and the caller's role must allow the action. For a site
// action the site comes from the {name} path value, and a user without a
// grant for it gets the same 404 as for a site that does not exist. This is
// the only place that checks a role for a token-capable route.
func (a authn) allow(action authz.Action, h func(http.ResponseWriter, *http.Request, auth.Principal)) http.HandlerFunc {
	return a.allowSite(action, siteFromPath, h)
}

// allowSite is allow with the site named by siteOf, for routes that name a
// site through another resource, such as a database.
func (a authn) allowSite(action authz.Action, siteOf siteOfFunc, h func(http.ResponseWriter, *http.Request, auth.Principal)) http.HandlerFunc {
	rule, known := authz.Lookup(action)
	if !known || rule.Scope == "" {
		panic("serve: allow needs a known action with a token scope: " + string(action))
	}

	return a.scoped(rule.Scope, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		if !authz.Allowed(authz.Role(p.User.Role), action) {
			writeError(w, http.StatusForbidden, "forbidden", "your role does not allow this")

			return
		}

		if p.SiteLimited() && !authz.ForSiteToken(action) {
			writeError(w, http.StatusForbidden, "forbidden", "this token is limited to some sites")

			return
		}

		// Admins and managers reach every site; the handler answers for
		// a site or resource that does not exist. A token with a site
		// list is checked against it for every role.
		if rule.Site && (p.SiteLimited() || !authz.SeesAllSites(authz.Role(p.User.Role))) {
			site, ok := siteOf(r)
			if !ok || !p.TokenReaches(site) || !a.reaches(w, r, p, site) {
				if ok {
					writeError(w, http.StatusNotFound, "not_found", "no such site")
				} else {
					writeError(w, http.StatusNotFound, "not_found", "not found")
				}

				return
			}
		}

		h(w, r, p)
	})
}

// alsoAllowed checks a second action of a request that allow already let
// through for its first one, such as the new databases of a clone: the
// token's scope, the role, and for a token with a site list that the
// action is one such a token may do. It writes the error answer itself.
func alsoAllowed(w http.ResponseWriter, p auth.Principal, action authz.Action) bool {
	if scope := authz.ScopeOf(action); !p.Allows(scope) {
		writeError(w, http.StatusForbidden, "insufficient_scope", "the token lacks the scope "+scope)

		return false
	}

	if !authz.Allowed(authz.Role(p.User.Role), action) {
		writeError(w, http.StatusForbidden, "forbidden", "your role does not allow this")

		return false
	}

	if p.SiteLimited() && !authz.ForSiteToken(action) {
		writeError(w, http.StatusForbidden, "forbidden", "this token is limited to some sites")

		return false
	}

	return true
}

// reaches reports whether the principal may work on site: admins and
// managers reach every site, a user only a granted one. An error of the
// store answers 500 and returns false as well.
func (a authn) reaches(w http.ResponseWriter, r *http.Request, p auth.Principal, site string) bool {
	if authz.SeesAllSites(authz.Role(p.User.Role)) {
		return true
	}

	ok, err := a.svc.HasSiteGrant(r.Context(), p.User.ID, site)
	if err != nil {
		a.fail(w, err, "check site grant")

		return false
	}

	return ok
}

// reachesOther reports whether the principal reaches a second site of a
// request, such as the source of a staging clone: a token's site list and
// the role's sites, without writing an answer.
func (a authn) reachesOther(r *http.Request, p auth.Principal, site string) (bool, error) {
	if !p.TokenReaches(site) {
		return false, nil
	}

	if authz.SeesAllSites(authz.Role(p.User.Role)) {
		return true, nil
	}

	return a.svc.HasSiteGrant(r.Context(), p.User.ID, site)
}

// siteFilter returns a function that reports whether the principal sees a
// site, for filtering lists: the role's sites, narrowed by a token's site
// list. nil means every site.
func (a authn) siteFilter(r *http.Request, p auth.Principal) (func(site string) bool, error) {
	if authz.SeesAllSites(authz.Role(p.User.Role)) {
		if p.SiteLimited() {
			return p.TokenReaches, nil
		}

		return nil, nil
	}

	granted, err := a.svc.SiteGrants(r.Context(), p.User.ID)
	if err != nil {
		return nil, err
	}

	set := make(map[string]bool, len(granted))
	for _, s := range granted {
		set[s] = true
	}

	return func(site string) bool { return set[site] && p.TokenReaches(site) }, nil
}

// sessionAllow accepts only a browser session whose role allows action, for
// the actions no token can carry. It writes the error answer itself.
func (a authn) sessionAllow(w http.ResponseWriter, r *http.Request, action authz.Action) (store.User, bool) {
	u, ok := a.session(w, r)
	if !ok || !a.secondFactorOK(w, r, u) {
		return store.User{}, false
	}

	if !authz.Allowed(authz.Role(u.Role), action) {
		writeError(w, http.StatusForbidden, "forbidden", "your role does not allow this")

		return store.User{}, false
	}

	return u, true
}

type tokenJSON struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Prefix      string     `json:"prefix"`
	Scopes      []string   `json:"scopes"`
	CreatedAt   time.Time  `json:"createdAt"`
	ExpiresAt   *time.Time `json:"expiresAt"` // null: never expires
	NeverExpire bool       `json:"neverExpires"`
	LastUsedAt  *time.Time `json:"lastUsedAt"`
	LastUsedIP  string     `json:"lastUsedIp,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
	// Sites limits the token to these sites; null: every site the owner
	// reaches.
	Sites []string `json:"sites"`
	// Warnings are codes such as "expires_soon" for a monitoring token
	// that ends within 30 days (ADR-0022).
	Warnings []string `json:"warnings,omitempty"`
}

// tokenCreatedJSON is a new token with its secret.
type tokenCreatedJSON struct {
	tokenJSON

	Token    string   `json:"token"` // the secret, shown only now
	Warnings []string `json:"warnings"`
}

// tokenCreateRequest asks for a new API token.
type tokenCreateRequest struct {
	Name          string   `json:"name"`
	Scopes        []string `json:"scopes"`
	ExpiresInDays int      `json:"expiresInDays"`
	Unlimited     bool     `json:"unlimited"`
	Sites         []string `json:"sites"` // null or missing: every site
}

// tokenRotateRequest gives a token a new secret. Every field left out
// keeps what the token has: its scopes, its sites and its lifetime in days.
type tokenRotateRequest struct {
	Scopes []string `json:"scopes,omitempty"`
	// Sites limits the token to these sites from now on.
	Sites []string `json:"sites,omitempty"`
	// AllSites true lets the token reach every site the owner reaches.
	AllSites *bool `json:"allSites,omitempty"`
	// ExpiresInDays counts from now; 0 or missing keeps the lifetime.
	ExpiresInDays int   `json:"expiresInDays,omitempty"`
	Unlimited     *bool `json:"unlimited,omitempty"`
}

type tokenListJSON struct {
	Tokens []tokenJSON `json:"tokens"`
}

type scopeListJSON struct {
	Scopes []auth.ScopeInfo `json:"scopes"`
}

// ipAllowlistJSON is the API's IP allowlist (ADR-0018); empty: no limit.
type ipAllowlistJSON struct {
	Entries []string `json:"entries"`
}

type ipAllowlistRequest struct {
	Entries []string `json:"entries"`
}

func toTokenJSON(t store.APIToken) tokenJSON {
	return tokenJSON{
		ID: t.ID, Name: t.Name, Prefix: auth.TokenPrefix + t.Prefix, Scopes: t.Scopes, CreatedAt: t.CreatedAt,
		ExpiresAt: t.ExpiresAt, NeverExpire: t.ExpiresAt == nil, LastUsedAt: t.LastUsedAt, LastUsedIP: t.LastUsedIP,
		RevokedAt: t.RevokedAt, Sites: t.Sites,
	}
}

// createdToken is the one answer with a new token's secret, with its
// warnings.
func (a authn) createdToken(nt auth.NewToken) tokenCreatedJSON {
	out := tokenCreatedJSON{tokenJSON: toTokenJSON(nt.Token), Token: nt.Secret, Warnings: []string{}}

	if nt.Token.ExpiresAt == nil {
		out.Warnings = append(out.Warnings, "never_expires: this token stays valid until it is revoked")
	}

	if len(a.svc.TokenWarnings(nt.Token)) > 0 {
		out.Warnings = append(out.Warnings, auth.WarnExpiresSoon+": a scrape with this token stops working within 30 days")
	}

	for _, s := range nt.Token.Scopes {
		for _, info := range auth.Scopes() {
			if info.Name == s && info.HighRisk {
				out.Warnings = append(out.Warnings, "high_risk_scope: "+s)
			}
		}
	}

	return out
}

func registerTokens(mux *routeMux, a authn) {
	mux.Op("GET /api/v1/scopes", openapi.Operation{
		ID: "listScopes", Tag: "tokens", Summary: "The token scopes the caller's role can use", Out: scopeListJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		p, ok := a.principal(w, r)
		if !ok {
			return
		}

		// Only the scopes the caller's role can use (ADR-0035).
		useful := authz.RoleScopes(authz.Role(p.User.Role))
		out := []auth.ScopeInfo{}

		for _, sc := range auth.Scopes() {
			if slices.Contains(useful, sc.Name) {
				out = append(out, sc)
			}
		}

		writeJSON(w, http.StatusOK, scopeListJSON{Scopes: out})
	})

	mux.Op("POST /api/v1/tokens", openapi.Operation{
		ID: "createToken", Tag: "tokens", Summary: "Create an API token; the secret is shown only in this answer",
		In: tokenCreateRequest{}, Out: tokenCreatedJSON{}, Status: http.StatusCreated,
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.session(w, r)
		if !ok || !a.secondFactorOK(w, r, u) {
			return
		}

		var in tokenCreateRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		nt, err := a.svc.CreateToken(r.Context(), u.ID, auth.TokenRequest{
			Name: in.Name, Scopes: in.Scopes, Days: in.ExpiresInDays, Unlimited: in.Unlimited, Sites: in.Sites,
		}, clientIP(r))
		if err != nil {
			a.fail(w, err, "create token")

			return
		}

		out := a.createdToken(nt)

		writeJSON(w, http.StatusCreated, out)
	})

	mux.Op("GET /api/v1/tokens", openapi.Operation{
		ID: "listTokens", Tag: "tokens", Summary: "The caller's API tokens", Out: tokenListJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.session(w, r)
		if !ok {
			return
		}

		ts, err := a.svc.ListTokens(r.Context(), u.ID)
		if err != nil {
			a.fail(w, err, "list tokens")

			return
		}

		out := make([]tokenJSON, 0, len(ts))
		for _, t := range ts {
			j := toTokenJSON(t)
			j.Warnings = a.svc.TokenWarnings(t)
			out = append(out, j)
		}

		writeJSON(w, http.StatusOK, tokenListJSON{Tokens: out})
	})

	mux.Op("DELETE /api/v1/tokens/{id}", openapi.Operation{
		ID: "revokeToken", Tag: "tokens", Summary: "Revoke one of the caller's API tokens",
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.session(w, r)
		if !ok {
			return
		}

		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			a.fail(w, auth.ErrTokenNotFound, "revoke token")

			return
		}

		if err := a.svc.RevokeToken(r.Context(), u.ID, id, clientIP(r)); err != nil {
			a.fail(w, err, "revoke token")

			return
		}

		w.WriteHeader(http.StatusNoContent)
	})

	mux.Op("POST /api/v1/tokens/{id}/rotate", openapi.Operation{
		ID: "rotateToken", Tag: "tokens",
		Summary: "Give one of the caller's API tokens a new secret, shown only in this answer; the old secret stops working at once. Works for expired tokens, not for revoked ones",
		In:      tokenRotateRequest{}, Out: tokenCreatedJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.session(w, r)
		if !ok || !a.secondFactorOK(w, r, u) {
			return
		}

		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			a.fail(w, auth.ErrTokenNotFound, "rotate token")

			return
		}

		var in tokenRotateRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		req := auth.RotateRequest{Scopes: in.Scopes, Days: in.ExpiresInDays, Unlimited: in.Unlimited}

		switch {
		case in.AllSites != nil && *in.AllSites:
			if in.Sites != nil {
				writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "allSites cannot be combined with sites")

				return
			}

			req.SetSites = true
		case in.Sites != nil:
			req.SetSites, req.Sites = true, in.Sites
		}

		nt, err := a.svc.RotateToken(r.Context(), u.ID, id, req, clientIP(r))
		if err != nil {
			a.fail(w, err, "rotate token")

			return
		}

		writeJSON(w, http.StatusOK, a.createdToken(nt))
	})

	mux.Op("GET /api/v1/settings/api-ip-allowlist", openapi.Operation{
		ID: "getAPIAllowlist", Tag: "settings", Summary: "The addresses API tokens may be used from", Out: ipAllowlistJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.SettingsRead); !ok {
			return
		}

		list, err := a.svc.IPAllowlist(r.Context())
		if err != nil {
			a.fail(w, err, "read allowlist")

			return
		}

		writeJSON(w, http.StatusOK, ipAllowlistJSON{Entries: list})
	})

	mux.Op("PUT /api/v1/settings/api-ip-allowlist", openapi.Operation{
		ID: "setAPIAllowlist", Tag: "settings", Summary: "Set the addresses API tokens may be used from; empty: anywhere. 127.0.0.1 and ::1 are always allowed", In: ipAllowlistRequest{}, Out: ipAllowlistJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.SettingsWrite)
		if !ok {
			return
		}

		var in ipAllowlistRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		list, err := a.svc.SetIPAllowlist(r.Context(), u.ID, in.Entries, clientIP(r))
		if err != nil {
			a.fail(w, err, "set allowlist")

			return
		}

		writeJSON(w, http.StatusOK, ipAllowlistJSON{Entries: list})
	})
}
