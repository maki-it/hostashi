// SPDX-License-Identifier: AGPL-3.0-or-later

package cpimport

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Several imports run at the same time (ADR-0026 Addendum 2). Each job
// first takes its site's lock, so one site never has two jobs and the
// web root swap and the clean-up of that site wait for it, and then one
// of the first Parallel slot locks. A job that finds none free waits in
// line: it takes a slot only when no import of another site queued before
// it still waits, so imports start in the order they were asked for.

// Waiting.
const (
	// DefaultWaitPoll is how often a waiting job looks for a free slot.
	DefaultWaitPoll = 2 * time.Second
	// MaxWait is how long a job waits for a slot before it gives up and
	// records the import as failed; the unit's TimeoutStartSec is longer
	// by the time an import may take.
	MaxWait = 12 * time.Hour
	// startGrace is how long a queued import counts as starting before
	// its job takes the site's lock.
	startGrace = time.Minute
)

// ErrWaitedTooLong is recorded when no slot came free within MaxWait.
var ErrWaitedTooLong = errors.New("cpimport: waited too long for a free import slot")

func siteLockPath(dir, site string) string { return filepath.Join(dir, "site-"+site+".lock") }

func slotPath(dir string, n int) string {
	return filepath.Join(dir, "slot-"+strconv.Itoa(n)+".lock")
}

// pending reports whether r waits for a slot or is about to: queued, and
// its job holds the site's lock or it was asked for less than a minute
// ago. A queued import whose job never came is stale and does not count.
func pending(dir string, r Import, now time.Time) bool {
	if r.State != agentapi.ImportQueued {
		return false
	}

	return now.Sub(r.Created) < startGrace || held(siteLockPath(dir, r.Site))
}

// siteBusy reports whether the site has an import that runs, waits or is
// about to start.
func siteBusy(dir, site string, all []Import, now time.Time) bool {
	if held(siteLockPath(dir, site)) {
		return true
	}

	for _, r := range all {
		if r.Site == site && r.State == agentapi.ImportQueued && now.Sub(r.Created) < startGrace {
			return true
		}
	}

	return false
}

// active reports whether r's job may still use its drop-in and record.
func active(dir string, r Import, now time.Time) bool {
	return r.State == agentapi.ImportRunning || pending(dir, r, now)
}

// ahead counts the imports of other sites that were queued before r and
// still wait or are about to start.
func ahead(dir string, r Import, all []Import, now time.Time) int {
	n := 0

	for _, o := range all {
		if o.ID == r.ID || o.Site == r.Site || !pending(dir, o, now) {
			continue
		}

		if o.Created.Before(r.Created) || (o.Created.Equal(r.Created) && o.ID < r.ID) {
			n++
		}
	}

	return n
}

// takeSlot takes the first free one of the first limit slots; ok is false
// when all are taken.
func takeSlot(dir string, limit int) (unlock func(), ok bool, err error) {
	for n := range max(limit, 1) {
		unlock, err := lock(slotPath(dir, n))

		switch {
		case err == nil:
			return unlock, true, nil
		case !errors.Is(err, ErrBusy):
			return nil, false, err
		}
	}

	return nil, false, nil
}

// slotWait is what waitSlot needs; tests shorten the times.
type slotWait struct {
	Dir     string
	Limit   func() int       // read again on every look, so a change applies to waiting jobs
	Report  func(ahead int)  // called when the job starts or keeps waiting and its place changed
	Poll    time.Duration    // DefaultWaitPoll if zero
	MaxWait time.Duration    // MaxWait if zero
	Now     func() time.Time // time.Now if nil
	Read    func() ([]Import, error)
}

// waitSlot returns once r holds a slot. The caller holds r's site lock.
func waitSlot(ctx context.Context, w slotWait, r Import) (func(), error) {
	poll, limit, now := w.Poll, w.MaxWait, w.Now
	if poll <= 0 {
		poll = DefaultWaitPoll
	}

	if limit <= 0 {
		limit = MaxWait
	}

	if now == nil {
		now = time.Now
	}

	deadline := now().Add(limit)
	last := -1

	for {
		all, err := w.Read()
		if err != nil {
			return nil, err
		}

		n := ahead(w.Dir, r, all, now())
		if n == 0 {
			unlock, ok, err := takeSlot(w.Dir, w.Limit())
			if err != nil {
				return nil, err
			}

			if ok {
				return unlock, nil
			}
		}

		if n != last {
			w.Report(n)
			last = n
		}

		if !now().Before(deadline) {
			return nil, fmt.Errorf("%w (%s)", ErrWaitedTooLong, limit)
		}

		t := time.NewTimer(poll)

		select {
		case <-ctx.Done():
			t.Stop()

			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// readImports reads every record in dir, newest first.
func readImports(dir string) ([]Import, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cpimport: %w", err)
	}

	var out []Import

	for _, e := range entries {
		m := importFileRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}

		r, err := readRecord(dir, m[1], owner())
		if err != nil {
			// A record the job could not finish writing; it no longer
			// counts as running.
			continue
		}

		out = append(out, r)
	}

	sortNewest(out)

	return out, nil
}
