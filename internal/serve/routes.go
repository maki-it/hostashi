// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"net/http"

	"github.com/maki-it/hostashi/internal/openapi"
)

// routeMux is an http.ServeMux that remembers every pattern registered on
// it, so a test can check that each route has an authorization entry
// (ADR-0035) and none is forgotten, and its operation record for the
// OpenAPI document (ADR-0058).
type routeMux struct {
	*http.ServeMux

	patterns []string
	ops      map[string]openapi.Operation

	// freeze, when set, refuses changes on a frozen old panel (ADR-0094
	// Addendum 1). It is read per request, so it may be set after the
	// routes are registered.
	freeze *instanceFreeze
}

func newRouteMux() *routeMux {
	return &routeMux{ServeMux: http.NewServeMux(), ops: map[string]openapi.Operation{}}
}

// HandleFunc registers h for pattern, like http.ServeMux.HandleFunc.
func (m *routeMux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, m.guarded(pattern, http.HandlerFunc(h)))
}

// Handle registers h for pattern, like http.ServeMux.Handle.
func (m *routeMux) Handle(pattern string, h http.Handler) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.Handle(pattern, m.guarded(pattern, h))
}

// guarded puts the freeze check in front of every changing route.
func (m *routeMux) guarded(pattern string, h http.Handler) http.Handler {
	if !freezeGuarded(pattern) {
		return h
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.freeze == nil {
			h.ServeHTTP(w, r)

			return
		}

		m.freeze.serve(w, r, h)
	})
}

// Op registers h for pattern together with its operation record, which the
// OpenAPI document is built from (ADR-0058). Every new route uses Op.
func (m *routeMux) Op(pattern string, op openapi.Operation, h http.HandlerFunc) {
	m.ops[pattern] = op
	m.HandleFunc(pattern, h)
}
