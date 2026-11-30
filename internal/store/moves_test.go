// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"errors"
	"testing"
	"time"
)

func TestSiteMoves(t *testing.T) {
	s, admin, _ := grantsEnv(t)
	ctx := t.Context()
	now := time.Unix(2_000_000, 0)

	site, err := s.SiteByName(ctx, "alpha")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := s.SiteMove(ctx, site.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no move yet: %v", err)
	}

	if err := s.StartSiteMove(ctx, SiteMove{SiteID: site.ID, FromPool: "vol9", ToPool: "vol2"}, now); !errors.Is(err, ErrMovePool) {
		t.Fatalf("wrong pool: %v", err)
	}

	if err := s.StartSiteMove(ctx, SiteMove{SiteID: 9999, FromPool: site.Pool, ToPool: "vol2"}, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	m := SiteMove{SiteID: site.ID, FromPool: site.Pool, ToPool: "vol2", StartedBy: admin.ID}
	if err := s.StartSiteMove(ctx, m, now); err != nil {
		t.Fatal(err)
	}

	if err := s.StartSiteMove(ctx, m, now); !errors.Is(err, ErrMoveBusy) {
		t.Fatalf("second move: %v", err)
	}

	beta, err := s.SiteByName(ctx, "beta")
	if err != nil {
		t.Fatal(err)
	}

	if err := s.StartSiteMove(ctx, SiteMove{SiteID: beta.ID, FromPool: beta.Pool, ToPool: "vol2"}, now); !errors.Is(err, ErrMoveBusy) {
		t.Fatalf("a move of another site at the same time: %v", err)
	}

	got, err := s.SiteMove(ctx, site.ID)
	if err != nil {
		t.Fatal(err)
	}

	if got.Phase != MoveCopying || !got.Running() || got.Stopped() || got.Committed() || got.StartedBy != admin.ID || !got.StartedAt.Equal(now) {
		t.Fatalf("started %+v", got)
	}

	// The first pass keeps nanoseconds: the final pass compares ctimes.
	copyAt := time.Unix(2_000_001, 123456789)
	got.Phase, got.Job, got.CopyStarted = MoveSyncing, "0123456789abcdef", copyAt
	got.SyncStarted = now.Add(time.Minute)

	if err := s.UpdateSiteMove(ctx, got, now); err != nil {
		t.Fatal(err)
	}

	if err := s.CancelSiteMove(ctx, site.ID); err != nil {
		t.Fatal(err)
	}

	got, err = s.SiteMove(ctx, site.ID)
	if err != nil {
		t.Fatal(err)
	}

	if !got.CopyStarted.Equal(copyAt) || !got.Cancel || !got.Stopped() || got.Job != "0123456789abcdef" || !got.SyncStarted.Equal(now.Add(time.Minute)) {
		t.Fatalf("syncing %+v", got)
	}

	// From the phase starting on, the site is on the new pool.
	got.Phase, got.Job, got.Cancel = MoveStarting, "", false
	if err := s.UpdateSiteMove(ctx, got, now); err != nil {
		t.Fatal(err)
	}

	if err := s.CancelSiteMove(ctx, site.ID); !errors.Is(err, ErrMovePast) {
		t.Fatalf("cancel after the switch: %v", err)
	}

	if st, _ := s.SiteByName(ctx, "alpha"); st.Pool != "vol2" {
		t.Fatalf("pool after the switch %q", st.Pool)
	}

	// A revert puts it back once it ends.
	got.Phase = MoveReverting
	if err := s.UpdateSiteMove(ctx, got, now); err != nil {
		t.Fatal(err)
	}

	if st, _ := s.SiteByName(ctx, "alpha"); st.Pool != "vol2" {
		t.Fatalf("pool while reverting %q", st.Pool)
	}

	got.Phase, got.Error = MoveFailed, string(make([]byte, 600))
	if err := s.UpdateSiteMove(ctx, got, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	got, err = s.SiteMove(ctx, site.ID)
	if err != nil {
		t.Fatal(err)
	}

	if st, _ := s.SiteByName(ctx, "alpha"); st.Pool != site.Pool {
		t.Fatalf("pool after the revert %q", st.Pool)
	}

	if got.Running() || len(got.Error) != MaxMoveError || !got.FinishedAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("failed %+v", got)
	}

	if err := s.CancelSiteMove(ctx, site.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cancel an ended move: %v", err)
	}

	// The next move replaces the last one.
	if err := s.StartSiteMove(ctx, m, now); err != nil {
		t.Fatal(err)
	}

	all, err := s.SiteMoves(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(all) != 1 || all[0].Phase != MoveCopying || all[0].Error != "" || !all[0].FinishedAt.IsZero() {
		t.Fatalf("moves %+v", all)
	}

	if err := s.UpdateSiteMove(ctx, SiteMove{SiteID: 9999, Phase: MoveDone}, now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update unknown: %v", err)
	}
}
