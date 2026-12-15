// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// Some checks need the network or the panel's database, which the agent
// does not have, so the panel runs them (internal/serve). The panel writes
// their results to PanelReportFile every PanelReportEvery, and hostashi
// doctor adds them to the agent's, so the CLI and its Checkmk local check
// (ADR-0083) show the same checks as the panel's Health page.

// PanelReportFile is where the panel leaves the results of its own checks:
// next to its database (store.DefaultPath).
const PanelReportFile = "/var/lib/hostashi/doctor-panel.json"

// PanelReportEvery is how often the panel writes the file.
const PanelReportEvery = 5 * time.Minute

// panelReportStale is the age from which the file no longer counts: the
// panel missed several rounds, so it is down or stuck.
const panelReportStale = 4 * PanelReportEvery

// panelReportMax bounds what hostashi doctor reads: the file is written by
// the unprivileged panel and read by root.
const panelReportMax = 4 << 20

// PanelReport is the content of PanelReportFile.
type PanelReport struct {
	CheckedAt time.Time `json:"checkedAt"`
	Checks    []Check   `json:"checks"`
	// SiteDisk are the panel's site disk warnings (ADR-0098), which
	// hostashi doctor passes on to the agent; nil: the defaults.
	SiteDisk *agentapi.SiteDiskWarnings `json:"siteDisk,omitempty"`
}

// WritePanelReport replaces the file at path with r in one step, so a
// reader never sees half of it.
func WritePanelReport(path string, r PanelReport) error {
	if r.Checks == nil {
		r.Checks = []Check{}
	}

	b, err := json.Marshal(r)
	if err != nil {
		return err
	}

	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}

	tmp := f.Name()

	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}

	if cerr := f.Close(); err == nil {
		err = cerr
	}

	if err == nil {
		err = os.Rename(tmp, path)
	}

	if err != nil {
		_ = os.Remove(tmp)
	}

	return err
}

// ReadPanelReport returns the panel's checks from the file at path. A
// file that is missing, unreadable or older than panelReportStale gives
// one warning instead, so monitoring notices that the panel's checks
// stopped.
func ReadPanelReport(path string, now time.Time) []Check {
	r, err := readPanelReport(path)

	switch {
	case errors.Is(err, fs.ErrNotExist):
		return []Check{New(agentapi.DoctorWarn, "panel.checks", "panelchecks.missing", "panelchecks.hint", nil)}
	case err != nil:
		return []Check{New(agentapi.DoctorWarn, "panel.checks", "panelchecks.unreadable", "panelchecks.hint", P{"error": err.Error()})}
	case now.Sub(r.CheckedAt) > panelReportStale:
		return []Check{New(agentapi.DoctorWarn, "panel.checks", "panelchecks.stale", "panelchecks.hint",
			P{"time": r.CheckedAt.UTC().Format("2006-01-02 15:04")})}
	}

	return r.Checks
}

// PanelSiteDisk returns the site disk warnings from the file at path, nil
// when it is missing, unreadable or holds none or invalid ones. A stale
// file still counts: the setting does not age.
func PanelSiteDisk(path string) *agentapi.SiteDiskWarnings {
	r, err := readPanelReport(path)
	if err != nil || r.SiteDisk == nil || r.SiteDisk.Validate() != nil {
		return nil
	}

	return r.SiteDisk
}

func readPanelReport(path string) (PanelReport, error) {
	var r PanelReport

	// The panel owns the directory: never follow a link it put there.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return r, err
	}
	defer func() { _ = f.Close() }()

	if st, err := f.Stat(); err != nil {
		return r, err
	} else if !st.Mode().IsRegular() {
		return r, errors.New("not a regular file")
	}

	b, err := io.ReadAll(io.LimitReader(f, panelReportMax+1))
	if err != nil {
		return r, err
	}

	if len(b) > panelReportMax {
		return r, errors.New("file too large")
	}

	if err := json.Unmarshal(b, &r); err != nil {
		return r, errors.New("not a panel report")
	}

	if r.CheckedAt.IsZero() {
		return r, errors.New("not a panel report")
	}

	return r, nil
}
