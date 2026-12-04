// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/mail"
	"github.com/maki-it/hostashi/internal/store"
)

// InvitationTTL is how long an invitation link works (ADR-0035).
const InvitationTTL = 24 * time.Hour

var (
	// ErrInvalidRole is returned for a role outside admin, manager, agency,
	// user.
	ErrInvalidRole = errors.New("auth: role must be admin, manager, agency or user")
	// ErrInvalidMaxSites is returned for a maximum number of sites outside
	// 0 to store.MaxSitesLimit (ADR-0088).
	ErrInvalidMaxSites = fmt.Errorf("auth: max sites must be between 0 and %d", store.MaxSitesLimit)
	// ErrSelf is returned when an admin tries to change their own role,
	// disable, delete or reset their own account.
	ErrSelf = errors.New("auth: you cannot do this to your own account")
	// ErrInvitationInvalid is returned for an unknown, used or expired link.
	ErrInvitationInvalid = errors.New("auth: the invitation link is invalid or expired")
	// ErrNotInvited is returned when an invitation is renewed for an
	// account that already has a password; reset it instead.
	ErrNotInvited = errors.New("auth: the account has already accepted its invitation; reset it instead")
	// ErrUserNotFound is returned for an unknown account id.
	ErrUserNotFound = errors.New("auth: no such user")
)

// ValidRole reports whether r is a role of ADR-0035 or ADR-0088.
func ValidRole(r string) bool {
	return r == "admin" || r == "manager" || r == "agency" || r == "user"
}

// NewInvitation is returned once, when an invitation is made. The secret
// is never stored.
type NewInvitation struct {
	Secret  string
	Expires time.Time
	// Email is the address to send the link to; empty means show only.
	Email string
}

// ForgetInvitationEmail is called when the invitation email could not be
// queued: the link is then only shown, and accepting it confirms nothing.
func (s *Service) ForgetInvitationEmail(ctx context.Context, userID int64) error {
	if err := s.st.ClearInvitationEmail(ctx, userID); err != nil {
		return fmt.Errorf("auth: %w", err)
	}

	return nil
}

func (s *Service) newInvitation() (store.Invitation, NewInvitation, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return store.Invitation{}, NewInvitation{}, fmt.Errorf("auth: %w", err)
	}

	secret := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	end := now.Add(InvitationTTL)

	return store.Invitation{TokenHash: hashToken(secret), Created: now, Expires: end},
		NewInvitation{Secret: secret, Expires: end}, nil
}

func accountErr(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrUserNotFound
	case errors.Is(err, store.ErrLastAdmin), errors.Is(err, store.ErrUserExists):
		return err
	default:
		return fmt.Errorf("auth: %w", err)
	}
}

func idString(id int64) string { return strconv.FormatInt(id, 10) }

// Accounts lists every account without secrets.
func (s *Service) Accounts(ctx context.Context) ([]store.Account, error) {
	a, err := s.st.Accounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}

	return a, nil
}

// AllSiteGrants returns the granted sites of every account that holds any,
// keyed by user ID.
func (s *Service) AllSiteGrants(ctx context.Context) (map[int64][]string, error) {
	g, err := s.st.AllSiteGrants(ctx)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}

	return g, nil
}

// Account returns one account or ErrUserNotFound.
func (s *Service) Account(ctx context.Context, id int64) (store.Account, error) {
	a, err := s.st.AccountByID(ctx, id)
	if err != nil {
		return store.Account{}, accountErr(err)
	}

	return a, nil
}

// CreateAccount adds an account without a password and returns its
// invitation. The caller has checked that actor may manage users.
//
// email is optional: the address the invitation is emailed to, which
// becomes the account's address once the link is accepted (ADR-0044).
func (s *Service) CreateAccount(ctx context.Context, actor store.User, username, role, email, ip string) (store.Account, NewInvitation, error) {
	return s.CreateAccountWithGrants(ctx, actor, username, role, email, nil, nil, ip)
}

