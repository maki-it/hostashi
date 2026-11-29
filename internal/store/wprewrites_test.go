// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"errors"
	"testing"
	"time"
)

func TestWordPressRewrites(t *testing.T) {
	s, ctx := open(t, dbPath(t)), t.Context()
	now := time.Date(2026, 11, 29, 15, 0, 0, 0, time.UTC)

	if _, err := s.CreateSite(ctx, "blog", "default", "", []string{"blog.example.com"}, now); err != nil {
		t.Fatal(err)
	}

	if err := s.SetWordPressRewrite(ctx, "nope", "a.example.com", "https://b.example.com", 0, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	if _, err := s.WordPressRewriteOf(ctx, "blog"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("none: %v", err)
	}

	if err := s.SetWordPressRewrite(ctx, "blog", "old.example.com", "https://blog.example.com", 0, now); err != nil {
		t.Fatal(err)
	}

	first, err := s.WordPressRewriteOf(ctx, "blog")
	if err != nil || first.URL != "https://blog.example.com" || first.Error != "" {
		t.Fatalf("%+v %v", first, err)
	}

	// A second change replaces it; the first one's result no longer
	// touches it.
	if err := s.SetWordPressRewrite(ctx, "blog", "old.example.com", "https://new.example.com", 0, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}

	if err := s.FailWordPressRewrite(ctx, first, "stale", "", now); err != nil {
		t.Fatal(err)
	}

	if ok, err := s.DeleteWordPressRewrite(ctx, first); err != nil || ok {
		t.Fatalf("stale delete: %v %v", ok, err)
	}

	got, err := s.WordPressRewrites(ctx)
	if err != nil || len(got) != 1 || got[0].URL != "https://new.example.com" || got[0].Error != "" || !got[0].RequestedAt.Equal(now.Add(time.Minute)) {
		t.Fatalf("%+v %v", got, err)
	}

	if err := s.FailWordPressRewrite(ctx, got[0], "wp failed", "20261129-150000-before-update.sql", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	failed, err := s.WordPressRewriteOf(ctx, "blog")
	if err != nil || failed.Error != "wp failed" || failed.Dump == "" || !failed.FailedAt.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("failed: %+v %v", failed, err)
	}

	// Asking again clears the failure.
	if err := s.SetWordPressRewrite(ctx, "blog", failed.From, failed.URL, 0, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}

	if w, _ := s.WordPressRewriteOf(ctx, "blog"); w.Error != "" || w.Dump != "" || !w.FailedAt.IsZero() {
		t.Fatalf("retry: %+v", w)
	}

	if ok, err := s.DeleteWordPressRewrite(ctx, WordPressRewrite{Site: "blog"}); err != nil || !ok {
		t.Fatalf("dismiss: %v %v", ok, err)
	}

	if got, _ := s.WordPressRewrites(ctx); len(got) != 0 {
		t.Fatalf("left: %+v", got)
	}
}
