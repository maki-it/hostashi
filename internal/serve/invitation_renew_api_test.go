// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestRenewInvitationOverHTTP(t *testing.T) {
	e := newAPI(t)
	c := e.adminCookie(t)

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/users", body: `{"username":"anna","role":"user"}`, cookie: c})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	var created struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
		Invitation struct {
			Token string `json:"token"`
		} `json:"invitation"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	path := userPath(created.User.ID, "/invitation")

	// An address needs email to be set up.
	rec = e.do(t, reqOpts{method: "POST", path: path, body: `{"email":"anna@example.com"}`, cookie: c})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "mail_not_configured" {
		t.Fatalf("while mail is off: %d %s", rec.Code, rec.Body)
	}

	// Without an address the new link is only shown, and the old one stops working.
	rec = e.do(t, reqOpts{method: "POST", path: path, body: `{}`, cookie: c})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "emailedTo") {
		t.Fatalf("renew: %d %s", rec.Code, rec.Body)
	}

	var renewed invitationResultJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &renewed); err != nil {
		t.Fatal(err)
	}

	if renewed.Invitation.Token == "" || renewed.Invitation.Token == created.Invitation.Token {
		t.Fatalf("token %q", renewed.Invitation.Token)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/invitations/check", body: `{"token":"` + created.Invitation.Token + `"}`})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("old link: %d %s", rec.Code, rec.Body)
	}

	// With email set up, the link goes to the given address.
	e.putMail(t, c, mailBody)

	rec = e.do(t, reqOpts{method: "POST", path: path, body: `{"email":"x"}`, cookie: c})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad address: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: path, body: `{"email":"Anna@Example.com"}`, cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"emailedTo":"anna@example.com"`) {
		t.Fatalf("renew by email: %d %s", rec.Code, rec.Body)
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &renewed); err != nil {
		t.Fatal(err)
	}

	if err := e.outbox.Process(t.Context()); err != nil {
		t.Fatal(err)
	}

	msgs := e.mailSent.messages()
	if last := msgs[len(msgs)-1]; last.To != "anna@example.com" || !strings.Contains(last.Body, testPublicURL+"/#/invite/"+renewed.Invitation.Token) {
		t.Fatalf("invitation email: %+v", last)
	}

	// The list shows the invitation's address as unconfirmed and no login yet.
	acc := e.findUser(t, c, "anna")
	if acc.Email != "" || acc.UnconfirmedEmail != "anna@example.com" || acc.LastLoginAt != nil || acc.InviteEnd == nil {
		t.Fatalf("listed %+v", acc)
	}

	// Without an address, the open invitation's address is kept.
	rec = e.do(t, reqOpts{method: "POST", path: path, body: `{}`, cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"emailedTo":"anna@example.com"`) {
		t.Fatalf("renew again: %d %s", rec.Code, rec.Body)
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &renewed); err != nil {
		t.Fatal(err)
	}

	// Accepting confirms the address and records the login.
	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/invitations/accept", body: `{"token":"` + renewed.Invitation.Token + `","password":"` + apiPassword + `"}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}

	acc = e.findUser(t, c, "anna")
	if acc.Email != "anna@example.com" || acc.UnconfirmedEmail != "" || acc.LastLoginAt == nil || acc.Invited {
		t.Fatalf("after accept %+v", acc)
	}

	// An account with a password needs a reset instead.
	rec = e.do(t, reqOpts{method: "POST", path: path, body: `{}`, cookie: c})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "not_invited" {
		t.Fatalf("accepted account: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: userPath(999, "/invitation"), body: `{}`, cookie: c})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown account: %d %s", rec.Code, rec.Body)
	}
}

func (e *apiEnv) findUser(t *testing.T, c *http.Cookie, name string) accountJSON {
	t.Helper()

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: c})
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	var out accountListJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}

	for _, a := range out.Users {
		if a.Username == name {
			return a
		}
	}

	t.Fatalf("no user %q in %s", name, rec.Body)

	return accountJSON{}
}
