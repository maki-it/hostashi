// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
)

// finalMigration is a new server after the first pass: every site was
// copied an hour ago.
func finalMigration(t *testing.T, f *fakeInstanceFiles, names ...string) RPCInstanceMigration {
	t.Helper()

	m := filesMigration(t, f)
	m.Sites = &fakeInstanceSites{}
	m.Jobs = &fakeImportJobs{job: &agentapi.InstanceImport{State: agentapi.ImportDone}}
	writeManifest(t, m.ImportDir, names...)
	panelSites(t, m, names...)

	for i, n := range names {
		f.copies = append(f.copies, agentapi.CloudPanelImport{
			ID: "old-" + n, Site: n, Home: true, State: agentapi.ImportDone, Created: time.Now().Add(-time.Hour - time.Duration(i)*time.Second),
		})
	}

	setRow(t, m, store.InstanceCopied)

	return m
}

func setRow(t *testing.T, m RPCInstanceMigration, state string) {
	t.Helper()

	row := store.InstanceMigration{Role: store.InstanceTarget, State: state, Peer: "203.0.113.7", Actor: "kim"}
	if err := m.Panel.SetInstanceMigrationState(t.Context(), row, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestInstanceFinalSync(t *testing.T) {
	f := &fakeInstanceFiles{}
	m := finalMigration(t, f, "alpha", "bravo", "charlie")

	if _, err := m.StartFinal(t.Context(), []string{"alpha", "bravo"}); err != nil {
		t.Fatal(err)
	}

	m.Runner.wg.Wait()

	if !slices.Equal(sorted(f.started), []string{"alpha", "bravo"}) {
		t.Fatalf("started %v", f.started)
	}

	fs, err := m.readFinal()
	if err != nil || len(fs.Pending) != 0 || len(fs.Synced) != 2 || fs.Synced["alpha"].IsZero() || !fs.Synced["charlie"].IsZero() {
		t.Fatalf("final %+v %v", fs, err)
	}

	st, err := m.ImportStatus(t.Context())
	if err != nil || st.State != store.InstanceCopied || st.Error != "" || st.Final == nil || st.Final.Total != 3 || len(st.Final.Synced) != 2 ||
		st.Run == nil || st.Run.Step != instanceStepFinal {
		t.Fatalf("status %+v %v", st, err)
	}

	// No sites: all of them, also those synced already.
	f.started = nil

	if _, err := m.StartFinal(t.Context(), nil); err != nil {
		t.Fatal(err)
	}

	m.Runner.wg.Wait()

	if !slices.Equal(sorted(f.started), []string{"alpha", "bravo", "charlie"}) {
		t.Fatalf("all: started %v", f.started)
	}
}

func TestInstanceFinalSyncFailure(t *testing.T) {
	f := &fakeInstanceFiles{fail: map[string]int{"bravo": 1}}
	m := finalMigration(t, f, "alpha", "bravo")

	if _, err := m.StartFinal(t.Context(), nil); err != nil {
		t.Fatal(err)
	}

	m.Runner.wg.Wait()

	row, err := m.state(t.Context())
	if err != nil || row.State != store.InstanceCopied || !strings.HasPrefix(row.Error, "final: 1 of 2 sites were not copied (bravo)") {
		t.Fatalf("row %+v %v", row, err)
	}

	fs, err := m.readFinal()
	if err != nil || len(fs.Pending) != 0 || !slices.Equal(sortedKeys(fs.Synced), []string{"alpha"}) {
		t.Fatalf("final %+v %v", fs, err)
	}

	// The failed site leaves the run: nothing resumes it by itself.
	if _, err := m.Resume(t.Context()); !errors.Is(err, errStepsNotDue) {
		t.Fatalf("resume: %v", err)
	}

	f.started = nil

	if _, err := m.StartFinal(t.Context(), []string{"bravo"}); err != nil {
		t.Fatal(err)
	}

	m.Runner.wg.Wait()

	row, _ = m.state(t.Context())
	fs, _ = m.readFinal()

	if !slices.Equal(f.started, []string{"bravo"}) || row.Error != "" || len(fs.Synced) != 2 {
		t.Fatalf("again: started %v, row %+v, final %+v", f.started, row, fs)
	}
}

func TestInstanceFinalSyncResumes(t *testing.T) {
	f := &fakeInstanceFiles{}
	m := finalMigration(t, f, "alpha", "bravo")

	// The panel stopped during the final sync of alpha.
	if err := m.writeFinal(finalSync{Started: time.Now().Add(-time.Minute), Pending: []string{"alpha"}, Synced: map[string]time.Time{}}); err != nil {
		t.Fatal(err)
	}

	m.ResumeSteps(t.Context())
	m.Runner.wg.Wait()

	fs, err := m.readFinal()
	if err != nil || !slices.Equal(f.started, []string{"alpha"}) || len(fs.Pending) != 0 || fs.Synced["alpha"].IsZero() {
		t.Fatalf("resume: started %v, final %+v %v", f.started, fs, err)
	}
}

func TestInstanceFinalSyncRefusals(t *testing.T) {
	f := &fakeInstanceFiles{}
	m := finalMigration(t, f, "alpha")

	if _, err := m.StartFinal(t.Context(), []string{"nosuch"}); !errors.Is(err, errFinalSite) {
		t.Fatalf("unknown site: %v", err)
	}

	m.Runner.mu.Lock()
	m.Runner.progress.Running = true
	m.Runner.mu.Unlock()

	if _, err := m.StartFinal(t.Context(), nil); !errors.Is(err, errFinalRunning) {
		t.Fatalf("running: %v", err)
	}

	m.Runner.mu.Lock()
	m.Runner.progress.Running = false
	m.Runner.mu.Unlock()

	for _, state := range []string{store.InstanceImported, store.InstanceSitesReady, store.InstanceClosed} {
		setRow(t, m, state)

		if _, err := m.StartFinal(t.Context(), nil); !errors.Is(err, errFinalNotDue) {
			t.Errorf("%s: %v", state, err)
		}
	}

	if len(f.started) != 0 {
		t.Fatalf("started %v", f.started)
	}
}

func sorted(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)

	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}

	slices.Sort(out)

	return out
}

