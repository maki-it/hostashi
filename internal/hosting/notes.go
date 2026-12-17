// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/maki-it/hostashi/internal/store"
)

// MaxNoteLen is the longest note of a site in characters (ADR-0099);
// migration 0092 holds the same limit.
const MaxNoteLen = 10000

// noteHeadLen is how many characters of a note's first line the site list
// gets.
const noteHeadLen = 120

// ValidNoteKind reports whether kind names a note of a site.
func ValidNoteKind(kind string) bool {
	return kind == store.NoteInternal || kind == store.NoteAgency
}

// NormalizeNote checks a note of a site and returns it with Windows line
// ends turned into "\n" and blank space at both ends removed. A note is
// plain text: line breaks and tabs are kept, other control characters and
// the characters that turn the direction of text are refused, so a note
// cannot hide or reorder what it shows.
func NormalizeNote(body string) (string, error) {
	if !utf8.ValidString(body) {
		return "", fmt.Errorf("%w: the note is not valid UTF-8", ErrInvalid)
	}

	b := strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if utf8.RuneCountInString(b) > MaxNoteLen {
		return "", fmt.Errorf("%w: the note has more than %d characters", ErrInvalid, MaxNoteLen)
	}

	for _, r := range b {
		switch {
		case r == '\n' || r == '\t':
		case unicode.IsControl(r), r == '\u2028', r == '\u2029', r >= '\u202a' && r <= '\u202e', r >= '\u2066' && r <= '\u2069':
			return "", fmt.Errorf("%w: the note contains the control character %U", ErrInvalid, r)
		}
	}

	return b, nil
}

// SiteNote returns one note of a site (ADR-0099). The caller checks that
// the account may read that kind.
func (s *Service) SiteNote(ctx context.Context, name, kind string) (store.SiteNote, error) {
	if !ValidNoteKind(kind) {
		return store.SiteNote{}, ErrNotFound
	}

	site, err := s.Get(ctx, name)
	if err != nil {
		return store.SiteNote{}, err
	}

	return s.st.SiteNoteOf(ctx, site.ID, kind)
}

// SetNote saves (or with an empty body deletes) one note of a site
// (ADR-0099). Only the panel's database changes. The audit log gets the
// lengths, not the text, so it keeps no second copy of the notes.
func (s *Service) SetNote(ctx context.Context, actor int64, name, kind, body string) (store.SiteNote, error) {
	if !ValidNoteKind(kind) {
		return store.SiteNote{}, ErrNotFound
	}

	b, err := NormalizeNote(body)
	if err != nil {
		return store.SiteNote{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	site, err := s.Get(ctx, name)
	if err != nil {
		return store.SiteNote{}, err
	}

	if site.State == store.SiteDeleting {
		return store.SiteNote{}, ErrState
	}

	old, err := s.st.SetSiteNote(ctx, site.ID, kind, b, actor, s.now())
	if err != nil {
		return store.SiteNote{}, err
	}

	if old != b {
		s.auditChange(ctx, actor, "site.note", name, map[string]string{"kind": kind},
			map[string]string{"length": strconv.Itoa(utf8.RuneCountInString(old))},
			map[string]string{"length": strconv.Itoa(utf8.RuneCountInString(b))})
	}

	return s.st.SiteNoteOf(ctx, site.ID, kind)
}

// NoteHeads returns the start of the first line of every note, by site id
// and kind, for the site list. The caller drops the kinds the account may
// not read.
func (s *Service) NoteHeads(ctx context.Context) (map[int64]map[string]string, error) {
	heads, err := s.st.SiteNoteHeads(ctx, noteHeadLen+1)
	if err != nil {
		return nil, err
	}

	for _, kinds := range heads {
		for k, h := range kinds {
			kinds[k] = noteHead(h)
		}
	}

	return heads, nil
}

// noteHead cuts a note to its first line and at most noteHeadLen
// characters, with "…" where it cut inside the line.
func noteHead(body string) string {
	line, _, _ := strings.Cut(body, "\n")
	line = strings.TrimSpace(line)

	if utf8.RuneCountInString(line) > noteHeadLen {
		r := []rune(line)

		return strings.TrimSpace(string(r[:noteHeadLen])) + "…"
	}

	return line
}
