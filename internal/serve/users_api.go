// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

type accountJSON struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	Role        string `json:"role"`
	Disabled    bool   `json:"disabled"`
	TOTPEnabled bool   `json:"totpEnabled"`
	Passkeys    int    `json:"passkeys"`
	// RequireSecondFactor is the admin's demand for the role user;
	// admins, managers and agencies need a second factor regardless.
	RequireSecondFactor bool `json:"requireSecondFactor"`
	// MaxSites is how many sites an agency may hold before it can create
	// no more (ADR-0088); 0 means it creates none. Other roles ignore it.
	MaxSites  int        `json:"maxSites"`
	Invited   bool       `json:"invited"`
	InviteEnd *time.Time `json:"invitationExpiresAt"`
	// Email is the confirmed address, empty if there is none.
	Email string `json:"email"`
	// UnconfirmedEmail waits for confirmation: a new address of the
	// account, or the one its open invitation went to.
	UnconfirmedEmail string `json:"unconfirmedEmail"`
	// LastLoginAt is when the account last logged in; null for never.
	LastLoginAt *time.Time `json:"lastLoginAt"`
	// Sites are the sites granted to a user or agency, sorted; only the
	// account list fills them in. Admins and managers reach every site and
	// never carry the field.
	Sites []string `json:"sites,omitempty"`
}

func toAccountJSON(a store.Account) accountJSON {
	return accountJSON{
		ID: a.ID, Username: a.Username, Role: a.Role, Disabled: a.Disabled, TOTPEnabled: a.TOTPEnabled,
		Passkeys: a.Passkeys, RequireSecondFactor: a.RequireSecondFactor, MaxSites: a.MaxSites, Invited: a.Invited, InviteEnd: a.InviteEnd,
		Email: a.Email, UnconfirmedEmail: a.Unconfirmed, LastLoginAt: a.LastLogin,
	}
}

// invitationJSON carries the secret of a new invitation link, once. The
// panel builds the link as <panel>/#/invite/<token>: the token stays in the
// URL fragment, which browsers never send and nginx never logs.
type invitationJSON struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
	// EmailedTo is the address the link was queued for; empty when it is
	// only shown (ADR-0044).
	EmailedTo string `json:"emailedTo,omitempty"`
}

func emailedTo(emailed bool, inv auth.NewInvitation) string {
	if emailed {
		return inv.Email
	}

	return ""
}

// usersFail writes the answer for an error of the account functions.
func usersFail(a authn, w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, auth.ErrUserNotFound):
		writeError(w, http.StatusNotFound, "not_found", "no such user")
	case errors.Is(err, auth.ErrSelf):
		writeError(w, http.StatusConflict, "own_account", "you cannot do this to your own account")
	case errors.Is(err, store.ErrLastAdmin):
		writeError(w, http.StatusConflict, "last_admin", "the last enabled admin cannot be demoted, disabled or deleted")
	case errors.Is(err, store.ErrUserExists):
		writeError(w, http.StatusConflict, "user_exists", "this username is taken")
	case errors.Is(err, store.ErrNotGrantee):
		writeError(w, http.StatusConflict, "not_grantee", "only accounts with the role user or agency get site grants; admins and managers reach every site")
	case errors.Is(err, store.ErrUnknownParked):
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "unknown parked domain: "+strings.TrimPrefix(err.Error(), store.ErrUnknownParked.Error()+": "))
	case errors.Is(err, store.ErrNotAgency):
		writeError(w, http.StatusConflict, "not_agency", "only an account with the role agency owns parked domains")
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "unknown site")
	case errors.Is(err, auth.ErrInvalidRole), errors.Is(err, auth.ErrEmailInvalid), errors.Is(err, auth.ErrInvalidMaxSites):
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", err.Error())
	case errors.Is(err, auth.ErrNotInvited):
		writeError(w, http.StatusConflict, "not_invited", "the account has already accepted its invitation; reset it instead")
	case errors.Is(err, auth.ErrInvitationInvalid):
		writeError(w, http.StatusNotFound, "invitation_invalid", "the invitation link is invalid or expired")
	default:
		a.fail(w, err, what)
	}
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "not_found", "no such user")

		return 0, false
	}

	return id, true
}

// userPolicyJSON is what applies to every account (ADR-0035, addendum 1).
type userPolicyJSON struct {
	// RequireSecondFactor requires TOTP or a passkey of every account,
	// whatever its role. Accounts without one are led to set one up at
	// their next login; until then they and their API tokens can do
	// nothing else.
	RequireSecondFactor bool `json:"requireSecondFactor"`
}

