// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/doctor"
)

// PanelDoctorPath is where the panel leaves the results of its own checks
// for hostashi doctor: doctor.PanelReportFile on a server.
func PanelDoctorPath(dbPath string) string {
	return filepath.Join(filepath.Dir(dbPath), filepath.Base(doctor.PanelReportFile))
}

// panelChecks are the checks the panel runs itself, because the agent has
// neither the network nor the panel's database; nil for none.
func panelChecks(deps Deps) PanelChecks {
	var panel []PanelChecks

	if deps.Sites != nil {
		panel = append(panel, deps.Sites.DBServerDoctor, deps.Sites.DatabaseDoctor, deps.Sites.MalwareDoctor, deps.Sites.PanelTLSDoctor, deps.Sites.MailPTRDoctor)

		if deps.PGClient != nil {
			panel = append(panel, pgClientCheck(deps.Sites.DBServerList, deps.PGClient))
		}
	}

	if deps.Mail != nil && deps.MailHistory != nil {
		panel = append(panel, mailCheck(deps.Mail, deps.MailHistory))
	}

	return allPanelChecks(panel)
}

// panelDoctorLoop writes the panel's checks to path every
// doctor.PanelReportEvery, so hostashi doctor, which asks only the agent,
// can show them too.
func panelDoctorLoop(ctx context.Context, panel PanelChecks, path string, log *slog.Logger) {
	t := time.NewTicker(doctor.PanelReportEvery)
	defer t.Stop()

	for {
		if err := writePanelDoctor(ctx, panel, path, time.Now(), log); err != nil && ctx.Err() == nil && log != nil {
			log.WarnContext(ctx, "doctor: write the panel's checks", "path", path, "err", err)
		}

		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func writePanelDoctor(ctx context.Context, panel PanelChecks, path string, now time.Time, log *slog.Logger) error {
	ctx, cancel := context.WithTimeout(ctx, agentTimeout)
	defer cancel()

	checks, err := panel(ctx, now)
	if err != nil {
		if log != nil {
			log.WarnContext(ctx, "doctor: panel checks", "err", err)
		}

		checks = append(checks, doctor.New(agentapi.DoctorWarn, "panel.checks", "panelchecks.error", "panellog.hint", nil))
	}

	// Shut down while the checks ran: they are incomplete.
	if errors.Is(ctx.Err(), context.Canceled) {
		return ctx.Err()
	}

	return doctor.WritePanelReport(path, doctor.PanelReport{CheckedAt: now.UTC().Truncate(time.Second), Checks: checks})
}
