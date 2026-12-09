// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	"github.com/maki-it/hostashi/internal/secrets"
)

// Sealer opens a value sealed with one server's key or seals one with it;
// secrets.Box implements it.
type Sealer interface {
	Seal(plaintext []byte, context string) ([]byte, error)
	Open(data []byte, context string) ([]byte, error)
}

// sealedColumn is a column of a moving table whose values are sealed with
// the server's secret.key (ADR-0094). The context of a value is built from
// the row's key columns with the same function the code that seals it uses.
type sealedColumn struct {
	table, column string
	key           []string // identify the row and build the context
	context       func(key []any) (string, error)
}

func intKey(f func(int64) string) func([]any) (string, error) {
	return func(k []any) (string, error) {
		id, ok := k[0].(int64)
		if !ok {
			return "", fmt.Errorf("key %v is not an integer", k[0])
		}

		return f(id), nil
	}
}

func gitKey(what string) func([]any) (string, error) {
	return intKey(func(id int64) string { return secrets.GitContext(id, what) })
}

// sealedColumns lists every sealed value in a moving table. A new sealed
// column must be added here, or TestSealedColumnsComplete fails on its BLOB
// column or TestSealCallSites on the new Seal call.
var sealedColumns = []sealedColumn{
	{table: "users", column: "totp_secret", key: []string{"id"}, context: intKey(secrets.TOTPContext)},
	{table: "users", column: "totp_pending_secret", key: []string{"id"}, context: intKey(secrets.TOTPContext)},
	{table: "site_git", column: "token", key: []string{"site_id"}, context: gitKey(secrets.GitToken)},
	{table: "site_git", column: "ssh_key", key: []string{"site_id"}, context: gitKey(secrets.GitKey)},
	{table: "site_git", column: "webhook_secret", key: []string{"site_id"}, context: gitKey(secrets.GitHook)},
	{table: "site_app_env", column: "value", key: []string{"site_id", "name"}, context: func(k []any) (string, error) {
		id, ok := k[0].(int64)
		name, ok2 := k[1].(string)

		if !ok || !ok2 {
			return "", fmt.Errorf("key %v", k)
		}

		return secrets.AppEnvContext(id, name), nil
	}},
	{table: "db_servers", column: "admin_password", key: []string{"id"}, context: intKey(secrets.DBServerContext)},
	{table: "dns_accounts", column: "credentials", key: []string{"id"}, context: intKey(secrets.DNSAccountContext)},
	{table: "site_mail_dkim", column: "rsa", key: []string{"site_id", "domain"}, context: dkimKey(secrets.DKIMRSA)},
	{table: "site_mail_dkim", column: "ed25519", key: []string{"site_id", "domain"}, context: dkimKey(secrets.DKIMEd25519)},
}

func dkimKey(alg string) func([]any) (string, error) {
	return func(k []any) (string, error) {
		id, ok := k[0].(int64)
		domain, ok2 := k[1].(string)

		if !ok || !ok2 {
			return "", fmt.Errorf("key %v", k)
		}

		return secrets.DKIMContext(id, domain, alg), nil
	}
}

// mailRelaySetting holds the relay as JSON with the sealed password in
// passwordField, base64 (internal/mail).
const (
	mailRelaySetting = "mail.relay"
	passwordField    = "password_sealed"
)

// settingStays reports whether a settings key belongs to the old machine and
// stays there: its ACME account keys (the new server keeps its own) and the
// note that its firewall was rolled back.
func settingStays(key string) bool {
	return strings.HasPrefix(key, "acme.account.") || key == "firewall.rolledBackAudited"
}

// ident quotes a table, column or schema name. The names come from
// InstanceTables, sealedColumns and this panel's schema, never from a
// request; anything else is a bug and panics instead of reaching SQL.
func ident(name string) string {
	if name == "" || strings.TrimLeft(name, "abcdefghijklmnopqrstuvwxyz0123456789_") != "" {
		panic(fmt.Sprintf("store: identifier %q", name))
	}

	return `"` + name + `"`
}

