// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// Moving a whole instance to a new server (ADR-0094), the old server's
// side: the agent writes one locked key line that lets the new server read
// this server over SFTP, for a limited time and from one address only.

// Bounds of a migration grant, in days.
const (
	MinMigrationDays     = 1
	MaxMigrationDays     = 30
	DefaultMigrationDays = 7
)

// MaxMigrationKey bounds the public key in a request.
const MaxMigrationKey = 1024

// ErrMigrationRejected wraps every reason a grant request is refused.
var ErrMigrationRejected = errors.New("migration grant rejected")

// InstanceMigrationAllowRequest lets the new server's key in. PublicKey is
// one ed25519 key in authorized_keys form without options; From is the
// new server's address, the only one the key works from.
type InstanceMigrationAllowRequest struct {
	PublicKey string `json:"publicKey"`
	From      string `json:"from"`
	// Days until sshd refuses the key (expiry-time); 0 is the default.
	Days int `json:"days,omitempty"`
}

// Validate implements agentrpc.Request.
func (r InstanceMigrationAllowRequest) Validate() error {
	if _, err := ParseMigrationKey(r.PublicKey); err != nil {
		return err
	}

	if _, err := ParseMigrationFrom(r.From); err != nil {
		return err
	}

	if r.Days != 0 && (r.Days < MinMigrationDays || r.Days > MaxMigrationDays) {
		return fmt.Errorf("%w: days must be between %d and %d", ErrMigrationRejected, MinMigrationDays, MaxMigrationDays)
	}

	return nil
}

// ParseMigrationKey accepts exactly one ed25519 public key in
// authorized_keys form, with an optional comment and no options, and
// returns it in canonical form without the comment.
func ParseMigrationKey(s string) (string, error) {
	if s == "" || len(s) > MaxMigrationKey || strings.ContainsAny(s, "\r\n\x00") {
		return "", fmt.Errorf("%w: public key must be one line of at most %d bytes", ErrMigrationRejected, MaxMigrationKey)
	}

	pk, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(s))
	if err != nil {
		return "", fmt.Errorf("%w: public key: %w", ErrMigrationRejected, err)
	}

	if len(opts) > 0 || len(rest) > 0 {
		return "", fmt.Errorf("%w: public key must not carry options", ErrMigrationRejected)
	}

	if pk.Type() != ssh.KeyAlgoED25519 {
		return "", fmt.Errorf("%w: public key must be ssh-ed25519", ErrMigrationRejected)
	}

	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk))), nil
}

// ParseMigrationFrom accepts one IPv4 or IPv6 address without a zone that
// can be a peer: not unspecified, multicast or link-local.
func ParseMigrationFrom(s string) (netip.Addr, error) {
	a, err := netip.ParseAddr(s)
	if err != nil || a.Zone() != "" {
		return netip.Addr{}, fmt.Errorf("%w: from must be one IP address", ErrMigrationRejected)
	}

	if a.IsUnspecified() || a.IsMulticast() || a.IsLinkLocalUnicast() {
		return netip.Addr{}, fmt.Errorf("%w: from %s cannot be the new server", ErrMigrationRejected, a)
	}

	return a.Unmap(), nil
}

// InstanceMigrationGetRequest reads the grant.
type InstanceMigrationGetRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceMigrationGetRequest) Validate() error { return nil }

// InstanceMigrationRevokeRequest removes the grant now.
type InstanceMigrationRevokeRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceMigrationRevokeRequest) Validate() error { return nil }

// InstanceMigrationGrant is the state of the grant. HostKey is this
// server's ed25519 SSH host key, for the administrator to paste into the
// new server, which pins it.
type InstanceMigrationGrant struct {
	Active bool `json:"active"`
	// From, Expires and Fingerprint (SHA256 of the new server's key) are
	// set while Active.
	From        string    `json:"from,omitempty"`
	Expires     time.Time `json:"expires,omitzero"`
	Fingerprint string    `json:"fingerprint,omitempty"`
	HostKey     string    `json:"hostKey,omitempty"`
}

// Operations of the migration grant (ADR-0094).
var (
	InstanceMigrationAllow  = agentrpc.Op[InstanceMigrationAllowRequest, InstanceMigrationGrant]{Name: "instance.migration.allow"}
	InstanceMigrationGet    = agentrpc.Op[InstanceMigrationGetRequest, InstanceMigrationGrant]{Name: "instance.migration.get"}
	InstanceMigrationRevoke = agentrpc.Op[InstanceMigrationRevokeRequest, InstanceMigrationGrant]{Name: "instance.migration.revoke"}
)

