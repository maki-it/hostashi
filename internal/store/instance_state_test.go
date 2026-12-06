// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"errors"
	"testing"
	"time"
)

func TestInstanceMigrationState(t *testing.T) {
	ctx := t.Context()
	s := open(t, dbPath(t))

	if _, err := s.InstanceMigrationState(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("none: %v", err)
	}

	t0 := time.Unix(2_000_000, 0)
	if err := s.SetInstanceMigrationState(ctx, InstanceMigration{Role: InstanceTarget, State: "importing", Peer: "203.0.113.7", Actor: "kim"}, t0); err != nil {
		t.Fatal(err)
	}

	if err := s.SetInstanceMigrationState(ctx, InstanceMigration{Role: InstanceTarget, State: "imported", Peer: "203.0.113.7", Actor: "kim"}, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	m, err := s.InstanceMigrationState(ctx)
	if err != nil || m.State != "imported" || !m.StartedAt.Equal(t0) || !m.UpdatedAt.Equal(t0.Add(time.Hour)) {
		t.Fatalf("same role %+v %v", m, err)
	}

	if err := s.SetInstanceMigrationState(ctx, InstanceMigration{Role: InstanceSource, State: "frozen"}, t0.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}

	if m, err = s.InstanceMigrationState(ctx); err != nil || m.Role != InstanceSource || !m.StartedAt.Equal(t0.Add(2*time.Hour)) {
		t.Fatalf("other role %+v %v", m, err)
	}

	for name, bad := range map[string]InstanceMigration{
		"role":  {Role: "both", State: "x"},
		"state": {Role: InstanceTarget, State: "Bad State"},
		"empty": {Role: InstanceTarget},
	} {
		if err := s.SetInstanceMigrationState(ctx, bad, t0); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	if err := s.DeleteInstanceMigrationState(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := s.InstanceMigrationState(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestInstanceHeld(t *testing.T) {
	ctx := t.Context()
	s := open(t, dbPath(t))

	if held, err := s.InstanceHeld(ctx); err != nil || held {
		t.Fatalf("no row: %v %v", held, err)
	}

	for _, c := range []struct {
		role, state string
		held        bool
	}{
		{InstanceTarget, InstanceImporting, false},
		{InstanceTarget, InstanceImported, true},
		{InstanceTarget, "synced", true},
		{InstanceTarget, InstanceClosed, false},
		{InstanceSource, InstanceFrozen, false},
		{InstanceSource, InstanceFinished, true},
	} {
		if err := s.SetInstanceMigrationState(ctx, InstanceMigration{Role: c.role, State: c.state}, time.Unix(2_000_000, 0)); err != nil {
			t.Fatal(err)
		}

		if held, err := s.InstanceHeld(ctx); err != nil || held != c.held {
			t.Errorf("%s/%s: held %v, %v", c.role, c.state, held, err)
		}
	}
}

func TestInstanceIsFrozen(t *testing.T) {
	ctx := t.Context()
	s := open(t, dbPath(t))

	if frozen, err := s.InstanceIsFrozen(ctx); err != nil || frozen {
		t.Fatalf("no row: %v %v", frozen, err)
	}

	for _, c := range []struct {
		role, state string
		frozen      bool
	}{
		{InstanceSource, InstanceFrozen, true},
		{InstanceSource, InstanceFinished, true},
		{InstanceSource, InstanceClosed, false},
		{InstanceTarget, InstanceImported, false},
		{InstanceTarget, InstanceFrozen, false},
	} {
		if err := s.SetInstanceMigrationState(ctx, InstanceMigration{Role: c.role, State: c.state}, time.Unix(2_000_000, 0)); err != nil {
			t.Fatal(err)
		}

		if frozen, err := s.InstanceIsFrozen(ctx); err != nil || frozen != c.frozen {
			t.Errorf("%s/%s: frozen %v, %v", c.role, c.state, frozen, err)
		}
	}

	if err := s.DeleteInstanceMigrationState(ctx); err != nil {
		t.Fatal(err)
	}

	if frozen, err := s.InstanceIsFrozen(ctx); err != nil || frozen {
		t.Fatalf("after delete: %v %v", frozen, err)
	}
}