func TestInstanceFinalSyncOverHTTP(t *testing.T) {
	e, _ := newFullAPIMux(t)
	c := e.adminCookie(t)

	const final = "/api/v1/migrations/instance/import/final"

	if rec := e.do(t, reqOpts{method: "POST", path: final, cookie: c, body: `{"sites":["alpha"]}`}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), `"final_not_due"`) {
		t.Fatalf("before the first pass: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: final, cookie: c, body: `{"sites":"alpha"}`}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/migrations/instance/import/close", cookie: c}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), `"close_not_due"`) {
		t.Fatalf("close before the first pass: %d %s", rec.Code, rec.Body)
	}
}

func TestInstanceClose(t *testing.T) {
	f := &fakeInstanceFiles{}
	m := finalMigration(t, f, "alpha", "bravo")
	jobs, _ := m.Jobs.(*fakeImportJobs)
	sites, _ := m.Sites.(*fakeInstanceSites)
	db, _ := m.Panel.(*store.Store)

	// Before the final sync of every site.
	if _, err := m.CloseImport(t.Context()); !errors.Is(err, errNotSynced) || !strings.Contains(err.Error(), "2 of 2 (alpha, bravo)") {
		t.Fatalf("nothing synced: %v", err)
	}

	if _, err := m.StartFinal(t.Context(), []string{"alpha"}); err != nil {
		t.Fatal(err)
	}

	m.Runner.wg.Wait()

	if _, err := m.CloseImport(t.Context()); !errors.Is(err, errNotSynced) || !strings.Contains(err.Error(), "1 of 2 (bravo)") {
		t.Fatalf("bravo not synced: %v", err)
	}

	if _, err := m.StartFinal(t.Context(), []string{"bravo"}); err != nil {
		t.Fatal(err)
	}

	m.Runner.wg.Wait()

	// A backup target of this server's own keeps the migration open.
	jobs.backupErr = &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "this server has a backup target of its own"}

	if _, err := m.CloseImport(t.Context()); err == nil || !strings.Contains(err.Error(), "backup target of its own") {
		t.Fatalf("own backup: %v", err)
	}

	if held, err := db.InstanceHeld(t.Context()); err != nil || !held {
		t.Fatalf("held after a refused close: %v %v", held, err)
	}

	// Nothing fetched is fine; a failed cron sync is a warning.
	jobs.backupErr = &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no fetched backup configuration waits"}
	sites.cronErr = errors.New("agent busy")

	st, err := m.CloseImport(t.Context())
	if err != nil || st.State != store.InstanceClosed || st.Final != nil || len(st.Warnings) != 1 || !strings.HasPrefix(st.Warnings[0], "cron jobs: agent busy") {
		t.Fatalf("close: %+v %v", st, err)
	}

	if held, err := db.InstanceHeld(t.Context()); err != nil || held {
		t.Fatalf("held after the close: %v %v", held, err)
	}

	if sites.crons != 1 || !slices.Equal(jobs.dumpsRemoved, []string{"alpha", "bravo"}) || !jobs.sourceDeleted || jobs.backups != 2 {
		t.Fatalf("close did: crons %d, dumps %v, source %v, backups %d", sites.crons, jobs.dumpsRemoved, jobs.sourceDeleted, jobs.backups)
	}

	if _, err := m.readFinal(); err != nil {
		t.Fatal(err)
	}

	if _, err := m.copyPlan(t.Context()); err == nil {
		t.Fatal("the manifest is still there")
	}

	// Closed is closed.
	if _, err := m.CloseImport(t.Context()); !errors.Is(err, errCloseNotDue) {
		t.Fatalf("close again: %v", err)
	}

	if _, err := m.StartFinal(t.Context(), nil); !errors.Is(err, errFinalNotDue) {
		t.Fatalf("final after close: %v", err)
	}
}