// CreateAccountWithGrants is CreateAccount that also grants sites to a new
// user or agency, in one step: an unknown site stores nothing and returns
// an error that matches store.ErrNotFound, and sites for an admin or
// manager return store.ErrNotGrantee. parked hands parked domains to a new
// agency (ADR-0088 addendum 1): an unknown one returns
// store.ErrUnknownParked, any for another role store.ErrNotAgency.
func (s *Service) CreateAccountWithGrants(ctx context.Context, actor store.User, username, role, email string, sites, parked []string, ip string) (store.Account, NewInvitation, error) {
	if err := ValidateUsername(username); err != nil {
		return store.Account{}, NewInvitation{}, err
	}

	if !ValidRole(role) {
		return store.Account{}, NewInvitation{}, ErrInvalidRole
	}

	if email != "" {
		addr, err := mail.ParseAddress(strings.TrimSpace(email))
		if err != nil {
			return store.Account{}, NewInvitation{}, ErrEmailInvalid
		}

		email = strings.ToLower(addr)
	}

	inv, out, err := s.newInvitation()
	if err != nil {
		return store.Account{}, NewInvitation{}, err
	}

	inv.Email = email
	out.Email = email

	a, err := s.st.CreateAccountWithGrants(ctx, username, role, inv, sites, parked, s.now())
	if err != nil {
		if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrNotGrantee) || errors.Is(err, store.ErrUnknownParked) || errors.Is(err, store.ErrNotAgency) {
			// An unknown site, not an unknown account.
			return store.Account{}, NewInvitation{}, err
		}

		return store.Account{}, NewInvitation{}, accountErr(err)
	}

	detail := map[string]string{"role": role, "id": idString(a.ID), "ip": ip}
	if email != "" {
		detail["email"] = email
	}

	if len(sites) > 0 {
		granted, err := s.st.SiteGrants(ctx, a.ID)
		if err != nil {
			return store.Account{}, NewInvitation{}, fmt.Errorf("auth: %w", err)
		}

		detail["sites"] = strings.Join(granted, " ")
	}

	if len(parked) > 0 {
		owned, err := s.st.OwnedParked(ctx, a.ID)
		if err != nil {
			return store.Account{}, NewInvitation{}, fmt.Errorf("auth: %w", err)
		}

		detail["parked"] = strings.Join(owned, " ")
	}

	_ = s.st.Audit(ctx, &actor.ID, "user.create", username, detail)

	return a, out, nil
}

// UpdateAccount changes another account's role, disabled flag or demand
// for a second factor. Nobody changes their own; the last enabled admin
// stays.
func (s *Service) UpdateAccount(ctx context.Context, actor store.User, id int64, c store.AccountChange, ip string) (store.Account, error) {
	if id == actor.ID {
		return store.Account{}, ErrSelf
	}

	if c.Role != nil && !ValidRole(*c.Role) {
		return store.Account{}, ErrInvalidRole
	}

	if c.MaxSites != nil && (*c.MaxSites < 0 || *c.MaxSites > store.MaxSitesLimit) {
		return store.Account{}, ErrInvalidMaxSites
	}

	before, after, err := s.st.UpdateAccount(ctx, id, c)
	if err != nil {
		return store.Account{}, accountErr(err)
	}

	detail := map[string]string{"id": idString(id), "ip": ip}
	if before.Role != after.Role {
		detail["role"] = before.Role + " -> " + after.Role
	}

	if before.Disabled != after.Disabled {
		detail["disabled"] = strconv.FormatBool(after.Disabled)
	}

	if before.RequireSecondFactor != after.RequireSecondFactor {
		detail["requireSecondFactor"] = strconv.FormatBool(after.RequireSecondFactor)
	}

	if before.MaxSites != after.MaxSites {
		detail["maxSites"] = strconv.Itoa(after.MaxSites)
	}

	if len(detail) > 2 {
		_ = s.st.AuditChange(ctx, &actor.ID, "user.update", after.Username, detail,
			store.DiffOf(accountFields(before), accountFields(after)))
	}

	return after, nil
}