// ErrInstanceSnapshot is returned for a snapshot the import cannot use.
var ErrInstanceSnapshot = errors.New("store: instance snapshot")

// snapshotDSN opens a copy made by CopyTo as one file: no WAL next to it,
// freed pages zeroed, and foreign keys off so that emptying the tables that
// stay is not refused by rows that point at them.
func snapshotDSN(path string) string {
	q := url.Values{}
	for _, p := range []string{"busy_timeout(5000)", "journal_mode(DELETE)", "foreign_keys(OFF)", "secure_delete(ON)"} {
		q.Add("_pragma", p)
	}

	return "file:" + path + "?" + q.Encode()
}

// PrepareInstanceSnapshot readies a copy of another instance's panel
// database for the import (ADR-0094). It empties the tables that stay on the
// old server, drops the settings of the old machine, and opens every sealed
// value with from (the old server's key) and seals it with to (this
// server's key). Opened values stay in memory. It runs in one transaction
// and returns how many values it sealed again; a value that does not open
// fails the whole run, so nothing half-converted is imported.
func PrepareInstanceSnapshot(ctx context.Context, path string, schema int, from, to Sealer) (int, error) {
	db, err := sql.Open("sqlite", snapshotDSN(path))
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	defer func() { _ = db.Close() }()

	db.SetMaxOpenConns(1)

	if err := checkSnapshot(ctx, db, schema); err != nil {
		return 0, err
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, name := range sortedTables(false) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+ident(name)); err != nil { //nolint:gosec // G202: checked identifier
			return 0, fmt.Errorf("%w: empty %s: %w", ErrInstanceSnapshot, name, err)
		}
	}

	if err := dropStayingSettings(ctx, tx); err != nil {
		return 0, err
	}

	n := 0

	for _, c := range sealedColumns {
		k, err := resealColumn(ctx, tx, c, from, to)
		if err != nil {
			return 0, err
		}

		n += k
	}

	k, err := resealMailRelay(ctx, tx, from, to)
	if err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	// Rows of the old machine's history leave no pages behind.
	if _, err := db.ExecContext(ctx, "VACUUM"); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	return n + k, nil
}

// checkSnapshot refuses a file that is not this schema version or that
// SQLite finds damaged.
func checkSnapshot(ctx context.Context, db *sql.DB, schema int) error {
	v, err := userVersion(ctx, db)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	if v != schema {
		return fmt.Errorf("%w: schema version %d, this panel has %d", ErrInstanceSnapshot, v, schema)
	}

	var ok string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&ok); err != nil || ok != "ok" {
		return fmt.Errorf("%w: integrity check: %q %w", ErrInstanceSnapshot, ok, err)
	}

	return nil
}

// sortedTables returns the tables that move (or stay), sorted.
func sortedTables(move bool) []string {
	var out []string

	for name, t := range InstanceTables {
		if t.Move == move {
			out = append(out, name)
		}
	}

	sort.Strings(out)

	return out
}

func dropStayingSettings(ctx context.Context, tx *sql.Tx) error {
	keys, err := settingKeys(ctx, tx, "main")
	if err != nil {
		return err
	}

	for _, k := range keys {
		if !settingStays(k) {
			continue
		}

		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, k); err != nil {
			return fmt.Errorf("%w: settings: %w", ErrInstanceSnapshot, err)
		}
	}

	return nil
}

