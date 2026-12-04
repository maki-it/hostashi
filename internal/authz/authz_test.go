// SPDX-License-Identifier: AGPL-3.0-or-later

package authz_test

import (
	"slices"
	"testing"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
)

func TestAdminMayDoEverything(t *testing.T) {
	for _, a := range authz.Actions() {
		if !authz.Allowed(authz.RoleAdmin, a) {
			t.Errorf("admin may not %s", a)
		}
	}
}

func TestUnknownIsDenied(t *testing.T) {
	cases := []struct {
		role   authz.Role
		action authz.Action
	}{
		{"", "sites:read"},
		{"Admin", "sites:read"},
		{"root", "sites:read"},
		{authz.RoleAdmin, ""},
		{authz.RoleAdmin, "sites:*"},
		{authz.RoleAdmin, "users:delete"},
	}

	for _, c := range cases {
		if authz.Allowed(c.role, c.action) {
			t.Errorf("Allowed(%q, %q) = true", c.role, c.action)
		}
	}
}

// The decisions of ADR-0035, spelled out so a change of the table shows up
// here as well.
func TestDecidedRules(t *testing.T) {
	never := map[authz.Role][]authz.Action{
		authz.RoleManager: {
			authz.UsersRead, authz.UsersWrite, authz.SettingsWrite, "firewall:write", "backups.server:write",
			"migrations:write", "doctor:read", "sites.snippets:write", "limits.presets:write", "web:sync", "profiles:write",
		},
		authz.RoleUser: {
			authz.UsersRead, authz.SettingsRead, "sites:create", "sites:delete", "sites.domains:write",
			"sites.tls:write", "sites.disabled:write", "sites.programs:write", "sites.php.mode:write", "limits:write",
			"sites.snippets:write", "parked:write", "pages:write", "backups.server:read", "firewall:read",
			"sites.pagecache.size:write", "sites.type:write", "sites.account:delete", "sites.backups.exclusion:write",
		},
	}

	for role, actions := range never {
		for _, a := range actions {
			if authz.Allowed(role, a) {
				t.Errorf("%s may %s", role, a)
			}
		}
	}

	userMay := []authz.Action{
		"sites:list", "overview.sites:read", "sites:read", "sites.php:write", "sites.maintenance:write", "limits:read",
		"cron:write", "ssh:write", "databases:write", "databases:delete", "backups:read", "backups:restore",
		"sites.pagecache:write", "sites.pagecache:purge", "sites.web:write", "sites.redirect:write", "sites.proxy:write", "sites.app:write", "sites.app.env:read", "sites.headers:write", "sites.access:write",
	}
	for _, a := range userMay {
		if !authz.Allowed(authz.RoleUser, a) {
			t.Errorf("user may not %s", a)
		}
	}

	for _, a := range []authz.Action{"sites:create", "sites.domains:write", "limits:write", "sites:delete", "sites.pagecache.size:write", "sites.type:write", "sites.account:delete"} {
		if !authz.Allowed(authz.RoleManager, a) {
			t.Errorf("manager may not %s", a)
		}
	}
}

// The decisions of ADR-0088: an agency does a manager's site work on its
// granted sites, and nothing that spans the server or other sites.
func TestAgencyRules(t *testing.T) {
	may := []authz.Action{
		"sites:list", "sites:read", "sites:delete", "sites.domains:write", "sites.www:write", "sites.tls:write",
		"sites.disabled:write", "sites.type:write", "sites.account:delete", "sites.git:write", "sites.deploy",
		"sites.malware:manage", "sites:create", "sites:clone", "sites.clone:refresh", "sites.pagecache.size:write", "sites.objectcache.size:write",
		"backups:read", "backups:restore", "sites.backups.exclusion:write", "files:write", "databases:write", "cron:write", "ssh:write", "sites.logs:read",
		// Its own parked domains only, checked by the handlers (addendum 1).
		"sites:park", "parked:read", "parked:write",
	}
	for _, a := range may {
		if !authz.Allowed(authz.RoleAgency, a) {
			t.Errorf("agency may not %s", a)
		}
	}

	never := []authz.Action{
		authz.UsersRead, authz.UsersWrite, authz.SettingsRead, authz.SettingsWrite, "limits:write", "limits.presets:read",
		"sites.programs:write", "sites.php.mode:write", "sites.proxy.private:write",
		"pages:write", "pools:read", "sites.snippets:write", "sites.tls.challenge:write", "sites.realip.ranges:write", "sites:move",
		"backups.server:read", "backups.server:write", "backups.server:restore", "audit:read", "usage:read", "firewall:read",
		"services:read", "system:read", "doctor:read", "metrics:read",
	}
	for _, a := range never {
		if authz.Allowed(authz.RoleAgency, a) {
			t.Errorf("agency may %s", a)
		}
	}

	if authz.SeesAllSites(authz.RoleAgency) {
		t.Error("an agency sees all sites")
	}

	if !authz.NeedsSecondFactor(authz.RoleAgency) {
		t.Error("an agency needs no second factor")
	}
}

