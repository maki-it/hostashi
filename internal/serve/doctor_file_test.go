// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/doctor"
	"github.com/maki-it/hostashi/internal/store"
)

// The panel writes where hostashi doctor reads.
func TestPanelDoctorPath(t *testing.T) {
	t.Parallel()

	if got := PanelDoctorPath(store.DefaultPath); got != doctor.PanelReportFile {
		t.Errorf("PanelDoctorPath = %q, want %q", got, doctor.PanelReportFile)
	}
}

func TestWritePanelDoctor(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "doctor-panel.json")
	now := time.Now()
	ptr := agentapi.DoctorCheck{ID: "service.mail.ptr", Status: agentapi.DoctorOK, Summary: "reverse DNS"}

	// One set of checks failed: the others still count, plus a warning.
	panel := func(context.Context, time.Time) ([]agentapi.DoctorCheck, error) {
		return []agentapi.DoctorCheck{ptr}, errors.New("database tool down")
	}

	if err := writePanelDoctor(context.Background(), panel, nil, path, now, nil); err != nil {
		t.Fatal(err)
	}

	got := doctor.ReadPanelReport(path, now)
	if len(got) != 2 || got[0].ID != "service.mail.ptr" || got[1].ID != "panel.checks" || got[1].Code != "panelchecks.error" {
		t.Fatalf("report = %+v", got)
	}

	// Shut down while the checks ran: the file keeps what it had.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := writePanelDoctor(ctx, func(context.Context, time.Time) ([]agentapi.DoctorCheck, error) { return nil, nil }, nil, path, now, nil); err == nil {
		t.Fatal("canceled: no error")
	}

	if got := doctor.ReadPanelReport(path, now); len(got) != 2 {
		t.Fatalf("report after cancel = %+v", got)
	}
}

// While the agent does not answer, as at the panel's start, the panel
// writes nothing and tries again soon.
// The panel leaves its site disk warnings (ADR-0098) for hostashi doctor.
func TestWritePanelDoctorSiteDisk(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "doctor-panel.json")
	none := func(context.Context, time.Time) ([]agentapi.DoctorCheck, error) { return nil, nil }
	off := agentapi.SiteDiskWarnings{Warning: 70, Critical: 90, Mail: 80}

	if err := writePanelDoctor(context.Background(), none, func(context.Context) (agentapi.SiteDiskWarnings, error) { return off, nil }, path, time.Now(), nil); err != nil {
		t.Fatal(err)
	}

	if got := doctor.PanelSiteDisk(path); got == nil || *got != off {
		t.Fatalf("site disk = %+v", got)
	}

	if err := writePanelDoctor(context.Background(), none, func(context.Context) (agentapi.SiteDiskWarnings, error) {
		return agentapi.SiteDiskWarnings{}, errors.New("database locked")
	}, path, time.Now(), nil); err == nil {
		t.Fatal("no error")
	}
}

func TestPanelDoctorOnceWaitsForAgent(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "doctor-panel.json")
	panel := func(context.Context, time.Time) ([]agentapi.DoctorCheck, error) {
		return []agentapi.DoctorCheck{{ID: "service.mail.ptr", Status: agentapi.DoctorOK, Summary: "reverse DNS"}}, nil
	}
	down := func(context.Context) error { return errors.New("permission denied") }

	if wait := panelDoctorOnce(context.Background(), panel, nil, down, path, nil); wait != panelDoctorRetry {
		t.Errorf("agent down: next in %v, want %v", wait, panelDoctorRetry)
	}

	if got := doctor.ReadPanelReport(path, time.Now()); len(got) != 1 || got[0].Code != "panelchecks.missing" {
		t.Fatalf("agent down: report = %+v", got)
	}

	up := func(context.Context) error { return nil }
	if wait := panelDoctorOnce(context.Background(), panel, nil, up, path, nil); wait != doctor.PanelReportEvery {
		t.Errorf("agent up: next in %v, want %v", wait, doctor.PanelReportEvery)
	}

	if got := doctor.ReadPanelReport(path, time.Now()); len(got) != 1 || got[0].ID != "service.mail.ptr" {
		t.Fatalf("agent up: report = %+v", got)
	}

	// The directory is gone: try again soon.
	if wait := panelDoctorOnce(context.Background(), panel, nil, up, filepath.Join(path, "x", "y"), nil); wait != panelDoctorRetry {
		t.Errorf("unwritable: next in %v, want %v", wait, panelDoctorRetry)
	}
}
