// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestPanelReport(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "doctor-panel.json")
	now := time.Date(2026, 12, 10, 11, 0, 0, 0, time.UTC)
	ptr := Check{ID: "service.mail.ptr", Status: agentapi.DoctorOK, Summary: "reverse DNS: a → b"}

	if err := WritePanelReport(path, PanelReport{CheckedAt: now, Checks: []Check{ptr}}); err != nil {
		t.Fatal(err)
	}

	if got := ReadPanelReport(path, now.Add(10*time.Minute)); len(got) != 1 || got[0].ID != "service.mail.ptr" || got[0].Status != agentapi.DoctorOK {
		t.Fatalf("fresh report = %+v", got)
	}

	if left, _ := filepath.Glob(filepath.Join(dir, ".*")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}

	// Written again: replaced, not appended.
	if err := WritePanelReport(path, PanelReport{CheckedAt: now}); err != nil {
		t.Fatal(err)
	}

	if got := ReadPanelReport(path, now); len(got) != 0 {
		t.Fatalf("empty report = %+v", got)
	}

	stale := ReadPanelReport(path, now.Add(21*time.Minute))
	if len(stale) != 1 || stale[0].ID != "panel.checks" || stale[0].Code != "panelchecks.stale" || stale[0].Status != agentapi.DoctorWarn {
		t.Fatalf("stale report = %+v", stale)
	}
}

func TestPanelReportBroken(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	now := time.Now()

	secret := filepath.Join(dir, "secret")
	if err := os.WriteFile(secret, []byte(`{"checkedAt":"2026-12-10T11:00:00Z","checks":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(secret, link); err != nil {
		t.Fatal(err)
	}

	garbage := filepath.Join(dir, "garbage.json")
	if err := os.WriteFile(garbage, []byte("root:x:0:0"), 0o600); err != nil {
		t.Fatal(err)
	}

	empty := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(empty, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, make([]byte, panelReportMax+1), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ path, code string }{
		{filepath.Join(dir, "none.json"), "panelchecks.missing"},
		{link, "panelchecks.unreadable"},
		{garbage, "panelchecks.unreadable"},
		{empty, "panelchecks.unreadable"},
		{big, "panelchecks.unreadable"},
		{dir, "panelchecks.unreadable"},
	} {
		got := ReadPanelReport(tc.path, now)
		if len(got) != 1 || got[0].ID != "panel.checks" || got[0].Code != tc.code || got[0].Status != agentapi.DoctorWarn {
			t.Errorf("%s: %+v, want one warning %s", filepath.Base(tc.path), got, tc.code)
		}
	}

	// The content of a file it refused never reaches the output.
	if got := ReadPanelReport(garbage, now); got[0].Summary != "cannot read the panel's checks: not a panel report" {
		t.Errorf("summary = %q", got[0].Summary)
	}
}

func TestPanelSiteDisk(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := filepath.Join(dir, "doctor-panel.json")
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC) // stale on purpose

	if got := PanelSiteDisk(path); got != nil {
		t.Fatalf("missing file: %+v", got)
	}

	if err := WritePanelReport(path, PanelReport{CheckedAt: old}); err != nil {
		t.Fatal(err)
	}

	if got := PanelSiteDisk(path); got != nil {
		t.Fatalf("none set: %+v", got)
	}

	off := agentapi.SiteDiskWarnings{Warning: 70, Critical: 90, Mail: 80}
	if err := WritePanelReport(path, PanelReport{CheckedAt: old, SiteDisk: &off}); err != nil {
		t.Fatal(err)
	}

	if got := PanelSiteDisk(path); got == nil || *got != off {
		t.Fatalf("set: %+v", got)
	}

	bad := agentapi.SiteDiskWarnings{Enabled: true, Warning: 99, Critical: 10, Mail: 80}
	if err := WritePanelReport(path, PanelReport{CheckedAt: old, SiteDisk: &bad}); err != nil {
		t.Fatal(err)
	}

	if got := PanelSiteDisk(path); got != nil {
		t.Fatalf("invalid: %+v", got)
	}
}