type userPolicyRequest struct {
	RequireSecondFactor *bool `json:"requireSecondFactor"`
}

type accountListJSON struct {
	Users []accountJSON `json:"users"`
}

// accountCreatedJSON is a new account with its invitation link token.
type accountCreatedJSON struct {
	User       accountJSON    `json:"user"`
	Invitation invitationJSON `json:"invitation"`
}

type invitationResultJSON struct {
	Invitation invitationJSON `json:"invitation"`
}

// grantsJSON lists the sites a user may reach.
type grantsJSON struct {
	Sites []string `json:"sites"`
}

type invitationCheckJSON struct {
	Username string `json:"username"`
}

type userCreateRequest struct {
	Username string `json:"username"`
	Role     string `json:"role"`
	// Email is optional: the invitation goes there (ADR-0044).
	Email string `json:"email"`
	// Sites are granted to a new user or agency in the same step; an
	// unknown site creates nothing. Admins and managers reach every site
	// and take none.
	Sites []string `json:"sites"`
	// ParkedDomains are handed to a new agency in the same step (ADR-0088
	// addendum 1); an unknown one creates nothing.
	ParkedDomains []string `json:"parkedDomains"`
}

type ownedParkedJSON struct {
	ParkedDomains []string `json:"parkedDomains"`
}

type userUpdateRequest struct {
	Role                *string `json:"role"`
	Disabled            *bool   `json:"disabled"`
	RequireSecondFactor *bool   `json:"requireSecondFactor"`
	// MaxSites sets an agency's maximum number of sites, 0 to 1000.
	MaxSites *int `json:"maxSites"`
}

type grantsRequest struct {
	Sites []string `json:"sites"`
}

// invitationRenewRequest makes a new invitation link for an account that
// has not set a password yet.
type invitationRenewRequest struct {
	// Email is optional: the new link goes there (ADR-0044). Without it,
	// the address of a still open invitation is used, if any, and the
	// link is otherwise only shown.
	Email string `json:"email"`
}

type invitationTokenRequest struct {
	Token string `json:"token"`
}

type invitationAcceptRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

