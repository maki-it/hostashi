// SPDX-License-Identifier: AGPL-3.0-or-later

package mariadb

import (
	"errors"
	"slices"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestMigrationUser(t *testing.T) {
	ctx := t.Context()
	db := &fakeDB{}
	m := newManager(t, stateDir(t), db)

	if err := m.CreateMigrationUser(ctx, testPW); err != nil {
		t.Fatal(err)
	}

	if err := m.DropMigrationUser(ctx); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"CREATE OR REPLACE USER 'hostashi_import'@'127.0.0.1' IDENTIFIED BY '" + testPW + "'",
		"GRANT SELECT, SHOW VIEW, TRIGGER, EVENT, LOCK TABLES ON *.* TO 'hostashi_import'@'127.0.0.1'",
		"DROP USER IF EXISTS 'hostashi_import'@'127.0.0.1'",
	}
	if !slices.Equal(db.stmts, want) {
		t.Fatalf("statements\n%q\nwant\n%q", db.stmts, want)
	}

	// A password the validator refuses never reaches the server.
	db.stmts = nil
	if err := m.CreateMigrationUser(ctx, "it's"); !errors.Is(err, ErrInvalid) || len(db.stmts) != 0 {
		t.Fatalf("bad password: %v %q", err, db.stmts)
	}

	// A failed grant takes the account away again.
	db.failOn, db.err = "GRANT", errors.New("boom")
	if err := m.CreateMigrationUser(ctx, testPW); err == nil || db.stmts[len(db.stmts)-1] != "DROP USER IF EXISTS 'hostashi_import'@'127.0.0.1'" {
		t.Fatalf("grant failure: %v %q", err, db.stmts)
	}
}

func TestAdoptUser(t *testing.T) {
	ctx := t.Context()
	db := &fakeDB{}
	dir := stateDir(t)
	m := newManager(t, dir, db)

	if _, err := m.Create(ctx, "shop", "shop_wp"); err != nil {
		t.Fatal(err)
	}

	if _, err := m.Create(ctx, "blog", "blog_wp"); err != nil {
		t.Fatal(err)
	}

	const hash = "*6BB4837EB74329105EE4568DDA7DC67ED2CA2AD9"

	a := agentapi.InstanceDBAccount{User: "shop_wp", Database: "shop_wp", Plugin: agentapi.DBPluginNative, Hash: hash}

	db.stmts = nil

	if err := m.AdoptUser(ctx, "shop", a); err != nil {
		t.Fatal(err)
	}

	// Again: the hash only.
	if err := m.AdoptUser(ctx, "shop", a); err != nil {
		t.Fatal(err)
	}

	want := []string{
		"CREATE USER 'shop_wp'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + hash + "'",
		"GRANT ALL PRIVILEGES ON `shop\\_wp`.* TO 'shop_wp'@'localhost'",
		"ALTER USER 'shop_wp'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + hash + "'",
	}
	if !slices.Equal(db.stmts, want) {
		t.Fatalf("statements\n%q\nwant\n%q", db.stmts, want)
	}

	// Kept in the registry.
	m2 := newManager(t, dir, &fakeDB{})
	if got := m2.List(); len(got) != 2 || !slices.Equal(got[1].Users, []string{"shop_wp"}) {
		t.Fatalf("registry %+v", got)
	}

	db.stmts = nil

	for _, bad := range []agentapi.InstanceDBAccount{
		{User: "shop_wp", Database: "shop_wp", Plugin: agentapi.DBPluginNative, Hash: "*6bb4837eb74329105ee4568dda7dc67ed2ca2ad9"},
		{User: "shop_wp", Database: "shop_wp", Plugin: "unix_socket", Hash: ""},
		{User: "shop_wp", Database: "shop_wp", Plugin: agentapi.DBPluginNative, Hash: hash + "' OR 1"},
	} {
		if err := m.AdoptUser(ctx, "shop", bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: %v", bad, err)
		}
	}

	if err := m.AdoptUser(ctx, "shop", agentapi.InstanceDBAccount{User: "x_wp", Database: "nope", Plugin: agentapi.DBPluginNative, Hash: hash}); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown database: %v", err)
	}

	// Another site's database is not there for this one.
	if err := m.AdoptUser(ctx, "shop", agentapi.InstanceDBAccount{User: "blog_wp", Database: "blog_wp", Plugin: agentapi.DBPluginNative, Hash: hash}); !errors.Is(err, ErrNotFound) {
		t.Errorf("other site: %v", err)
	}

	// The user of another database stays as it is.
	if err := m.AdoptUser(ctx, "blog", agentapi.InstanceDBAccount{User: "shop_wp", Database: "blog_wp", Plugin: agentapi.DBPluginNative, Hash: hash}); !errors.Is(err, ErrExists) {
		t.Errorf("other database: %v", err)
	}

	if len(db.stmts) != 0 {
		t.Fatalf("statements for refused requests: %q", db.stmts)
	}
}
