// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// ErrInstanceNotEmpty is returned when this panel already has sites: an
// instance is only imported into an empty one (ADR-0094).
var ErrInstanceNotEmpty = errors.New("store: this panel already has sites")

// ImportInstance replaces this panel's state with a snapshot that
// PrepareInstanceSnapshot readied (ADR-0094). The tables that move get the
// snapshot's rows with their ids, so references and sealed contexts stay
// valid; the tables that stay are emptied, as their rows would point at
// accounts and sites that are gone, except this panel's own state of the
// migration (Keep). Settings of this machine (its ACME
// account) are kept. All sessions end, also the one that started the
// import: the accounts are the old server's from now on.
//
// It runs in one transaction on the write connection and checks the foreign
// keys before it commits, so a panel sees the old state or the new one.
func (s *Store) ImportInstance(ctx context.Context, path string) (err error) {
	schema, err := s.SchemaVersion(ctx)
	if err != nil {
		return err
	}

	conn, err := s.w.Conn(ctx)
	if err != nil {
		return fmt.Errorf("store: import instance: %w", err)
	}

	defer func() { _ = conn.Close() }()

	// The pragma has no effect inside a transaction; the stay tables are
	// emptied before the rows they point at are replaced.
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("store: import instance: %w", err)
	}

	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "PRAGMA foreign_keys = ON") }()

	if _, err := conn.ExecContext(ctx, "ATTACH DATABASE ? AS mig", "file:"+path+"?"+url.Values{"mode": {"ro"}}.Encode()); err != nil {
		return fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	defer func() { _, _ = conn.ExecContext(context.WithoutCancel(ctx), "DETACH DATABASE mig") }()

	var v int
	if err := conn.QueryRowContext(ctx, "PRAGMA mig.user_version").Scan(&v); err != nil {
		return fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	if v != schema {
		return fmt.Errorf("%w: schema version %d, this panel has %d", ErrInstanceSnapshot, v, schema)
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: import instance: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var sites int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM main.sites`).Scan(&sites); err != nil {
		return fmt.Errorf("store: import instance: %w", err)
	}

	if sites > 0 {
		return ErrInstanceNotEmpty
	}

	order, err := insertOrder(ctx, tx)
	if err != nil {
		return err
	}

	// Guards against deleting rows (the append-only audit log, a database
	// server still in use) are lifted for this transaction and put back,
	// unchanged, before it commits; the guards on inserts stay in place.
	restore, err := dropDeleteTriggers(ctx, tx)
	if err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `CREATE TEMP TABLE own_audit AS SELECT * FROM main.audit_log`); err != nil {
		return fmt.Errorf("store: import instance: %w", err)
	}

	for _, name := range sortedTables(false) {
		if InstanceTables[name].Keep {
			continue
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+ident(name)); err != nil { //nolint:gosec // G202: checked identifier
			return fmt.Errorf("store: import instance: empty %s: %w", name, err)
		}
	}

	for _, name := range order {
		if name == "settings" {
			continue
		}

		if err := copyTable(ctx, tx, name); err != nil {
			return err
		}
	}

	if err := appendOwnAudit(ctx, tx); err != nil {
		return err
	}

	if err := copySettings(ctx, tx); err != nil {
		return err
	}

	for _, q := range restore {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("store: import instance: restore trigger: %w", err)
		}
	}

	if err := mainForeignKeysHold(ctx, tx); err != nil {
		return fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: import instance: %w", err)
	}

	return nil
}

// insertOrder returns the moving tables with every table after the tables
// it references, so the guards on inserts find the rows they look up.
func insertOrder(ctx context.Context, tx *sql.Tx) ([]string, error) {
	deps := map[string][]string{}

	for _, name := range sortedTables(true) {
		rows, err := tx.QueryContext(ctx, `SELECT DISTINCT "table" FROM pragma_foreign_key_list(?, 'main')`, name)
		if err != nil {
			return nil, fmt.Errorf("store: import instance: %s: %w", name, err)
		}

		for rows.Next() {
			var parent string
			if err := rows.Scan(&parent); err != nil {
				_ = rows.Close()

				return nil, fmt.Errorf("store: import instance: %s: %w", name, err)
			}

			if parent != name {
				deps[name] = append(deps[name], parent)
			}
		}

		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, fmt.Errorf("store: import instance: %s: %w", name, err)
		}
	}

	var (
		order []string
		state = map[string]int{} // 1 visiting, 2 done
		visit func(string) error
	)

	visit = func(n string) error {
		switch state[n] {
		case 1:
			return fmt.Errorf("store: import instance: foreign keys form a cycle at %s", n)
		case 2:
			return nil
		}

		state[n] = 1

		for _, p := range deps[n] {
			if err := visit(p); err != nil {
				return err
			}
		}

		state[n] = 2
		order = append(order, n)

		return nil
	}

	for _, name := range sortedTables(true) {
		if err := visit(name); err != nil {
			return nil, err
		}
	}

	return order, nil
}

// dropDeleteTriggers drops the triggers that fire on DELETE of a table in
// this panel and returns the statements that create them again.
func dropDeleteTriggers(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT name, sql FROM main.sqlite_schema WHERE type = 'trigger' AND sql LIKE '% DELETE ON %' ORDER BY name`)
	if err != nil {
		return nil, fmt.Errorf("store: import instance: %w", err)
	}

	var names, restore []string

	for rows.Next() {
		var n, q string
		if err := rows.Scan(&n, &q); err != nil {
			_ = rows.Close()

			return nil, fmt.Errorf("store: import instance: %w", err)
		}

		names, restore = append(names, n), append(restore, q)
	}

	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, fmt.Errorf("store: import instance: %w", err)
	}

	for _, n := range names {
		if _, err := tx.ExecContext(ctx, `DROP TRIGGER main.`+ident(n)); err != nil {
			return nil, fmt.Errorf("store: import instance: %w", err)
		}
	}

	return restore, nil
}

