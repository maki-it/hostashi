// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The server-wide never-block list of fail2ban (ADR-0078 addendum 2). An
// admin names addresses and ranges that no Hostashi jail ever blocks, for
// example the office, a VPN or the monitoring server. The panel keeps the
// list with a note per entry; web.apply sends only the addresses, and the
// agent writes them into fail2ban's ignoreip next to the trusted proxies.

// MaxNeverBan bounds the entries of the list.
const MaxNeverBan = 100

// MaxNeverBanNote bounds the note of an entry, in characters.
const MaxNeverBanNote = 100

// Narrowest allowed prefix lengths. A wider range would exempt a large
// part of an ISP or the internet from every jail, SSH included.
const (
	MinNeverBanBits4 = 16
	MinNeverBanBits6 = 32
)

// ErrNeverBanRejected wraps every reason an entry is refused.
var ErrNeverBanRejected = errors.New("never-block entry rejected")

// NeverBanEntry is one address or range of the list with the admin's note.
// The note stays in the panel and never reaches a configuration file.
type NeverBanEntry struct {
	// Address is an IPv4 or IPv6 address or a CIDR range.
	Address string `json:"address"`
	Note    string `json:"note,omitempty"`
}

// CheckNeverBan parses one address or range and refuses what must not be
// on the list: too wide ranges and addresses that are loopback (already
// never blocked), link-local, multicast or unspecified.
func CheckNeverBan(s string) (netip.Prefix, error) {
	p, err := ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("%w: %w", ErrNeverBanRejected, err)
	}

	a := p.Addr()

	minBits := MinNeverBanBits6
	if a.Is4() {
		minBits = MinNeverBanBits4
	}

	switch {
	case p.Bits() < minBits:
		return netip.Prefix{}, fmt.Errorf("%w: range %s is too wide (at least /%d)", ErrNeverBanRejected, s, minBits)
	case a.IsLoopback():
		return netip.Prefix{}, fmt.Errorf("%w: %s is loopback, which is never blocked anyway", ErrNeverBanRejected, s)
	case a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast():
		return netip.Prefix{}, fmt.Errorf("%w: %s is link-local", ErrNeverBanRejected, s)
	case a.IsMulticast() || a.IsInterfaceLocalMulticast():
		return netip.Prefix{}, fmt.Errorf("%w: %s is multicast", ErrNeverBanRejected, s)
	case a.IsUnspecified():
		return netip.Prefix{}, fmt.Errorf("%w: %s is unspecified", ErrNeverBanRejected, s)
	}

	return p, nil
}

// ValidateNeverBan checks the addresses of the list: each one valid, none
// twice, at most MaxNeverBan.
func ValidateNeverBan(list []string) error {
	_, err := NeverBanPrefixes(list)

	return err
}

// NeverBanPrefixes returns the parsed list, or the first reason to refuse it.
func NeverBanPrefixes(list []string) ([]netip.Prefix, error) {
	if len(list) > MaxNeverBan {
		return nil, fmt.Errorf("%w: more than %d entries", ErrNeverBanRejected, MaxNeverBan)
	}

	out := make([]netip.Prefix, 0, len(list))

	for _, s := range list {
		p, err := CheckNeverBan(s)
		if err != nil {
			return nil, err
		}

		for _, q := range out {
			if q == p {
				return nil, fmt.Errorf("%w: %s is listed twice", ErrNeverBanRejected, p)
			}
		}

		out = append(out, p)
	}

	return out, nil
}

// ValidateNeverBanEntries checks the list as the panel stores it: the
// addresses as ValidateNeverBan, the notes short and on one line.
func ValidateNeverBanEntries(list []NeverBanEntry) error {
	addrs := make([]string, 0, len(list))

	for _, e := range list {
		if utf8.RuneCountInString(e.Note) > MaxNeverBanNote {
			return fmt.Errorf("%w: the note of %s is longer than %d characters", ErrNeverBanRejected, e.Address, MaxNeverBanNote)
		}

		if !utf8.ValidString(e.Note) || strings.IndexFunc(e.Note, unicode.IsControl) >= 0 {
			return fmt.Errorf("%w: the note of %s holds control characters", ErrNeverBanRejected, e.Address)
		}

		addrs = append(addrs, e.Address)
	}

	return ValidateNeverBan(addrs)
}

// CanonicalNeverBan returns the address in the form the panel stores: a
// single address without /32 or /128, a range masked, such as
// 203.0.113.0/24 for 203.0.113.7/24. Call it only after CheckNeverBan.
func CanonicalNeverBan(s string) string {
	p, err := ParsePrefix(s)
	if err != nil {
		return s
	}

	if p.IsSingleIP() {
		return p.Addr().String()
	}

	return p.String()
}
