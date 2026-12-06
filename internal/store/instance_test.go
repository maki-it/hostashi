// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"testing"
)

// TestInstanceTablesComplete fails when a migration adds a table that the
// instance migration (ADR-0094) does not classify, or when the list names a
// table that no longer exists.
func TestInstanceTablesComplete(t *testing.T) {
	ctx := context.Background()

	s, err := Open(ctx, dbPath(t))
	if err != nil {
		t.Fatal(err)
	}

	defer func() { _ = s.Close() }()

	names, err := s.TableNames(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if len(names) == 0 {
		t.Fatal("no tables")
	}

	seen := map[string]bool{}

	for _, n := range names {
		seen[n] = true

		if _, ok := InstanceTables[n]; !ok {
			t.Errorf("table %q is missing in InstanceTables: decide whether an instance migration moves it (ADR-0094)", n)
		}
	}

	for n, c := range InstanceTables {
		if !seen[n] {
			t.Errorf("InstanceTables names %q, which is not a table", n)
		}

		if c.Keep && c.Move {
			t.Errorf("InstanceTables[%q] cannot both move and keep this panel's rows", n)
		}

		if c.Why == "" {
			t.Errorf("InstanceTables[%q] has no reason", n)
		}
	}
}
