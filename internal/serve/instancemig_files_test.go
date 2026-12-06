// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/store"
)

// fakeInstanceFiles stands for the agent's copy jobs: a started copy runs
// at the next look and is done at the one after, unless its site fails.
type fakeInstanceFiles struct {
	mu       sync.Mutex
	copies   []agentapi.CloudPanelImport // newest first
	started  []string
	homes    map[string]string
	fail     map[string]int // site → how many of its copies fail
	refuse   map[string]bool
	maxAlive int
	listErr  error
}

func (f *fakeInstanceFiles) StartCopy(_ context.Context, site, home string) (agentapi.CloudPanelImport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.refuse[site] {
		return agentapi.CloudPanelImport{}, errors.New("no such site on this server")
	}

	if f.homes == nil {
		f.homes = map[string]string{}
	}

	f.started = append(f.started, site)
	f.homes[site] = home
	c := agentapi.CloudPanelImport{Site: site, DocRoot: home, Home: true, Dir: ".", State: agentapi.ImportQueued, Created: time.Now()}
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
			}
		}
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

	return RPCInstanceMigration{ImportDir: filepath.Join(t.TempDir(), "instance-import"), Files: f, Runner: &InstanceRunner{Ctx: t.Context(), Poll: time.Millisecond}}
}

func TestInstanceCopyFiles(t *testing.T) {
	names := []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"}
	f := &fakeInstanceFiles{fail: map[string]int{"bravo": 1}}
	m := filesMigration(t, f)
	writeManifest(t, m.ImportDir, names...)

	// An earlier run copied echo already.
	f.copies = []agentapi.CloudPanelImport{{Site: "echo", Home: true, State: agentapi.ImportDone}}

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

	if f.homes["alpha"] != "/srv/vol1/alpha" {
		t.Fatalf("home %q", f.homes["alpha"])
	}

	// The next run copies only bravo.
	f.started = nil
	if err := m.copyFiles(t.Context(), func(int, int, string) {}); err != nil || !slices.Equal(f.started, []string{"bravo"}) {
		t.Fatalf("again: %v %v", err, f.started)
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
