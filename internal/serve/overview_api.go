// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/openapi"
	"github.com/maki-it/hostashi/internal/servermon"
	"github.com/maki-it/hostashi/internal/store"
)

// OverviewSources are what the overview of the sites reads. Sites is
// required; every other source may be nil or fail, and its part of the
// answer is then left out, so one slow or broken part does not empty the
// page.
type OverviewSources struct {
	Sites func(ctx context.Context) ([]store.Site, error)
	// DiskLimits are the disk limits by site id, 0 for none.
	DiskLimits func(ctx context.Context) (map[int64]int64, error)
	// Deploys are the newest deploy runs by site id (ADR-0062).
	Deploys func(ctx context.Context) (map[int64]store.SiteDeploy, error)
	// Traffic are the sites' totals over the last 24 hours (ADR-0063).
	Traffic func(ctx context.Context) ([]store.SiteTotal, error)
	// Disk are the agent's last disk measurements of the homes.
	Disk func(ctx context.Context) ([]agentapi.SiteStats, error)
	// BackupStatus is the last backup run; BackupInfo names the excluded
	// sites (ADR-0084).
	BackupStatus func(ctx context.Context) (agentapi.BackupStatus, error)
	BackupInfo   func(ctx context.Context) (agentapi.BackupInfo, error)
	// SiteDisk are the site disk warnings (ADR-0098); nil: the defaults.
	SiteDisk func(ctx context.Context) (agentapi.SiteDiskWarnings, error)
}

// overviewTimeout bounds the agent calls of the overview: the page shows
// what came back in time.
const overviewTimeout = 5 * time.Second

type siteBackupSummaryJSON struct {
	At time.Time `json:"at"`
	OK bool      `json:"ok"`
}

type siteDeploySummaryJSON struct {
	Number int64     `json:"number"`
	State  string    `json:"state"`
	At     time.Time `json:"at"`
}

type siteSummaryJSON struct {
	Site           string                 `json:"site"`
	DiskUsedBytes  *uint64                `json:"diskUsedBytes,omitempty"`
	DiskLimitBytes int64                  `json:"diskLimitBytes"`
	Requests       float64                `json:"requests"`
	OutBytes       float64                `json:"outBytes"`
	Backup         *siteBackupSummaryJSON `json:"backup,omitempty"`
	BackupExcluded bool                   `json:"backupExcluded"`
	Deploy         *siteDeploySummaryJSON `json:"deploy,omitempty"`
}

type sitesSummaryJSON struct {
	Sites []siteSummaryJSON `json:"sites"`
	// DiskWarnings say from which share of its limit a site's disk is a
	// warning or critical (ADR-0098); enabled false: never.
	DiskWarnings diskWarningsJSON `json:"diskWarnings"`
}

type diskWarningsJSON struct {
	Enabled  bool `json:"enabled"`
	Warning  int  `json:"warning"`
	Critical int  `json:"critical"`
}

// registerOverview adds the overview of the visible sites. It answers
// only for the sites the account may see, like the list of sites, and
// carries nothing of the server: no backup target or error text, no other
// site (ADR-0035, ADR-0088).
func registerOverview(mux *routeMux, a authn, src OverviewSources, log *slog.Logger) {
	mux.Op("GET /api/v1/overview/sites", openapi.Operation{
		ID: "getSitesOverview", Tag: "sites",
		Summary: "Disk, traffic of the last 24 hours, last backup and last deploy of the visible sites",
		Out:     sitesSummaryJSON{},
	}, a.allow("overview.sites:read", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		sites, err := src.Sites(r.Context())
		if err != nil {
			log.ErrorContext(r.Context(), "overview: list sites", "err", err)
			writeError(w, http.StatusInternalServerError, "internal", "internal error")

			return
		}

		sees, err := a.siteFilter(r, p)
		if err != nil {
			a.fail(w, err, "overview of sites")

			return
		}

		visible := make([]store.Site, 0, len(sites))

		for _, s := range sites {
			if s.State == "deleting" || (sees != nil && !sees(s.Name)) {
				continue
			}

			visible = append(visible, s)
		}

		sd := agentapi.DefaultSiteDiskWarnings()

		if src.SiteDisk != nil {
			if v, err := src.SiteDisk(r.Context()); err != nil {
				log.WarnContext(r.Context(), "overview: site disk warnings", "err", err)
			} else {
				sd = v
			}
		}

		out := sitesSummaryJSON{
			Sites:        make([]siteSummaryJSON, 0, len(visible)),
			DiskWarnings: diskWarningsJSON{Enabled: sd.Enabled, Warning: sd.Warning, Critical: sd.Critical},
		}
		if len(visible) == 0 {
			writeJSON(w, http.StatusOK, out)

			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), overviewTimeout)
		defer cancel()

		part := overviewParts(ctx, src, log)

		for _, s := range visible {
			row := siteSummaryJSON{Site: s.Name, DiskLimitBytes: part.limits[s.ID]}

			if d, ok := part.disk[s.Name]; ok && !d.DiskMeasuredAt.IsZero() {
				used := d.DiskUsedBytes
				row.DiskUsedBytes = &used
			}

			if t, ok := part.traffic[s.Name]; ok {
				row.Requests, row.OutBytes = t.HTTPRequests, t.HTTPOutBytes
			}

			row.BackupExcluded = part.excluded[s.Name]
			if b, ok := part.backups[s.Name]; ok && !row.BackupExcluded {
				row.Backup = &b
			}

			if d, ok := part.deploys[s.ID]; ok {
				at := d.Finished
				if at.IsZero() {
					at = d.Created
				}

				row.Deploy = &siteDeploySummaryJSON{Number: d.Number, State: d.State, At: at}
			}

			out.Sites = append(out.Sites, row)
		}

		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusOK, out)
	}))
}