// appendOwnAudit puts this panel's own audit entries (installation, the
// pairing) after the old server's, with new ids. Their accounts are gone,
// so the entries keep the name in actor and lose the user id.
func appendOwnAudit(ctx context.Context, tx *sql.Tx) error {
	cols, err := tableColumns(ctx, tx, "audit_log")
	if err != nil {
		return err
	}

	var into, from []string

	for _, c := range cols {
		switch c {
		case "id":
			continue
		case "user_id":
			into, from = append(into, ident(c)), append(from, "NULL")
		default:
			into, from = append(into, ident(c)), append(from, ident(c))
		}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO main.audit_log (`+strings.Join(into, ", ")+`) SELECT `+ //nolint:gosec // G202: checked identifiers
		strings.Join(from, ", ")+` FROM temp.own_audit ORDER BY id`); err != nil {
		return fmt.Errorf("store: import instance: audit log: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DROP TABLE temp.own_audit`); err != nil {
		return fmt.Errorf("store: import instance: audit log: %w", err)
	}

	return nil
}

// copyTable replaces the rows of one moving table with the snapshot's. The
// columns are this panel's, named, so a column order that differs between
// the two files does not shift values.
func copyTable(ctx context.Context, tx *sql.Tx, name string) error {
	cols, err := tableColumns(ctx, tx, name)
	if err != nil {
		return err
	}

	quoted := make([]string, len(cols))
	for i, c := range cols {
		quoted[i] = ident(c)
	}

	list := strings.Join(quoted, ", ")

	if _, err := tx.ExecContext(ctx, `DELETE FROM main.`+ident(name)); err != nil { //nolint:gosec // G202: checked identifier
		return fmt.Errorf("store: import instance: %s: %w", name, err)
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO main.`+ident(name)+` (`+list+`) SELECT `+list+` FROM mig.`+ident(name)); err != nil { //nolint:gosec // G202: checked identifiers
		return fmt.Errorf("%w: %s: %w", ErrInstanceSnapshot, name, err)
	}

	return nil
}

func tableColumns(ctx context.Context, tx *sql.Tx, name string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM pragma_table_info(?, 'main') ORDER BY cid`, name)
	if err != nil {
		return nil, fmt.Errorf("store: import instance: %s: %w", name, err)
	}

	defer func() { _ = rows.Close() }()

	var cols []string

	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, fmt.Errorf("store: import instance: %s: %w", name, err)
		}

		cols = append(cols, c)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: import instance: %s: %w", name, err)
	}

	if len(cols) == 0 {
		return nil, fmt.Errorf("store: import instance: table %s has no columns", name)
	}

	return cols, nil
}

// copySettings replaces the settings that move; this machine's own keep
// their values, and the snapshot's of that kind are ignored.
func copySettings(ctx context.Context, tx *sql.Tx) error {
	own, err := settingKeys(ctx, tx, "main")
	if err != nil {
		return err
	}

	for _, k := range own {
		if settingStays(k) {
			continue
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM main.settings WHERE key = ?`, k); err != nil {
			return fmt.Errorf("store: import instance: settings: %w", err)
		}
	}

	theirs, err := settingKeys(ctx, tx, "mig")
	if err != nil {
		return err
	}

	for _, k := range theirs {
		if settingStays(k) {
			continue
		}

		if _, err := tx.ExecContext(ctx,
			`INSERT INTO main.settings (key, value) SELECT key, value FROM mig.settings WHERE key = ?`, k); err != nil {
			return fmt.Errorf("%w: settings %s: %w", ErrInstanceSnapshot, k, err)
		}
	}

	return nil
}

// mainForeignKeysHold is foreignKeysHold for the main schema only: the
// attached snapshot is not this panel's to judge.
func mainForeignKeysHold(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA main.foreign_key_check")
	if err != nil {
		return err
	}

	defer func() { _ = rows.Close() }()

	if rows.Next() {
		var (
			table, parent string
			rowid         sql.NullInt64
			fk            int
		)

		if err := rows.Scan(&table, &rowid, &parent, &fk); err != nil {
			return err
		}

		return fmt.Errorf("foreign key violation: %s row %d references %s", table, rowid.Int64, parent)
	}

	return rows.Err()
}
