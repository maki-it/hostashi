// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"strconv"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Backup checks the scheduled backup (ADR-0008, ADR-0083): that it is set
// up, that the last run saved everything, and that no run is missing.
// The panel mails the same events; the check lets a monitoring system
// see them too.
func Backup(info agentapi.BackupInfo, st agentapi.BackupStatus, err error, now time.Time) Check {
	const id = "system.backup"

	if err != nil {
		return warnT(id, "backup.error", "backup.error.hint", P{"error": describe(err)})
	}

	if !info.Ready {
		return warnT(id, "backup.off", "backup.off.hint", nil)
	}

	if st.Finished.IsZero() {
		if st.Running {
			return okT(id, "backup.first", nil)
		}

		return warnT(id, "backup.none", "backup.none.hint", nil)
	}

	age := now.Sub(st.Finished)
	params := P{"time": st.Finished.UTC().Format("2006-01-02 15:04") + " UTC", "hours": strconv.Itoa(int(age.Hours()))}

	if agentapi.BackupOverdue(info.Settings, info.Ready, st, now) {
		return failT(id, "backup.overdue", "backup.overdue.hint", params)
	}

	if failed := backupFailed(st); !st.OK || failed > 0 {
		params["items"] = strconv.Itoa(failed)
		params["error"] = firstLine(st.Error)

		key := "backup.failed"
		if st.Error == "" {
			key = "backup.failed.items"
		}

		return failT(id, key, "backup.failed.hint", params)
	}

	if !st.MaintenanceOK && st.Maintenance != "" {
		params["error"] = firstLine(st.Maintenance)

		return warnT(id, "backup.maintenance", "backup.maintenance.hint", params)
	}

	// Excluded sites are a decision, not a failure (ADR-0084).
	if n := len(info.Excluded); n > 0 {
		params["sites"] = strconv.Itoa(n)

		return okT(id, "backup.ok.excluded", params)
	}

	return okT(id, "backup.ok", params)
}

// backupFailed counts the items of the last run that did not save
// everything.
func backupFailed(st agentapi.BackupStatus) int {
	n := 0

	for _, it := range st.Items {
		if it.Error != "" || it.Partial {
			n++
		}
	}

	return n
}

// firstLine keeps a multi-line error on one line.
func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")

	return line
}
