// SPDX-License-Identifier: AGPL-3.0-or-later

// Package migratekey writes, on the old server, the one key line that lets
// the new server read this server during an instance migration (ADR-0094).
//
// The installer adds a fixed sshd drop-in (packaging/ssh/11-hostashi-migrate.conf)
// that makes sshd read root's keys also from File below Dir. Normally that
// file does not exist. Allow writes it with one line, locked like the
// CloudPanel import key (ADR-0026: read-only SFTP, one port forward to
// MariaDB) and further limited to one source address and an expiry time
// that sshd itself enforces. sshd reads key files at every login, so
// nothing is reloaded and no process is started.
package migratekey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/statefile"
)

// DefaultDir is the directory the sshd drop-in names.
const DefaultDir = "/etc/hostashi-ssh/migrate"

// Files below Dir. KeyFile is the one sshd reads; GrantFile keeps the
// grant's details for the panel; DBPasswordFile is the password of the
// dump user, which the new server reads over the migration key before it
// dumps the site databases.
const (
	KeyFile        = "root"
	GrantFile      = "grant.json"
	DBPasswordFile = "db_password"
)

// DumpUser creates and removes the read-only database account the new
// server dumps through (mariadb.Manager).
type DumpUser interface {
	CreateMigrationUser(ctx context.Context, password string) error
	DropMigrationUser(ctx context.Context) error
}

// DefaultHostKey is this server's ed25519 SSH host key.
const DefaultHostKey = "/etc/ssh/ssh_host_ed25519_key.pub"

const comment = "hostashi-migrate"

// Keys manages the grant.
type Keys struct {
	Dir string // created root 0700
	// HostKey is the public host key file; empty is DefaultHostKey.
	HostKey string
	// Now returns the time; nil is time.Now.
	Now func() time.Time
	// DB makes the dump user; nil leaves the databases out (tests).
	DB DumpUser

	mu sync.Mutex
}

type grant struct {
	From        string    `json:"from"`
	Expires     time.Time `json:"expires"`
	Fingerprint string    `json:"fingerprint"`
}

func owner() uint32 { return uint32(os.Geteuid()) } //nolint:gosec // uids fit in uint32

func (k *Keys) now() time.Time {
	if k.Now != nil {
		return k.Now()
	}

	return time.Now()
}

// Line returns the authorized_keys line for key, usable only from the
// address in from and only until expires (sshd's expiry-time, in UTC, to the minute).
func Line(key, from string, expires time.Time) string {
	return `from="` + from + `",expiry-time="` + expires.UTC().Format("200601021504") + `Z",` +
		cpsource.AuthorizedKeysLine(key) + " " + comment
}

// Allow replaces any earlier grant with one for the request.
func (k *Keys) Allow(ctx context.Context, req agentapi.InstanceMigrationAllowRequest) (agentapi.InstanceMigrationGrant, error) {
	if err := req.Validate(); err != nil {
		return agentapi.InstanceMigrationGrant{}, err
	}

	key, err := agentapi.ParseMigrationKey(req.PublicKey)
	if err != nil {
		return agentapi.InstanceMigrationGrant{}, err
	}

	from, err := agentapi.ParseMigrationFrom(req.From)
	if err != nil {
		return agentapi.InstanceMigrationGrant{}, err
	}

	days := req.Days
	if days == 0 {
		days = agentapi.DefaultMigrationDays
	}

	g := grant{
		From:        from.String(),
		Expires:     k.now().UTC().Add(time.Duration(days) * 24 * time.Hour).Truncate(time.Minute),
		Fingerprint: fingerprint(key),
	}

	k.mu.Lock()
	defer k.mu.Unlock()

	if err := os.MkdirAll(k.Dir, 0o700); err != nil {
		return agentapi.InstanceMigrationGrant{}, fmt.Errorf("migratekey: %w", err)
	}

	if err := statefile.CheckDir(k.Dir, owner()); err != nil {
		return agentapi.InstanceMigrationGrant{}, fmt.Errorf("migratekey: %w", err)
	}

	raw, err := json.Marshal(g)
	if err != nil {
		return agentapi.InstanceMigrationGrant{}, fmt.Errorf("migratekey: %w", err)
	}

	// The dump user before the key: the new server finds its password
	// once it can log in.
	if err := k.createDumpUser(ctx); err != nil {
		return agentapi.InstanceMigrationGrant{}, err
	}

	// The details first: a crash in between leaves details without a key
	// (shown, harmless), never a key the panel does not know about.
	if err := statefile.Write(k.Dir, GrantFile, raw); err != nil {
		return agentapi.InstanceMigrationGrant{}, fmt.Errorf("migratekey: %w", err)
	}

	if err := statefile.Write(k.Dir, KeyFile, []byte(Line(key, g.From, g.Expires)+"\n")); err != nil {
		return agentapi.InstanceMigrationGrant{}, fmt.Errorf("migratekey: %w", err)
	}

	return k.info(g, true), nil
}

