// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/store"
)

type createdUser struct {
	User       accountJSON    `json:"user"`
	Invitation invitationJSON `json:"invitation"`
}

func (e *apiEnv) createUser(t *testing.T, c *http.Cookie, name, role string) createdUser {
	t.Helper()

	rec := e.do(t, reqOpts{
		method: "POST", path: "/api/v1/users", cookie: c,
		body: `{"username":"` + name + `","role":"` + role + `"}`,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user: %d %s", rec.Code, rec.Body)
	}

	var out createdUser
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}

	return out
}

func userPath(id int64, rest string) string {
	return "/api/v1/users/" + strconv.FormatInt(id, 10) + rest
}

func TestUsersOverHTTP(t *testing.T) {
	e := newAPI(t)
	c := e.adminCookie(t)

	anna := e.createUser(t, c, "anna", "manager")
	if anna.User.Role != "manager" || !anna.User.Invited || anna.Invitation.Token == "" {
		t.Fatalf("created %+v", anna)
	}

	// The list never carries a secret.
	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: c})
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), anna.Invitation.Token) ||
		!strings.Contains(rec.Body.String(), `"username":"anna"`) || !strings.Contains(rec.Body.String(), `"username":"kim"`) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	for _, c2 := range []struct {
		body, code string
		status     int
	}{
		{`{"username":"anna","role":"user"}`, "user_exists", http.StatusConflict},
		{`{"username":"bob","role":"root"}`, "invalid_argument", http.StatusUnprocessableEntity},
		{`{"username":"Bad Name","role":"user"}`, "invalid_argument", http.StatusUnprocessableEntity},
	} {
		rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/users", cookie: c, body: c2.body})
		if rec.Code != c2.status || errCode(t, rec) != c2.code {
			t.Errorf("%s: %d %s", c2.body, rec.Code, rec.Body)
		}
	}

	// Check and accept the invitation; that logs anna in.
	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/invitations/check", body: `{"token":"` + anna.Invitation.Token + `"}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"anna"`) {
		t.Fatalf("check: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{
		method: "POST", path: "/api/v1/invitations/accept",
		body: `{"token":"` + anna.Invitation.Token + `","password":"` + apiPassword + `"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}

	annaCookie := sessionCookieOf(t, rec)

	rec = e.do(t, reqOpts{
		method: "POST", path: "/api/v1/invitations/accept",
		body: `{"token":"` + anna.Invitation.Token + `","password":"` + apiPassword + `"}`,
	})
	if rec.Code != http.StatusNotFound || errCode(t, rec) != "invitation_invalid" {
		t.Fatalf("second accept: %d %s", rec.Code, rec.Body)
	}

	// A manager without a second factor can only set one up (ADR-0035).
	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: annaCookie})
	if rec.Code != http.StatusForbidden || errCode(t, rec) != "second_factor_required" {
		t.Fatalf("manager without second factor: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/auth/me", cookie: annaCookie})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"secondFactor":false,"secondFactorRequired":true`) {
		t.Fatalf("me without second factor: %d %s", rec.Code, rec.Body)
	}

	e.giveSecondFactor(t, "anna")

	// A manager cannot manage users.
	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: annaCookie})
	if rec.Code != http.StatusForbidden || errCode(t, rec) != "forbidden" {
		t.Fatalf("manager lists users: %d %s", rec.Code, rec.Body)
	}

	// Kim cannot change their own account.
	kimID := int64(1)
	for _, o := range []reqOpts{
		{method: "PUT", path: userPath(kimID, ""), body: `{"role":"user"}`},
		{method: "DELETE", path: userPath(kimID, "")},
		{method: "POST", path: userPath(kimID, "/reset")},
	} {
		o.cookie = c
		if rec := e.do(t, o); rec.Code != http.StatusConflict || errCode(t, rec) != "own_account" {
			t.Errorf("%s %s: %d %s", o.method, o.path, rec.Code, rec.Body)
		}
	}

	// Disabling anna ends her session.
	rec = e.do(t, reqOpts{method: "PUT", path: userPath(anna.User.ID, ""), cookie: c, body: `{"disabled":true}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"disabled":true`) {
		t.Fatalf("disable: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/auth/me", cookie: annaCookie}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("disabled session: %d %s", rec.Code, rec.Body)
	}

	for _, o := range []reqOpts{
		{method: "PUT", path: userPath(anna.User.ID, ""), body: `{}`},
		{method: "PUT", path: userPath(99, ""), body: `{"role":"user"}`},
		{method: "GET", path: "/api/v1/users/abc"},
		{method: "GET", path: "/api/v1/users/0"},
	} {
		o.cookie = c
		if rec := e.do(t, o); rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s", o.method, o.path, rec.Code, rec.Body)
		}
	}

	// Reset returns a new link; delete removes the account.
	rec = e.do(t, reqOpts{method: "POST", path: userPath(anna.User.ID, "/reset"), cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("reset: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: userPath(anna.User.ID, ""), cookie: c}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: userPath(anna.User.ID, ""), cookie: c}); rec.Code != http.StatusNotFound {
		t.Fatalf("deleted user: %d %s", rec.Code, rec.Body)
	}
}

func TestLastAdminOverHTTP(t *testing.T) {
	e := newAPI(t)
	c := e.adminCookie(t)

	bob := e.createUser(t, c, "bob", "admin")

	rec := e.do(t, reqOpts{
		method: "POST", path: "/api/v1/invitations/accept",
		body: `{"token":"` + bob.Invitation.Token + `","password":"` + apiPassword + `"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}

	bobCookie := sessionCookieOf(t, rec)
	e.giveSecondFactor(t, "bob")

	// Bob demotes Kim; then Kim, now a manager, cannot touch users, and Bob
	// cannot be removed because he is the last admin.
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(1, ""), cookie: bobCookie, body: `{"role":"manager"}`}); rec.Code != http.StatusOK {
		t.Fatalf("demote: %d %s", rec.Code, rec.Body)
	}

	// The role change ended Kim's session.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: c}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("old session: %d %s", rec.Code, rec.Body)
	}

	// Kim, now a manager, cannot change Bob back. Kim's test passkey would
	// refuse the password login, so it goes and comes back after it.
	if err := e.st.RawExec(t.Context(), `DELETE FROM passkeys WHERE user_id = 1`); err != nil {
		t.Fatal(err)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/auth/login", body: `{"username":"kim","password":"` + apiPassword + `"}`})
	kimCookie := sessionCookieOf(t, rec)
	e.giveSecondFactor(t, "kim")

	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(bob.User.ID, ""), cookie: kimCookie, body: `{"role":"user"}`}); rec.Code != http.StatusForbidden || errCode(t, rec) != "forbidden" {
		t.Fatalf("manager demotes admin: %d %s", rec.Code, rec.Body)
	}

	// Through the API an admin always acts on someone else, so at least
	// the acting admin stays; the store's last-admin guard is the second
	// line (tested in internal/store). Self changes are refused here.
	for _, o := range []reqOpts{
		{method: "PUT", path: userPath(bob.User.ID, ""), body: `{"disabled":true}`},
		{method: "DELETE", path: userPath(bob.User.ID, "")},
	} {
		o.cookie = bobCookie
		if rec := e.do(t, o); errCode(t, rec) != "own_account" {
			t.Errorf("%s: %d %s", o.method, rec.Code, rec.Body)
		}
	}
}

func TestGrantsOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{
		method: "POST", path: "/api/v1/sites", cookie: c,
		body: `{"name":"alpha","domains":["alpha.example"]}`,
	}); rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
		t.Fatalf("create site: %d %s", rec.Code, rec.Body)
	}

	u := e.createUser(t, c, "anna", "user")

	rec := e.do(t, reqOpts{method: "PUT", path: userPath(u.User.ID, "/grants"), cookie: c, body: `{"sites":["alpha"]}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `["alpha"]`) {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: userPath(u.User.ID, "/grants"), cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `["alpha"]`) {
		t.Fatalf("read grants: %d %s", rec.Code, rec.Body)
	}

	// The account list names the granted sites of users and agencies; the
	// admin reaches every site and carries no list.
	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: c})
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	var list struct {
		Users []struct {
			Username string    `json:"username"`
			Sites    *[]string `json:"sites"`
		} `json:"users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}

	for _, x := range list.Users {
		switch {
		case x.Username == "anna" && (x.Sites == nil || !slices.Equal(*x.Sites, []string{"alpha"})):
			t.Errorf("anna's sites in the list: %v", x.Sites)
		case x.Username != "anna" && x.Sites != nil:
			t.Errorf("%s carries sites: %v", x.Username, *x.Sites)
		}
	}

	for _, c2 := range []struct {
		path, body, code string
	}{
		{userPath(u.User.ID, "/grants"), `{"sites":["missing"]}`, "invalid_argument"},
		{userPath(u.User.ID, "/grants"), `{}`, "invalid_argument"},
		{userPath(1, "/grants"), `{"sites":["alpha"]}`, "not_grantee"},
		{userPath(99, "/grants"), `{"sites":[]}`, "not_found"},
	} {
		rec := e.do(t, reqOpts{method: "PUT", path: c2.path, cookie: c, body: c2.body})
		if errCode(t, rec) != c2.code {
			t.Errorf("%s %s: %d %s", c2.path, c2.body, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "PUT", path: userPath(u.User.ID, "/grants"), cookie: c, body: `{"sites":[]}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sites":[]`) {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body)
	}
}