// registerUsers adds account management (admins, browser session only) and
// the public invitation routes (ADR-0035).
func registerUsers(mux *routeMux, a authn, m *mailer) {
	mux.Op("GET /api/v1/users", openapi.Operation{
		ID: "listUsers", Tag: "users", Summary: "List the panel accounts", Out: accountListJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.UsersRead); !ok {
			return
		}

		all, err := a.svc.Accounts(r.Context())
		if err != nil {
			usersFail(a, w, err, "list users")

			return
		}

		grants, err := a.svc.AllSiteGrants(r.Context())
		if err != nil {
			usersFail(a, w, err, "list users")

			return
		}

		out := make([]accountJSON, 0, len(all))
		for _, x := range all {
			// Only users and agencies hold grants (the store ends them on a
			// change to manager or admin).
			j := toAccountJSON(x)
			j.Sites = grants[x.ID]
			out = append(out, j)
		}

		writeJSON(w, http.StatusOK, accountListJSON{Users: out})
	})

	mux.Op("POST /api/v1/users", openapi.Operation{
		ID: "createUser", Tag: "users", Summary: "Invite a new account, for a user or agency with the sites it may reach", In: userCreateRequest{}, Out: accountCreatedJSON{}, Status: http.StatusCreated,
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		var in userCreateRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Email != "" && !m.ready(r.Context()) {
			writeError(w, http.StatusConflict, "mail_not_configured", "email is not set up; leave the address empty and pass the link on yourself")

			return
		}

		if len(in.Sites) > store.MaxGrantsPerUser {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "too many sites")

			return
		}

		if len(in.ParkedDomains) > store.MaxParkedPerAgency {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "too many parked domains")

			return
		}

		acc, inv, err := a.svc.CreateAccountWithGrants(r.Context(), u, in.Username, in.Role, in.Email, in.Sites, in.ParkedDomains, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "create user")

			return
		}

		emailed := m.invitation(r.Context(), u.ID, acc.ID, u.Username, acc.Username, acc.Role, false, inv)
		if inv.Email != "" && !emailed {
			// Not sent: accepting the shown link must not confirm the address.
			_ = a.svc.ForgetInvitationEmail(r.Context(), acc.ID)
		}

		created := toAccountJSON(acc)
		if len(in.Sites) > 0 {
			if created.Sites, err = a.svc.SiteGrants(r.Context(), acc.ID); err != nil {
				usersFail(a, w, err, "read grants")

				return
			}
		}

		writeJSON(w, http.StatusCreated, accountCreatedJSON{
			User:       created,
			Invitation: invitationJSON{Token: inv.Secret, ExpiresAt: inv.Expires, EmailedTo: emailedTo(emailed, inv)},
		})
	})

	mux.Op("GET /api/v1/users/policy", openapi.Operation{
		ID: "getUserPolicy", Tag: "users", Summary: "What applies to every account, such as a required second factor", Out: userPolicyJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.UsersRead); !ok {
			return
		}

		on, err := a.svc.SecondFactorForAll(r.Context())
		if err != nil {
			usersFail(a, w, err, "read user policy")

			return
		}

		writeJSON(w, http.StatusOK, userPolicyJSON{RequireSecondFactor: on})
	})

	mux.Op("PUT /api/v1/users/policy", openapi.Operation{
		ID: "setUserPolicy", Tag: "users", Summary: "Require a second factor of every account, or stop requiring it", In: userPolicyRequest{}, Out: userPolicyJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		var in userPolicyRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.RequireSecondFactor == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "requireSecondFactor is required")

			return
		}

		if err := a.svc.SetSecondFactorForAll(r.Context(), u, *in.RequireSecondFactor, clientIP(r)); err != nil {
			if errors.Is(err, auth.ErrSecondFactorRequired) {
				writeError(w, http.StatusConflict, "second_factor_required", "set up a second factor for your own account first")

				return
			}

			usersFail(a, w, err, "store user policy")

			return
		}

		writeJSON(w, http.StatusOK, userPolicyJSON{RequireSecondFactor: *in.RequireSecondFactor})
	})

	mux.Op("GET /api/v1/users/{id}", openapi.Operation{
		ID: "getUser", Tag: "users", Summary: "Read one account", Out: accountJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.UsersRead); !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		acc, err := a.svc.Account(r.Context(), id)
		if err != nil {
			usersFail(a, w, err, "read user")

			return
		}

		writeJSON(w, http.StatusOK, toAccountJSON(acc))
	})

	mux.Op("PUT /api/v1/users/{id}", openapi.Operation{
		ID: "updateUser", Tag: "users", Summary: "Change role, disabled state, the second-factor rule or an agency's maximum number of sites of an account", In: userUpdateRequest{}, Out: accountJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		var in userUpdateRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Role == nil && in.Disabled == nil && in.RequireSecondFactor == nil && in.MaxSites == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "role, disabled, requireSecondFactor or maxSites is required")

			return
		}

		acc, err := a.svc.UpdateAccount(r.Context(), u, id, store.AccountChange{
			Role: in.Role, Disabled: in.Disabled, RequireSecondFactor: in.RequireSecondFactor, MaxSites: in.MaxSites,
		}, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "update user")

			return
		}

		writeJSON(w, http.StatusOK, toAccountJSON(acc))
	})

	mux.Op("DELETE /api/v1/users/{id}", openapi.Operation{
		ID: "deleteUser", Tag: "users", Summary: "Delete an account",
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		if err := a.svc.DeleteAccount(r.Context(), u, id, clientIP(r)); err != nil {
			usersFail(a, w, err, "delete user")

			return
		}

		w.WriteHeader(http.StatusNoContent)
	})

	mux.Op("POST /api/v1/users/{id}/reset", openapi.Operation{
		ID: "resetUser", Tag: "users", Summary: "Reset password and second factors and make a new invitation", Out: invitationResultJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		inv, err := a.svc.ResetAccount(r.Context(), u, id, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "reset user")

			return
		}

		acc, err := a.svc.Account(r.Context(), id)
		if err != nil {
			usersFail(a, w, err, "read user")

			return
		}

		emailed := m.invitation(r.Context(), u.ID, acc.ID, u.Username, acc.Username, acc.Role, true, inv)

		writeJSON(w, http.StatusOK, invitationResultJSON{Invitation: invitationJSON{Token: inv.Secret, ExpiresAt: inv.Expires, EmailedTo: emailedTo(emailed, inv)}})
	})

	mux.Op("POST /api/v1/users/{id}/invitation", openapi.Operation{
		ID: "renewUserInvitation", Tag: "users", Summary: "Make a new invitation link for an account that has not accepted its invitation", In: invitationRenewRequest{}, Out: invitationResultJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		var in invitationRenewRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Email != "" && !m.ready(r.Context()) {
			writeError(w, http.StatusConflict, "mail_not_configured", "email is not set up; leave the address empty and pass the link on yourself")

			return
		}

		inv, err := a.svc.RenewInvitation(r.Context(), u, id, in.Email, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "renew invitation")

			return
		}

		acc, err := a.svc.Account(r.Context(), id)
		if err != nil {
			usersFail(a, w, err, "read user")

			return
		}

		emailed := m.invitation(r.Context(), u.ID, acc.ID, u.Username, acc.Username, acc.Role, false, inv)
		if inv.Email != "" && !emailed {
			// Not sent: accepting the shown link must not confirm the address.
			_ = a.svc.ForgetInvitationEmail(r.Context(), acc.ID)
		}

		writeJSON(w, http.StatusOK, invitationResultJSON{Invitation: invitationJSON{Token: inv.Secret, ExpiresAt: inv.Expires, EmailedTo: emailedTo(emailed, inv)}})
	})

	mux.Op("GET /api/v1/users/{id}/grants", openapi.Operation{
		ID: "getUserGrants", Tag: "users", Summary: "The sites a user account may reach", Out: grantsJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.UsersRead); !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		g, err := a.svc.SiteGrants(r.Context(), id)
		if err != nil {
			usersFail(a, w, err, "read grants")

			return
		}

		writeJSON(w, http.StatusOK, grantsJSON{Sites: g})
	})

	mux.Op("PUT /api/v1/users/{id}/grants", openapi.Operation{
		ID: "setUserGrants", Tag: "users", Summary: "Set the sites a user account may reach; an empty list removes all", In: grantsRequest{}, Out: grantsJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		var in grantsRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.Sites == nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "sites is required, an empty list removes every grant")

			return
		}

		if len(in.Sites) > store.MaxGrantsPerUser {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "too many sites")

			return
		}

		g, err := a.svc.SetSiteGrants(r.Context(), u, id, in.Sites, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "set grants")

			return
		}

		writeJSON(w, http.StatusOK, grantsJSON{Sites: g})
	})

	// The parked domains of an agency (ADR-0088 addendum 1): account
	// management like the grants, admins and browser sessions only.
	mux.Op("GET /api/v1/users/{id}/parked-domains", openapi.Operation{
		ID: "getUserParkedDomains", Tag: "users", Summary: "The parked domains an agency owns", Out: ownedParkedJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.sessionAllow(w, r, authz.UsersRead); !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		d, err := a.svc.OwnedParked(r.Context(), id)
		if err != nil {
			usersFail(a, w, err, "read parked domains")

			return
		}

		writeJSON(w, http.StatusOK, ownedParkedJSON{ParkedDomains: d})
	})

	mux.Op("PUT /api/v1/users/{id}/parked-domains", openapi.Operation{
		ID: "setUserParkedDomains", Tag: "users", Summary: "Set the parked domains an agency owns; the others it owned go back to the server", In: ownedParkedJSON{}, Out: ownedParkedJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		u, ok := a.sessionAllow(w, r, authz.UsersWrite)
		if !ok {
			return
		}

		id, ok := pathID(w, r)
		if !ok {
			return
		}

		var in ownedParkedJSON
		if !decodeJSON(w, r, &in) {
			return
		}

		if in.ParkedDomains == nil || len(in.ParkedDomains) > store.MaxParkedPerAgency {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "parkedDomains is required (an empty list hands every one back to the server), at most 1000")

			return
		}

		d, err := a.svc.SetOwnedParked(r.Context(), u, id, in.ParkedDomains, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "set parked domains")

			return
		}

		writeJSON(w, http.StatusOK, ownedParkedJSON{ParkedDomains: d})
	})

	// The invitation routes are public: the token in the body is the
	// credential. It never goes into a URL path or query.
	mux.Op("POST /api/v1/invitations/check", openapi.Operation{
		ID: "checkInvitation", Tag: "users", Summary: "The account name of an invitation token", In: invitationTokenRequest{}, Out: invitationCheckJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		var in invitationTokenRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		name, err := a.svc.InvitedUsername(r.Context(), in.Token, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "check invitation")

			return
		}

		writeJSON(w, http.StatusOK, invitationCheckJSON{Username: name})
	})

	mux.Op("POST /api/v1/invitations/accept", openapi.Operation{
		ID: "acceptInvitation", Tag: "users", Summary: "Set the password of an invited account and log in", In: invitationAcceptRequest{}, Out: meJSON{},
	}, func(w http.ResponseWriter, r *http.Request) {
		var in invitationAcceptRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		token, u, err := a.svc.AcceptInvitation(r.Context(), in.Token, in.Password, clientIP(r))
		if err != nil {
			usersFail(a, w, err, "accept invitation")

			return
		}

		setSessionCookie(w, token, int(auth.SessionTTL.Seconds()))
		a.writeLoggedIn(w, r, u)
	})
}
