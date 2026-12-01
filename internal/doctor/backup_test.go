// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestBackup(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	ready := agentapi.BackupInfo{Settings: agentapi.DefaultBackupSettings(), Ready: true}
	done := agentapi.BackupStatus{Finished: now.Add(-3 * time.Hour), OK: true, MaintenanceOK: true}

	hourly := ready
	hourly.Settings.IntervalHours = 1

	late := done
	late.Finished = now.Add(-4 * time.Hour)

	partial := done
	partial.Items = []agentapi.BackupItemResult{{Kind: "files", Site: "shop", Partial: true}, {Kind: "db", Database: "shop", Error: "dump failed"}}

	failed := done
	failed.OK, failed.Error = false, "repository locked\nmore"

	excluded := ready
	excluded.Excluded = []agentapi.BackupExclusion{{Site: "test"}, {Site: "stage"}}

	maint := done
	maint.MaintenanceOK, maint.Maintenance = false, "prune: no space"

	cases := []struct {
		name   string
		info   agentapi.BackupInfo
		st     agentapi.BackupStatus
		err    error
		status string
		code   string
		want   string
	}{
		{"error", ready, done, errors.New("bad file"), agentapi.DoctorWarn, "backup.error", "bad file"},
		{"not set up", agentapi.BackupInfo{}, agentapi.BackupStatus{}, nil, agentapi.DoctorWarn, "backup.off", ""},
		{"no run yet", ready, agentapi.BackupStatus{}, nil, agentapi.DoctorWarn, "backup.none", ""},
		{"first run", ready, agentapi.BackupStatus{Running: true}, nil, agentapi.DoctorOK, "backup.first", ""},
		{"ok", ready, done, nil, agentapi.DoctorOK, "backup.ok", "2026-11-30 09:00 UTC (3 hours ago)"},
		{"not yet overdue", hourly, done, nil, agentapi.DoctorOK, "backup.ok", ""},
		{"overdue hourly", hourly, late, nil, agentapi.DoctorFail, "backup.overdue", "4 hours ago"},
		{"overdue but running", hourly, func() agentapi.BackupStatus { s := late; s.Running = true; return s }(), nil, agentapi.DoctorOK, "backup.ok", ""},
		{"failed", ready, failed, nil, agentapi.DoctorFail, "backup.failed", "repository locked"},
		{"items", ready, partial, nil, agentapi.DoctorFail, "backup.failed.items", "did not save 2 item(s)"},
		{"excluded sites", excluded, done, nil, agentapi.DoctorOK, "backup.ok.excluded", "backups of 2 site(s) disabled on purpose"},
		{"maintenance", ready, maint, nil, agentapi.DoctorWarn, "backup.maintenance", "prune: no space"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := Backup(tc.info, tc.st, tc.err, now)
			if c.ID != "system.backup" || c.Status != tc.status || c.Code != tc.code || !strings.Contains(c.Summary, tc.want) {
				t.Fatalf("got %+v", c)
			}

			if strings.Contains(c.Summary, "\n") {
				t.Fatalf("summary has a newline: %q", c.Summary)
			}

			if (c.Status == agentapi.DoctorOK) != (c.Hint == "") {
				t.Fatalf("hint %q with status %s", c.Hint, c.Status)
			}
		})
	}
}

func TestUnits(t *testing.T) {
	if c := Units(nil, nil); c.Status != agentapi.DoctorOK || c.ID != "system.units" {
		t.Errorf("none: %+v", c)
	}

	c := Units([]string{"hostashi-cpscan@1.service", "freshclam-once.service"}, nil)
	if c.Status != agentapi.DoctorWarn || c.Summary != "failed systemd units: freshclam-once.service, hostashi-cpscan@1.service" {
		t.Errorf("two: %+v", c)
	}

	if de, _ := German(c); !strings.HasPrefix(de, "fehlgeschlagene systemd-Units: freshclam") {
		t.Errorf("German: %q", de)
	}

	var many []string
	for _, n := range "abcdefghijkl" {
		many = append(many, string(n)+".service")
	}

	c = Units(many, nil)
	if !strings.HasSuffix(c.Summary, "j.service and 2 more") {
		t.Errorf("many: %q", c.Summary)
	}

	if de, _ := German(c); !strings.HasSuffix(de, "und 2 weitere") {
		t.Errorf("many German: %q", de)
	}

	if c := Units(nil, errors.New("no bus")); c.Status != agentapi.DoctorWarn || c.Code != "units.error" {
		t.Errorf("error: %+v", c)
	}
}