// DeleteAccount removes another account. The last enabled admin stays.
func (s *Service) DeleteAccount(ctx context.Context, actor store.User, id int64, ip string) error {
	if id == actor.ID {
		return ErrSelf
	}

	a, err := s.st.DeleteAccount(ctx, id)
	if err != nil {
		return accountErr(err)
	}

	_ = s.st.Audit(ctx, &actor.ID, "user.delete", a.Username, map[string]string{"id": idString(id), "role": a.Role, "ip": ip})

	return nil
}

// ResetAccount removes another account's password and second factors,
// ends its sessions and returns a new invitation.
func (s *Service) ResetAccount(ctx context.Context, actor store.User, id int64, ip string) (NewInvitation, error) {
	if id == actor.ID {
		return NewInvitation{}, ErrSelf
	}

	a, err := s.st.AccountByID(ctx, id)
	if err != nil {
		return NewInvitation{}, accountErr(err)
	}

	e, err := s.st.UserEmail(ctx, id, s.now())
	if err != nil {
		return NewInvitation{}, accountErr(err)
	}

	inv, out, err := s.newInvitation()
	if err != nil {
		return NewInvitation{}, err
	}

	// The reset link goes to the confirmed address, if there is one.
	inv.Email, out.Email = e.Confirmed, e.Confirmed

	if err := s.st.ResetAccount(ctx, id, inv); err != nil {
		return NewInvitation{}, accountErr(err)
	}

	_ = s.st.Audit(ctx, &actor.ID, "user.reset", a.Username, map[string]string{"id": idString(id), "ip": ip})

	return out, nil
}

// RenewInvitation makes a new invitation link for an account that has not
// set a password yet, for example after the first one expired. The old
// link stops working. email is optional: without it the link goes to the
// address of a still open invitation, if there is one, and is otherwise
// only shown. The caller has checked that actor may manage users.
func (s *Service) RenewInvitation(ctx context.Context, actor store.User, id int64, email, ip string) (NewInvitation, error) {
	if id == actor.ID {
		return NewInvitation{}, ErrSelf
	}

	if email != "" {
		addr, err := mail.ParseAddress(strings.TrimSpace(email))
		if err != nil {
			return NewInvitation{}, ErrEmailInvalid
		}

		email = strings.ToLower(addr)
	}

	a, err := s.st.AccountByID(ctx, id)
	if err != nil {
		return NewInvitation{}, accountErr(err)
	}

	inv, out, err := s.newInvitation()
	if err != nil {
		return NewInvitation{}, err
	}

	inv.Email = email

	stored, err := s.st.RenewInvitation(ctx, id, inv)
	if err != nil {
		if errors.Is(err, store.ErrNotInvited) {
			return NewInvitation{}, ErrNotInvited
		}

		return NewInvitation{}, accountErr(err)
	}

	out.Email = stored.Email

	detail := map[string]string{"id": idString(id), "ip": ip}
	if out.Email != "" {
		detail["email"] = out.Email
	}

	_ = s.st.Audit(ctx, &actor.ID, "user.invite_again", a.Username, detail)

	return out, nil
}

