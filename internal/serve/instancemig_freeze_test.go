// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/store"
)

func TestFreezeGuarded(t *testing.T) {
	for pattern, want := range map[string]bool{
		"GET /api/v1/sites":                              false,
		"HEAD /api/v1/sites":                             false,
		"POST /api/v1/sites":                             true,
		"DELETE /api/v1/sites/{name}":                    true,
		"PATCH /api/v1/sites/{name}":                     true,
		"PUT /api/v1/sites/{name}/php":                   true,
		"POST /api/v1/auth/password":                     true,
		"POST /api/v1/auth/login":                        false,
		"POST /api/v1/auth/logout":                       false,
		"PUT /api/v1/sites/{name}/maintenance":           false,
		"POST /api/v1/web/sync":                          false,
		"POST " + MCPPath:                                false,
		"PUT /api/v1/migrations/instance/grant":          false,
		"DELETE /api/v1/migrations/instance/grant":       false,
		"POST /api/v1/migrations/cloudpanel/scans":       true,
		"/api/v1/no-method":                              false,
		"POST /api/v1/migrations/instance-lookalike/new": true,
	} {
		if got := freezeGuarded(pattern); got != want {
			t.Errorf("%s: guarded %v, want %v", pattern, got, want)
		}
	}
}

// TestFreezeAllowedRoutesExist keeps the allow list in step with the
// routes: a renamed route must not silently fall out of it.
func TestFreezeAllowedRoutesExist(t *testing.T) {
	_, mux := newFullAPIMux(t)

	for pattern := range freezeAllowed {
		if !slices.Contains(mux.patterns, pattern) {
			t.Errorf("%s is in freezeAllowed but not a route", pattern)
		}
	}
}

func TestFreezeRefusesChanges(t *testing.T) {
	var (
		frozen bool
		err    error
		ran    int
	)

	mux := newRouteMux()
	mux.freeze = &instanceFreeze{frozen: func(context.Context) (bool, error) { return frozen, err }}

	ok := func(w http.ResponseWriter, _ *http.Request) { ran++; w.WriteHeader(http.StatusNoContent) }
	mux.HandleFunc("POST /change", ok)
	mux.HandleFunc("GET /read", ok)

	serve := func(method, path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, nil))

		return rec
	}

	if rec := serve("POST", "/change"); rec.Code != http.StatusNoContent {
		t.Fatalf("not frozen: %d", rec.Code)
	}

	frozen = true

	if rec := serve("POST", "/change"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"instance_frozen"`) {
		t.Fatalf("frozen: %d %s", rec.Code, rec.Body)
	}

	if rec := serve("GET", "/read"); rec.Code != http.StatusNoContent {
		t.Fatalf("frozen read: %d", rec.Code)
	}

	frozen, err = false, errors.New("disk on fire")

	if rec := serve("POST", "/change"); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"freeze_unknown"`) {
		t.Fatalf("unknown state: %d %s", rec.Code, rec.Body)
	}

	if ran != 2 {
		t.Fatalf("handlers ran %d times, want 2", ran)
	}
}

func TestFreezeDrainWaitsForRunningChanges(t *testing.T) {
	f := &instanceFreeze{frozen: func(context.Context) (bool, error) { return false, nil }}

	mux := newRouteMux()
	mux.freeze = f

	started, release := make(chan struct{}), make(chan struct{})

	mux.HandleFunc("POST /slow", func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		<-release
		w.WriteHeader(http.StatusNoContent)
	})

	done := make(chan struct{})

	go func() {
		defer close(done)

		mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/slow", nil))
	}()

	<-started

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()

	if err := f.drain(ctx); !errors.Is(err, errFreezeBusy) {
		t.Fatalf("drain with a running change: %v", err)
	}

	close(release)
	<-done

	if err := f.drain(t.Context()); err != nil {
		t.Fatalf("drain after the change: %v", err)
	}

	var none *instanceFreeze
	if err := none.drain(t.Context()); err != nil {
		t.Fatalf("nil freeze: %v", err)
	}
}