// The new server's side (ADR-0094): its own key, the old server's address
// and the old server's pinned host key, kept by the agent like the
// CloudPanel source (ADR-0026 Part 3) in a directory of its own.

// MigrationCodePrefix starts a migration code, so the old panel can tell
// it from a pasted SSH key or anything else.
const MigrationCodePrefix = "hostashi-migrate:1:"

// EncodeMigrationCode returns the code the new panel shows and the person
// pastes into the old panel: the new server's public key, which the old
// server's agent puts into its locked line.
func EncodeMigrationCode(publicKey string) (string, error) {
	key, err := ParseMigrationKey(publicKey)
	if err != nil {
		return "", err
	}

	return MigrationCodePrefix + base64.RawURLEncoding.EncodeToString([]byte(key)), nil
}

// DecodeMigrationCode returns the public key of a code. Spaces around the
// code are ignored, since it is pasted.
func DecodeMigrationCode(code string) (string, error) {
	code = strings.TrimSpace(code)

	rest, ok := strings.CutPrefix(code, MigrationCodePrefix)
	if !ok || len(rest) > 2*MaxMigrationKey {
		return "", fmt.Errorf("%w: not a migration code from a Hostashi server", ErrMigrationRejected)
	}

	raw, err := base64.RawURLEncoding.DecodeString(rest)
	if err != nil {
		return "", fmt.Errorf("%w: damaged migration code", ErrMigrationRejected)
	}

	return ParseMigrationKey(string(raw))
}

// InstanceSourceGetRequest reads the new server's view of the old server.
type InstanceSourceGetRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceSourceGetRequest) Validate() error { return nil }

// InstanceSourceSetRequest sets the old server's address. The key is
// created on first use and kept; another address drops the pinned host key.
type InstanceSourceSetRequest struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

// Validate implements agentrpc.Request.
func (r InstanceSourceSetRequest) Validate() error {
	return CloudPanelSource{Host: r.Host, Port: r.Port}.Validate()
}

// InstanceSourceHostKeyRequest pins the old server's host key, as the old
// panel shows it.
type InstanceSourceHostKeyRequest struct {
	Key string `json:"key"`
}

// Validate implements agentrpc.Request.
func (r InstanceSourceHostKeyRequest) Validate() error {
	return CloudPanelHostKeyRequest(r).Validate()
}

// InstanceSourceDeleteRequest removes the key, the address and the pinned
// host key at the close or cancel of a migration.
type InstanceSourceDeleteRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceSourceDeleteRequest) Validate() error { return nil }

// InstanceSourceInfo is the new server's view without secrets. Code is the
// migration code for the old panel; HostKey the pinned key's fingerprint.
type InstanceSourceInfo struct {
	Host    string `json:"host,omitempty"`
	Port    int    `json:"port,omitempty"`
	Code    string `json:"code,omitempty"`
	HostKey string `json:"hostKey,omitempty"`
	Ready   bool   `json:"ready"`
}

// Operations of the new server's source (ADR-0094).
var (
	InstanceSourceGet     = agentrpc.Op[InstanceSourceGetRequest, InstanceSourceInfo]{Name: "instance.source.get"}
	InstanceSourceSet     = agentrpc.Op[InstanceSourceSetRequest, InstanceSourceInfo]{Name: "instance.source.set"}
	InstanceSourceHostKey = agentrpc.Op[InstanceSourceHostKeyRequest, InstanceSourceInfo]{Name: "instance.source.hostkey"}
	InstanceSourceDelete  = agentrpc.Op[InstanceSourceDeleteRequest, InstanceSourceInfo]{Name: "instance.source.delete"}
)

// InstanceImportDir is where the import job leaves the old panel's
// prepared snapshot and manifest for the panel: in the panel's own data
// directory, created and owned by the panel user, who also owns the job
// after it dropped root.
const InstanceImportDir = "/var/lib/hostashi/instance-import"

// Steps of the import job, in order.
const (
	InstanceStepConnect  = "connect"
	InstanceStepCerts    = "certs"
	InstanceStepBackup   = "backup"
	InstanceStepKey      = "key"
	InstanceStepManifest = "manifest"
	InstanceStepSnapshot = "snapshot"
	InstanceStepSeal     = "seal"
)

// InstanceImportStartRequest starts the job that fetches the old panel's
// state and seals its secrets again (hostashi-instance-import.service).
type InstanceImportStartRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceImportStartRequest) Validate() error { return nil }