// RecoverAccount is the way back in for someone with root on the server
// (ADR-0035): it resets the account like ResetAccount, enables it if it
// was disabled, and returns a new invitation. No panel account acts, so
// the audit log names root.
func (s *Service) RecoverAccount(ctx context.Context, username string) (NewInvitation, store.Account, error) {
	u, err := s.st.UserByUsername(ctx, username)
	if err != nil {
		return NewInvitation{}, store.Account{}, accountErr(err)
	}

	inv, out, err := s.newInvitation()
	if err != nil {
		return NewInvitation{}, store.Account{}, err
	}

	if err := s.st.ResetAccount(ctx, u.ID, inv); err != nil {
		return NewInvitation{}, store.Account{}, accountErr(err)
	}

	detail := map[string]string{"id": idString(u.ID), "by": "root"}

	if u.Disabled {
		off := false
		if _, _, err := s.st.UpdateAccount(ctx, u.ID, store.AccountChange{Disabled: &off}); err != nil {
			return NewInvitation{}, store.Account{}, accountErr(err)
		}

		detail["disabled"] = "false"
	}

	_ = s.st.Audit(ctx, nil, "user.recover", u.Username, detail)

	a, err := s.st.AccountByID(ctx, u.ID)
	if err != nil {
		return NewInvitation{}, store.Account{}, accountErr(err)
	}

	return out, a, nil
}

// accountFields describes the changeable fields of an account for a diff.
func accountFields(a store.Account) map[string]string {
	return map[string]string{
		"role": a.Role, "disabled": strconv.FormatBool(a.Disabled), "requireSecondFactor": strconv.FormatBool(a.RequireSecondFactor),
		"maxSites": strconv.Itoa(a.MaxSites),
	}
}

// SetSiteGrants replaces the sites granted to a user with the role user.
func (s *Service) SetSiteGrants(ctx context.Context, actor store.User, id int64, sites []string, ip string) ([]string, error) {
	a, err := s.st.AccountByID(ctx, id)
	if err != nil {
		return nil, accountErr(err)
	}

	was, err := s.st.SiteGrants(ctx, id)
	if err != nil {
		return nil, err
	}

	added, removed, err := s.st.SetSiteGrants(ctx, id, sites, s.now())
	if err != nil {
		return nil, err
	}

	if len(added)+len(removed) > 0 {
		now, err := s.st.SiteGrants(ctx, id)
		if err != nil {
			return nil, err
		}

		_ = s.st.AuditChange(ctx, &actor.ID, "user.grants", a.Username, map[string]string{
			"id": idString(id), "added": fmt.Sprint(added), "removed": fmt.Sprint(removed), "ip": ip,
		}, store.DiffOf(map[string]string{"sites": strings.Join(was, " ")}, map[string]string{"sites": strings.Join(now, " ")}))

		return now, nil
	}

	return s.st.SiteGrants(ctx, id)
}

// SetOwnedParked makes domains the parked domains of an agency (ADR-0088
// addendum 1); those it owned before and are not listed go back to the
// server.
func (s *Service) SetOwnedParked(ctx context.Context, actor store.User, id int64, domains []string, ip string) ([]string, error) {
	a, err := s.st.AccountByID(ctx, id)
	if err != nil {
		return nil, accountErr(err)
	}

	was, err := s.st.OwnedParked(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}

	added, removed, err := s.st.SetOwnedParked(ctx, id, domains, s.now())
	if err != nil {
		return nil, err
	}

	now, err := s.st.OwnedParked(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}

	if len(added)+len(removed) > 0 {
		_ = s.st.AuditChange(ctx, &actor.ID, "user.parked", a.Username, map[string]string{
			"id": idString(id), "added": fmt.Sprint(added), "removed": fmt.Sprint(removed), "ip": ip,
		}, store.DiffOf(map[string]string{"parked": strings.Join(was, " ")}, map[string]string{"parked": strings.Join(now, " ")}))
	}

	return now, nil
}

// OwnedParked returns the parked domains of an account.
func (s *Service) OwnedParked(ctx context.Context, id int64) ([]string, error) {
	if _, err := s.st.AccountByID(ctx, id); err != nil {
		return nil, accountErr(err)
	}

	return s.st.OwnedParked(ctx, id)
}

// SiteGrants returns the sites granted to a user.
func (s *Service) SiteGrants(ctx context.Context, id int64) ([]string, error) {
	if _, err := s.st.AccountByID(ctx, id); err != nil {
		return nil, accountErr(err)
	}

	g, err := s.st.SiteGrants(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}

	return g, nil
}

