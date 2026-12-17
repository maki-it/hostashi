// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

// noteJSON is one note of a site (ADR-0099).
type noteJSON struct {
	// Kind is "internal" (admins and managers) or "agency" (also the
	// agency of the site).
	Kind string `json:"kind"`
	// Body is the plain text, "" for no note.
	Body string `json:"body"`
	// MaxLength is the longest note in characters.
	MaxLength int `json:"maxLength"`
	// UpdatedAt and UpdatedBy are missing for no note; UpdatedBy is also
	// missing when the account that saved it was deleted.
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	UpdatedBy string     `json:"updatedBy,omitempty"`
}

// maxNoteBodyBytes bounds a request that saves a note: 10,000 characters
// of up to 4 bytes each, with room for JSON escapes.
const maxNoteBodyBytes = 128 << 10

// noteRequest saves a note; an empty body deletes it.
type noteRequest struct {
	Body *string `json:"body"`
}

func toNoteJSON(n store.SiteNote) noteJSON {
	out := noteJSON{Kind: n.Kind, Body: n.Body, MaxLength: hosting.MaxNoteLen, UpdatedBy: n.UpdatedByName}

	if !n.UpdatedAt.IsZero() {
		t := n.UpdatedAt
		out.UpdatedAt = &t
	}

	return out
}

// noteAction is the action that reads or writes a kind of note.
func noteAction(kind string, write bool) authz.Action {
	a := "sites.note." + kind
	if write {
		return authz.Action(a + ":write")
	}

	return authz.Action(a + ":read")
}

// readableNotes reports which kinds of note an account may read, for the
// marks of the site list. A token needs the scope of the action as well.
func readableNotes(p auth.Principal) map[string]bool {
	out := map[string]bool{}

	for _, k := range []string{store.NoteInternal, store.NoteAgency} {
		a := noteAction(k, false)
		if authz.Allowed(authz.Role(p.User.Role), a) && p.Allows(authz.ScopeOf(a)) {
			out[k] = true
		}
	}

	return out
}

// registerNotes adds one GET and one PUT route per kind of note, each with
// its own action: a role without the internal note gets 403 for every
// site alike, so it learns nothing about whether one is there.
func registerNotes(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	for _, kind := range []string{store.NoteInternal, store.NoteAgency} {
		who := "admins and managers"
		if kind == store.NoteAgency {
			who = "admins, managers and the site's agency"
		}

		mux.Op("GET /api/v1/sites/{name}/notes/"+kind, openapi.Operation{
			ID: "getSite" + titleWord(kind) + "Note", Tag: "sites", Summary: "Get the " + kind + " note of the site (" + who + ")", Out: noteJSON{},
		}, a.allow(noteAction(kind, false), func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
			n, err := svc.SiteNote(r.Context(), r.PathValue("name"), kind)
			if err != nil {
				siteFail(log, w, err, "get note")

				return
			}

			writeJSON(w, http.StatusOK, toNoteJSON(n))
		}))

		// A note changes nothing on the server (ADR-0099).
		mux.Op("PUT /api/v1/sites/{name}/notes/"+kind, openapi.Operation{
			ID: "setSite" + titleWord(kind) + "Note", Tag: "sites", Summary: "Save the " + kind + " note of the site as plain text, empty deletes it (" + who + ")", In: noteRequest{}, Out: noteJSON{},
		}, a.allow(noteAction(kind, true), func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
			var in noteRequest
			if !decodeJSONLimit(w, r, &in, maxNoteBodyBytes) {
				return
			}

			if in.Body == nil {
				writeError(w, http.StatusUnprocessableEntity, "invalid_argument", `"body" is required`)

				return
			}

			n, err := svc.SetNote(r.Context(), p.User.ID, r.PathValue("name"), kind, *in.Body)
			if err != nil {
				siteFail(log, w, err, "set note")

				return
			}

			writeJSON(w, http.StatusOK, toNoteJSON(n))
		}))
	}
}

// titleWord is a kind of note with a capital first letter, for operation
// ids.
func titleWord(kind string) string {
	return strings.ToUpper(kind[:1]) + kind[1:]
}
