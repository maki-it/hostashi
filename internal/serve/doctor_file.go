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
// can show them too, with the site disk warnings (ADR-0098) it passes on
// to the agent. While the agent does not answer, as at the panel's
// start, it writes nothing and tries again soon: most checks ask the agent
// and would only report that it is away.
func panelDoctorLoop(ctx context.Context, panel PanelChecks, siteDisk SiteDiskSource, ping func(context.Context) error, path string, log *slog.Logger) {
	for {
		t := time.NewTimer(panelDoctorOnce(ctx, panel, siteDisk, ping, path, log))

		select {
		case <-ctx.Done():
			t.Stop()

			return
		case <-t.C:
		}
	}
}

// panelDoctorOnce writes the file once, if the agent answers, and returns
// when to do it next.
func panelDoctorOnce(ctx context.Context, panel PanelChecks, siteDisk SiteDiskSource, ping func(context.Context) error, path string, log *slog.Logger) time.Duration {
	if pingAgent(ctx, ping) != nil {
		return panelDoctorRetry
	}

	if err := writePanelDoctor(ctx, panel, siteDisk, path, time.Now(), log); err != nil {
		if ctx.Err() == nil && log != nil {
			log.WarnContext(ctx, "doctor: write the panel's checks", "path", path, "err", err)
		}

		return panelDoctorRetry
	}

	return doctor.PanelReportEvery
}

// panelDoctorRetry is how soon the panel tries again when the agent did
// not answer or the file could not be written.
const panelDoctorRetry = 15 * time.Second

func pingAgent(ctx context.Context, ping func(context.Context) error) error {
	if ping == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	return ping(ctx)
}

// SiteDiskSource gives the server's site disk warnings (ADR-0098).
type SiteDiskSource func(ctx context.Context) (agentapi.SiteDiskWarnings, error)

func writePanelDoctor(ctx context.Context, panel PanelChecks, siteDisk SiteDiskSource, path string, now time.Time, log *slog.Logger) error {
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

	r := doctor.PanelReport{CheckedAt: now.UTC().Truncate(time.Second), Checks: checks}

	if siteDisk != nil {
		w, err := siteDisk(ctx)
		if err != nil {
			return err
		}

		r.SiteDisk = &w
	}

	return doctor.WritePanelReport(path, r)
}
