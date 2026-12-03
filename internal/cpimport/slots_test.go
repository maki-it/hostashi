// SPDX-License-Identifier: AGPL-3.0-or-later

package cpimport

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func importsDir(t *testing.T) string {
	t.Helper()

	dir := filepath.Join(t.TempDir(), "imports")
	must(t, ensureDir(dir))

	return dir
}

func queued(t *testing.T, dir, id, site string, created time.Time) Import {
	t.Helper()

	r := Import{ID: id, Site: site, RemoteUser: "old" + site, DocRoot: "/home/old" + site + "/htdocs", Dir: agentapi.CloudPanelImportDir, State: agentapi.ImportQueued, Created: created}
	must(t, writeRecord(dir, r))

	return r
}

func waiter(dir string, limit *int, reports *[]int) slotWait {
	return slotWait{
		Dir:    dir,
		Limit:  func() int { return *limit },
		Report: func(n int) { *reports = append(*reports, n) },
		Poll:   5 * time.Millisecond,
		Read:   func() ([]Import, error) { return readImports(dir) },
	}
}

func TestWaitSlot(t *testing.T) {
	dir := importsDir(t)
	old := time.Now().Add(-time.Hour)
	limit := 2

	a := queued(t, dir, "000000000000000a", "alpha", old)
	b := queued(t, dir, "000000000000000b", "beta", old.Add(time.Second))
	c := queued(t, dir, "000000000000000c", "gamma", old.Add(2*time.Second))

	// Every job holds its site's lock while it waits.
	for _, s := range []string{"alpha", "beta", "gamma"} {
		unlock, err := lock(siteLockPath(dir, s))
		must(t, err)
		t.Cleanup(unlock)
	}

	var reports []int

	// The first two take a slot each without waiting.
	relA, err := waitSlot(t.Context(), waiter(dir, &limit, &reports), a)
	must(t, err)

	a.State = agentapi.ImportRunning
	must(t, writeRecord(dir, a))

	relB, err := waitSlot(t.Context(), waiter(dir, &limit, &reports), b)
	must(t, err)

	b.State = agentapi.ImportRunning
	must(t, writeRecord(dir, b))

	if len(reports) != 0 {
		t.Fatalf("reported without waiting: %v", reports)
	}

	// The third waits until one of them ends.
	got := make(chan error, 1)

	var cReports []int

	go func() {
		rel, err := waitSlot(t.Context(), waiter(dir, &limit, &cReports), c)
		if err == nil {
			rel()
		}

		got <- err
	}()

	select {
	case err := <-got:
		t.Fatalf("third import started with both slots taken: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	relA()
	relB()

	select {
	case err := <-got:
		must(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("third import did not start after a slot came free")
	}

	if !slices.Equal(cReports, []int{0}) {
		t.Fatalf("reports %v", cReports)
	}
}

// A later import waits behind an earlier one, even when a slot is free
// for a moment, and a lower limit applies to jobs that already wait.
func TestWaitSlotOrder(t *testing.T) {
	dir := importsDir(t)
	old := time.Now().Add(-time.Hour)
	limit := 1

	queued(t, dir, "00000000000000a1", "alpha", old)
	later := queued(t, dir, "00000000000000b1", "beta", old.Add(time.Second))

	unlock, err := lock(siteLockPath(dir, "alpha"))
	must(t, err)
	t.Cleanup(unlock)

	var reports []int

	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Millisecond)
	defer cancel()

	if _, err := waitSlot(ctx, waiter(dir, &limit, &reports), later); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("later import started before the first: %v", err)
	}

	if !slices.Equal(reports, []int{1}) {
		t.Fatalf("reports %v", reports)
	}

	// The first one's job is gone and its record is stale: it no longer
	// counts.
	unlock()

	reports = nil

	rel, err := waitSlot(t.Context(), waiter(dir, &limit, &reports), later)
	must(t, err)

	// Its slot is the only one: nothing else gets in.
	if _, ok, err := takeSlot(dir, limit); err != nil || ok {
		t.Fatalf("second slot under limit 1: %v", err)
	}

	rel()
}

func TestWaitSlotGivesUp(t *testing.T) {
	dir := importsDir(t)
	limit := 1
	r := queued(t, dir, "00000000000000c1", "alpha", time.Now().Add(-time.Hour))

	hold, err := lock(slotPath(dir, 0))
	must(t, err)

	defer hold()

	var reports []int

	w := waiter(dir, &limit, &reports)
	w.MaxWait = 20 * time.Millisecond

	if _, err := waitSlot(t.Context(), w, r); !errors.Is(err, ErrWaitedTooLong) {
		t.Fatalf("got %v", err)
	}
}

func TestPending(t *testing.T) {
	dir := importsDir(t)
	now := time.Now()

	fresh := Import{Site: "alpha", State: agentapi.ImportQueued, Created: now.Add(-10 * time.Second)}
	stale := Import{Site: "beta", State: agentapi.ImportQueued, Created: now.Add(-time.Hour)}
	running := Import{Site: "gamma", State: agentapi.ImportRunning, Created: now.Add(-time.Hour)}

	if !pending(dir, fresh, now) || pending(dir, stale, now) || pending(dir, running, now) {
		t.Fatal("pending without locks")
	}

	unlock, err := lock(siteLockPath(dir, "beta"))
	must(t, err)

	defer unlock()

	if !pending(dir, stale, now) {
		t.Fatal("a job that holds the site's lock waits")
	}

	if !active(dir, running, now) || active(dir, Import{Site: "delta", State: agentapi.ImportDone}, now) {
		t.Fatal("active")
	}
}