// What an agency may do beyond a user is a manager's right too, so the
// agency stays between the two.
func TestAgencyBetweenUserAndManager(t *testing.T) {
	for _, a := range authz.Actions() {
		if authz.Allowed(authz.RoleUser, a) && !authz.Allowed(authz.RoleAgency, a) {
			t.Errorf("a user may %s, an agency not", a)
		}

		if authz.Allowed(authz.RoleAgency, a) && !authz.Allowed(authz.RoleManager, a) {
			t.Errorf("an agency may %s, a manager not", a)
		}
	}
}

// The actions of a user and an agency on one site must be site actions, or
// a grant would not limit them.
func TestUserActionsAreSiteBound(t *testing.T) {
	unbound := []authz.Action{"sites:list", "overview.sites:read", "databases:list", "db_servers:list", "php.versions:read", "node:read", "python:read", "ssh.hostkeys:read", "pages:read", "profiles:read", authz.MCPUse}

	for _, a := range authz.Actions() {
		r, _ := authz.Lookup(a)
		for _, role := range []authz.Role{authz.RoleUser, authz.RoleAgency} {
			// An agency's new site is granted to it, up to its maximum.
			if role == authz.RoleAgency && a == "sites:create" {
				continue
			}

			// Parked domains belong to no site; an agency reaches its own
			// only, which the handlers check (ADR-0088 addendum 1).
			if role == authz.RoleAgency && (a == "parked:read" || a == "parked:write") {
				continue
			}

			if authz.Allowed(role, a) && !r.Site && !slices.Contains(unbound, a) {
				t.Errorf("%s action %s is not bound to a site", role, a)
			}
		}
	}
}

// Every token scope is needed by an action, and every action names a scope
// of the catalog or none.
func TestTableMatchesScopes(t *testing.T) {
	scopes := map[string]bool{}
	for _, s := range auth.Scopes() {
		scopes[s.Name] = false
	}

	for _, a := range authz.Actions() {
		s := authz.ScopeOf(a)
		if s == "" {
			if !authz.SessionOnly(a) {
				t.Errorf("action %s without scope is not session-only", a)
			}

			continue
		}

		if _, ok := scopes[s]; !ok {
			t.Errorf("action %s names unknown scope %s", a, s)
		}

		scopes[s] = true
	}

	for s, used := range scopes {
		if !used {
			t.Errorf("scope %s has no action", s)
		}
	}
}

func TestRoleScopes(t *testing.T) {
	user := authz.RoleScopes(authz.RoleUser)
	for _, s := range []string{"firewall:write", "migrations:write", "sites.snippets:write", "doctor:read", "metrics:read"} {
		if slices.Contains(user, s) {
			t.Errorf("user offered %s", s)
		}
	}

	if !slices.Contains(user, "cron:write") {
		t.Error("user not offered cron:write")
	}

	if got := authz.RoleScopes(authz.RoleAdmin); len(got) != len(auth.Scopes()) {
		t.Errorf("admin offered %d of %d scopes", len(got), len(auth.Scopes()))
	}
}

func TestForSiteToken(t *testing.T) {
	for a, want := range map[authz.Action]bool{
		"sites:read":          true,  // a site action
		"cron:write":          true,  // a site action
		"sites:list":          true,  // filtered list
		"overview.sites:read": true,  // filtered list
		"databases:list":      true,  // filtered list
		"sites:create":        false, // claims a name for all sites
		"firewall:read":       false, // server
		"parked:write":        false, // spans all sites
		authz.UsersWrite:      false, // session only, no scope
		"unknown:action":      false,
		"sites.tls:write":     true, // a site action of managers
	} {
		if got := authz.ForSiteToken(a); got != want {
			t.Errorf("%s: %v, want %v", a, got, want)
		}
	}
}
