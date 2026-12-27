// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/authz"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/store"
)

// scanEngineJSON is ClamAV on the server (ADR-0064).
type scanEngineJSON struct {
	// State is "off", "installing", "removing", "on" or "failed".
	State string `json:"state"`
	// Version is the installed ClamAV package, "" while off.
	Version string `json:"version"`
	// Signatures is when the newest signature file was written, RFC 3339;
	// "" before freshclam's first download.
	Signatures string `json:"signatures"`
	// Error is the end of the install log when State or Realtime is
	// "failed".
	Error string `json:"error"`
	// Realtime is the real-time mode (clamd and clamonacc), with the words
	// of State; "off" while ClamAV is off.
	Realtime string `json:"realtime"`
	// RealtimeActive reports whether clamonacc watches the sites now.
	RealtimeActive bool `json:"realtimeActive"`
	// MemTotal is the server's RAM in bytes, 0 if unknown. A scan needs
	// about 1.5 GB while it runs, the real-time mode about as much all
	// the time.
	MemTotal uint64 `json:"memTotal"`
}

type scanEngineRequest struct {
	// On installs ClamAV (true) or removes it (false), with the real-time
	// mode.
	On *bool `json:"on,omitempty"`
	// Realtime switches the real-time mode; ClamAV must be on. Give either
	// on or realtime.
	Realtime *bool `json:"realtime,omitempty"`
}

// scanRunJSON is one malware scan of a site.
type scanRunJSON struct {
	ID int64 `json:"id"`
	// Source is "panel", "api", "schedule" or "realtime".
	Source string `json:"source"`
	// State is "queued", "running", "succeeded" or "failed".
	State string `json:"state"`
	// Error says why a scan failed, or (succeeded) that some files could
	// not be scanned.
	Error string `json:"error"`
	// Found counts the flagged files, NewFound those not reported before.
	Found    int `json:"found"`
	NewFound int `json:"newFound"`
	// Dropped counts log lines the server did not accept as findings.
	Dropped    int    `json:"dropped"`
	CreatedAt  string `json:"createdAt"`
	StartedAt  string `json:"startedAt"`
	FinishedAt string `json:"finishedAt"`
	// Paths are the files and folders a scan of a selection covered,
	// relative to the site's home; empty for the whole site.
	Paths []string `json:"paths"`
	// WordPress is what the scan compared with the files WordPress.org
	// published; missing when the site has no WordPress, and for a scan of
	// a selection.
	WordPress *scanCompareJSON `json:"wordpress,omitempty"`
	// Progress is set while the scan runs.
	Progress *scanProgressJSON `json:"progress,omitempty"`
}

// scanCompareJSON is the comparison of WordPress and its plugins with the
// originals (ADR-0103).
type scanCompareJSON struct {
	// Only is true when ClamAV was off, so that the scan looked at nothing
	// else.
	Only bool `json:"only"`
	// Skipped counts files that could not be read.
	Skipped int               `json:"skipped"`
	Items   []scanCompareItem `json:"items"`
}

// scanCompareItem is WordPress itself or one plugin.
type scanCompareItem struct {
	// Plugin is the plugin's folder name, "" for WordPress itself.
	Plugin  string `json:"plugin"`
	Version string `json:"version"`
	// State is "compared" when every file was compared. Otherwise it says
	// why not: "unknown" (WordPress.org does not have this plugin or
	// version), "elsewhere" (the plugin is updated from somewhere else),
	// "noversion" (its files name no version), "differs" (another plugin
	// with the same name), "changed" (updated during the scan),
	// "unreachable" (WordPress.org did not answer) or "failed" (the scan
	// did not finish).
	State string `json:"state"`
}

// scanProgressJSON is how far a running scan is: Scanned of Total files.
// Total is 0 while the server still lists the files, or when a site has
// too many to list.
type scanProgressJSON struct {
	Scanned int64 `json:"scanned"`
	Total   int64 `json:"total"`
}

// scanStartRequest narrows a scan to files and folders; without a body,
// or with no paths, the whole site is scanned.
type scanStartRequest struct {
	// Paths are relative to the site's home, at most 100.
	Paths []string `json:"paths,omitempty"`
}

