// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"errors"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/store"
)

func TestNormalizeNote(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"  \n ", ""},
		{"Contact: Jane\r\nTel. 0123\n\tnever update Z  \n", "Contact: Jane\nTel. 0123\n\tnever update Z"},
		{"Müller 👩‍💻 ok", "Müller 👩‍💻 ok"},
		{strings.Repeat("ä", MaxNoteLen), strings.Repeat("ä", MaxNoteLen)},
	} {
		if got, err := NormalizeNote(c.in); err != nil || got != c.want {
			t.Errorf("NormalizeNote(%q) = %q, %v", c.in, got, err)
		}
	}

	for _, bad := range []string{
		strings.Repeat("x", MaxNoteLen+1),
		"bell\a",
		"esc \x1b[31m red",
		"a\rb",
		"left \u202e thgir",
		"isolate \u2066x\u2069",
		"line\u2028sep",
		string([]byte{0xff}),
	} {
		if _, err := NormalizeNote(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("NormalizeNote(%q) = %v, want ErrInvalid", bad, err)
		}
	}
}

func TestNoteHead(t *testing.T) {
	long := strings.Repeat("a", noteHeadLen+5)

	for _, c := range []struct{ in, want string }{
		{"Contact: Jane\nmore", "Contact: Jane"},
		{"  one line  ", "one line"},
		{long, strings.Repeat("a", noteHeadLen) + "…"},
		{strings.Repeat("b", noteHeadLen) + "\nnext", strings.Repeat("b", noteHeadLen)},
	} {
		if got := noteHead(c.in); got != c.want {
			t.Errorf("noteHead(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSetNote(t *testing.T) {
	s, ag, st := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "shop", Domains: []string{"shop.example.com"}}); err != nil {
		t.Fatal(err)
	}

	// Notes are panel data only: nothing goes to the agent.
	applies := ag.applies

	n, err := s.SetNote(ctx, 1, "shop", store.NoteInternal, " Contact: Jane\r\nPays late ")
	if err != nil || n.Body != "Contact: Jane\nPays late" || n.Kind != store.NoteInternal || n.UpdatedAt.IsZero() {
		t.Fatalf("set: %+v %v", n, err)
	}

	if ag.applies != applies {
		t.Fatal("a note applied the web state")
	}

	// The audit log gets the lengths, never the text.
	d := lastDiff(t, st, "site.note")
	if !changed(d["length"], "0", "23") || len(d) != 1 {
		t.Fatalf("audit diff %+v", d)
	}

	es, _, err := st.AuditEntries(ctx, store.AuditFilter{Action: "site.note"}, 0, 1)
	if err != nil || len(es) != 1 || strings.Contains(string(es[0].Diff)+string(es[0].Detail), "Jane") || !strings.Contains(string(es[0].Detail), "internal") {
		t.Fatalf("audit entry %+v %v", es, err)
	}

	if _, err := s.SetNote(ctx, 1, "shop", store.NoteAgency, "Theme by agency"); err != nil {
		t.Fatal(err)
	}

	heads, err := s.NoteHeads(ctx)
	if err != nil {
		t.Fatal(err)
	}

	site, _ := st.SiteByName(ctx, "shop")
	if heads[site.ID][store.NoteInternal] != "Contact: Jane" || heads[site.ID][store.NoteAgency] != "Theme by agency" {
		t.Fatalf("heads %+v", heads)
	}

	// The two kinds are separate.
	if n, err := s.SiteNote(ctx, "shop", store.NoteAgency); err != nil || n.Body != "Theme by agency" {
		t.Fatalf("agency: %+v %v", n, err)
	}

	// Saving the same text again writes no audit entry.
	before, _, _ := st.AuditEntries(ctx, store.AuditFilter{Action: "site.note"}, 0, 10)

	if _, err := s.SetNote(ctx, 1, "shop", store.NoteAgency, "Theme by agency\n"); err != nil {
		t.Fatal(err)
	}

	if after, _, _ := st.AuditEntries(ctx, store.AuditFilter{Action: "site.note"}, 0, 10); len(after) != len(before) {
		t.Fatalf("unchanged note logged: %d -> %d", len(before), len(after))
	}

	// Invalid input changes nothing.
	if _, err := s.SetNote(ctx, 1, "shop", store.NoteInternal, "a\x00b"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("control character: %v", err)
	}

	if n, _ := s.SiteNote(ctx, "shop", store.NoteInternal); n.Body != "Contact: Jane\nPays late" {
		t.Fatalf("after refused change: %q", n.Body)
	}

	// Empty deletes it.
	if n, err := s.SetNote(ctx, 1, "shop", store.NoteInternal, " "); err != nil || n.Body != "" || !n.UpdatedAt.IsZero() {
		t.Fatalf("clear: %+v %v", n, err)
	}

	if d := lastDiff(t, st, "site.note"); !changed(d["length"], "23", "0") {
		t.Fatalf("clear diff %+v", d)
	}

	for _, c := range []struct {
		site, kind string
		want       error
	}{
		{"gone", store.NoteInternal, ErrNotFound},
		{"shop", "secret", ErrNotFound},
	} {
		if _, err := s.SetNote(ctx, 1, c.site, c.kind, "x"); !errors.Is(err, c.want) {
			t.Errorf("SetNote(%s, %s) = %v", c.site, c.kind, err)
		}

		if _, err := s.SiteNote(ctx, c.site, c.kind); !errors.Is(err, c.want) {
			t.Errorf("SiteNote(%s, %s) = %v", c.site, c.kind, err)
		}
	}
}
