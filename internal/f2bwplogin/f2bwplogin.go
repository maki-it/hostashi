// SPDX-License-Identifier: AGPL-3.0-or-later

// Package f2bwplogin keeps fail2ban's WordPress login jail (ADR-0021
// addendum 1) in step with the sites. The jail reads the access logs of
// the sites whose hardening rate-limits wp-login.php and blocks an address
// after too many failed logins there. The installer ships the jail's filter;
// this package writes the jail itself, because its log files change with
// the sites, and fail2ban refuses a jail without log files, so the file is
// removed when no site needs it.
package f2bwplogin

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// DefaultPath is the file on the server.
const DefaultPath = "/etc/fail2ban/jail.d/hostashi-wp-login.local"

// Jail is the jail's name, agentapi.Fail2banWPLoginJail.
const Jail = agentapi.Fail2banWPLoginJail

// Render returns the jail for the given access logs, or nil when there is
// none. The paths are built by the agent from validated site users; they
// are sorted and deduplicated so the file only changes when the set does.
// A path with a character that would break fail2ban's list is skipped.
func Render(logs []string) []byte {
	ls := slices.Clone(logs)
	ls = slices.DeleteFunc(ls, func(p string) bool {
		return p == "" || !filepath.IsAbs(p) || strings.ContainsAny(p, " \t\r\n%#;")
	})

	slices.Sort(ls)
	ls = slices.Compact(ls)

	if len(ls) == 0 {
		return nil
	}

	var b bytes.Buffer

	b.WriteString("# Managed by Hostashi (ADR-0021 addendum 1); web.apply rewrites this file.\n")
	b.WriteString("# Blocks an address after 10 failed WordPress logins within 10 minutes on\n")
	b.WriteString("# the sites whose hardening rate-limits wp-login.php.\n\n")
	b.WriteString("[" + Jail + "]\n")
	b.WriteString("enabled = true\nbackend = auto\nfilter = " + Jail + "\nport = http,https\nfindtime = 10m\nmaxretry = 10\nlogpath = ")

	for i, p := range ls {
		if i > 0 {
			b.WriteString("\n          ")
		}

		b.WriteString(p)
	}

	b.WriteString("\n")

	return b.Bytes()
}

// File is the managed file and how fail2ban learns about a change.
type File struct {
	Path string
	// Reload makes fail2ban read its configuration again; nil skips it.
	Reload func(ctx context.Context) error
}

// Sync writes the jail for the given access logs (or removes it when there
// is none) and reloads fail2ban when the content changed. It reports
// whether it changed anything.
func (f *File) Sync(ctx context.Context, logs []string) (bool, error) {
	want := Render(logs)

	have, err := os.ReadFile(f.Path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if want == nil {
			return false, nil
		}
	case err != nil:
		return false, fmt.Errorf("f2bwplogin: %w", err)
	case bytes.Equal(have, want):
		return false, nil
	}

	if want == nil {
		if err := os.Remove(f.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("f2bwplogin: %w", err)
		}
	} else if err := writeAtomic(f.Path, want); err != nil {
		return false, err
	}

	if f.Reload != nil {
		if err := f.Reload(ctx); err != nil {
			return true, fmt.Errorf("f2bwplogin: reload fail2ban: %w", err)
		}
	}

	return true, nil
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".hostashi-wp-login-*")
	if err != nil {
		return fmt.Errorf("f2bwplogin: %w", err)
	}

	defer os.Remove(tmp.Name())

	for _, step := range []func() error{
		func() error { _, err := tmp.Write(b); return err },
		func() error { return tmp.Chmod(0o644) },
		tmp.Sync,
	} {
		if err := step(); err != nil {
			_ = tmp.Close()

			return fmt.Errorf("f2bwplogin: %w", err)
		}
	}

	if err := tmp.Close(); err != nil {
		return fmt.Errorf("f2bwplogin: %w", err)
	}

	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("f2bwplogin: %w", err)
	}

	return nil
}
