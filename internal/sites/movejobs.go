// SPDX-License-Identifier: AGPL-3.0-or-later

package sites

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// StartMoveCopy starts a pass of a move of a site to another pool in the
// background (ADR-0082), as a copy job that CopyJob reports. The first
// pass makes a new copy (PrepareMove with needBytes and needInodes) and
// calls prepared with its path before anything is copied, so the caller
// can put it into the site's disk quota; the final pass (req.Sync) opens
// the copy of the first. Only one copy may touch a site at a time.
func (m *Manager) StartMoveCopy(ctx context.Context, req agentapi.SiteMoveCopyRequest, needBytes, needInodes uint64, prepared func(stage string, uid uint32) error) (agentapi.SiteHomeCopyJob, error) {
	if err := req.Validate(); err != nil {
		return agentapi.SiteHomeCopyJob{}, err
	}

	m.mu.Lock()
	site, ok := m.reg.Site(req.Site)
	m.mu.Unlock()

	if !ok {
		return agentapi.SiteHomeCopyJob{}, ErrNotFound
	}

	c := &m.copies

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.busy[req.Site] {
		return agentapi.SiteHomeCopyJob{}, ErrCopyBusy
	}

	var (
		tg  MoveTarget
		err error
	)

	if req.Sync {
		tg, err = m.openMoveCopy(req.Site, req.Pool)
	} else {
		tg, err = m.PrepareMove(req.Site, req.Pool, needBytes, needInodes)
		if err == nil && prepared != nil {
			if err = prepared(tg.Stage, site.UID); err != nil {
				unix.Close(tg.FD)

				if aerr := m.AbortMove(req.Site, req.Pool); aerr != nil {
					m.opt.Log.ErrorContext(ctx, "move: remove the new copy", "site", req.Site, "err", aerr)
				}
			}
		}
	}

	if err != nil {
		return agentapi.SiteHomeCopyJob{}, err
	}

	if c.jobs == nil {
		c.jobs, c.busy = map[string]*copyJob{}, map[string]bool{}
	}

	c.prune()

	b := make([]byte, 8)
	_, _ = rand.Read(b)

	j := &copyJob{
		job:  agentapi.SiteHomeCopyJob{ID: hex.EncodeToString(b), Source: req.Site, Pool: req.Pool, Sync: req.Sync, State: agentapi.JobRunning, Started: time.Now().UTC()},
		done: make(chan struct{}),
	}

	c.jobs[j.job.ID] = j
	c.busy[req.Site] = true

	go m.runMoveCopy(context.WithoutCancel(ctx), j, tg, req.Since)

	return j.job, nil
}

func (m *Manager) runMoveCopy(ctx context.Context, j *copyJob, tg MoveTarget, since time.Time) {
	defer close(j.done)
	defer unix.Close(tg.FD)

	ctx, cancel := context.WithTimeout(ctx, MaxCopyDuration)
	defer cancel()

	walk, err := m.walkForMove(ctx, j.job.Source, tg.FD, tg.Home, func(w *copyWalk) {
		if j.job.Sync {
			w.sync, w.since = true, unix.NsecToTimespec(since.UnixNano())
		}

		m.copies.mu.Lock()
		j.walk = w
		m.copies.mu.Unlock()
	})

	c := &m.copies

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.busy, j.job.Source)

	j.walk = walk
	j.job.Finished = time.Now().UTC()
	j.job.State = agentapi.JobDone

	if err != nil {
		j.job.State = agentapi.JobFailed
		j.job.Error = copyError(err)
		m.opt.Log.ErrorContext(ctx, "site move copy failed", "job", j.job.ID, "site", j.job.Source, "pool", j.job.Pool, "sync", j.job.Sync, "err", err)
	}
}

// MoveBusy reports whether a copy touches site user (a clone or a move),
// so other steps of a move wait for it.
func (m *Manager) MoveBusy(user string) bool {
	m.copies.mu.Lock()
	defer m.copies.mu.Unlock()

	return m.copies.busy[user]
}
