// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
)

// freezeDrainTimeout bounds the wait for changes that were already running
// when the old panel froze (ADR-0094 Addendum 1).
const freezeDrainTimeout = 30 * time.Second

// errFreezeBusy: a change that started before the freeze did not finish in
// time, so the snapshot would miss it.
var errFreezeBusy = errors.New("changes started before the freeze are still running; try again in a moment")

// freezeAllowed are the changing routes a frozen old panel still serves
// (ADR-0094 Addendum 1): signing in and out, the maintenance page of a
// site, sending the stored state to the agent again (it changes no row),
// and the MCP endpoint, whose tool calls pass this check one by one.
// Everything under freezeAllowedPrefix is the migration itself.
var freezeAllowed = map[string]bool{
	"POST /api/v1/auth/login":                true,
	"POST /api/v1/auth/logout":               true,
	"POST /api/v1/auth/passkey/login/begin":  true,
	"POST /api/v1/auth/passkey/login/finish": true,
	"PUT /api/v1/sites/{name}/maintenance":   true,
	"POST /api/v1/web/sync":                  true,
	"POST " + MCPPath:                        true,
}

const freezeAllowedPrefix = "/api/v1/migrations/instance/"

// freezeGuarded reports whether a frozen panel refuses the route: every
// POST, PUT, PATCH and DELETE that freezeAllowed does not name.
func freezeGuarded(pattern string) bool {
	method, path, ok := strings.Cut(pattern, " ")
	if !ok {
		return false
	}

	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return false
	}

	return !freezeAllowed[pattern] && !strings.HasPrefix(path, freezeAllowedPrefix)
}

// instanceFreeze refuses changes while this server is the frozen old
// server of an instance migration (ADR-0094 Addendum 1). The check sits in
// the route mux, so a token request and an MCP tool call meet it the same
// way as the browser.
//
// Every guarded request holds a read lock while it runs; drain takes the
// write lock once, so the snapshot after it sees every change that passed
// the check before the freeze.
type instanceFreeze struct {
	frozen func(ctx context.Context) (bool, error)
	mu     sync.RWMutex
}

// serve runs h unless the panel is frozen. A state that cannot be read
// refuses the change: the snapshot must not miss one.
func (f *instanceFreeze) serve(w http.ResponseWriter, r *http.Request, h http.Handler) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	frozen, err := f.frozen(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "freeze_unknown", "the panel could not check whether it is frozen for a migration; try again")

		return
	}

	if frozen {
		writeError(w, http.StatusConflict, "instance_frozen", "this panel is frozen while it moves to a new server; cancel the migration on this server to change something")

		return
	}

	h.ServeHTTP(w, r)
}

// drain waits until every change that passed the check before the freeze
// has finished, at most until ctx ends. A nil freeze has nothing to wait
// for.
func (f *instanceFreeze) drain(ctx context.Context) error {
	if f == nil {
		return nil
	}

	done := make(chan struct{})

	go func() {
		f.mu.Lock()
		f.mu.Unlock() //nolint:staticcheck // an empty critical section is the point: wait for the readers
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return errFreezeBusy
	}
}
