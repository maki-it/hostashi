// SPDX-License-Identifier: AGPL-3.0-or-later

package cpimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/pkg/sftp"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/statefile"
)

// Copying a whole home from another Hostashi server (ADR-0094) also reads
// the dump user's password on the old server, which its agent wrote next
// to the migration key, and the password hashes of the site's database
// users, which instance.db.adopt gives the users here.

// RemoteDBPassword is where the old server's agent keeps the dump user's
// password (migratekey.DBPasswordFile below migratekey.DefaultDir).
const RemoteDBPassword = "/etc/hostashi-ssh/migrate/db_password" //nolint:gosec // a path, not a password

// ErrNoAccounts: no finished copy of the site has accounts that wait.
var ErrNoAccounts = errors.New("cpimport: no database users read from the old server wait")

func accountsFile(id string) string { return "accounts-" + id + ".json" }

// remotePassword reads the dump user's password over SFTP, as root.
func remotePassword(c *sftp.Client, path string) (string, error) {
	f, err := c.Open(path)
	if err != nil {
		return "", fmt.Errorf("the dump user's password on the old server: %w", err)
	}
	defer f.Close()

	buf := make([]byte, 257)

	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return "", fmt.Errorf("the dump user's password on the old server: %w", err)
	}

	pw := strings.TrimSpace(string(buf[:n]))
	if err := agentapi.ValidateDBPassword(pw); err != nil || n > 256 {
		return "", errors.New("the dump user's password on the old server is not one the agent writes")
	}

	return pw, nil
}

// readAccounts reads the password hashes of users from the old server's
// MariaDB through the session's port forward.
func readAccounts(ctx context.Context, dial func(network, addr string) (net.Conn, error), password string, users []agentapi.InstanceDBUser) ([]agentapi.InstanceDBAccount, error) {
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd = agentapi.CloudPanelDBUser, password
	cfg.Net, cfg.Addr = "tcp", "127.0.0.1:3306"
	cfg.Timeout, cfg.ReadTimeout = 30*time.Second, 60*time.Second
	cfg.DialFunc = func(_ context.Context, network, addr string) (net.Conn, error) { return dial(network, addr) }

	conn, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("database users: %w", err)
	}

	db := sql.OpenDB(conn)
	defer db.Close()

	out := make([]agentapi.InstanceDBAccount, 0, len(users))

	for _, u := range users {
		a := agentapi.InstanceDBAccount{User: u.User, Database: u.Database}

		err := db.QueryRowContext(ctx,
			`SELECT COALESCE(JSON_VALUE(Priv, '$.plugin'), ''), COALESCE(JSON_VALUE(Priv, '$.authentication_string'), '')
			FROM mysql.global_priv WHERE User = ? AND Host = 'localhost'`, u.User).Scan(&a.Plugin, &a.Hash)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, fmt.Errorf("database user %s does not exist on the old server", u.User)
		}

		if err != nil {
			return nil, fmt.Errorf("database user %s: %w", u.User, err)
		}

		if err := a.Validate(); err != nil {
			return nil, err
		}

		out = append(out, a)
	}

	return out, nil
}

// writeAccounts keeps the hashes root-only next to the copy's record.
func writeAccounts(dir, id string, accounts []agentapi.InstanceDBAccount) error {
	raw, err := json.Marshal(accounts)
	if err != nil {
		return err
	}

	return statefile.Write(dir, accountsFile(id), raw)
}

// AdoptAccounts hands the hashes the newest finished copy of site read to
// adopt, then removes them. Without such a copy, or once taken, it
// answers ErrNoAccounts.
func (a *Agent) AdoptAccounts(site string, adopt func(agentapi.InstanceDBAccount) error) ([]string, error) {
	if err := agentapi.ValidateSiteUser(site); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	all, err := a.List(site)
	if err != nil {
		return nil, err
	}

	var newest *Import

	for i := range all {
		if all[i].Home && all[i].State == agentapi.ImportDone {
			newest = &all[i]

			break
		}
	}

	if newest == nil {
		return nil, ErrNoAccounts
	}

	name := accountsFile(newest.ID)

	raw, err := statefile.Read(a.Dir, name, owner(), maxRecord)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoAccounts
	}

	if err != nil {
		return nil, err
	}

	var accounts []agentapi.InstanceDBAccount
	if err := json.Unmarshal(raw, &accounts); err != nil {
		return nil, fmt.Errorf("cpimport: %s: %w", name, err)
	}

	done := make([]string, 0, len(accounts))

	for _, acc := range accounts {
		if err := acc.Validate(); err != nil {
			return done, err
		}

		if err := adopt(acc); err != nil {
			return done, fmt.Errorf("database user %s: %w", acc.User, err)
		}

		done = append(done, acc.User)
	}

	if err := os.Remove(filepath.Join(a.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return done, err
	}

	return done, nil
}
