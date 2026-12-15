// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import (
	"errors"

	"github.com/maki-it/hostashi/internal/agentrpc"
)

// Doctor check results, from good to bad.
const (
	DoctorOK   = "ok"
	DoctorWarn = "warn"
	DoctorFail = "fail"
)

// DoctorCheck is the result of one check of hostashi doctor. Summary says
// what was found, Hint what to do about it (empty when all is well).
type DoctorCheck struct {
	ID      string `json:"id"`             // for example "system.quota" or "site.disk"
	Site    string `json:"site,omitempty"` // the site of a per-site check
	Status  string `json:"status"`         // DoctorOK, DoctorWarn or DoctorFail
	Summary string `json:"summary"`
	Hint    string `json:"hint,omitempty"`
	// Code and HintCode name the wording of Summary and Hint in the texts
	// of internal/doctor, and Params holds their values, so emails and the
	// panel can say them in the reader's language (ADR-0071). Summary and
	// Hint stay the English text.
	Code     string            `json:"code,omitempty"`
	HintCode string            `json:"hintCode,omitempty"`
	Params   map[string]string `json:"params,omitempty"`
}

// DoctorRequest asks for every check. SiteDisk sets the warnings of the
// site disk checks (ADR-0098); nil means the defaults.
type DoctorRequest struct {
	SiteDisk *SiteDiskWarnings `json:"siteDisk,omitempty"`
}

// Validate checks the thresholds, if any.
func (r DoctorRequest) Validate() error {
	if r.SiteDisk == nil {
		return nil
	}

	return r.SiteDisk.Validate()
}

// SiteDiskWarnings are the server-wide warnings of a site's disk space,
// files and databases against their limits, in percent (ADR-0098).
// Mail is only used by the panel's notifications.
type SiteDiskWarnings struct {
	Enabled  bool `json:"enabled"`
	Warning  int  `json:"warning"`
	Critical int  `json:"critical"`
	Mail     int  `json:"mail"`
}

// DefaultSiteDiskWarnings are the thresholds of ADR-0015, ADR-0044 and
// ADR-0057.
func DefaultSiteDiskWarnings() SiteDiskWarnings {
	return SiteDiskWarnings{Enabled: true, Warning: 80, Critical: 95, Mail: 90}
}

// Validate accepts whole percents from 1 to 100 with the warning at or
// below the critical level.
func (w SiteDiskWarnings) Validate() error {
	for _, v := range []int{w.Warning, w.Critical, w.Mail} {
		if v < 1 || v > 100 {
			return errors.New("site disk warnings: percent must be between 1 and 100")
		}
	}

	if w.Warning > w.Critical {
		return errors.New("site disk warnings: warning must not be above critical")
	}

	return nil
}

// Level is the status of a use of pct percent: DoctorOK when the
// warnings are off.
func (w SiteDiskWarnings) Level(pct uint64) string {
	switch {
	case !w.Enabled:
		return DoctorOK
	case pct >= uint64(max(w.Critical, 0)):
		return DoctorFail
	case pct >= uint64(max(w.Warning, 0)):
		return DoctorWarn
	}

	return DoctorOK
}

// Mails reports whether a use of pct percent is worth an email.
func (w SiteDiskWarnings) Mails(pct int) bool {
	return w.Enabled && pct >= w.Mail
}

// DoctorReport lists the checks in a fixed order: the system first, then
// the sites sorted by name.
type DoctorReport struct {
	Checks []DoctorCheck `json:"checks"`
}

// Worst returns the worst status in the report, DoctorOK for an empty one.
func (r DoctorReport) Worst() string {
	worst := DoctorOK

	for _, c := range r.Checks {
		switch c.Status {
		case DoctorFail:
			return DoctorFail
		case DoctorWarn:
			worst = DoctorWarn
		}
	}

	return worst
}

// Doctor runs the read-only health checks of the server. It changes
// nothing.
var Doctor = agentrpc.Op[DoctorRequest, DoctorReport]{Name: "doctor.run"}
