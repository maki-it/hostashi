// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/purgeunit"
)

// purgeQuiet is how long a purge waits for further changes before it
// purges once more (ADR-0080 part 4, Kim 2026-11-29).
const purgeQuiet = 5 * time.Second

// pagecachePurge serves hostashi-pagecache-purge@SITE.service: it purges
// the site's page cache at once, waits, and purges again only when the
// signal file changed in the meantime. Only the file's modification time
// is read (Lstat, so a link is not followed); its content never.
type pagecachePurge struct {
	purge func(ctx context.Context, user string) error
	mtime func(path string) (time.Time, bool)
	sleep func(ctx context.Context, d time.Duration) error
	now   func() time.Time
}

func newPagecachePurge(socket string) pagecachePurge {
	c := agentrpc.NewClient(socket)

	return pagecachePurge{
		purge: func(ctx context.Context, user string) error {
			_, err := agentapi.PageCachePurge.Call(ctx, c, agentapi.PageCachePurgeRequest{User: user})

			return err
		},
		mtime: func(path string) (time.Time, bool) {
			fi, err := os.Lstat(path) //nolint:gosec // only the time of the file the agent named in the drop-in, no link followed
			if err != nil {
				return time.Time{}, false
			}

			return fi.ModTime(), true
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

func (p pagecachePurge) run(ctx context.Context, site, signal string) error {
	if err := (agentapi.PageCachePurgeRequest{User: site}).Validate(); err != nil {
		return err
	}

	if signal == "" {
		return errors.New("pagecache-purge: " + purgeunit.EnvSignal + " is not set")
	}

	start := p.now()

	if err := p.purge(ctx, site); err != nil {
		return fmt.Errorf("pagecache-purge %s: %w", site, err)
	}

	if err := p.sleep(ctx, purgeQuiet); err != nil {
		return err
	}

	// A change after the first purge began wants one more. The
	// modification time has whole-second resolution on some file systems:
	// a write in the same second as the start counts as later.
	if t, ok := p.mtime(signal); ok && !t.Before(start.Truncate(time.Second)) {
		if err := p.purge(ctx, site); err != nil {
			return fmt.Errorf("pagecache-purge %s: %w", site, err)
		}
	}

	return nil
}
