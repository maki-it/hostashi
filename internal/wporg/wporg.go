// SPDX-License-Identifier: AGPL-3.0-or-later

// Package wporg reads from WordPress.org what it published: the checksums
// of a version of WordPress or of a plugin, and single files of its
// archive (ADR-0103). A request names the version, the language or the
// plugin and nothing about the server or its sites.
//
// Answers are kept on disk, because many sites run the same versions: the
// files of a published version do not change.
package wporg

import (
	"archive/zip"
	"cmp"
	"context"
	"crypto/md5" // #nosec G501 -- WordPress.org publishes MD5 only for WordPress itself
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// The addresses of WordPress.org.
const (
	DefaultAPI       = "https://api.wordpress.org"
	DefaultDownloads = "https://downloads.wordpress.org"
)

const (
	sumsAge     = 14 * 24 * time.Hour
	archiveAge  = 24 * time.Hour
	sumsTimeout = 20 * time.Second
	// archiveTimeout: WordPress itself has about 35 MB.
	archiveTimeout = 3 * time.Minute
	maxSums        = 16 << 20
	maxArchive     = 256 << 20
	// maxFiles bounds the files of one version.
	maxFiles = 100_000
)

// Errors of a Source.
var (
	// ErrUnknown: WordPress.org has no such version or plugin.
	ErrUnknown = errors.New("wporg: unknown to WordPress.org")
	// ErrNoFile: the version has no such file.
	ErrNoFile = errors.New("wporg: no such file in this version")
	// ErrTooLarge: the file is larger than the caller takes.
	ErrTooLarge = errors.New("wporg: the file is too large")
)

// Version is a version of WordPress (Slug "", with its Locale, "" for
// English) or of a plugin.
type Version struct {
	Slug, Version, Locale string
}

// Source reads from WordPress.org.
type Source struct {
	// Dir keeps the answers. It is created when needed.
	Dir string
	// API and Downloads replace the addresses in tests.
	API, Downloads string
	Client         *http.Client
	Now            func() time.Time

	// mu: one download at a time; whoever waits finds the answer on disk.
	mu sync.Mutex
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}

	return time.Now()
}

func (v Version) check() error {
	if !agentapi.ValidWPVersion(v.Version) || (v.Locale != "" && !agentapi.ValidWPLocale(v.Locale)) {
		return ErrUnknown
	}

	if v.Slug != "" && agentapi.ValidateWPSlug(v.Slug) != nil {
		return ErrUnknown
	}

	return nil
}

// Files returns the published files of a version with their checksums,
// sorted by path, or ErrUnknown.
func (s *Source) Files(ctx context.Context, v Version) ([]agentapi.OriginalFile, error) {
	if err := v.check(); err != nil {
		return nil, err
	}

	addr := cmp.Or(s.Downloads, DefaultDownloads) + "/plugin-checksums/" + url.PathEscape(v.Slug) + "/" + url.PathEscape(v.Version) + ".json"
	if v.Slug == "" {
		addr = cmp.Or(s.API, DefaultAPI) + "/core/checksums/1.0/?" + url.Values{"version": {v.Version}, "locale": {cmp.Or(v.Locale, "en_US")}}.Encode()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	name, err := s.fetch(ctx, addr, ".json", sumsAge, sumsTimeout, maxSums)
	if err != nil {
		return nil, err
	}

	b, err := os.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("wporg: %w", err)
	}

	files, err := parse(v.Slug, b)
	if err != nil {
		// Not to be used again: neither a broken answer nor one for a
		// version that may still be published.
		_ = os.Remove(name)
	}

	return files, err
}

// oneOrMore is a checksum, or a list of them for a file that was published
// in more than one form.
type oneOrMore []string

// UnmarshalJSON reads both forms.
func (o *oneOrMore) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*o = oneOrMore{one}

		return nil
	}

	return json.Unmarshal(b, (*[]string)(o))
}

type pluginSums struct {
	Files map[string]struct {
		MD5    oneOrMore `json:"md5"`
		SHA256 oneOrMore `json:"sha256"`
	} `json:"files"`
}

func parse(slug string, b []byte) ([]agentapi.OriginalFile, error) {
	var out []agentapi.OriginalFile

	if slug == "" {
		var in struct {
			Checksums json.RawMessage `json:"checksums"`
		}

		if err := json.Unmarshal(b, &in); err != nil {
			return nil, fmt.Errorf("wporg: checksums: %w", err)
		}

		// "false" for a version it does not know.
		var sums map[string]string
		if json.Unmarshal(in.Checksums, &sums) != nil {
			return nil, ErrUnknown
		}

		for p, m := range sums {
			out = append(out, agentapi.OriginalFile{Path: p, Sums: []string{strings.ToLower(m)}})
		}
	} else {
		var in pluginSums
		if err := json.Unmarshal(b, &in); err != nil {
			return nil, fmt.Errorf("wporg: checksums: %w", err)
		}

		for p, f := range in.Files {
			sums := f.SHA256
			if len(sums) == 0 {
				sums = f.MD5
			}

			for i := range sums {
				sums[i] = strings.ToLower(sums[i])
			}

			out = append(out, agentapi.OriginalFile{Path: p, Sums: sums})
		}
	}

	if len(out) == 0 {
		return nil, ErrUnknown
	}

	if len(out) > maxFiles {
		return nil, fmt.Errorf("wporg: %d files in one version", len(out))
	}

	for _, f := range out {
		if err := agentapi.ValidateOriginalFile(f); err != nil {
			return nil, fmt.Errorf("wporg: checksums: %w", err)
		}
	}

	slices.SortFunc(out, func(a, b agentapi.OriginalFile) int { return strings.Compare(a.Path, b.Path) })

	return out, nil
}

