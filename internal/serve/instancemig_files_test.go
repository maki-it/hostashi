// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/store"
)

// fakeInstanceFiles stands for the agent's copy jobs: a started copy runs
// at the next look and is done at the one after, unless its site fails;
// a load is done at the second look.
type fakeInstanceFiles struct {
	mu       sync.Mutex
	copies   []agentapi.CloudPanelImport // newest first
	started  []string
	reqs     map[string]agentapi.InstanceFilesRequest
	fail     map[string]int // site → how many of its copies fail
	refuse   map[string]bool
	maxAlive int
	listErr  error

	adopted  []string
	adoptErr error
	loads    map[string]*agentapi.DBJob
	loaded   []string
	failLoad map[string]bool
}

func (f *fakeInstanceFiles) StartCopy(_ context.Context, req agentapi.InstanceFilesRequest) (agentapi.CloudPanelImport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.refuse[req.Site] {
		return agentapi.CloudPanelImport{}, errors.New("no such site on this server")
	}

	if f.reqs == nil {
		f.reqs = map[string]agentapi.InstanceFilesRequest{}
	}

	f.started = append(f.started, req.Site)
	f.reqs[req.Site] = req
	c := agentapi.CloudPanelImport{
		ID: strconv.Itoa(len(f.started)), Site: req.Site, DocRoot: req.Home, Home: true, Dir: ".", State: agentapi.ImportQueued, Created: time.Now(),
	}

	for _, d := range req.Databases {
		c.Databases = append(c.Databases, agentapi.CloudPanelDBMap{From: d, To: d})
	}

	f.copies = append([]agentapi.CloudPanelImport{c}, f.copies...)

	alive := 0

	for _, c := range f.copies {
		if c.State == agentapi.ImportQueued || c.State == agentapi.ImportRunning {
			alive++
		}
	}

	f.maxAlive = max(f.maxAlive, alive)

	return c, nil
}

func (f *fakeInstanceFiles) Copies(context.Context) ([]agentapi.CloudPanelImport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.listErr != nil {
		return nil, f.listErr
	}

	out := slices.Clone(f.copies)

	for i := range f.copies {
		c := &f.copies[i]

		switch c.State {
		case agentapi.ImportQueued:
			c.State = agentapi.ImportRunning
		case agentapi.ImportRunning:
			c.State = agentapi.ImportDone
			if f.fail[c.Site] > 0 {
				f.fail[c.Site]--
				c.State, c.Error = agentapi.ImportFailed, "sftp: connection lost"

				continue
			}

			for _, d := range c.Databases {
				c.Dumps = append(c.Dumps, "cloudpanel-import-db/"+d.To+".sql")
			}
		}
	}

	return out, nil
}

func (f *fakeInstanceFiles) AdoptUsers(_ context.Context, site string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.adoptErr != nil {
		return f.adoptErr
	}

	f.adopted = append(f.adopted, site)

	return nil
}

func (f *fakeInstanceFiles) LoadDump(_ context.Context, database, path string) (agentapi.DBJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.loads == nil {
		f.loads = map[string]*agentapi.DBJob{}
	}

	j := &agentapi.DBJob{ID: "job-" + strconv.Itoa(len(f.loads)), Database: database, Path: path, State: agentapi.JobRunning}
	f.loads[j.ID] = j
	f.loaded = append(f.loaded, database)

	return *j, nil
}

func (f *fakeInstanceFiles) DumpJob(_ context.Context, id string) (agentapi.DBJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	j, ok := f.loads[id]
	if !ok {
		return agentapi.DBJob{}, errors.New("unknown job")
	}

	out := *j

	switch {
	case f.failLoad[j.Database]:
		j.State, j.Error = agentapi.JobFailed, "line 3: error 1064"
	default:
		j.State = agentapi.JobDone
	}

	return out, nil
}