// InstanceImportGetRequest asks for the job's record.
type InstanceImportGetRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceImportGetRequest) Validate() error { return nil }

// InstanceImport is the record of the import job. State is ImportQueued,
// ImportRunning, ImportDone or ImportFailed, Step one of the InstanceStep
// constants. Bytes counts the snapshot received so far, Size is its size
// on the old server, Sealed how many secrets were sealed again, Certs how
// many certificate pairs were fetched.
type InstanceImport struct {
	State    string    `json:"state"`
	Step     string    `json:"step,omitempty"`
	Error    string    `json:"error,omitempty"`
	Created  time.Time `json:"created"`
	Started  time.Time `json:"started,omitzero"`
	Finished time.Time `json:"finished,omitzero"`
	Bytes    int64     `json:"bytes,omitempty"`
	Size     int64     `json:"size,omitempty"`
	Sealed   int       `json:"sealed,omitempty"`
	Certs    int       `json:"certs,omitempty"`
	// Backup: the old server's backup configuration was fetched; it
	// applies when the migration is closed.
	Backup bool `json:"backup,omitempty"`
}

// InstanceBackupAdoptRequest makes the backup configuration fetched from
// the old server this server's (ADR-0094), when the migration is closed.
type InstanceBackupAdoptRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceBackupAdoptRequest) Validate() error { return nil }

// InstanceBackupAdopt answers ErrNotFound when no fetched configuration
// waits, and ErrConflict when this server has a backup target of its own.
var InstanceBackupAdopt = agentrpc.Op[InstanceBackupAdoptRequest, BackupInfo]{Name: "instance.backup.adopt"}

// Operations of the import job (ADR-0094). Get answers ErrNotFound before
// the first start.
var (
	InstanceImportStart = agentrpc.Op[InstanceImportStartRequest, InstanceImport]{Name: "instance.import.start"}
	InstanceImportGet   = agentrpc.Op[InstanceImportGetRequest, InstanceImport]{Name: "instance.import.get"}
)

// MaxInstanceCerts bounds the certificate pairs of an instance: one per
// site, one per parked domain and the panel's.
const MaxInstanceCerts = MaxSites + MaxParked + 1

// InstanceCertsAdoptRequest makes the certificate pairs the import job
// fetched from the old server live here, for the names the imported panel
// knows (sites, ParkName, PanelCert). The fetched pairs are removed
// afterwards, also those not asked for.
type InstanceCertsAdoptRequest struct {
	Names []string `json:"names"`
}

// Validate implements agentrpc.Request.
func (r InstanceCertsAdoptRequest) Validate() error {
	if len(r.Names) > MaxInstanceCerts {
		return fmt.Errorf("at most %d certificates", MaxInstanceCerts)
	}

	seen := make(map[string]bool, len(r.Names))

	for _, n := range r.Names {
		if err := ValidateCertName(n); err != nil {
			return err
		}

		if seen[n] {
			return fmt.Errorf("certificate %s twice", n)
		}

		seen[n] = true
	}

	return nil
}

// InstanceCert is the outcome for one name: the certificate now live, or
// why it was not taken (Error, a fixed text). A name without a fetched
// pair has Missing set.
type InstanceCert struct {
	Name     string    `json:"name"`
	Domains  []string  `json:"domains,omitempty"`
	NotAfter time.Time `json:"notAfter,omitzero"`
	Trusted  bool      `json:"trusted,omitempty"`
	Missing  bool      `json:"missing,omitempty"`
	Error    string    `json:"error,omitempty"`
}

// InstanceCertsAdopted answers instance.certs.adopt in the order asked.
type InstanceCertsAdopted struct {
	Certs []InstanceCert `json:"certs"`
}

// InstanceCertsAdopt answers ErrNotFound when no fetched pairs wait, for
// example because an earlier call took them (ADR-0094).
var InstanceCertsAdopt = agentrpc.Op[InstanceCertsAdoptRequest, InstanceCertsAdopted]{Name: "instance.certs.adopt"}

// InstanceFilesRequest copies a site's whole home from the old server, at
// Home there, into the site's home here, its SSH keys excepted (ADR-0094).
// Databases are dumped first, under the same names, into the site's
// CloudPanelImportDBDir, and the password hashes of Users are read for
// instance.db.adopt. A second request for the same site is the final
// sync: it copies what changed and removes what is gone.
type InstanceFilesRequest struct {
	Site      string           `json:"site"`
	Home      string           `json:"home"`
	Databases []string         `json:"databases,omitempty"`
	Users     []InstanceDBUser `json:"users,omitempty"`
}