// TestUserPolicyOverHTTP requires a second factor of every account
// (ADR-0035, addendum 1).
func TestUserPolicyOverHTTP(t *testing.T) {
	e := newAPI(t)
	c := e.adminCookie(t)

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/users/policy", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"requireSecondFactor":false`) {
		t.Fatalf("default policy: %d %s", rec.Code, rec.Body)
	}

	bob := e.createUser(t, c, "bob", "user")

	rec = e.do(t, reqOpts{
		method: "POST", path: "/api/v1/invitations/accept",
		body: `{"token":"` + bob.Invitation.Token + `","password":"` + apiPassword + `"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}

	bobCookie := sessionCookieOf(t, rec)

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/auth/me", cookie: bobCookie})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"secondFactor":false,"secondFactorRequired":false`) {
		t.Fatalf("me before: %d %s", rec.Code, rec.Body)
	}

	for _, body := range []string{`{}`, `{"requireSecondFactor":"yes"}`} {
		rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/users/policy", cookie: c, body: body})
		if rec.Code != http.StatusUnprocessableEntity && rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/users/policy", cookie: c, body: `{"requireSecondFactor":true}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"requireSecondFactor":true`) {
		t.Fatalf("turn on: %d %s", rec.Code, rec.Body)
	}

	// Bob is led to the setup and can do nothing else until then.
	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/auth/me", cookie: bobCookie})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"secondFactor":false,"secondFactorRequired":true`) {
		t.Fatalf("me after: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/account/notifications", cookie: bobCookie})
	if rec.Code != http.StatusForbidden || errCode(t, rec) != "second_factor_required" {
		t.Fatalf("notifications without second factor: %d %s", rec.Code, rec.Body)
	}

	// The admin who turned it on still works.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: c}); rec.Code != http.StatusOK {
		t.Fatalf("admin after: %d %s", rec.Code, rec.Body)
	}

	e.giveSecondFactor(t, "bob")

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/account/notifications", cookie: bobCookie}); rec.Code != http.StatusOK {
		t.Fatalf("notifications with second factor: %d %s", rec.Code, rec.Body)
	}

	// Only admins read or change the policy.
	for _, o := range []reqOpts{
		{method: "GET", path: "/api/v1/users/policy"},
		{method: "PUT", path: "/api/v1/users/policy", body: `{"requireSecondFactor":false}`},
	} {
		o.cookie = bobCookie
		if rec := e.do(t, o); rec.Code != http.StatusForbidden || errCode(t, rec) != "forbidden" {
			t.Errorf("user %s: %d %s", o.method, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/users/policy", cookie: c, body: `{"requireSecondFactor":false}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"requireSecondFactor":false`) {
		t.Fatalf("turn off: %d %s", rec.Code, rec.Body)
	}
}

// TestAgencyOverHTTP walks an agency account (ADR-0088): it needs a second
// factor, sees only its granted sites, does a manager's site work there and
// gets the 404 of a missing site for the others.
func TestAgencyOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	for _, name := range []string{"alpha", "beta"} {
		if rec := e.do(t, reqOpts{
			method: "POST", path: "/api/v1/sites", cookie: c,
			body: `{"name":"` + name + `","domains":["` + name + `.example"]}`,
		}); rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
			t.Fatalf("create site %s: %d %s", name, rec.Code, rec.Body)
		}
	}

	u := e.createUser(t, c, "ada", "agency")
	if u.User.Role != "agency" {
		t.Fatalf("role %q", u.User.Role)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(u.User.ID, "/grants"), cookie: c, body: `{"sites":["alpha"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{
		method: "POST", path: "/api/v1/invitations/accept",
		body: `{"token":"` + u.Invitation.Token + `","password":"` + apiPassword + `"}`,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("accept: %d %s", rec.Code, rec.Body)
	}

	ada := sessionCookieOf(t, rec)

	// Like a manager, an agency must set up a second factor first.
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites", cookie: ada}); rec.Code != http.StatusForbidden || errCode(t, rec) != "second_factor_required" {
		t.Fatalf("without second factor: %d %s", rec.Code, rec.Body)
	}

	e.giveSecondFactor(t, "ada")

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites", cookie: ada})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"alpha"`) || strings.Contains(rec.Body.String(), `"beta"`) {
		t.Fatalf("site list: %d %s", rec.Code, rec.Body)
	}

	for _, o := range []reqOpts{
		{method: "GET", path: "/api/v1/sites/beta"},
		{method: "DELETE", path: "/api/v1/sites/beta"},
		{method: "PUT", path: "/api/v1/sites/beta/disabled", body: `{"disabled":true}`},
	} {
		o.cookie = ada
		if rec := e.do(t, o); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d %s, want 404", o.method, o.path, rec.Code, rec.Body)
		}
	}

	for _, o := range []reqOpts{
		{method: "GET", path: "/api/v1/users"},
		{method: "GET", path: "/api/v1/audit"},
		{method: "PUT", path: "/api/v1/sites/alpha/limits", body: `{}`},
	} {
		o.cookie = ada
		if rec := e.do(t, o); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s: %d %s, want 403", o.method, o.path, rec.Code, rec.Body)
		}
	}

	// Creating sites: none until an admin sets a maximum; granted sites
	// count against it (ADR-0088).
	create := func(name, extra string) *httptest.ResponseRecorder {
		return e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: ada, body: `{"name":"` + name + `","domains":["` + name + `.example"]` + extra + `}`})
	}

	if rec := create("gamma", ""); rec.Code != http.StatusConflict || errCode(t, rec) != "site_limit_reached" {
		t.Fatalf("without a maximum: %d %s", rec.Code, rec.Body)
	}

	for _, bad := range []string{`{"maxSites":-1}`, `{"maxSites":1001}`} {
		if rec := e.do(t, reqOpts{method: "PUT", path: userPath(u.User.ID, ""), cookie: c, body: bad}); rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", bad, rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(u.User.ID, ""), cookie: c, body: `{"maxSites":2}`}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"maxSites":2`) {
		t.Fatalf("set maximum: %d %s", rec.Code, rec.Body)
	}

	if rec := create("gamma", `,"pool":"default"`); rec.Code != http.StatusForbidden {
		t.Errorf("agency chooses a pool: %d %s", rec.Code, rec.Body)
	}

	if rec := create("gamma", ""); rec.Code != http.StatusCreated {
		t.Fatalf("create within the maximum: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/gamma", cookie: ada}); rec.Code != http.StatusOK {
		t.Errorf("own new site: %d %s", rec.Code, rec.Body)
	}

	if rec := create("delta", ""); rec.Code != http.StatusConflict || errCode(t, rec) != "site_limit_reached" {
		t.Errorf("over the maximum: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/auth/me", cookie: ada}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"siteQuota":{"held":2,"max":2}`) {
		t.Errorf("me: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/auth/me", cookie: c}); strings.Contains(rec.Body.String(), "siteQuota") {
		t.Errorf("admin me has a quota: %s", rec.Body)
	}

	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "user.update"}, 0, 5)
	if err != nil || len(entries) == 0 || !strings.Contains(string(entries[0].Diff), `"maxSites"`) {
		t.Errorf("audit of the maximum: %+v, %v", entries, err)
	}

	// A change to user keeps the grants, a change to manager ends them.
	for _, step := range []struct {
		role   string
		grants string
	}{{"user", `["alpha","gamma"]`}, {"agency", `["alpha","gamma"]`}, {"manager", `[]`}} {
		if rec := e.do(t, reqOpts{method: "PUT", path: userPath(u.User.ID, ""), cookie: c, body: `{"role":"` + step.role + `"}`}); rec.Code != http.StatusOK {
			t.Fatalf("role %s: %d %s", step.role, rec.Code, rec.Body)
		}

		rec := e.do(t, reqOpts{method: "GET", path: userPath(u.User.ID, "/grants"), cookie: c})
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sites":`+step.grants) {
			t.Fatalf("grants as %s: %d %s", step.role, rec.Code, rec.Body)
		}
	}
}

