// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/resticctl"
	"github.com/maki-it/hostashi/internal/statefile"
)

// SiteRun is one backup of a site on demand (ADR-0008 addendum 1).
type SiteRun = agentapi.BackupSiteRun

// Errors of backups of one site.
var (
	// ErrSiteExcluded refuses a backup of a site left out of the backups
	// (ADR-0084).
	ErrSiteExcluded = errors.New("backup: the site is left out of the backups")
	// ErrSiteRunBusy means a backup of a site on demand is queued or
	// running; one runs at a time on the server.
	ErrSiteRunBusy = errors.New("backup: a backup of a site is in progress")
	// ErrSiteRunNotFound means no such backup of a site.
	ErrSiteRunNotFound = errors.New("backup: no such backup of a site")
)

// TooSoonError refuses a backup of a site on demand before Next.
type TooSoonError struct{ Next time.Time }

func (e *TooSoonError) Error() string {
	return "backup: the site was backed up on demand less than the allowed time ago; next possible at " + e.Next.UTC().Format(time.RFC3339)
}

// keepSiteRuns is how many records of backups of sites the agent keeps.
const keepSiteRuns = 200

var siteRunFileRe = regexp.MustCompile(`^site-run-([0-9a-f]{16})\.json$`)

func siteRunFile(id string) string { return "site-run-" + id + ".json" }