func settingKeys(ctx context.Context, tx *sql.Tx, schema string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT key FROM `+ident(schema)+`.settings`) //nolint:gosec // G202: checked identifier
	if err != nil {
		return nil, fmt.Errorf("%w: settings: %w", ErrInstanceSnapshot, err)
	}

	defer func() { _ = rows.Close() }()

	var keys []string

	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, fmt.Errorf("%w: settings: %w", ErrInstanceSnapshot, err)
		}

		keys = append(keys, k)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: settings: %w", ErrInstanceSnapshot, err)
	}

	return keys, nil
}

type sealedRow struct {
	key   []any
	value []byte
}

func resealColumn(ctx context.Context, tx *sql.Tx, c sealedColumn, from, to Sealer) (int, error) {
	cols := []string{ident(c.column)}
	for _, k := range c.key {
		cols = append(cols, ident(k))
	}

	rows, err := tx.QueryContext(ctx, `SELECT `+strings.Join(cols, ", ")+` FROM `+ident(c.table)+ //nolint:gosec // G202: checked identifiers
		` WHERE `+ident(c.column)+` IS NOT NULL`)
	if err != nil {
		return 0, fmt.Errorf("%w: %s.%s: %w", ErrInstanceSnapshot, c.table, c.column, err)
	}

	var all []sealedRow

	for rows.Next() {
		r := sealedRow{key: make([]any, len(c.key))}

		dest := []any{&r.value}
		for i := range r.key {
			dest = append(dest, &r.key[i])
		}

		if err := rows.Scan(dest...); err != nil {
			_ = rows.Close()

			return 0, fmt.Errorf("%w: %s.%s: %w", ErrInstanceSnapshot, c.table, c.column, err)
		}

		all = append(all, r)
	}

	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, fmt.Errorf("%w: %s.%s: %w", ErrInstanceSnapshot, c.table, c.column, err)
	}

	where := make([]string, len(c.key))
	for i, k := range c.key {
		where[i] = ident(k) + ` = ?`
	}

	update := `UPDATE ` + ident(c.table) + ` SET ` + ident(c.column) + ` = ? WHERE ` + strings.Join(where, " AND ") //nolint:gosec // G202: checked identifiers

	for _, r := range all {
		sctx, err := c.context(r.key)
		if err != nil {
			return 0, fmt.Errorf("%w: %s.%s: %w", ErrInstanceSnapshot, c.table, c.column, err)
		}

		sealed, err := reseal(r.value, sctx, from, to)
		if err != nil {
			return 0, fmt.Errorf("%w: %s.%s of %v: %w", ErrInstanceSnapshot, c.table, c.column, r.key, err)
		}

		if _, err := tx.ExecContext(ctx, update, append([]any{sealed}, r.key...)...); err != nil {
			return 0, fmt.Errorf("%w: %s.%s: %w", ErrInstanceSnapshot, c.table, c.column, err)
		}
	}

	return len(all), nil
}

// reseal opens a value with the old key and seals it with the new one. The
// opened value is cleared before it goes back to the allocator.
func reseal(sealed []byte, context string, from, to Sealer) ([]byte, error) {
	plain, err := from.Open(sealed, context)
	if err != nil {
		return nil, err
	}

	defer clear(plain)

	return to.Seal(plain, context)
}

// resealMailRelay seals the relay password in the settings JSON again; the
// other fields keep their values.
func resealMailRelay(ctx context.Context, tx *sql.Tx, from, to Sealer) (int, error) {
	var v string

	err := tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, mailRelaySetting).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}

	if err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrInstanceSnapshot, mailRelaySetting, err)
	}

	if v == "null" { // email off
		return 0, nil
	}

	var m map[string]json.RawMessage
	if err := json.Unmarshal([]byte(v), &m); err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrInstanceSnapshot, mailRelaySetting, err)
	}

	raw, ok := m[passwordField]
	if !ok {
		return 0, nil
	}

	var b64 string
	if err := json.Unmarshal(raw, &b64); err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrInstanceSnapshot, mailRelaySetting, err)
	}

	if b64 == "" {
		return 0, nil
	}

	sealed, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrInstanceSnapshot, mailRelaySetting, err)
	}

	out, err := reseal(sealed, secrets.SMTPContext, from, to)
	if err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrInstanceSnapshot, mailRelaySetting, err)
	}

	if m[passwordField], err = json.Marshal(base64.StdEncoding.EncodeToString(out)); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	b, err := json.Marshal(m)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrInstanceSnapshot, err)
	}

	if _, err := tx.ExecContext(ctx, `UPDATE settings SET value = ? WHERE key = ?`, string(b), mailRelaySetting); err != nil {
		return 0, fmt.Errorf("%w: %s: %w", ErrInstanceSnapshot, mailRelaySetting, err)
	}

	return 1, nil
}