// InstanceDBUser is a site database user and its database.
type InstanceDBUser struct {
	User     string `json:"user"`
	Database string `json:"database"`
}

// MaxInstanceDBUsers bounds the users of one copy.
const MaxInstanceDBUsers = 200

// Validate implements agentrpc.Request; the agent checks Home once more.
func (r InstanceFilesRequest) Validate() error {
	if err := ValidateSiteUser(r.Site); err != nil {
		return err
	}

	if r.Home == "" || len(r.Home) > 1024 || !strings.HasPrefix(r.Home, "/") || strings.ContainsAny(r.Home, "\x00\r\n") {
		return errors.New("home on the old server must be an absolute path")
	}

	if len(r.Databases) > MaxImportDatabases {
		return fmt.Errorf("databases: at most %d", MaxImportDatabases)
	}

	dbs := make(map[string]bool, len(r.Databases))

	for _, d := range r.Databases {
		if err := ValidateDBName(d); err != nil {
			return err
		}

		if dbs[d] {
			return fmt.Errorf("database %s: named twice", d)
		}

		dbs[d] = true
	}

	if len(r.Users) > MaxInstanceDBUsers {
		return fmt.Errorf("database users: at most %d", MaxInstanceDBUsers)
	}

	users := make(map[string]bool, len(r.Users))

	for _, u := range r.Users {
		if err := ValidateDBUser(u.User); err != nil {
			return err
		}

		if !dbs[u.Database] {
			return fmt.Errorf("database user %s: database %q is not copied", u.User, u.Database)
		}

		if users[u.User] {
			return fmt.Errorf("database user %s: named twice", u.User)
		}

		users[u.User] = true
	}

	return nil
}

// Database authentication plugins whose hashes move (ADR-0094).
const (
	DBPluginNative  = "mysql_native_password"
	DBPluginEd25519 = "ed25519"
)

var (
	nativeHashRe  = regexp.MustCompile(`^\*[0-9A-F]{40}$`)
	ed25519HashRe = regexp.MustCompile(`^[A-Za-z0-9+/]{43}$`)
)

// InstanceDBAccount is a site database user with its password as the old
// server's MariaDB keeps it, so the application keeps its password.
type InstanceDBAccount struct {
	User     string `json:"user"`
	Database string `json:"database"`
	Plugin   string `json:"plugin"`
	Hash     string `json:"hash"`
}

// Validate accepts the plugins the panel's users get and their hash
// forms only; the hash is put into SQL as a literal.
func (a InstanceDBAccount) Validate() error {
	if err := ValidateDBUser(a.User); err != nil {
		return err
	}

	if err := ValidateDBName(a.Database); err != nil {
		return err
	}

	switch {
	case a.Plugin == DBPluginNative && nativeHashRe.MatchString(a.Hash):
	case a.Plugin == DBPluginEd25519 && ed25519HashRe.MatchString(a.Hash):
	default:
		return fmt.Errorf("database user %s: password kept by plugin %q in a form that cannot move", a.User, a.Plugin)
	}

	return nil
}

// InstanceDBAdoptRequest creates the database users of a site that its
// newest finished copy read on the old server, with their hashes, or gives
// existing ones the hash again (final sync).
type InstanceDBAdoptRequest struct {
	Site string `json:"site"`
}

// Validate implements agentrpc.Request.
func (r InstanceDBAdoptRequest) Validate() error { return ValidateSiteUser(r.Site) }

// InstanceDBAdopted names the users created or updated.
type InstanceDBAdopted struct {
	Users []string `json:"users"`
}

// InstanceDBAdopt answers ErrNotFound when the site has no finished copy
// with accounts that wait.
var InstanceDBAdopt = agentrpc.Op[InstanceDBAdoptRequest, InstanceDBAdopted]{Name: "instance.db.adopt"}

// InstanceFilesListRequest asks for the kept copies of every site.
type InstanceFilesListRequest struct{}

// Validate implements agentrpc.Request.
func (InstanceFilesListRequest) Validate() error { return nil }

// InstanceFilesCopies are the kept copies, newest first; each is a
// CloudPanelImport with Home set.
type InstanceFilesCopies struct {
	Copies []CloudPanelImport `json:"copies"`
}

// Copying the sites' homes (ADR-0094).
var (
	InstanceFilesStart = agentrpc.Op[InstanceFilesRequest, CloudPanelImport]{Name: "instance.files.start"}
	InstanceFilesList  = agentrpc.Op[InstanceFilesListRequest, InstanceFilesCopies]{Name: "instance.files.list"}
)
