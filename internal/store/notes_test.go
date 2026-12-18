// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"strings"
	"testing"
	"time"
)

func TestSiteNotes(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	site, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	if n, err := s.SiteNoteOf(ctx, site.ID, NoteInternal); err != nil || n.Body != "" || n.Kind != NoteInternal || !n.UpdatedAt.IsZero() {
		t.Fatalf("none: %+v %v", n, err)
	}

	old, err := s.SetSiteNote(ctx, site.ID, NoteInternal, "Contact: Jane\nPays late", 0, now)
	if err != nil || old != "" {
		t.Fatalf("set: %q %v", old, err)
	}

	if _, err := s.SetSiteNote(ctx, site.ID, NoteAgency, "Theme by us", 0, now); err != nil {
		t.Fatal(err)
	}

	later := now.Add(time.Hour)

	old, err = s.SetSiteNote(ctx, site.ID, NoteInternal, "Contact: John", 0, later)
	if err != nil || old != "Contact: Jane\nPays late" {
		t.Fatalf("update: %q %v", old, err)
	}

	n, err := s.SiteNoteOf(ctx, site.ID, NoteInternal)
	if err != nil || n.Body != "Contact: John" || !n.UpdatedAt.Equal(later) || n.UpdatedBy != 0 || n.UpdatedByName != "" {
		t.Fatalf("get: %+v %v", n, err)
	}

	// The username of the last writer comes along; a deleted account
	// leaves the note without one.
	if err := s.RawExec(ctx, `INSERT INTO users (id, username) VALUES (7, 'mona')`); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetSiteNote(ctx, site.ID, NoteAgency, "Theme by us", 7, later); err != nil {
		t.Fatal(err)
	}

	if n, err := s.SiteNoteOf(ctx, site.ID, NoteAgency); err != nil || n.UpdatedBy != 7 || n.UpdatedByName != "mona" {
		t.Fatalf("by: %+v %v", n, err)
	}

	if err := s.RawExec(ctx, `DELETE FROM users WHERE id = 7`); err != nil {
		t.Fatal(err)
	}

	if n, err := s.SiteNoteOf(ctx, site.ID, NoteAgency); err != nil || n.UpdatedBy != 0 || n.UpdatedByName != "" || n.Body != "Theme by us" {
		t.Fatalf("deleted user: %+v %v", n, err)
	}

	heads, err := s.SiteNoteHeads(ctx, 4)
	if err != nil || heads[site.ID][NoteInternal] != "Cont" || heads[site.ID][NoteAgency] != "Them" {
		t.Fatalf("heads: %+v %v", heads, err)
	}

	// An empty body deletes the note, the other one stays.
	if old, err := s.SetSiteNote(ctx, site.ID, NoteInternal, "", 0, later); err != nil || old != "Contact: John" {
		t.Fatalf("clear: %q %v", old, err)
	}

	if heads, err := s.SiteNoteHeads(ctx, 100); err != nil || len(heads[site.ID]) != 1 {
		t.Fatalf("after clear: %+v %v", heads, err)
	}

	// The table refuses what the panel refuses.
	for _, bad := range []struct{ kind, body string }{{"secret", "x"}, {NoteAgency, strings.Repeat("x", 10001)}} {
		if _, err := s.SetSiteNote(ctx, site.ID, bad.kind, bad.body, 0, now); err == nil {
			t.Fatalf("accepted %q with %d characters", bad.kind, len(bad.body))
		}
	}

	// Deleting the site deletes its notes.
	if _, err := s.w.ExecContext(ctx, `DELETE FROM sites WHERE id = ?`, site.ID); err != nil {
		t.Fatal(err)
	}

	if heads, err := s.SiteNoteHeads(ctx, 100); err != nil || len(heads) != 0 {
		t.Fatalf("after site delete: %+v %v", heads, err)
	}
}
