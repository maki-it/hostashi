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

	if err := writePanelDoctor(context.Background(), panel, path, now, nil); err != nil {
		t.Fatal(err)
	}

	got := doctor.ReadPanelReport(path, now)
	if len(got) != 2 || got[0].ID != "service.mail.ptr" || got[1].ID != "panel.checks" || got[1].Code != "panelchecks.error" {
		t.Fatalf("report = %+v", got)
	}

	// Shut down while the checks ran: the file keeps what it had.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := writePanelDoctor(ctx, func(context.Context, time.Time) ([]agentapi.DoctorCheck, error) { return nil, nil }, path, now, nil); err == nil {
		t.Fatal("canceled: no error")
	}

	if got := doctor.ReadPanelReport(path, now); len(got) != 2 {
		t.Fatalf("report after cancel = %+v", got)
	}
}