func TestInstanceMigrationFreezesPanel(t *testing.T) {
	e, _ := newFullAPIMux(t)
	c := e.adminCookie(t)

	const (
		grant  = "/api/v1/migrations/instance/grant"
		source = "/api/v1/migrations/instance/source"
	)

	rec := e.do(t, reqOpts{method: "PUT", path: source, cookie: c, body: `{"host":"203.0.113.7","port":22}`})
	if rec.Code != http.StatusOK {
		t.Fatalf("set source: %d %s", rec.Code, rec.Body)
	}

	var src agentapi.InstanceSourceInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &src); err != nil {
		t.Fatal(err)
	}

	body := `{"code":"` + src.Code + `","from":"198.51.100.4","days":3}`

	// The new server of an open migration is no old server.
	if err := e.st.SetInstanceMigrationState(t.Context(), store.InstanceMigration{Role: store.InstanceTarget, State: store.InstanceImported}, time.Now()); err != nil {
		t.Fatal(err)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: grant, cookie: c, body: body}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"instance_target"`) {
		t.Fatalf("allow on a target: %d %s", rec.Code, rec.Body)
	}

	if err := e.st.DeleteInstanceMigrationState(t.Context()); err != nil {
		t.Fatal(err)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: grant, cookie: c}); !strings.Contains(rec.Body.String(), `"frozen":false`) {
		t.Fatalf("grant before: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: grant, cookie: c, body: body}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"frozen":true`) {
		t.Fatalf("allow: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: grant, cookie: c}); !strings.Contains(rec.Body.String(), `"frozen":true`) {
		t.Fatalf("grant while frozen: %d %s", rec.Code, rec.Body)
	}

	m, err := e.st.InstanceMigrationState(t.Context())
	if err != nil || m.Role != store.InstanceSource || m.State != store.InstanceFrozen || m.Peer != "198.51.100.4" || m.Actor == "" {
		t.Fatalf("row %+v %v", m, err)
	}

	// Changes are refused, reads and the maintenance page are not.
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"shop","domain":"shop.example.com"}`}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), `"instance_frozen"`) {
		t.Fatalf("create site while frozen: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites", cookie: c}); rec.Code != http.StatusOK {
		t.Fatalf("list sites while frozen: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/nosuch/maintenance", cookie: c, body: `{"enabled":true}`}); strings.Contains(rec.Body.String(), `"instance_frozen"`) {
		t.Fatalf("maintenance page while frozen: %d %s", rec.Code, rec.Body)
	}

	// Allowing again keeps the freeze and writes no second freeze entry.
	if rec := e.do(t, reqOpts{method: "PUT", path: grant, cookie: c, body: body}); rec.Code != http.StatusOK {
		t.Fatalf("allow again: %d %s", rec.Code, rec.Body)
	}

	// Cancel unfreezes.
	if rec := e.do(t, reqOpts{method: "DELETE", path: grant, cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"frozen":false`) {
		t.Fatalf("revoke: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{}`}); strings.Contains(rec.Body.String(), `"instance_frozen"`) {
		t.Fatalf("change after cancel: %d %s", rec.Code, rec.Body)
	}

	if _, err := e.st.InstanceMigrationState(t.Context()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("row after cancel: %v", err)
	}

	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "instance.migration"}, 0, 50)
	if err != nil {
		t.Fatal(err)
	}

	count := map[string]int{}
	for _, en := range entries {
		count[en.Action]++
	}

	if count["instance.migration.freeze"] != 1 || count["instance.migration.unfreeze"] != 1 || count["instance.migration.allow"] != 2 {
		t.Fatalf("audit %v", count)
	}
}

func TestInstanceMigrationFinish(t *testing.T) {
	e, _ := newFullAPIMux(t)
	c := e.adminCookie(t)

	const (
		grant  = "/api/v1/migrations/instance/grant"
		finish = "/api/v1/migrations/instance/finish"
	)

	// Only a frozen old server finishes.
	if rec := e.do(t, reqOpts{method: "POST", path: finish, cookie: c}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"finish_not_due"`) {
		t.Fatalf("finish unfrozen: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/migrations/instance/source", cookie: c, body: `{"host":"203.0.113.7","port":22}`})

	var src agentapi.InstanceSourceInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &src); err != nil {
		t.Fatal(err)
	}

	body := `{"code":"` + src.Code + `","from":"198.51.100.4","days":3}`
	if rec := e.do(t, reqOpts{method: "PUT", path: grant, cookie: c, body: body}); rec.Code != http.StatusOK {
		t.Fatalf("allow: %d %s", rec.Code, rec.Body)
	}

	crons := e.instance.sites.crons

	rec = e.do(t, reqOpts{method: "POST", path: finish, cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"finished":true`) || strings.Contains(rec.Body.String(), `"active":true`) {
		t.Fatalf("finish: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: grant, cookie: c}); !strings.Contains(rec.Body.String(), `"frozen":true`) || !strings.Contains(rec.Body.String(), `"finished":true`) {
		t.Fatalf("grant after finish: %d %s", rec.Code, rec.Body)
	}

	if e.instance.backupsStopped != 1 || e.instance.sites.crons != crons+1 {
		t.Fatalf("backups stopped %d, cron syncs %d", e.instance.backupsStopped, e.instance.sites.crons-crons)
	}

	if _, err := os.Stat(filepath.Join(e.instance.dir, instancemig.SnapshotFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("export after finish: %v", err)
	}

	if held, err := e.st.InstanceHeld(t.Context()); err != nil || !held {
		t.Fatalf("held: %v %v", held, err)
	}

	// Finished stays frozen: a cancel no longer thaws, allowing again is
	// refused, and so is a second finish.
	if rec := e.do(t, reqOpts{method: "DELETE", path: grant, cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"frozen":true`) {
		t.Fatalf("revoke after finish: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{}`}); !strings.Contains(rec.Body.String(), `"instance_frozen"`) {
		t.Fatalf("change after finish: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: grant, cookie: c, body: body}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"instance_finished"`) {
		t.Fatalf("allow after finish: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: finish, cookie: c}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"finish_not_due"`) {
		t.Fatalf("finish again: %d %s", rec.Code, rec.Body)
	}

	entries, _, err := e.st.AuditEntries(t.Context(), store.AuditFilter{Action: "instance.migration.finish"}, 0, 10)
	if err != nil || len(entries) != 1 {
		t.Fatalf("audit %v %v", entries, err)
	}
}
