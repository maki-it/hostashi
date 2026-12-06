// SPDX-License-Identifier: AGPL-3.0-or-later

package mariadb

import (
	"context"
	"fmt"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// migrationAccount is the read-only account the new server of an instance
// migration dumps the site databases through (ADR-0094): the same name
// and rights as the dump user of a CloudPanel server (ADR-0026 Part 2),
// reachable only over TCP on the loopback address, which is where the
// migration key's single port forward ends. Site users are
// 'name'@'localhost', so it never meets one of theirs.
const migrationAccount = "'" + agentapi.CloudPanelDBUser + "'@'127.0.0.1'"

// CreateMigrationUser creates the dump account of an instance migration
// with password, or gives an existing one the password and rights anew.
func (m *Manager) CreateMigrationUser(ctx context.Context, password string) error {
	pw, err := quotePassword(password)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if err := m.exec(ctx, "create migration user", "CREATE OR REPLACE USER "+migrationAccount+" IDENTIFIED BY "+pw); err != nil {
		return err
	}

	if err := m.exec(ctx, "grant migration user", "GRANT "+agentapi.CloudPanelDBGrant+" ON *.* TO "+migrationAccount); err != nil {
		m.undo(ctx, "DROP USER IF EXISTS "+migrationAccount)

		return fmt.Errorf("mariadb: %w", err)
	}

	return nil
}

// DropMigrationUser removes the dump account; a missing one is fine.
func (m *Manager) DropMigrationUser(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.exec(ctx, "drop migration user", "DROP USER IF EXISTS "+migrationAccount)
}

// AdoptUser creates a site database user with the password hash it had on
// the old server of an instance migration, with all privileges on its
// database like CreateUser; a user already registered for that database
// gets the hash again (final sync). The database must be one of site's.
func (m *Manager) AdoptUser(ctx context.Context, site string, a agentapi.InstanceDBAccount) error {
	if err := a.Validate(); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	d, ok := m.reg.dbs[a.Database]
	if !ok || d.Site != site {
		return ErrNotFound
	}

	acct, err := quoteAccount(a.User)
	if err != nil {
		return err
	}

	// Validate allows only the plugin names and hash characters, so the
	// literal needs no escaping.
	via := " IDENTIFIED VIA " + a.Plugin + " USING '" + a.Hash + "'"

	if db, ok := m.reg.users[a.User]; ok {
		if db != a.Database {
			return fmt.Errorf("%w: user %s belongs to database %s", ErrExists, a.User, db)
		}

		return m.exec(ctx, "set password hash", "ALTER USER "+acct+via)
	}

	grantOn, err := quoteGrantName(a.Database)
	if err != nil {
		return err
	}

	if err := m.exec(ctx, "create user", "CREATE USER "+acct+via); err != nil {
		return err
	}

	if err := m.exec(ctx, "grant", "GRANT ALL PRIVILEGES ON "+grantOn+".* TO "+acct); err != nil {
		m.undo(ctx, "DROP USER IF EXISTS "+acct)

		return err
	}

	before := m.reg.snapshot()

	d.Users = append(d.Users, a.User)
	m.reg.users[a.User] = a.Database

	if err := m.reg.commit(before); err != nil {
		m.undo(ctx, "DROP USER IF EXISTS "+acct)

		return err
	}

	return nil
}