// InvitedUsername returns the username of an open invitation, so the page
// can greet the new user. Wrong links count against the address.
func (s *Service) InvitedUsername(ctx context.Context, secret, ip string) (string, error) {
	key := ipKey("ip:", ip)
	if s.ipLimit.Blocked(key) {
		return "", ErrRateLimited
	}

	if secret == "" || len(secret) > 128 {
		s.ipLimit.Fail(key)

		return "", ErrInvitationInvalid
	}

	u, err := s.st.InvitedUser(ctx, hashToken(secret), s.now())
	if errors.Is(err, store.ErrNotFound) || err == nil && u.Disabled {
		s.ipLimit.Fail(key)

		return "", ErrInvitationInvalid
	}

	if err != nil {
		return "", fmt.Errorf("auth: %w", err)
	}

	return u.Username, nil
}

// AcceptInvitation sets the password through an invitation link and
// starts a session, so the new user can enroll a second factor right away.
func (s *Service) AcceptInvitation(ctx context.Context, secret, password, ip string) (string, store.User, error) {
	key := ipKey("ip:", ip)
	if s.ipLimit.Blocked(key) {
		return "", store.User{}, ErrRateLimited
	}

	if err := ValidatePassword(password); err != nil {
		return "", store.User{}, err
	}

	if secret == "" || len(secret) > 128 {
		s.ipLimit.Fail(key)

		return "", store.User{}, ErrInvitationInvalid
	}

	hash, err := HashPassword(password)
	if err != nil {
		return "", store.User{}, err
	}

	u, err := s.st.AcceptInvitation(ctx, hashToken(secret), hash, s.now())
	if errors.Is(err, store.ErrNotFound) {
		s.ipLimit.Fail(key)

		return "", store.User{}, ErrInvitationInvalid
	}

	if err != nil {
		return "", store.User{}, fmt.Errorf("auth: %w", err)
	}

	token, err := s.newSession(ctx, u.ID)
	if err != nil {
		return "", store.User{}, err
	}

	_ = s.st.Audit(ctx, &u.ID, "invitation.accept", u.Username, map[string]string{"ip": ip})

	u.PasswordHash, u.TOTPSecret = "", nil

	return token, u, nil
}

// HasSiteGrant reports whether the site is granted to the user.
func (s *Service) HasSiteGrant(ctx context.Context, userID int64, site string) (bool, error) {
	ok, err := s.st.HasSiteGrant(ctx, userID, site)
	if err != nil {
		return false, fmt.Errorf("auth: %w", err)
	}

	return ok, nil
}

// ChangePassword sets a new password for the logged-in user. It needs the
// current password, so a stolen session alone cannot take the account
// over, and ends every other session of the account; the session with the
// token keep stays.
func (s *Service) ChangePassword(ctx context.Context, userID int64, current, next, keep, ip string) error {
	u, err := s.st.UserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("auth: %w", err)
	}

	key := "user:" + u.Username
	if s.userLimit.Blocked(key) {
		return ErrRateLimited
	}

	ok, verr := VerifyPassword(u.PasswordHash, current)
	if verr != nil || !ok {
		s.userLimit.Fail(key)

		return ErrInvalidCredentials
	}

	if err := ValidatePassword(next); err != nil {
		return err
	}

	hash, err := HashPassword(next)
	if err != nil {
		return err
	}

	if err := s.st.SetPassword(ctx, u.ID, hash, hashToken(keep)); err != nil {
		return fmt.Errorf("auth: %w", err)
	}

	_ = s.st.Audit(ctx, &u.ID, "password.change", u.Username, map[string]string{"ip": ip})
	s.notify(ctx, AccountEvent{UserID: u.ID, Kind: EventPasswordChanged, IP: ip})

	return nil
}
