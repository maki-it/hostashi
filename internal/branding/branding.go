// SPDX-License-Identifier: AGPL-3.0-or-later

// Package branding holds the operator's brand of the panel (ADR-0104): a
// name, a logo, an accent color and links that replace Hostashi's own
// where clients look. Every field is optional; empty is the default.
package branding

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultName is the name without an own one.
const DefaultName = "Hostashi"

const (
	maxName = 40
	maxLink = 500
)

// ErrInvalid wraps every rejected value. The text names the field.
var ErrInvalid = errors.New("invalid branding")

// Settings are the values an admin sets.
type Settings struct {
	Name       string `json:"name"`       // at most 40 characters
	Color      string `json:"color"`      // "#rrggbb"
	SupportURL string `json:"supportUrl"` // https: or mailto:
	ImprintURL string `json:"imprintUrl"` // https:
	PrivacyURL string `json:"privacyUrl"` // https:
	// HideDocs takes the link to the Hostashi documentation out of the
	// sidebar of everyone but admins.
	HideDocs bool `json:"hideDocs"`
}

// Brand is the brand in use: the settings and which logo is stored.
type Brand struct {
	Settings
	LogoType   string // "image/png" or "image/svg+xml", empty without a logo
	LogoSHA256 string
}

// DisplayName is the own name or Hostashi.
func (b Brand) DisplayName() string {
	if b.Name == "" {
		return DefaultName
	}

	return b.Name
}

// LogoPath is the public address of the logo, or "". The hash makes a new
// logo a new address, so browsers may keep the old one forever.
func (b Brand) LogoPath() string {
	v := b.LogoVersion()
	if v == "" {
		return ""
	}

	return "/api/branding/logo?v=" + v
}

// LogoVersion names the stored logo in its address, or "".
func (b Brand) LogoVersion() string {
	if len(b.LogoSHA256) < 16 {
		return ""
	}

	return b.LogoSHA256[:16]
}

// ThemePath is the public address of the stylesheet, or "" without a color.
func (b Brand) ThemePath() string {
	if b.Color == "" {
		return ""
	}

	return "/api/branding/theme.css?v=" + strings.TrimPrefix(b.Color, "#")
}

// Clean trims and checks the settings.
func Clean(s Settings) (Settings, error) {
	s.Name = strings.TrimSpace(s.Name)
	s.Color = strings.ToLower(strings.TrimSpace(s.Color))
	s.SupportURL = strings.TrimSpace(s.SupportURL)
	s.ImprintURL = strings.TrimSpace(s.ImprintURL)
	s.PrivacyURL = strings.TrimSpace(s.PrivacyURL)

	if !validName(s.Name) {
		return Settings{}, fmt.Errorf(`%w: name must be at most %d characters without control characters, quotes or angle brackets`, ErrInvalid, maxName)
	}

	if s.Color != "" {
		if _, ok := parseHex(s.Color); !ok {
			return Settings{}, fmt.Errorf("%w: color must be written as #rrggbb", ErrInvalid)
		}
	}

	if !validLink(s.SupportURL, true) {
		return Settings{}, fmt.Errorf("%w: supportUrl must be an https:// address or mailto: with an email address", ErrInvalid)
	}

	if !validLink(s.ImprintURL, false) {
		return Settings{}, fmt.Errorf("%w: imprintUrl must be an https:// address", ErrInvalid)
	}

	if !validLink(s.PrivacyURL, false) {
		return Settings{}, fmt.Errorf("%w: privacyUrl must be an https:// address", ErrInvalid)
	}

	return s, nil
}

func validName(s string) bool {
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxName || strings.ContainsAny(s, `<>"`) {
		return false
	}

	for _, r := range s {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Co) {
			return false
		}
	}

	return true
}

func validLink(s string, mailto bool) bool {
	if s == "" {
		return true
	}

	if len(s) > maxLink || strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f || strings.ContainsRune("\"'<>\\`", r) }) {
		return false
	}

	if addr, ok := strings.CutPrefix(s, "mailto:"); ok {
		a, err := mail.ParseAddress(addr)

		return mailto && err == nil && a.Name == "" && a.Address == addr && !strings.ContainsAny(addr, "?&%")
	}

	u, err := url.Parse(s)

	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}
