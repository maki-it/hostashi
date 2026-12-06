// SPDX-License-Identifier: AGPL-3.0-or-later

package migratekey

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

type fakeDumpUser struct {
	pw                 string
	created, dropped   int
	createErr, dropErr error
}

func (f *fakeDumpUser) CreateMigrationUser(_ context.Context, pw string) error {
	if f.createErr != nil {
		return f.createErr
	}

	f.pw = pw
	f.created++

	return nil
}

func (f *fakeDumpUser) DropMigrationUser(context.Context) error {
	if f.dropErr != nil {
		return f.dropErr
	}

	f.dropped++

	return nil
}

func TestAllowCreatesDumpUser(t *testing.T) {
	k, c := newKeys(t)
	db := &fakeDumpUser{}
	k.DB = db
	ctx := t.Context()
	req := agentapi.InstanceMigrationAllowRequest{PublicKey: newKey(t), From: "203.0.113.7", Days: 1}

	if _, err := k.Allow(ctx, req); err != nil {
		t.Fatal(err)
	}

	pwFile := filepath.Join(k.Dir, DBPasswordFile)

	raw, err := os.ReadFile(pwFile)
	if err != nil || strings.TrimSpace(string(raw)) != db.pw || len(db.pw) != agentapi.GeneratedDBPasswordLen || db.created != 1 {
		t.Fatalf("password %q (%v), user %q", raw, err, db.pw)
	}

	if fi, err := os.Stat(pwFile); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("password file %v %v", fi, err)
	}

	// Another grant gives the user a new password.
	first := db.pw
	if _, err := k.Allow(ctx, req); err != nil || db.pw == first || db.created != 2 {
		t.Fatalf("second grant: %v", err)
	}

	// A user that cannot be dropped keeps its password for the next try;
	// the key is gone already.
	db.dropErr = errors.New("server down")

	if _, err := k.Revoke(ctx); err == nil {
		t.Fatal("revoke without the dump user dropped")
	}

	if _, err := os.Stat(filepath.Join(k.Dir, KeyFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("key kept: %v", err)
	}

	if _, err := os.Stat(pwFile); err != nil {
		t.Fatalf("password gone before the user: %v", err)
	}

	db.dropErr = nil
	if _, err := k.Revoke(ctx); err != nil || db.dropped != 1 {
		t.Fatalf("revoke: %v (%d)", err, db.dropped)
	}

	if _, err := os.Stat(pwFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("password kept: %v", err)
	}

	// An expired grant takes the user with it.
	if _, err := k.Allow(ctx, req); err != nil {
		t.Fatal(err)
	}

	c.t = c.t.Add(25 * time.Hour)

	if g, err := k.Get(ctx); err != nil || g.Active || db.dropped != 2 {
		t.Fatalf("expired %+v %v (%d)", g, err, db.dropped)
	}
}

func TestAllowWithoutDumpUser(t *testing.T) {
	k, _ := newKeys(t)
	k.DB = &fakeDumpUser{createErr: errors.New("server down")}

	_, err := k.Allow(t.Context(), agentapi.InstanceMigrationAllowRequest{PublicKey: newKey(t), From: "203.0.113.7"})
	if err == nil || !strings.Contains(err.Error(), "dump user") {
		t.Fatalf("allow: %v", err)
	}

	// No key without the dump user.
	for _, f := range []string{KeyFile, GrantFile} {
		if _, err := os.Stat(filepath.Join(k.Dir, f)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s written: %v", f, err)
		}
	}
}
