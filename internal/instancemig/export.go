// SPDX-License-Identifier: AGPL-3.0-or-later

// Package instancemig moves a whole Hostashi instance to a new, empty
// Hostashi server (ADR-0094). This file is the old server's side: a
// consistent copy of the panel database and a manifest that the new server
// reads over the locked read-only SFTP session, plus the pre-flight checks
// the new server runs on that manifest before it imports anything.
package instancemig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/statefile"
	"github.com/maki-it/hostashi/internal/store"
)

// Format is the version of the manifest. The new server refuses a manifest
// with another format instead of guessing.
const Format = 1

// File names in the export directory.
const (
	SnapshotFile = "panel.db"
	ManifestFile = "manifest.json"
)

// MaxManifestSize bounds the manifest the new server reads.
const MaxManifestSize = 1 << 20

// Manifest describes an export.
type Manifest struct {
	Format int `json:"format"`
	// Version is the Hostashi version of the old server; Schema the panel
	// database's schema version of the snapshot.
	Version   string    `json:"version"`
	Schema    int       `json:"schema"`
	CreatedAt time.Time `json:"createdAt"`
	Sites     []Site    `json:"sites"`
	// Pools and PHP are the storage pools and PHP versions the sites use,
	// sorted and without duplicates, for the pre-flight check.
	Pools []string `json:"pools"`
	PHP   []string `json:"php"`
}

// Site is one site in the manifest.
type Site struct {
	Name string `json:"name"`
	Type string `json:"type"`
	PHP  string `json:"php,omitempty"`
	Pool string `json:"pool"`
	// Home is the site's home on the old server, where the new one reads
	// its files; empty for a site without an account.
	Home string `json:"home,omitempty"`
}

// Source is the old server's panel database.
type Source interface {
	SchemaVersion(ctx context.Context) (int, error)
	Sites(ctx context.Context) ([]store.Site, error)
	CopyTo(ctx context.Context, path string) error
}

var _ Source = (*store.Store)(nil)

// Prepare writes a consistent copy of the panel database and its manifest
// into dir, which must be an absolute clean path without symlinks, owned by
// the current user with mode 0700. The snapshot comes first, so the
// manifest never describes a newer database than the one next to it.
// Running it again replaces both (the final sync refreshes the export).
// pools maps the storage pools to their paths, for the sites' homes.
func Prepare(ctx context.Context, src Source, dir, version string, pools map[string]string, now time.Time) (Manifest, error) {
	if version == "" {
		return Manifest{}, errors.New("instancemig: empty version")
	}

	if err := statefile.CheckDir(dir, uint32(os.Geteuid())); err != nil { //nolint:gosec // uids fit in uint32
		return Manifest{}, fmt.Errorf("instancemig: %w", err)
	}

	if err := src.CopyTo(ctx, filepath.Join(dir, SnapshotFile)); err != nil {
		return Manifest{}, fmt.Errorf("instancemig: snapshot: %w", err)
	}

	m, err := build(ctx, src, version, pools, now)
	if err != nil {
		return Manifest{}, err
	}

	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return Manifest{}, fmt.Errorf("instancemig: %w", err)
	}

	if len(raw) > MaxManifestSize {
		return Manifest{}, fmt.Errorf("instancemig: manifest is larger than %d bytes", MaxManifestSize)
	}

	if err := statefile.Write(dir, ManifestFile, raw); err != nil {
		return Manifest{}, fmt.Errorf("instancemig: %w", err)
	}

	return m, nil
}

func build(ctx context.Context, src Source, version string, poolPaths map[string]string, now time.Time) (Manifest, error) {
	schema, err := src.SchemaVersion(ctx)
	if err != nil {
		return Manifest{}, fmt.Errorf("instancemig: %w", err)
	}

	sites, err := src.Sites(ctx)
	if err != nil {
		return Manifest{}, fmt.Errorf("instancemig: %w", err)
	}

	m := Manifest{
		Format:    Format,
		Version:   version,
		Schema:    schema,
		CreatedAt: now.UTC(),
		Sites:     make([]Site, 0, len(sites)),
		Pools:     []string{},
		PHP:       []string{},
	}

	pools := map[string]bool{}
	php := map[string]bool{}

	for _, s := range sites {
		site := Site{Name: s.Name, Type: s.Type, PHP: s.PHP, Pool: s.Pool}

		if s.Account {
			p, ok := poolPaths[s.Pool]
			if !ok {
				return Manifest{}, fmt.Errorf("instancemig: site %s: storage pool %q is unknown", s.Name, s.Pool)
			}

			site.Home = path.Join(p, s.Name)
			if err := checkHome(site); err != nil {
				return Manifest{}, err
			}
		}

		m.Sites = append(m.Sites, site)
		pools[s.Pool] = true

		if s.PHP != "" {
			php[s.PHP] = true
		}
	}

	m.Pools = sortedKeys(pools)
	m.PHP = sortedKeys(php)

	return m, nil
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}

	sort.Strings(out)

	return out
}

// ParseManifest decodes a manifest the new server read from the old one.
// Unknown fields and another format are refused.
func ParseManifest(raw []byte) (Manifest, error) {
	if len(raw) > MaxManifestSize {
		return Manifest{}, fmt.Errorf("instancemig: manifest is larger than %d bytes", MaxManifestSize)
	}

	var m Manifest

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("instancemig: manifest: %w", err)
	}

	if m.Format != Format {
		return Manifest{}, fmt.Errorf("instancemig: manifest format %d, want %d", m.Format, Format)
	}

	for _, site := range m.Sites {
		if err := agentapi.ValidateSiteUser(site.Name); err != nil {
			return Manifest{}, fmt.Errorf("instancemig: manifest: site %q: %w", site.Name, err)
		}

		if site.Home != "" {
			if err := checkHome(site); err != nil {
				return Manifest{}, err
			}
		}
	}

	return m, nil
}

// homeRe is what a home path may hold: it lands in a systemd drop-in and
// in SFTP requests.
var homeRe = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,1000}$`)

// checkHome accepts a clean absolute path that ends in the site's name.
func checkHome(s Site) error {
	if !homeRe.MatchString(s.Home) || path.Clean(s.Home) != s.Home || path.Base(s.Home) != s.Name || strings.Contains(s.Home, "/../") {
		return fmt.Errorf("instancemig: site %s: home %q is not a plain path ending in the site's name", s.Name, s.Home)
	}

	return nil
}
