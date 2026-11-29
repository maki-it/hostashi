// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestPagecachePurge(t *testing.T) {
	start := time.Date(2026, 11, 29, 14, 0, 0, 500_000_000, time.UTC)

	for name, tc := range map[string]struct {
		mtime  time.Time
		exists bool
		want   int
	}{
		"no change":         {mtime: start.Add(-time.Minute), exists: true, want: 1},
		"changed meanwhile": {mtime: start.Add(3 * time.Second), exists: true, want: 2},
		"same second":       {mtime: start.Truncate(time.Second), exists: true, want: 2},
		"no file":           {want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			var purged []string

			var slept time.Duration

			p := pagecachePurge{
				purge: func(_ context.Context, user string) error { purged = append(purged, user); return nil },
				mtime: func(path string) (time.Time, bool) {
					if path != "/home/blog/.hostashi/purge" {
						t.Fatalf("path %q", path)
					}

					return tc.mtime, tc.exists
				},
				sleep: func(_ context.Context, d time.Duration) error { slept += d; return nil },
				now:   func() time.Time { return start },
			}

			if err := p.run(t.Context(), "blog", "/home/blog/.hostashi/purge"); err != nil {
				t.Fatal(err)
			}

			if len(purged) != tc.want || purged[0] != "blog" || slept != purgeQuiet {
				t.Fatalf("purged %v, slept %v", purged, slept)
			}
		})
	}

	fail := errors.New("agent down")
	p := pagecachePurge{
		purge: func(context.Context, string) error { return fail },
		mtime: func(string) (time.Time, bool) { return time.Time{}, false },
		sleep: func(context.Context, time.Duration) error { t.Fatal("slept after a failed purge"); return nil },
		now:   time.Now,
	}

	if err := p.run(t.Context(), "blog", "/x"); !errors.Is(err, fail) {
		t.Fatalf("failed purge: %v", err)
	}

	if err := p.run(t.Context(), "../x", "/x"); err == nil {
		t.Fatal("bad site name")
	}

	if err := p.run(t.Context(), "blog", ""); err == nil {
		t.Fatal("no signal file")
	}
}