// scanFindingJSON is one flagged file.
type scanFindingJSON struct {
	ID int64 `json:"id"`
	// Path is relative to the site's home.
	Path string `json:"path"`
	// Signature is ClamAV's, or one of Hostashi's own: a name that starts
	// with "Hostashi.".
	Signature string `json:"signature"`
	SHA256    string `json:"sha256"`
	Size      int64  `json:"size"`
	// State is "open", "ignored", "quarantined", "gone" or "restored".
	State     string `json:"state"`
	FirstSeen string `json:"firstSeen"`
	LastSeen  string `json:"lastSeen"`
	DecidedAt string `json:"decidedAt"`
	// Original is true when the original from WordPress.org took the place
	// of a changed file, which is now in the quarantine.
	Original bool `json:"original"`
}

// siteScanJSON is the malware scan of one site.
type siteScanJSON struct {
	// Engine is the state of ClamAV on the server ("off", "on", ...).
	Engine string `json:"engine"`
	// Schedule is "off", "daily" or "weekly".
	Schedule string `json:"schedule"`
	// NextScheduled is the next scheduled scan, RFC 3339; "" when off.
	NextScheduled string `json:"nextScheduled"`
	// WaitingForOther is true while the site's queued run waits for the
	// scan of another site; a queued run without it is about to start.
	WaitingForOther bool `json:"waitingForOther"`
	// WordPress is true when the site has a WordPress. A scan compares it
	// with the originals, also while ClamAV is off.
	WordPress bool              `json:"wordpress"`
	Runs      []scanRunJSON     `json:"runs"`
	Findings  []scanFindingJSON `json:"findings"`
}

type scanScheduleRequest struct {
	Schedule string `json:"schedule"`
}

func toScanEngineJSON(s agentapi.ScanEngineStatus) scanEngineJSON {
	rt := s.Realtime
	if rt == "" {
		rt = agentapi.ScanEngineOff
	}

	return scanEngineJSON{State: s.State, Version: s.Version, Signatures: s.Signatures, Error: s.Error, Realtime: rt, RealtimeActive: s.RealtimeActive, MemTotal: s.MemTotal}
}

func toScanRunJSON(r store.ScanRun) scanRunJSON {
	out := scanRunJSON{
		ID: r.ID, Source: r.Source, State: r.State, Error: r.Error, Found: r.Found, NewFound: r.NewFound, Dropped: r.Dropped,
		CreatedAt: rfc3339(r.Created), StartedAt: rfc3339(r.Started), FinishedAt: rfc3339(r.Finished),
		Paths: append([]string{}, r.Paths...),
	}

	if c := r.Compare; c != nil && c.Dir != "" {
		out.WordPress = &scanCompareJSON{Only: c.Only, Skipped: c.Skipped, Items: make([]scanCompareItem, 0, len(c.Items))}

		for _, it := range c.Items {
			out.WordPress.Items = append(out.WordPress.Items, scanCompareItem{Plugin: it.Slug, Version: it.Version, State: it.State})
		}
	}

	return out
}

func toScanFindingJSON(f store.ScanFinding) scanFindingJSON {
	return scanFindingJSON{
		ID: f.ID, Path: f.Path, Signature: f.Signature, SHA256: f.SHA256, Size: f.Size, State: f.State,
		FirstSeen: rfc3339(f.FirstSeen), LastSeen: rfc3339(f.LastSeen), DecidedAt: rfc3339(f.DecidedAt), Original: f.Original != "",
	}
}

func scanSource(p auth.Principal) string {
	if p.TokenID != 0 {
		return store.ScanSourceAPI
	}

	return store.ScanSourcePanel
}