// TestCreateUserWithSites grants sites in the same request that creates
// the account; a bad site or a role that reaches every site creates
// nothing.
func TestCreateUserWithSites(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	for _, name := range []string{"alpha", "beta"} {
		if rec := e.do(t, reqOpts{
			method: "POST", path: "/api/v1/sites", cookie: c,
			body: `{"name":"` + name + `","domains":["` + name + `.example"]}`,
		}); rec.Code != http.StatusCreated && rec.Code != http.StatusAccepted {
			t.Fatalf("create site %s: %d %s", name, rec.Code, rec.Body)
		}
	}

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/users", cookie: c, body: `{"username":"anna","role":"user","sites":["beta","alpha"]}`})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	var out createdUser
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(out.User.Sites, []string{"alpha", "beta"}) || out.Invitation.Token == "" {
		t.Fatalf("created %+v", out)
	}

	rec = e.do(t, reqOpts{method: "GET", path: userPath(out.User.ID, "/grants"), cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `["alpha","beta"]`) {
		t.Fatalf("grants: %d %s", rec.Code, rec.Body)
	}

	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "user.create"}, 0, 5)
	if err != nil || len(entries) != 1 || !strings.Contains(string(entries[0].Detail), `"sites":"alpha beta"`) {
		t.Errorf("audit: %+v, %v", entries, err)
	}

	many := make([]string, store.MaxGrantsPerUser+1)
	for i := range many {
		many[i] = "s" + strconv.Itoa(i)
	}

	tooMany, _ := json.Marshal(map[string]any{"username": "zoe", "role": "user", "sites": many})

	for _, c2 := range []struct {
		body, code string
	}{
		{`{"username":"bob","role":"agency","sites":["alpha","missing"]}`, "invalid_argument"},
		{`{"username":"bob","role":"manager","sites":["alpha"]}`, "not_grantee"},
		{`{"username":"bob","role":"admin","sites":["alpha"]}`, "not_grantee"},
		{`{"username":"anna","role":"user","sites":["alpha"]}`, "user_exists"},
		{string(tooMany), "invalid_argument"},
	} {
		rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/users", cookie: c, body: c2.body})
		if errCode(t, rec) != c2.code {
			t.Errorf("%.60s: %d %s", c2.body, rec.Code, rec.Body)
		}
	}

	// None of the failed requests left an account behind.
	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/users", cookie: c})
	if strings.Contains(rec.Body.String(), `"bob"`) || strings.Contains(rec.Body.String(), `"zoe"`) {
		t.Fatalf("left behind: %s", rec.Body)
	}

	// A manager without sites is still fine, and an empty list too.
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/users", cookie: c, body: `{"username":"max","role":"manager","sites":[]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("manager: %d %s", rec.Code, rec.Body)
	}
}
