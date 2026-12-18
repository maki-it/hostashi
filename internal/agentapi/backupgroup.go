// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"cmp"
	"slices"
	"time"
)

// BackupGroupWindow is the longest time between the start of a site's
// files snapshot and a database snapshot of the same backup run
// (ADR-0008 addendum 2).
const BackupGroupWindow = 6 * time.Hour

// GroupBackups sets Backup on every snapshot of one site. A run writes the
// site's files first and then each database, and restic tags carry no run
// id, so the grouping is by time: a database snapshot belongs to the
// newest files snapshot with the same reason that started at or before it,
// within BackupGroupWindow, unless that backup already holds the same
// database. Every other snapshot is a backup of its own. The order of
// list is kept.
func GroupBackups(list []BackupSnapshot) {
	idx := make([]int, len(list))
	for i := range idx {
		idx[i] = i
	}

	// Oldest first; at the same time the files snapshot comes first.
	slices.SortStableFunc(idx, func(a, b int) int {
		if c := list[a].Time.Compare(list[b].Time); c != 0 {
			return c
		}

		return cmp.Compare(kindOrder(list[a].Kind), kindOrder(list[b].Kind))
	})

	type open struct {
		id   string
		time time.Time
		dbs  map[string]bool
	}

	last := map[string]*open{} // by reason

	for _, i := range idx {
		s := &list[i]
		s.Backup = s.ID

		switch s.Kind {
		case "files":
			last[s.Reason] = &open{id: s.ID, time: s.Time, dbs: map[string]bool{}}
		case "db":
			g := last[s.Reason]
			if g == nil || s.Time.Sub(g.time) > BackupGroupWindow || g.dbs[s.Database] {
				continue
			}

			g.dbs[s.Database] = true
			s.Backup = g.id
		}
	}
}

func kindOrder(kind string) int {
	if kind == "files" {
		return 0
	}

	return 1
}
