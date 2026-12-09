// SPDX-License-Identifier: AGPL-3.0-or-later

package secrets

import "strconv"

// Contexts of the sealed values in the panel database. A sealed value opens
// only with the context it was sealed with, so the code that seals a value
// and the instance migration (ADR-0094), which opens every value with the
// old server's key and seals it again with the new one, build it here.

// SMTPContext seals the password of the mail relay (ADR-0044).
const SMTPContext = "smtp"

// TOTPContext seals a user's TOTP seed, also the pending one while it is
// being replaced.
func TOTPContext(userID int64) string { return "totp:user:" + strconv.FormatInt(userID, 10) }

// Git secrets of a site (ADR-0062).
const (
	GitToken = "token"
	GitKey   = "key"
	GitHook  = "hook"
)

// GitContext seals a site's Git token, deploy key or webhook secret.
func GitContext(siteID int64, what string) string {
	return "git-" + what + ":site:" + strconv.FormatInt(siteID, 10)
}

// AppEnvContext seals the value of one environment variable of a site's app.
func AppEnvContext(siteID int64, name string) string {
	return "app-env:site:" + strconv.FormatInt(siteID, 10) + ":" + name
}

// DBServerContext seals the admin password of an external database server.
func DBServerContext(id int64) string { return "db-server:" + strconv.FormatInt(id, 10) }

// DNSAccountContext seals the credentials of a DNS provider account.
func DNSAccountContext(id int64) string { return "dns-account:" + strconv.FormatInt(id, 10) }

// DKIMRSA is the DKIM key type of a site's domain (ADR-0097); the
// context names it so that another type can follow.
const DKIMRSA = "rsa"

// DKIMContext seals one DKIM private key of a domain of a site.
func DKIMContext(siteID int64, domain, alg string) string {
	return "dkim-" + alg + ":site:" + strconv.FormatInt(siteID, 10) + ":" + domain
}