// File returns one published file of a version, at most limit bytes, from
// its archive. The content must have one of the published checksums.
func (s *Source) File(ctx context.Context, v Version, name string, limit int64) ([]byte, error) {
	files, err := s.Files(ctx, v)
	if err != nil {
		return nil, err
	}

	i, ok := slices.BinarySearchFunc(files, name, func(f agentapi.OriginalFile, n string) int { return strings.Compare(f.Path, n) })
	if !ok {
		return nil, ErrNoFile
	}

	addr, top := cmp.Or(s.Downloads, DefaultDownloads), v.Slug

	switch {
	case v.Slug != "":
		addr += "/plugin/" + url.PathEscape(v.Slug+"."+v.Version) + ".zip"
	case v.Locale == "" || v.Locale == "en_US":
		addr, top = addr+"/release/wordpress-"+url.PathEscape(v.Version)+".zip", "wordpress"
	default:
		addr, top = addr+"/release/"+v.Locale+"/wordpress-"+url.PathEscape(v.Version)+".zip", "wordpress"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	archive, err := s.fetch(ctx, addr, ".zip", archiveAge, archiveTimeout, maxArchive)
	if err != nil {
		return nil, err
	}

	b, err := unpack(archive, top+"/"+name, limit)
	if err != nil {
		return nil, err
	}

	if !published(b, files[i].Sums) {
		return nil, fmt.Errorf("wporg: %s in the archive of %s %s does not have its published checksum", name, top, v.Version)
	}

	return b, nil
}

func unpack(archive, name string, limit int64) ([]byte, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return nil, fmt.Errorf("wporg: archive: %w", err)
	}
	defer z.Close()

	f, err := z.Open(name)
	if err != nil {
		return nil, ErrNoFile
	}
	defer f.Close()

	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return nil, ErrNoFile
	}

	// The size in the archive's index is not trusted.
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, fmt.Errorf("wporg: archive: %w", err)
	}

	if int64(len(b)) > limit {
		return nil, ErrTooLarge
	}

	return b, nil
}

func published(b []byte, sums []string) bool {
	s, m := sha256.Sum256(b), md5.Sum(b) // #nosec G401 -- see the import

	return slices.ContainsFunc(sums, func(v string) bool {
		if len(v) == hex.EncodedLen(sha256.Size) {
			return v == hex.EncodeToString(s[:])
		}

		return v == hex.EncodeToString(m[:])
	})
}

// fetch returns the file that holds the answer of addr, from the disk while
// it is younger than age. Callers hold s.mu.
func (s *Source) fetch(ctx context.Context, addr, ext string, age, timeout time.Duration, limit int64) (string, error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return "", fmt.Errorf("wporg: %w", err)
	}

	h := sha256.Sum256([]byte(addr))
	name := filepath.Join(s.Dir, hex.EncodeToString(h[:])+ext)

	s.prune()

	if fi, err := os.Stat(name); err == nil && s.now().Sub(fi.ModTime()) < age {
		return name, nil
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return "", fmt.Errorf("wporg: %w", err)
	}

	req.Header.Set("User-Agent", "hostashi")

	client := s.Client
	if client == nil {
		client = http.DefaultClient
	}

	res, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("wporg: %w", err)
	}
	defer res.Body.Close()

	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return "", ErrUnknown
	default:
		return "", fmt.Errorf("wporg: %s answered %s", req.URL.Host, res.Status)
	}

	tmp, err := os.CreateTemp(s.Dir, ".download-*")
	if err != nil {
		return "", fmt.Errorf("wporg: %w", err)
	}
	defer os.Remove(tmp.Name())

	n, err := io.Copy(tmp, io.LimitReader(res.Body, limit+1))
	if err == nil && n > limit {
		err = ErrTooLarge
	}

	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), name)
	}

	if err != nil {
		return "", fmt.Errorf("wporg: %w", err)
	}

	now := s.now()
	_ = os.Chtimes(name, now, now)

	return name, nil
}

// prune deletes the answers that are too old to be used.
func (s *Source) prune() {
	es, err := os.ReadDir(s.Dir)
	if err != nil {
		return
	}

	for _, e := range es {
		age := archiveAge
		if filepath.Ext(e.Name()) == ".json" {
			age = sumsAge
		}

		if fi, err := e.Info(); err == nil && s.now().Sub(fi.ModTime()) >= age {
			_ = os.Remove(filepath.Join(s.Dir, e.Name()))
		}
	}
}