// StartSiteRun checks that a backup of the site can start, records it and
// starts its unit. It refuses while a run or another backup of a site is
// in progress, for an excluded site, and while an earlier backup of the
// site on demand started less than notWithin ago.
func (a *Agent) StartSiteRun(ctx context.Context, req agentapi.BackupSiteRunRequest) (SiteRun, error) {
	if err := req.Validate(); err != nil {
		return SiteRun{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	info, err := a.info()
	if err != nil {
		return SiteRun{}, err
	}

	if !info.Ready {
		return SiteRun{}, ErrNotReady
	}

	if _, err := a.siteHome(req.Site); err != nil {
		if errors.Is(err, ErrSnapshotNotFound) {
			return SiteRun{}, ErrSiteNotFound
		}

		return SiteRun{}, err
	}

	for _, x := range info.Excluded {
		if x.Site == req.Site {
			return SiteRun{}, ErrSiteExcluded
		}
	}

	if Running(a.statusDir()) {
		return SiteRun{}, ErrRunning
	}

	all, err := a.siteRuns()
	if err != nil {
		return SiteRun{}, err
	}

	now := time.Now().UTC()

	for _, r := range all {
		// A queued job whose unit never started is stale after a minute.
		if r.State == agentapi.RestoreRunning || (r.State == agentapi.RestoreQueued && now.Sub(r.Created) < time.Minute) {
			return SiteRun{}, ErrSiteRunBusy
		}
	}

	if req.NotWithin > 0 {
		for _, r := range all {
			if r.Site == req.Site && r.State != agentapi.RestoreFailed && now.Sub(r.Created) < req.NotWithin {
				return SiteRun{}, &TooSoonError{Next: r.Created.Add(req.NotWithin)}
			}
		}
	}

	a.pruneSiteRuns(all)

	id := make([]byte, 8)
	_, _ = rand.Read(id)

	r := SiteRun{ID: hex.EncodeToString(id), Site: req.Site, State: agentapi.RestoreQueued, Created: now, Items: []ItemResult{}}

	if err := writeJSON(a.statusDir(), siteRunFile(r.ID), r); err != nil {
		return SiteRun{}, err
	}

	if err := a.Units.StartSiteRun(ctx, r.ID); err != nil {
		r.State, r.Error, r.Finished = agentapi.RestoreFailed, "the job could not be started", time.Now().UTC()
		_ = writeJSON(a.statusDir(), siteRunFile(r.ID), r)

		return SiteRun{}, err
	}

	return r, nil
}

// GetSiteRun returns one backup of a site.
func (a *Agent) GetSiteRun(id string) (SiteRun, error) {
	if err := (agentapi.BackupSiteRunGetRequest{ID: id}).Validate(); err != nil {
		return SiteRun{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return readSiteRun(a.statusDir(), id)
}

// siteRuns reads every record, newest first.
func (a *Agent) siteRuns() ([]SiteRun, error) {
	entries, err := os.ReadDir(a.statusDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("backup: status directory: %w", err)
	}

	var out []SiteRun

	for _, e := range entries {
		m := siteRunFileRe.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}

		r, err := readSiteRun(a.statusDir(), m[1])
		if err != nil {
			return nil, err
		}

		out = append(out, r)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })

	return out, nil
}

// pruneSiteRuns removes the records beyond keepSiteRuns.
func (a *Agent) pruneSiteRuns(all []SiteRun) {
	for i, r := range all {
		if i >= keepSiteRuns-1 {
			_ = os.Remove(filepath.Join(a.statusDir(), siteRunFile(r.ID)))
		}
	}
}

func readSiteRun(dir, id string) (SiteRun, error) {
	raw, err := statefile.Read(dir, siteRunFile(id), owner(), maxFileSize)

	switch {
	case errors.Is(err, os.ErrNotExist):
		return SiteRun{}, ErrSiteRunNotFound
	case err != nil:
		return SiteRun{}, err
	}

	var r SiteRun
	if err := decodeStrict(raw, &r); err != nil || r.ID != id {
		return SiteRun{}, fmt.Errorf("backup: record of site backup %s is damaged", id)
	}

	return r, nil
}

// SiteRunOnce is hostashi backup site-run ID: one backup of a site as
// root, started by the agent in hostashi-backup-site@ID.service. It takes
// the lock of the scheduled run, so the two never overlap, and writes the
// outcome to the record whatever happens after the lock.
func SiteRunOnce(ctx context.Context, cfg RunConfig, id string) error {
	if os.Geteuid() != 0 {
		return errors.New("backup: must run as root")
	}

	if !resticctl.ValidRestoreID(id) {
		return fmt.Errorf("%w: job id", ErrInvalid)
	}

	cfg = cfg.withDefaults()

	if err := statefile.CheckDir(cfg.StatusDir, 0); err != nil {
		return fmt.Errorf("status directory: %w", err)
	}

	r, err := readSiteRun(cfg.StatusDir, id)
	if err != nil {
		return err
	}

	if r.State != agentapi.RestoreQueued {
		return fmt.Errorf("backup: site backup %s is %s, not queued", id, r.State)
	}

	unlock, err := lock(filepath.Join(cfg.StatusDir, runLock))
	if err != nil {
		r.State, r.Finished = agentapi.RestoreFailed, time.Now().UTC()
		r.Error = "a backup run was in progress"

		if werr := writeJSON(cfg.StatusDir, siteRunFile(id), r); werr != nil {
			return werr
		}

		return err
	}
	defer unlock()

	r.State, r.Started = agentapi.RestoreRunning, time.Now().UTC()
	if err := writeJSON(cfg.StatusDir, siteRunFile(id), r); err != nil {
		return err
	}

	items, snaps, err := siteRun(ctx, cfg, r.Site)

	r.Items, r.Finished, r.State = items, time.Now().UTC(), agentapi.RestoreDone
	if r.Items == nil {
		r.Items = []ItemResult{}
	}

	failed := err != nil

	for _, it := range items {
		if it.Error != "" {
			failed = true
		}
	}

	if err != nil {
		r.Error = err.Error()
	}

	if failed {
		r.State = agentapi.RestoreFailed
		cfg.Log.ErrorContext(ctx, "site backup failed", "id", id, "site", r.Site, "err", r.Error)
	}

	if snaps != nil {
		if err := WriteSnapshots(cfg.StatusDir, snaps); err != nil {
			cfg.Log.ErrorContext(ctx, "write snapshot list", "err", err)
		}
	}

	if len(items) > 0 {
		if err := mergeSiteItems(cfg.StatusDir, r.Site, items, r.Finished); err != nil {
			cfg.Log.ErrorContext(ctx, "status of the last run", "err", err)
		}
	}

	if werr := writeJSON(cfg.StatusDir, siteRunFile(id), r); werr != nil {
		return fmt.Errorf("write site backup record: %w", werr)
	}

	if failed {
		return ErrFailed
	}

	return nil
}

// siteRun saves the items of one site and lists the repository's
// snapshots afterwards. It does no retention and no maintenance: the next
// scheduled run does.
func siteRun(ctx context.Context, cfg RunConfig, name string) ([]ItemResult, []SnapshotEntry, error) {
	settings, err := ReadSettings(cfg.ConfigDir, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("settings: %w", err)
	}

	if settings.Target == nil {
		return nil, nil, errors.New("no backup target is set up")
	}

	all, err := Sites(cfg.StateDir, 0)
	if err != nil {
		return nil, nil, err
	}

	var sites []Site

	for _, s := range all {
		if s.Name == name {
			sites = append(sites, s)
		}
	}

	if len(sites) == 0 {
		return nil, nil, fmt.Errorf("site %s no longer exists", name)
	}

	// The site may have been excluded since the job was queued.
	x, err := ReadExclusions(cfg.ConfigDir, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("excluded sites: %w", err)
	}

	if kept, _ := Skip(sites, x); len(kept) == 0 {
		return nil, nil, ErrSiteExcluded
	}

	var warning error

	if sites, err = external(cfg, sites); err != nil {
		cfg.Log.ErrorContext(ctx, "external databases", "err", err)

		warning = err
	}

	repo, err := NewRepo(settings, cfg.ConfigDir, cfg.CacheDir, cfg.Host)
	if err != nil {
		return nil, nil, err
	}

	repo.Log = cfg.Log

	if err := repo.Unlock(ctx); err != nil {
		return nil, nil, fmt.Errorf("open repository: %w", err)
	}

	r := &Runner{Repo: repo, Settings: settings, Log: cfg.Log}

	items := r.items(ctx, Plan(sites, nil), os.Lstat, cfg.Log)

	var entries []SnapshotEntry

	if snaps, err := repo.Snapshots(ctx, nil); err != nil {
		cfg.Log.ErrorContext(ctx, "list snapshots", "err", err)
	} else {
		entries = entriesOf(snaps)
	}

	return items, entries, warning
}

// entriesOf is entries; a name of its own keeps this file apart from the
// run's internals.
func entriesOf(snaps []resticctl.Snapshot) []SnapshotEntry { return entries(snaps) }

// mergeSiteItems puts a site's results from a backup on demand into the
// status of the last run, in place of that run's results for the site, so
// every view of the site shows its newest backup. The run's own times stay.
func mergeSiteItems(dir, site string, items []ItemResult, at time.Time) error {
	st, err := ReadStatus(dir, owner())
	if err != nil {
		return err
	}

	if st.Finished.IsZero() {
		// No run finished yet: nothing to merge into. The snapshot list
		// already holds the new snapshots.
		return nil
	}

	kept := st.Items[:0:0]

	for _, it := range st.Items {
		if it.Site != site {
			kept = append(kept, it)
		}
	}

	for _, it := range items {
		it.At = at
		kept = append(kept, it)
	}

	st.Items = kept

	// OK means what it means after a run: no run-level error and every
	// item saved.
	st.OK = st.Error == ""
	for _, it := range st.Items {
		if it.Error != "" {
			st.OK = false
		}
	}

	return WriteStatus(dir, st)
}
