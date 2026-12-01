// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// lazyReloadDelay is how long after the last skipped reload the one
// deferred reload runs. A batch of new sites (an import, a script) ends
// with a single reload.
const lazyReloadDelay = 30 * time.Second

// lazyReload answers php.Manager.Loaded and siteslice.Manager.Loaded. A
// unit systemd has not loaded reads its new files when it first starts,
// so the immediate daemon-reload, which re-reads every unit (about 3 s
// with 1000 sites, docs/performance-baseline.md), is skipped. systemd
// still marks every unit as changed on disk until the next reload, and
// systemctl warns about that, so one reload follows lazyReloadDelay after
// the last skip, outside any request.
type lazyReload struct {
	loaded func(ctx context.Context, unit string) (bool, error)
	reload func(ctx context.Context) error
	delay  time.Duration
	log    *slog.Logger

	mu    sync.Mutex
	timer *time.Timer
}

// Loaded reports whether systemd has unit loaded; when it has not, it
// schedules the deferred reload.
func (l *lazyReload) Loaded(ctx context.Context, unit string) (bool, error) {
	ok, err := l.loaded(ctx, unit)
	if err == nil && !ok {
		l.schedule()
	}

	return ok, err
}

func (l *lazyReload) schedule() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.timer != nil {
		l.timer.Reset(l.delay)

		return
	}

	l.timer = time.AfterFunc(l.delay, l.fire)
}

func (l *lazyReload) fire() {
	l.mu.Lock()
	l.timer = nil
	l.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	if err := l.reload(ctx); err != nil && l.log != nil {
		l.log.WarnContext(ctx, "deferred systemd reload failed", "err", err)
	}
}
