// SPDX-License-Identifier: AGPL-3.0-or-later

package notify

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// A failed backup of one site on demand is reported with its own time,
// so it gets a mail of its own after a scheduled run that went well.
func TestBackupEventSiteRun(t *testing.T) {
	now := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	w := &Watcher{Now: func() time.Time { return now }}
	finished, at := now.Add(-15*time.Hour), now.Add(-time.Minute)

	ok := agentapi.BackupStatus{OK: true, Finished: finished, Items: []agentapi.BackupItemResult{{Kind: "files", Site: "blog"}}}
	if _, sent := w.backupEvent(ok); sent {
		t.Fatal("event for a good run")
	}

	failed := agentapi.BackupStatus{Finished: finished, Items: []agentapi.BackupItemResult{
		{Kind: "files", Site: "blog", Error: "connection refused", At: at},
		{Kind: "files", Site: "shop"},
	}}

	ev, sent := w.backupEvent(failed)
	if !sent || ev.Key != "backup-failed:"+strconv.FormatInt(at.Unix(), 10) || !strings.Contains(ev.Mail.Lines[0], when(at)) {
		t.Fatalf("site run: %v %+v", sent, ev)
	}

	// A good site run after a failed scheduled one keeps the run's key, so
	// the failure of the other site is not mailed again.
	mixed := agentapi.BackupStatus{Finished: finished, Items: []agentapi.BackupItemResult{
		{Kind: "files", Site: "blog", At: at},
		{Kind: "files", Site: "shop", Error: "exit 1"},
	}}

	if ev, _ := w.backupEvent(mixed); ev.Key != "backup-failed:"+strconv.FormatInt(finished.Unix(), 10) {
		t.Errorf("mixed: %s", ev.Key)
	}

	// An old run with a recent failed site job still counts as recent.
	old := failed
	old.Finished = now.Add(-72 * time.Hour)

	if _, sent := w.backupEvent(old); !sent {
		t.Error("recent site run after an old run not reported")
	}
}