type overviewData struct {
	limits   map[int64]int64
	deploys  map[int64]store.SiteDeploy
	traffic  map[string]store.SiteTotal
	disk     map[string]agentapi.SiteStats
	backups  map[string]siteBackupSummaryJSON
	excluded map[string]bool
}

// overviewParts reads every source; a source that fails is logged and
// left empty.
func overviewParts(ctx context.Context, src OverviewSources, log *slog.Logger) overviewData {
	d := overviewData{
		limits: map[int64]int64{}, deploys: map[int64]store.SiteDeploy{}, traffic: map[string]store.SiteTotal{},
		disk: map[string]agentapi.SiteStats{}, backups: map[string]siteBackupSummaryJSON{}, excluded: map[string]bool{},
	}

	warn := func(what string, err error) {
		log.WarnContext(ctx, "overview: "+what, "err", err)
	}

	if src.DiskLimits != nil {
		if m, err := src.DiskLimits(ctx); err != nil {
			warn("disk limits", err)
		} else {
			d.limits = m
		}
	}

	if src.Deploys != nil {
		if m, err := src.Deploys(ctx); err != nil {
			warn("deploys", err)
		} else {
			d.deploys = m
		}
	}

	if src.Traffic != nil {
		if list, err := src.Traffic(ctx); err != nil {
			warn("traffic", err)
		} else {
			for _, t := range list {
				d.traffic[t.Site] = t
			}
		}
	}

	if src.Disk != nil {
		if list, err := src.Disk(ctx); err != nil {
			warn("disk use", err)
		} else {
			for _, s := range list {
				d.disk[s.Name] = s
			}
		}
	}

	if src.BackupInfo != nil {
		if info, err := src.BackupInfo(ctx); err != nil {
			warn("backup settings", err)
		} else {
			for _, x := range info.Excluded {
				d.excluded[x.Site] = true
			}
		}
	}

	if src.BackupStatus != nil {
		if st, err := src.BackupStatus(ctx); err != nil {
			warn("backup status", err)
		} else {
			d.backups = backupsBySite(st)
		}
	}

	return d
}

// backupsBySite turns the last finished run into a result per site: OK
// when every item of the site (files and databases) went through. The
// error text stays out: it can name the backup target.
func backupsBySite(st agentapi.BackupStatus) map[string]siteBackupSummaryJSON {
	out := map[string]siteBackupSummaryJSON{}
	if st.Finished.IsZero() {
		return out
	}

	for _, it := range st.Items {
		if it.Site == "" {
			continue
		}

		b, seen := out[it.Site]
		if !seen {
			b = siteBackupSummaryJSON{At: st.Finished, OK: true}
		}

		// A backup of the site on demand saved it after the run
		// (ADR-0008 addendum 1).
		if it.At.After(b.At) {
			b.At = it.At
		}

		if it.Error != "" {
			b.OK = false
		}

		out[it.Site] = b
	}

	return out
}

// overviewTraffic reads the sites' totals of the last 24 hours.
func overviewTraffic(u SiteUsage) func(ctx context.Context) ([]store.SiteTotal, error) {
	return func(ctx context.Context) ([]store.SiteTotal, error) {
		return u.SiteRanking(ctx, servermon.Range24h, servermon.SortTraffic)
	}
}

// overviewSources takes the overview's sources from what the panel has.
func overviewSources(deps Deps) OverviewSources {
	src := OverviewSources{
		Sites:      deps.Sites.List,
		DiskLimits: deps.Sites.DiskLimits,
		Deploys:    deps.Sites.LatestDeploys,
		Disk:       deps.SiteDisk,
		SiteDisk:   deps.Sites.SiteDiskWarnings,
	}

	if deps.Usage != nil {
		src.Traffic = overviewTraffic(deps.Usage)
	}

	if deps.Backups != nil {
		src.BackupStatus = deps.Backups.Status
		src.BackupInfo = deps.Backups.Get
	}

	return src
}
