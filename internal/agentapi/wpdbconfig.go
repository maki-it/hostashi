// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// Pointing an existing WordPress at a database of this server, for a site
// moved from another server (CloudPanel import, ADR-0026): hostashi-wp@
// <site> keeps a copy of wp-config.php below the home, then sets DB_NAME,
// DB_USER, DB_HOST and DB_PASSWORD. Its run is reported by
// site.wordpress.status like a quick install.
var WPDBConfigStart = agentrpc.Op[WPDBConfigRequest, WPInstallStatus]{Name: "site.wordpress.dbconfig"}

// WPDBHost is the only DB_HOST the panel writes: the local MariaDB over
// its socket, like a quick install.
const WPDBHost = "localhost"

// WPDBConfigRequest sets the database of a site's wp-config.php.
type WPDBConfigRequest struct {
	Site string `json:"site"`
	// PHP is the site's PHP version; its CLI runs WP-CLI.
	PHP string `json:"php"`
	// WebDir is the document root below htdocs.
	WebDir   string `json:"webDir,omitempty"`
	Database string `json:"database"`
	User     string `json:"user"`
	// Backup is the name of the copy of wp-config.php, below
	// CloudPanelWPConfigBackupDir in the home (LeftoverWPConfigRe).
	Backup string `json:"backup"`
	// Password is the user's new password; it reaches the unit as a
	// credential.
	Password string `json:"password"`
}

// Validate checks every field.
func (r WPDBConfigRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	if err := ValidatePHPVersion(r.PHP); err != nil {
		return err
	}

	if err := ValidateWebDir(r.WebDir); err != nil {
		return err
	}

	if err := ValidateDBName(r.Database); err != nil {
		return err
	}

	if err := ValidateDBUser(r.User); err != nil {
		return err
	}

	if !LeftoverWPConfigRe.MatchString(r.Backup) {
		return errors.New("wordpress: the backup name must be wp-config-<UTC time>.php")
	}

	return ValidateWPPassword(r.Password)
}
