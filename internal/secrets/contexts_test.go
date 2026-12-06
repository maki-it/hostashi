// SPDX-License-Identifier: AGPL-3.0-or-later

package secrets

import "testing"

// TestContextsStable: values sealed by earlier releases open only with the
// same context, so these strings never change.
func TestContextsStable(t *testing.T) {
	for got, want := range map[string]string{
		SMTPContext:                 "smtp",
		TOTPContext(7):              "totp:user:7",
		GitContext(3, GitToken):     "git-token:site:3",
		GitContext(3, GitKey):       "git-key:site:3",
		GitContext(3, GitHook):      "git-hook:site:3",
		AppEnvContext(3, "API_KEY"): "app-env:site:3:API_KEY",
		DBServerContext(2):          "db-server:2",
		DNSAccountContext(5):        "dns-account:5",
	} {
		if got != want {
			t.Errorf("context %q, want %q", got, want)
		}
	}
}
