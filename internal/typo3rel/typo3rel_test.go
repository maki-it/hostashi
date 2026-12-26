// SPDX-License-Identifier: AGPL-3.0-or-later

package typo3rel

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

const (
	majorsJSON = `[{"version":13.0,"maintained_until":"2027-12-31T00:00:00+01:00","elts_until":"2030-12-31T00:00:00+01:00"},
{"version":12.0,"maintained_until":"2026-04-30T00:00:00+02:00","elts_until":"2030-04-30T00:00:00+02:00"},{"version":6.2}]`
	releases13 = `[{"version":"13.4.9","type":"regular"},{"version":"13.4.10","type":"regular"},{"version":"13.4.8","type":"security"},{"version":"broken"}]`
	releases12 = `[{"version":"12.4.50","type":"security","elts":true},{"version":"12.4.45","type":"regular","elts":true},{"version":"12.4.41","type":"security"}]`
)

func newSource(t *testing.T) (s *Source, hits *atomic.Int32, down *atomic.Bool, now *time.Time) {
	t.Helper()

	hits, down = &atomic.Int32{}, &atomic.Bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)

		if down.Load() {
			w.WriteHeader(http.StatusBadGateway)

			return
		}

		body, ok := map[string]string{"/major/": majorsJSON, "/major/13/release/": releases13, "/major/12/release/": releases12, "/major/15/release/": releases13}[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)

			return
		}

		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	at := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	now = &at

	return &Source{URL: srv.URL, Now: func() time.Time { return *now }}, hits, down, now
}

func TestInfo(t *testing.T) {
	s, _, _, _ := newSource(t)

	for _, tc := range []struct {
		installed, latest string
		security          bool
	}{
		{"13.4.10", "13.4.10", false},
		{"13.4.8", "13.4.10", false},
		{"13.4.7", "13.4.10", true},
		// Newer than the API knows: nothing to do.
		{"13.4.11", "13.4.10", false},
		// The free line ended with 12.4.41; paid releases do not count...
		{"12.4.41", "12.4.41", false},
		{"12.4.40", "12.4.41", true},
		// ... unless the site already runs one.
		{"12.4.45", "12.4.50", true},
	} {
		got, err := s.Info(t.Context(), tc.installed)
		if err != nil || got.Latest != tc.latest || got.Security != tc.security {
			t.Errorf("%s: %+v, %v", tc.installed, got, err)
		}
	}

	got, _ := s.Info(t.Context(), "12.4.41")
	if got.FreeUntil.Year() != 2026 || got.PaidUntil.Year() != 2030 {
		t.Errorf("support ends: %+v", got)
	}

	for _, v := range []string{"", "13", "13.4", "13.4.10/../..", "11.5.1", "15.0.1"} {
		if got, err := s.Info(t.Context(), v); err == nil {
			t.Errorf("%q: %+v, want an error", v, got)
		}
	}
}

func TestInfoCache(t *testing.T) {
	s, hits, down, now := newSource(t)
	ask := func() (Info, error) { return s.Info(t.Context(), "13.4.8") }

	down.Store(true)

	if _, err := ask(); err == nil {
		t.Fatal("no error while the service is down")
	}

	n := hits.Load()

	if _, err := ask(); err == nil || hits.Load() != n {
		t.Fatalf("a failed request was repeated at once: %v, %d hits", err, hits.Load())
	}

	down.Store(false)

	*now = now.Add(retryAfter + time.Second)

	first, err := ask()
	if err != nil {
		t.Fatal(err)
	}

	n = hits.Load()
	*now = now.Add(maxAge - time.Minute)

	if _, err := ask(); err != nil || hits.Load() != n {
		t.Fatalf("asked again within a day: %v", err)
	}

	// An outage keeps the last answer with its time.
	down.Store(true)

	*now = now.Add(time.Hour)

	got, err := ask()
	if err != nil || got != first || hits.Load() == n {
		t.Fatalf("after an outage: %+v, %v", got, err)
	}
}
