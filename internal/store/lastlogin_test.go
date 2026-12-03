// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// The migration takes each account's last login from the audit log; an
// account that never logged in keeps none.
func TestLastLoginMigration(t *testing.T) {
	migrations = migrationsBefore(t, "last_login")

	t.Cleanup(func() { migrations = embedded })

	ctx := context.Background()
	p := dbPath(t)

	s, err := Open(ctx, p)
	if err != nil {
		t.Fatal(err)
	}

	for _, q := range []string{
		`INSERT INTO users (id, username, role, password_hash) VALUES (1, 'kim', 'admin', 'x'), (2, 'anna', 'user', 'x'), (3, 'bert', 'user', '')`,
		`INSERT INTO audit_log (at, user_id, action) VALUES
		   ('2026-11-01T08:00:00.000Z', 1, 'login'),
		   ('2026-11-20T09:30:00.123Z', 1, 'login'),
		   ('2026-11-25T10:00:00.000Z', 1, 'logout'),
		   ('2026-11-02T12:00:00.000Z', 2, 'invitation.accept'),
		   ('2026-11-03T12:00:00.000Z', 3, 'login.failed')`,
	} {
		if err := s.RawExec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	_ = s.Close()
	migrations = embedded
	s = open(t, p)

	want := map[int64]time.Time{
		1: time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC),
		2: time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC),
	}

	for id := int64(1); id <= 3; id++ {
		a, err := s.AccountByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}

		w, ok := want[id]
		if !ok {
			if a.LastLogin != nil {
				t.Fatalf("account %d: last login %v, want none", id, a.LastLogin)
			}

			continue
		}

		if a.LastLogin == nil || !a.LastLogin.Equal(w) {
			t.Fatalf("account %d: last login %v, want %v", id, a.LastLogin, w)
		}
	}

	// A new session moves it forward.
	now := time.Date(2026, 12, 3, 22, 0, 0, 0, time.UTC)
	if err := s.CreateSession(ctx, 3, make32(7), now, now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if a, err := s.AccountByID(ctx, 3); err != nil || a.LastLogin == nil || !a.LastLogin.Equal(now) {
		t.Fatalf("after login %+v %v", a, err)
	}
}

func TestRenewInvitationStore(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := context.Background()

	now := time.Now()

	a, err := s.CreateAccount(ctx, "anna", "user", Invitation{TokenHash: make32(1), Created: now, Expires: now.Add(time.Hour), Email: "anna@example.com"})
	if err != nil {
		t.Fatal(err)
	}

	got, err := s.RenewInvitation(ctx, a.ID, Invitation{TokenHash: make32(2), Created: now, Expires: now.Add(2 * time.Hour)})
	if err != nil || got.Email != "anna@example.com" {
		t.Fatalf("renew %+v %v", got, err)
	}

	if _, err := s.InvitedUser(ctx, make32(1), now); err == nil {
		t.Fatal("old token still works")
	}

	if u, err := s.InvitedUser(ctx, make32(2), now); err != nil || u.ID != a.ID {
		t.Fatalf("new token: %+v %v", u, err)
	}

	if acc, err := s.AccountByID(ctx, a.ID); err != nil || acc.Unconfirmed != "anna@example.com" || acc.Email != "" {
		t.Fatalf("account %+v %v", acc, err)
	}

	if _, err := s.RenewInvitation(ctx, 999, Invitation{TokenHash: make32(3), Created: now, Expires: now}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}

	if err := s.RawExec(ctx, `UPDATE users SET password_hash = 'x' WHERE id = ?`, a.ID); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RenewInvitation(ctx, a.ID, Invitation{TokenHash: make32(4), Created: now, Expires: now}); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("accepted: %v", err)
	}
}
