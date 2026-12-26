// SPDX-License-Identifier: AGPL-3.0-or-later

// Package typo3rel tells which TYPO3 releases exist and how long a line
// gets free updates, from get.typo3.org (ADR-0102). A line is asked for
// only when a site of the panel uses it, at most once a day; the request
// names the major version and nothing about the server or its sites.
package typo3rel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// DefaultURL is TYPO3's release API.
const DefaultURL = "https://get.typo3.org/api/v1"

const (
	// maxAge is how long an answer is used.
	maxAge = 24 * time.Hour
	// retryAfter is the pause after a failed request.
	retryAfter = 10 * time.Minute
	timeout    = 5 * time.Second
	maxBody    = 1 << 20
	// typeSecurity marks a release with security fixes.
	typeSecurity = "security"
)

// Info is what is known about the line of an installed version.
type Info struct {
	// Latest is the newest release the installed version can move to: of
	// the free ones, or also of the paid ones when the installed version
	// is itself newer than the last free one.
	Latest string
	// Security: a release after the installed one, up to Latest, fixes
	// security problems.
	Security bool
	// FreeUntil and PaidUntil are the ends of free and of paid (ELTS)
	// updates.
	FreeUntil, PaidUntil time.Time
	// Checked is when the data was read.
	Checked time.Time
}

// Source reads and caches the releases.
type Source struct {
	URL    string       // DefaultURL unless set
	Client *http.Client // a client with a timeout unless set
	Now    func() time.Time

	mu    sync.Mutex
	lines map[int]*line
}

type line struct {
	releases   []release
	free, paid time.Time
	checked    time.Time
	tried      time.Time
	err        error
}

type release struct {
	Version string `json:"version"`
	Type    string `json:"type"`
	ELTS    bool   `json:"elts"`
}

type major struct {
	Version json.Number `json:"version"`
	Free    string      `json:"maintained_until"`
	Paid    string      `json:"elts_until"`
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}

	return time.Now()
}

// Info returns what is known about the line of the installed version. When
// a new request fails, the last answer is returned as long as there is one.
func (s *Source) Info(ctx context.Context, installed string) (Info, error) {
	v, ok := parse(installed)
	if !ok {
		return Info{}, fmt.Errorf("typo3rel: invalid version %q", installed)
	}

	// One request at a time: everyone else waits for its answer.
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.lines == nil {
		s.lines = map[int]*line{}
	}

	l := s.lines[v[0]]
	if l == nil {
		l = &line{}
		s.lines[v[0]] = l
	}

	now := s.now()
	if now.Sub(l.checked) > maxAge && now.Sub(l.tried) > retryAfter {
		l.tried = now
		l.err = s.fetch(ctx, v[0], l)

		if l.err == nil {
			l.checked = now
		}
	}

	if l.checked.IsZero() {
		return Info{}, l.err
	}

	return l.info(v), nil
}

func (l *line) info(installed [3]int) Info {
	out := Info{FreeUntil: l.free, PaidUntil: l.paid, Checked: l.checked}

	var free [3]int

	for _, r := range l.releases {
		if v, ok := parse(r.Version); ok && !r.ELTS && less(free, v) {
			free = v
		}
	}

	paid := less(free, installed)
	latest := [3]int{}

	for _, r := range l.releases {
		v, ok := parse(r.Version)
		if !ok || (r.ELTS && !paid) {
			continue
		}

		if less(latest, v) {
			latest, out.Latest = v, r.Version
		}

		if r.Type == typeSecurity && less(installed, v) {
			out.Security = true
		}
	}

	return out
}

func (s *Source) fetch(ctx context.Context, maj int, l *line) error {
	// The panel's request may end early; its answer is for everyone.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	var majors []major
	if err := s.get(ctx, "/major/", &majors); err != nil {
		return err
	}

	var releases []release
	if err := s.get(ctx, "/major/"+strconv.Itoa(maj)+"/release/", &releases); err != nil {
		return err
	}

	if len(releases) == 0 {
		return fmt.Errorf("typo3rel: no releases of TYPO3 %d", maj)
	}

	for _, m := range majors {
		// The API writes 13 as 13.0.
		if f, err := m.Version.Float64(); err != nil || math.Abs(f-float64(maj)) > 1e-9 {
			continue
		}

		free, err := time.Parse(time.RFC3339, m.Free)
		if err != nil {
			return errors.New("typo3rel: the end of free updates is not a time")
		}

		l.free, l.paid, l.releases = free, time.Time{}, releases
		if paid, err := time.Parse(time.RFC3339, m.Paid); err == nil {
			l.paid = paid
		}

		return nil
	}

	return fmt.Errorf("typo3rel: TYPO3 %d is unknown", maj)
}

func (s *Source) get(ctx context.Context, path string, into any) error {
	base := s.URL
	if base == "" {
		base = DefaultURL
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return fmt.Errorf("typo3rel: %w", err)
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "hostashi")

	client := s.Client
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}

	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("typo3rel: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("typo3rel: %s answered %s", path, res.Status)
	}

	if err := json.NewDecoder(io.LimitReader(res.Body, maxBody)).Decode(into); err != nil {
		return fmt.Errorf("typo3rel: %s: %w", path, err)
	}

	return nil
}

// parse splits a released version.
func parse(v string) (out [3]int, ok bool) {
	if !agentapi.ValidTYPO3Version(v) {
		return out, false
	}

	for i, p := range strings.SplitN(v, ".", 3) {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}

		out[i] = n
	}

	return out, true
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}

	return false
}
