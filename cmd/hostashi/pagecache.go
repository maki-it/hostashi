// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
)

// purgeQuiet is how long a purge waits for further changes before it
// purges once more (ADR-0080 part 4, Kim 2026-11-29).
const purgeQuiet = 5 * time.Second

// pagecachePurge serves hostashi-pagecache-purge@SITE.service: it purges
// the site's page cache at once, waits, and purges again only when the
// signal file changed in the meantime. The service has no capabilities and
// cannot look into the site's home, so the agent checks the file's time.
type pagecachePurge struct {
	purge func(ctx context.Context, req agentapi.PageCachePurgeRequest) error
	sleep func(ctx context.Context, d time.Duration) error
	now   func() time.Time
}

func newPagecachePurge(socket string) pagecachePurge {
	c := agentrpc.NewClient(socket)

	return pagecachePurge{
		purge: func(ctx context.Context, req agentapi.PageCachePurgeRequest) error {
			_, err := agentapi.PageCachePurge.Call(ctx, c, req)

			return err
		},
		sleep: func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()

			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		},
		now: time.Now,
	}
}

func (p pagecachePurge) run(ctx context.Context, site string) error {
	if err := (agentapi.PageCachePurgeRequest{User: site}).Validate(); err != nil {
		return err
	}

	start := p.now()

	if err := p.purge(ctx, agentapi.PageCachePurgeRequest{User: site}); err != nil {
		return fmt.Errorf("pagecache-purge %s: %w", site, err)
	}

	if err := p.sleep(ctx, purgeQuiet); err != nil {
		return err
	}

	// A change after the first purge began wants one more.
	if err := p.purge(ctx, agentapi.PageCachePurgeRequest{User: site, ChangedSince: start}); err != nil {
		return fmt.Errorf("pagecache-purge %s: %w", site, err)
	}

	return nil
}
