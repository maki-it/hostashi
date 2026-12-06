// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"fmt"
	"net/netip"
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