// writeManifest leaves the manifest of an old panel with the given sites
// in the import directory, as the import does.
func writeManifest(t *testing.T, dir string, sites ...string) {
	t.Helper()

	ctx := t.Context()

	old, err := store.Open(ctx, filepath.Join(t.TempDir(), "hostashi.db"))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = old.Close() }()

	for _, s := range sites {
		if _, err := old.CreateSite(ctx, s, "default", "", []string{s + ".example.com"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	exp := filepath.Join(t.TempDir(), "export")
	if err := os.Mkdir(exp, 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := instancemig.Prepare(ctx, old, exp, "1.0.0-test", map[string]string{"default": "/srv/vol1"}, time.Now()); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(exp, instancemig.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, instancemig.ManifestFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func filesMigration(t *testing.T, f *fakeInstanceFiles) RPCInstanceMigration {
	t.Helper()

	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "hostashi.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = db.Close() })

	return RPCInstanceMigration{
		Panel: db, ImportDir: filepath.Join(t.TempDir(), "instance-import"), Files: f,
		Runner: &InstanceRunner{Ctx: t.Context(), Poll: time.Millisecond},
	}
}

// panelSites creates the sites in the new panel, as the import does, and
// gives the first one a database with two users.
func panelSites(t *testing.T, m RPCInstanceMigration, names ...string) {
	t.Helper()

	ctx := t.Context()
	db, _ := m.Panel.(*store.Store)

	for _, n := range names {
		if _, err := db.CreateSite(ctx, n, "default", "", []string{n + ".example.com"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := db.CreateDatabase(ctx, names[0], names[0]+"_db", time.Now()); err != nil {
		t.Fatal(err)
	}

	for _, u := range []string{names[0] + "_wp", names[0] + "_ro"} {
		if err := db.CreateDatabaseUser(ctx, names[0]+"_db", u, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInstanceCopyFiles(t *testing.T) {
	names := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	f := &fakeInstanceFiles{fail: map[string]int{"bravo": 1}}
	m := filesMigration(t, f)
	writeManifest(t, m.ImportDir, names...)
	panelSites(t, m, names...)

	// An earlier run copied echo already: its users and dumps are taken
	// again, the copy is not.
	f.copies = []agentapi.CloudPanelImport{{ID: "0", Site: "echo", Home: true, State: agentapi.ImportDone}}

	var last [2]int

	err := m.copyFiles(t.Context(), func(d, total int, _ string) { last = [2]int{d, total} })

	// bravo failed once and is not tried again in the same run.
	if err == nil || !strings.Contains(err.Error(), "1 of 6 sites were not copied (bravo)") || !strings.Contains(err.Error(), "sftp: connection lost") {
		t.Fatalf("copy: %v", err)
	}

	if last != [2]int{5, 6} {
		t.Fatalf("progress %v", last)
	}

	if slices.Contains(f.started, "echo") || len(f.started) != 5 {
		t.Fatalf("started %v", f.started)
	}

	if f.maxAlive > instanceFilesActive {
		t.Fatalf("%d copies at once", f.maxAlive)
	}

	alpha := f.reqs["alpha"]
	if alpha.Home != "/srv/vol1/alpha" || !slices.Equal(alpha.Databases, []string{"alpha_db"}) || len(alpha.Users) != 2 || alpha.Users[0].Database != "alpha_db" {
		t.Fatalf("alpha %+v", alpha)
	}

	if len(f.reqs["charlie"].Databases) != 0 || f.reqs["charlie"].Users == nil {
		t.Fatalf("charlie %+v", f.reqs["charlie"])
	}

	if !slices.Contains(f.adopted, "echo") || len(f.adopted) != 5 || !slices.Equal(f.loaded, []string{"alpha_db"}) {
		t.Fatalf("adopted %v, loaded %v", f.adopted, f.loaded)
	}

	// The next run copies only bravo.
	f.started = nil
	if err := m.copyFiles(t.Context(), func(int, int, string) {}); err != nil || !slices.Equal(f.started, []string{"bravo"}) {
		t.Fatalf("again: %v %v", err, f.started)
	}
}

func TestInstanceCopyFilesDatabaseFailures(t *testing.T) {
	f := &fakeInstanceFiles{failLoad: map[string]bool{"alpha_db": true}}
	m := filesMigration(t, f)
	writeManifest(t, m.ImportDir, "alpha", "bravo")
	panelSites(t, m, "alpha", "bravo")

	err := m.copyFiles(t.Context(), func(int, int, string) {})
	if err == nil || !strings.Contains(err.Error(), "1 of 2 sites were not copied (alpha); first reason: alpha: load alpha_db: line 3: error 1064") {
		t.Fatalf("load: %v", err)
	}

	// Users that cannot get their hashes stop the site before its loads.
	f.failLoad, f.adoptErr, f.loaded = nil, errors.New("server down"), nil
	f.copies = nil

	err = m.copyFiles(t.Context(), func(int, int, string) {})
	if err == nil || !strings.Contains(err.Error(), "2 of 2 sites were not copied") || !strings.Contains(err.Error(), "database users: server down") || len(f.loaded) != 0 {
		t.Fatalf("adopt: %v (loaded %v)", err, f.loaded)
	}
}

func TestInstanceCopyFilesRefusals(t *testing.T) {
	f := &fakeInstanceFiles{refuse: map[string]bool{"alpha": true}}
	m := filesMigration(t, f)

	// No manifest.
	if err := m.copyFiles(t.Context(), func(int, int, string) {}); err == nil || !strings.Contains(err.Error(), "manifest") {
		t.Fatalf("no manifest: %v", err)
	}

	writeManifest(t, m.ImportDir, "alpha", "bravo")
	panelSites(t, m, "alpha", "bravo")

	err := m.copyFiles(t.Context(), func(int, int, string) {})
	if err == nil || !strings.Contains(err.Error(), "1 of 2 sites were not copied (alpha); first reason: alpha: no such site") {
		t.Fatalf("refused: %v", err)
	}

	f.listErr = errors.New("agent down")
	if err := m.copyFiles(t.Context(), func(int, int, string) {}); !errors.Is(err, f.listErr) {
		t.Fatalf("list: %v", err)
	}

	// A stopped panel stops the wait.
	f.listErr = nil
	f.refuse = nil
	f.copies = []agentapi.CloudPanelImport{{Site: "alpha", Home: true, State: agentapi.ImportRunning}}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	m.Runner.Poll = time.Hour
	if err := m.copyFiles(ctx, func(int, int, string) {}); !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
}

func TestRowError(t *testing.T) {
	long := strings.Repeat("ä", maxRowError)
	if got := rowError(long); len(got) > maxRowError+len("…") || !strings.HasSuffix(got, "…") || !strings.HasPrefix(long, strings.TrimSuffix(got, "…")) {
		t.Fatalf("cut %d bytes", len(got))
	}

	if rowError("short") != "short" {
		t.Fatal("short error changed")
	}
}