// Get returns the grant. An expired grant is removed first: sshd already
// refuses the key, the files only go away.
func (k *Keys) Get(ctx context.Context) (agentapi.InstanceMigrationGrant, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	g, ok, err := k.read()
	if err != nil {
		return agentapi.InstanceMigrationGrant{}, err
	}

	if ok && !k.now().Before(g.Expires) {
		if err := k.remove(ctx); err != nil {
			return agentapi.InstanceMigrationGrant{}, err
		}

		ok = false
	}

	return k.info(g, ok), nil
}

// Revoke removes the key and the dump user now.
func (k *Keys) Revoke(ctx context.Context) (agentapi.InstanceMigrationGrant, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if err := k.remove(ctx); err != nil {
		return agentapi.InstanceMigrationGrant{}, err
	}

	return k.info(grant{}, false), nil
}

func (k *Keys) read() (grant, bool, error) {
	raw, err := statefile.Read(k.Dir, GrantFile, owner(), 4096)
	if errors.Is(err, os.ErrNotExist) {
		return grant{}, false, nil
	}

	if err != nil {
		return grant{}, false, fmt.Errorf("migratekey: %w", err)
	}

	var g grant
	if err := json.Unmarshal(raw, &g); err != nil {
		return grant{}, false, fmt.Errorf("migratekey: %s: %w", GrantFile, err)
	}

	return g, true, nil
}

// remove deletes the key before the details, so a crash never leaves a
// key without them; then the dump user and its password. A dump user that
// cannot be dropped keeps its password file, so the next try finds it.
func (k *Keys) remove(ctx context.Context) error {
	for _, name := range []string{KeyFile, GrantFile} {
		if err := os.Remove(filepath.Join(k.Dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("migratekey: %w", err)
		}
	}

	if k.DB != nil {
		if err := k.DB.DropMigrationUser(ctx); err != nil {
			return fmt.Errorf("migratekey: dump user: %w", err)
		}
	}

	if err := os.Remove(filepath.Join(k.Dir, DBPasswordFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("migratekey: %w", err)
	}

	return nil
}

// createDumpUser writes a new password for the dump user and gives it to
// the account. The file comes first, so a crash leaves a password
// without an account (harmless) and never an account nobody knows the
// password of.
func (k *Keys) createDumpUser(ctx context.Context) error {
	if k.DB == nil {
		return nil
	}

	pw := agentapi.GenerateDBPassword()
	if err := statefile.Write(k.Dir, DBPasswordFile, []byte(pw+"\n")); err != nil {
		return fmt.Errorf("migratekey: %w", err)
	}

	if err := k.DB.CreateMigrationUser(ctx, pw); err != nil {
		return fmt.Errorf("migratekey: dump user: %w", err)
	}

	return nil
}

func (k *Keys) info(g grant, active bool) agentapi.InstanceMigrationGrant {
	out := agentapi.InstanceMigrationGrant{Active: active, HostKey: k.hostKey()}
	if active {
		out.From, out.Expires, out.Fingerprint = g.From, g.Expires, g.Fingerprint
	}

	return out
}

// hostKey returns this server's ed25519 host key in canonical form, empty
// when it cannot be read; the panel then says so.
func (k *Keys) hostKey() string {
	path := k.HostKey
	if path == "" {
		path = DefaultHostKey
	}

	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > agentapi.MaxMigrationKey {
		return ""
	}

	pk, _, _, _, err := ssh.ParseAuthorizedKey(raw)
	if err != nil || pk.Type() != ssh.KeyAlgoED25519 {
		return ""
	}

	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))
}

func fingerprint(key string) string {
	pk, _, _, _, err := ssh.ParseAuthorizedKey([]byte(key))
	if err != nil {
		return ""
	}

	return ssh.FingerprintSHA256(pk)
}
