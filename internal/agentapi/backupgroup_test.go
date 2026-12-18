// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"testing"
	"time"
)

func TestGroupBackups(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 12, 18, h, m, 0, 0, time.UTC) }

	// Newest first, as the agent lists them.
	list := []BackupSnapshot{
		{ID: "safe-db", Time: at(14, 1), Kind: "db", Database: "shop", Reason: "pre-restore"},
		{ID: "safe-files", Time: at(14, 0), Kind: "files", Reason: "pre-restore"},
		{ID: "db-late", Time: at(9, 30), Kind: "db", Database: "news"},
		{ID: "db-blog-2", Time: at(4, 2), Kind: "db", Database: "blog"},
		{ID: "db-shop-2", Time: at(4, 1), Kind: "db", Database: "shop"},
		{ID: "files-2", Time: at(4, 0), Kind: "files"},
		{ID: "db-same-second", Time: at(3, 0), Kind: "db", Database: "shop"},
		{ID: "files-1", Time: at(3, 0), Kind: "files"},
		{ID: "db-orphan", Time: at(2, 0), Kind: "db", Database: "shop"},
		{ID: "db-twice", Time: at(4, 3), Kind: "db", Database: "shop"},
	}

	GroupBackups(list)

	want := map[string]string{
		"safe-db":        "safe-files",
		"safe-files":     "safe-files",
		"db-late":        "files-2", // within six hours, no newer files
		"db-blog-2":      "files-2",
		"db-shop-2":      "files-2",
		"files-2":        "files-2",
		"db-same-second": "files-1",
		"files-1":        "files-1",
		"db-orphan":      "db-orphan", // no files snapshot before it
		"db-twice":       "db-twice",  // files-2 already holds shop
	}

	for _, s := range list {
		if s.Backup != want[s.ID] {
			t.Errorf("%s: backup %q, want %q", s.ID, s.Backup, want[s.ID])
		}
	}

	if list[0].ID != "safe-db" || list[9].ID != "db-twice" {
		t.Error("the order of the list changed")
	}
}

func TestGroupBackupsWindow(t *testing.T) {
	t0 := time.Date(2026, 12, 18, 3, 0, 0, 0, time.UTC)
	list := []BackupSnapshot{
		{ID: "db", Time: t0.Add(BackupGroupWindow + time.Second), Kind: "db", Database: "shop"},
		{ID: "files", Time: t0, Kind: "files"},
	}

	GroupBackups(list)

	if list[0].Backup != "db" {
		t.Errorf("a database after the window joined %q", list[0].Backup)
	}
}
