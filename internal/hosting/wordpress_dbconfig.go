// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

// ErrNoWPConfig: the site's document root has no wp-config.php.
var ErrNoWPConfig = errors.New("hosting: the site has no wp-config.php")

// WPDBConfigStart calls site.wordpress.dbconfig.
func (a RPCAgent) WPDBConfigStart(ctx context.Context, req agentapi.WPDBConfigRequest) (agentapi.WPInstallStatus, error) {
	return agentapi.WPDBConfigStart.Call(ctx, a.C, req)
}

// WordPressDatabaseStart is a started database configuration and the
// copy of wp-config.php it keeps, relative to the site's home.
type WordPressDatabaseStart struct {
	Status   agentapi.WPInstallStatus
	Database string
	User     string
	Host     string
	Backup   string
}

// SetWordPressDatabase points the WordPress of a site moved here at one of
// its databases on the local server (CloudPanel import, ADR-0026). The
// database user gets a new password, which only goes into wp-config.php;
// the previous file is kept below the home. The panel stores no
// passwords, so this is the only way to write a working one.
func (s *Service) SetWordPressDatabase(ctx context.Context, actor int64, name, database, user string) (WordPressDatabaseStart, error) {
	if s.wp == nil {
		return WordPressDatabaseStart{}, ErrNoWordPress
	}

	if err := agentapi.ValidateDBName(database); err != nil {
		return WordPressDatabaseStart{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if err := agentapi.ValidateDBUser(user); err != nil {
		return WordPressDatabaseStart{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return WordPressDatabaseStart{}, err
	}

	if site.Type != store.SiteTypePHP || site.PHP == "" {
		return WordPressDatabaseStart{}, ErrSiteType
	}

	if site.State != store.SiteActive {
		return WordPressDatabaseStart{}, ErrState
	}

	db, err := s.Database(ctx, database)
	if err != nil {
		return WordPressDatabaseStart{}, err
	}

	// Only a local database of this site, and one of its users.
	if db.Site != site.Name || db.Server != store.LocalDBServer {
		return WordPressDatabaseStart{}, ErrDatabaseNotFound
	}

	if err := s.userOf(ctx, database, user); err != nil {
		return WordPressDatabaseStart{}, err
	}

	cur, err := s.wp.WPInstallStatus(ctx, agentapi.WPStatusRequest{Site: site.Name, WebDir: site.WebDir})
	if err != nil {
		return WordPressDatabaseStart{}, err
	}

	if !cur.Config {
		return WordPressDatabaseStart{}, ErrNoWPConfig
	}

	if cur.State == agentapi.DeployRunning {
		return WordPressDatabaseStart{}, ErrState
	}

	pw := agentapi.GenerateDBPassword()
	backup := "wp-config-" + s.now().UTC().Format("20060102T150405Z") + ".php"
	req := agentapi.WPDBConfigRequest{
		Site: site.Name, PHP: site.PHP, WebDir: site.WebDir, Database: database, User: user, Backup: backup, Password: pw,
	}

	if err := req.Validate(); err != nil {
		return WordPressDatabaseStart{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	// The password changes first: a run that fails afterwards is started
	// again, with yet another password.
	if _, err := s.SetDatabaseUserPassword(ctx, actor, database, user, pw); err != nil {
		return WordPressDatabaseStart{}, err
	}

	st, err := s.wp.WPDBConfigStart(ctx, req)
	if err != nil {
		return WordPressDatabaseStart{}, err
	}

	s.audit(ctx, actor, "site.wordpress.database", site.Name, map[string]string{
		"database": database, "user": user, "host": agentapi.WPDBHost,
		"oldDatabase": cur.Database, "oldUser": cur.DBUser, "oldHost": cur.DBHost, "backup": backup,
	})

	return WordPressDatabaseStart{
		Status: st, Database: database, User: user, Host: agentapi.WPDBHost,
		Backup: agentapi.CloudPanelWPConfigBackupDir + "/" + backup,
	}, nil
}