// scanFail answers the errors of the malware scan routes.
func scanFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	switch {
	case errors.Is(err, hosting.ErrNoScans):
		writeError(w, http.StatusConflict, "scan_unavailable", "the malware scan is not available on this panel")
	case errors.Is(err, hosting.ErrScanEngineOff):
		writeError(w, http.StatusConflict, "scan_off", "switch the malware scan on first")
	case errors.Is(err, hosting.ErrScanEngineBusy):
		writeError(w, http.StatusConflict, "scan_engine_busy", "ClamAV is being installed or removed; wait until that ends")
	case errors.Is(err, hosting.ErrScanBusy):
		writeError(w, http.StatusConflict, "scan_running", "a scan of this site is queued or running")
	case errors.Is(err, hosting.ErrFindingNotFound):
		writeError(w, http.StatusNotFound, "finding_not_found", "no such finding")
	case errors.Is(err, hosting.ErrFindingState):
		writeError(w, http.StatusConflict, "finding_state", "the finding is not in a state for this")
	case errors.Is(err, hosting.ErrNotModified):
		writeError(w, http.StatusConflict, "finding_not_modified", "only a changed file of WordPress or a plugin has an original")
	case errors.Is(err, hosting.ErrNoOriginal):
		writeError(w, http.StatusConflict, "no_original", "WordPress.org has no original of this file for the installed version")
	case errors.Is(err, hosting.ErrOriginalSize):
		writeError(w, http.StatusConflict, "original_too_large", "the original of this file is too large; reinstall the plugin or WordPress instead")
	case errors.Is(err, hosting.ErrWordPressOrg):
		writeError(w, http.StatusBadGateway, "wordpress_org_unreachable", "WordPress.org could not be reached; try again later")
	case errors.Is(err, hosting.ErrScanSchedule):
		writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "schedule must be off, daily or weekly")
	default:
		siteFail(log, w, err, what)
	}
}

func findingID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "finding_not_found", "no such finding")

		return 0, false
	}

	return id, true
}

// originalTimeout stays below nginx's proxy_read_timeout for the panel
// (60 s). WordPress itself is a download of about 35 MB.
const originalTimeout = 50 * time.Second

