// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestPagecachePurge(t *testing.T) {
	start := time.Date(2026, 11, 29, 14, 0, 0, 500_000_000, time.UTC)

	var (
		calls []agentapi.PageCachePurgeRequest
		slept time.Duration
	)

	p := pagecachePurge{
		purge: func(_ context.Context, req agentapi.PageCachePurgeRequest) error {
			calls = append(calls, req)
			return nil
		},
		sleep: func(_ context.Context, d time.Duration) error { slept += d; return nil },
		now:   func() time.Time { return start },
	}

	if err := p.run(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}

	// At once, then after the quiet time only for a change since the start.
	if len(calls) != 2 || calls[0] != (agentapi.PageCachePurgeRequest{User: "blog"}) ||
		calls[1] != (agentapi.PageCachePurgeRequest{User: "blog", ChangedSince: start}) || slept != purgeQuiet {
		t.Fatalf("calls %+v, slept %v", calls, slept)
	}

	fail := errors.New("agent down")
	p = pagecachePurge{
		purge: func(context.Context, agentapi.PageCachePurgeRequest) error { return fail },
		sleep: func(context.Context, time.Duration) error { t.Fatal("slept after a failed purge"); return nil },
		now:   time.Now,
	}

	if err := p.run(t.Context(), "blog"); !errors.Is(err, fail) {
		t.Fatalf("failed purge: %v", err)
	}

	if err := p.run(t.Context(), "../x"); err == nil {
		t.Fatal("bad site name")
	}
}