// registerScans adds the routes of the malware scan (ADR-0064).
func registerScans(mux *routeMux, a authn, svc *hosting.Service, log *slog.Logger) {
	mux.Op("GET /api/v1/malware-scan", openapi.Operation{
		ID: "getMalwareScan", Tag: "malware", Summary: "ClamAV on the server: installed or not, its version and how fresh its signatures are", Out: scanEngineJSON{},
	}, a.allow("malware.engine:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		st, err := svc.ScanEngine(r.Context())
		if err != nil {
			scanFail(log, w, err, "scan engine")

			return
		}

		writeJSON(w, http.StatusOK, toScanEngineJSON(st))
	}))

	mux.Op("PUT /api/v1/malware-scan", openapi.Operation{
		ID: "setMalwareScan", Tag: "malware", Summary: "Install or remove ClamAV for the malware scan, or switch its real-time mode; the result follows in getMalwareScan",
		In: scanEngineRequest{}, Out: scanEngineJSON{}, Status: http.StatusAccepted,
	}, a.allow("malware.engine:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in scanEngineRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if (in.On == nil) == (in.Realtime == nil) {
			writeError(w, http.StatusUnprocessableEntity, "invalid_argument", "give either on or realtime")

			return
		}

		var (
			st  agentapi.ScanEngineStatus
			err error
		)

		if in.Realtime != nil {
			st, err = svc.SetScanRealtime(r.Context(), p.User.ID, *in.Realtime)
		} else {
			st, err = svc.SetScanEngine(r.Context(), p.User.ID, *in.On)
		}

		if err != nil {
			scanFail(log, w, err, "set scan engine")

			return
		}

		writeJSON(w, http.StatusAccepted, toScanEngineJSON(st))
	}))

	mux.Op("GET /api/v1/sites/{name}/malware-scan", openapi.Operation{
		ID: "getSiteMalwareScan", Tag: "malware", Summary: "The malware scan of a site: schedule, newest runs and flagged files", Out: siteScanJSON{},
	}, a.allow("sites.malware:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		v, err := svc.SiteScan(r.Context(), r.PathValue("name"))
		if err != nil {
			scanFail(log, w, err, "site scan")

			return
		}

		out := siteScanJSON{
			Engine: agentapi.ScanEngineOff, Schedule: v.Schedule, NextScheduled: rfc3339(v.NextScheduled), WaitingForOther: v.WaitingForOther,
			WordPress: v.WordPress,
			Runs:      make([]scanRunJSON, 0, len(v.Runs)), Findings: make([]scanFindingJSON, 0, len(v.Findings)),
		}

		if eng, err := svc.ScanEngine(r.Context()); err == nil {
			out.Engine = eng.State
		}

		for _, run := range v.Runs {
			j := toScanRunJSON(run)
			if p, ok := v.Progress[run.ID]; ok {
				j.Progress = &scanProgressJSON{Scanned: p.Scanned, Total: p.Total}
			}

			out.Runs = append(out.Runs, j)
		}

		for _, f := range v.Findings {
			out.Findings = append(out.Findings, toScanFindingJSON(f))
		}

		writeJSON(w, http.StatusOK, out)
	}))

	mux.Op("PUT /api/v1/sites/{name}/malware-scan", openapi.Operation{
		ID: "setSiteMalwareSchedule", Tag: "malware", Summary: "Scan a site daily, weekly or only on request", In: scanScheduleRequest{},
		Status: http.StatusNoContent,
	}, a.allow("sites.malware:manage", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in scanScheduleRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		if err := svc.SetScanSchedule(r.Context(), p.User.ID, r.PathValue("name"), in.Schedule); err != nil {
			scanFail(log, w, err, "set scan schedule")

			return
		}

		w.WriteHeader(http.StatusNoContent)
	}))

	mux.Op("POST /api/v1/sites/{name}/malware-scans", openapi.Operation{
		ID: "startSiteMalwareScan", Tag: "malware", Summary: "Scan a site, or some of its files and folders, now; it waits while another site is scanned",
		In: scanStartRequest{}, Out: scanRunJSON{}, Status: http.StatusAccepted,
	}, a.allow("sites.malware:scan", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in scanStartRequest
		if r.ContentLength != 0 && !decodeJSON(w, r, &in) {
			return
		}

		run, err := svc.StartScan(r.Context(), p.User.ID, r.PathValue("name"), scanSource(p), in.Paths)
		if err != nil {
			scanFail(log, w, err, "start scan")

			return
		}

		writeJSON(w, http.StatusAccepted, toScanRunJSON(run))
	}))

	finding := func(path, id, summary string, action authz.Action, do func(r *http.Request, p auth.Principal, name string, id int64) (store.ScanFinding, error)) {
		mux.Op("POST /api/v1/sites/{name}/malware-findings/{id}/"+path, openapi.Operation{
			ID: id, Tag: "malware", Summary: summary, Out: scanFindingJSON{},
		}, a.allow(action, func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
			fid, ok := findingID(w, r)
			if !ok {
				return
			}

			if path == "original" {
				_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(originalTimeout + 5*time.Second))
			}

			f, err := do(r, p, r.PathValue("name"), fid)
			if err != nil {
				scanFail(log, w, err, path+" finding")

				return
			}

			writeJSON(w, http.StatusOK, toScanFindingJSON(f))
		}))
	}

	finding("quarantine", "quarantineSiteMalwareFinding", "Move a flagged file into the quarantine, only if it is unchanged since the scan", "sites.malware:scan",
		func(r *http.Request, p auth.Principal, name string, id int64) (store.ScanFinding, error) {
			return svc.QuarantineFinding(r.Context(), p.User.ID, name, id)
		})
	finding("original", "replaceSiteMalwareFinding", "Put the original from WordPress.org in place of a changed file of WordPress or a plugin; the changed file moves into the quarantine", "sites.malware:scan",
		func(r *http.Request, p auth.Principal, name string, id int64) (store.ScanFinding, error) {
			// The first file of a version downloads its archive.
			ctx, cancel := context.WithTimeout(r.Context(), originalTimeout)
			defer cancel()

			return svc.OriginalFinding(ctx, p.User.ID, name, id)
		})
	finding("restore", "restoreSiteMalwareFinding", "Put a quarantined file back where it was", "sites.malware:manage",
		func(r *http.Request, p auth.Principal, name string, id int64) (store.ScanFinding, error) {
			return svc.RestoreFinding(r.Context(), p.User.ID, name, id)
		})
	finding("ignore", "ignoreSiteMalwareFinding", "Mark a flagged file as a false positive: the same content with the same signature is not reported again", "sites.malware:manage",
		func(r *http.Request, p auth.Principal, name string, id int64) (store.ScanFinding, error) {
			return svc.IgnoreFinding(r.Context(), p.User.ID, name, id, true)
		})
	finding("reopen", "reopenSiteMalwareFinding", "Report an ignored file again", "sites.malware:manage",
		func(r *http.Request, p auth.Principal, name string, id int64) (store.ScanFinding, error) {
			return svc.IgnoreFinding(r.Context(), p.User.ID, name, id, false)
		})
}
