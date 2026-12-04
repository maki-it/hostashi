// SPDX-License-Identifier: AGPL-3.0-or-later

package backup

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/dbserver"
	"github.com/maki-it/hostashi/internal/php"
	"github.com/maki-it/hostashi/internal/resticctl"
)

// Kinds of backup items; each is a restic tag kind:<kind>.
const (
	KindFiles = "files"
	KindDB    = "db"
	KindPanel = "panel"
)

// Item is one snapshot of a run.
type Item struct {
	Kind     string
	Site     string   // files and db
	Database string   // db
	Paths    []string // files and panel
	// Excludes are paths below Paths that the snapshot leaves out (files).
	Excludes []string

	// Remote is the server of a database on an external server
	// (ADR-0041); nil for the local server.
	Remote *dbserver.Config
	// Err fails the item without running it, for an external database
	// whose server could not be opened.
	Err error
}

// Tags are the restic tags of the item. Together with the host they form
// the group that the retention policy keeps.
func (i Item) Tags() []string {
	switch i.Kind {
	case KindFiles:
		return []string{"site:" + i.Site, "kind:files"}
	case KindDB:
		return []string{"site:" + i.Site, "kind:db", "db:" + i.Database}
	default:
		return []string{"kind:panel"}
	}
}

// Site is what a run needs to know about one site.
type Site struct {
	Name      string
	Home      string
	UID, GID  uint32
	Databases []string
	// External are the site's databases on external servers.
	External []ExternalDB
	// Skips are paths below Home the files snapshot leaves out besides
	// the PHP sessions: with Git deploy the Git cache and the releases
	// that are not live (ADR-0062 Addendum 1).
	Skips []string
}

// ExternalDB is a database on an external server with its connection, or
// the reason it cannot be reached.
type ExternalDB struct {
	Name   string
	Server *dbserver.Config
	Err    error
}

// PanelPaths are the panel's state in a backup: its environment file, the
// copy of the panel database the panel writes with VACUUM INTO (never the
// live file), and the agent's registries, certificates and generations.
// Left out on purpose: ConfigDir with the backup secrets, and the panel's
// encryption key /etc/hostashi/secret.key, which stays apart from the data
// it protects; both are exported by the administrator instead.
var PanelPaths = []string{"/etc/hostashi/hostashi.env", "/var/lib/hostashi/backup", "/var/lib/hostashi-agent"}

// Plan returns the items of a run: per site its files, then each of its
// databases, sorted by site and database; the panel last.
func Plan(sites []Site, panelPaths []string) []Item {
	sorted := append([]Site{}, sites...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })

	var items []Item

	for _, s := range sorted {
		// PHP's sessions are only good for minutes and hold visitors'
		// logins and data: a backup would keep them for months and a
		// restore could make old logins valid again (ADR-0085).
		excludes := append([]string{s.Home + "/" + php.SessionDirName}, s.Skips...)
		items = append(items, Item{Kind: KindFiles, Site: s.Name, Paths: []string{s.Home}, Excludes: excludes})

		dbs := append([]string{}, s.Databases...)
		sort.Strings(dbs)

		for _, d := range dbs {
			items = append(items, Item{Kind: KindDB, Site: s.Name, Database: d})
		}

		ext := append([]ExternalDB{}, s.External...)
		sort.Slice(ext, func(i, j int) bool { return ext[i].Name < ext[j].Name })

		for _, d := range ext {
			items = append(items, Item{Kind: KindDB, Site: s.Name, Database: d.Name, Remote: d.Server, Err: d.Err})
		}
	}

	if len(panelPaths) > 0 {
		items = append(items, Item{Kind: KindPanel, Paths: append([]string{}, panelPaths...)})
	}

	return items
}

// Repo is the part of resticctl.Repo a run uses.
type Repo interface {
	Init(ctx context.Context) error
	Unlock(ctx context.Context) error
	Snapshots(ctx context.Context, tags []string) ([]resticctl.Snapshot, error)
	Backup(ctx context.Context, tags, excludes []string, paths ...string) (resticctl.Summary, error)
	BackupDatabase(ctx context.Context, tags []string, database string) (resticctl.Summary, error)
	BackupRemoteDatabase(ctx context.Context, tags []string, database string, cfg dbserver.Config) (resticctl.Summary, error)
	Forget(ctx context.Context, k resticctl.Keep) error
	ForgetIDs(ctx context.Context, ids []string) error
	Prune(ctx context.Context) error
	Size(ctx context.Context) (int64, error)
	Check(ctx context.Context, part, total int) error
}

// ItemResult is the outcome of one item.
type ItemResult = agentapi.BackupItemResult

// Status is the result of the last run, kept in StatusDir.
type Status struct {
	Version  int          `json:"version"`
	Started  time.Time    `json:"started"`
	Finished time.Time    `json:"finished"`
	OK       bool         `json:"ok"`
	Error    string       `json:"error,omitempty"` // run-level failure
	Items    []ItemResult `json:"items"`

	// Maintenance, carried from run to run.
	LastPrune     time.Time `json:"lastPrune,omitzero"`
	LastCheck     time.Time `json:"lastCheck,omitzero"`
	LastReadCheck time.Time `json:"lastReadCheck,omitzero"`
	ReadPart      int       `json:"readPart,omitempty"` // part read by the last data check
	MaintenanceOK bool      `json:"maintenanceOk"`
	Maintenance   string    `json:"maintenance,omitempty"` // last maintenance error
	// Initialized: this run created the repository.
	Initialized bool `json:"initialized,omitempty"`
	// Removed and RemoveError: snapshots of deleted sites this run took
	// out of the list (ADR-0074).
	Removed     []agentapi.BackupRemoved `json:"removed,omitempty"`
	RemoveError string                   `json:"removeError,omitempty"`
	// RepoSize is the bytes all snapshots take in the target at the end
	// of the run; 0 when restic could not tell.
	RepoSize int64 `json:"repoSize,omitempty"`
	// Skipped are the excluded sites the run left out (ADR-0084).
	Skipped []string `json:"skipped,omitempty"`

	// Snapshots is the repository's list at the end of the run, kept in a
	// file of its own; nil if it could not be read.
	Snapshots []SnapshotEntry `json:"-"`
}

// SnapshotEntry is one snapshot of this server, with its tags decoded.
type SnapshotEntry struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"`
	Site     string    `json:"site,omitempty"`
	Database string    `json:"database,omitempty"`
	// Bytes and Files are the size of the content, 0 when restic did not
	// record it.
	Bytes int64 `json:"bytes,omitempty"`
	Files int64 `json:"files,omitempty"`
	// Reason is why a snapshot was taken outside the schedule:
	// "pre-restore" for the safety snapshot of a restore in place.
	Reason string `json:"reason,omitempty"`
}

// entries decodes the tags Item.Tags writes; snapshots with other tags
// (made by hand) are left out.
func entries(snaps []resticctl.Snapshot) []SnapshotEntry {
	out := []SnapshotEntry{}

	for _, s := range snaps {
		e := SnapshotEntry{ID: s.ID, Time: s.Time.UTC()}
		if s.Summary != nil {
			e.Bytes, e.Files = s.Summary.TotalBytesProcessed, s.Summary.TotalFilesProcessed
		}

		for _, t := range s.Tags {
			k, v, _ := strings.Cut(t, ":")

			switch k {
			case "kind":
				e.Kind = v
			case "site":
				e.Site = v
			case "db":
				e.Database = v
			case "reason":
				e.Reason = v
			}
		}

		valid := (e.Kind == KindPanel && e.Site == "" && e.Database == "") ||
			(e.Kind == KindFiles && e.Site != "" && e.Database == "") ||
			(e.Kind == KindDB && e.Site != "" && e.Database != "")
		if valid {
			out = append(out, e)
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Time.After(out[j].Time) })

	return out
}

// StatusVersion is the current format of the status file.
const StatusVersion = 1

// Maintenance intervals. A little slack keeps a daily run that starts a
// few minutes earlier than last week from skipping a week.
const (
	pruneEvery     = 7*24*time.Hour - 6*time.Hour
	checkEvery     = 7*24*time.Hour - 6*time.Hour
	readCheckEvery = 30*24*time.Hour - 6*time.Hour
)

// Runner runs one backup.
type Runner struct {
	Repo     Repo
	Settings Settings
	Prev     Status // the status of the previous run, zero if none
	Now      func() time.Time
	Log      *slog.Logger
	// Lstat is os.Lstat; tests replace it.
	Lstat func(string) (os.FileInfo, error)
	// Warning is a problem found before the run that left something out,
	// such as an unreadable list of external databases. The run saves the
	// rest and reports it as its error.
	Warning string
	// Live names the sites that exist; Marks are the sites whose
	// snapshots to remove (ADR-0074). With Live nil nothing is removed.
	Live  map[string]bool
	Marks []agentapi.BackupForgetMark
	// Skipped are the sites left out because they are excluded
	// (ADR-0084); the status reports them.
	Skipped []string
	// Parallel overrides how many items run at the same time; 0 picks
	// it by the number of sites (Parallel).
	Parallel int
}

// Run backs up all items, applies the retention policy and does the
// maintenance that is due. It always returns a status; OK is true only if
// every item and the retention step succeeded. A failed item does not stop
// the others.
func (r *Runner) Run(ctx context.Context, items []Item) Status {
	now, lstat, log := r.Now, r.Lstat, r.Log
	if now == nil {
		now = time.Now
	}

	if lstat == nil {
		lstat = os.Lstat
	}

	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}

	st := newStatus(r.Prev, now())
	st.Skipped = r.Skipped

	finish := func(err error) Status {
		if err != nil {
			st.Error = err.Error()
		}

		st.OK = st.Error == ""

		for _, it := range st.Items {
			if it.Error != "" {
				st.OK = false
			}
		}

		st.Finished = now().UTC()

		return st
	}

	if err := r.Settings.Validate(); err != nil {
		return finish(err)
	}

	if r.Settings.Target == nil {
		return finish(errors.New("no backup target is set up"))
	}

	err := r.Repo.Unlock(ctx)
	if errors.Is(err, resticctl.ErrNoRepository) {
		// The first run after the target was set up creates the repository
		// with the password the agent generated.
		if err = r.Repo.Init(ctx); err == nil {
			st.Initialized = true
		}
	}

	if err != nil {
		return finish(fmt.Errorf("open repository: %w", err))
	}

	st.Items = append(st.Items, r.items(ctx, items, lstat, log)...)
	if ctx.Err() != nil {
		return finish(ctx.Err())
	}

	r.removeDeleted(ctx, &st, now(), log)

	if err := r.Repo.Forget(ctx, keep(r.Settings.Retention)); err != nil {
		return finish(fmt.Errorf("retention: %w", err))
	}

	r.maintain(ctx, &st, now)

	if snaps, err := r.Repo.Snapshots(ctx, nil); err != nil {
		log.ErrorContext(ctx, "list snapshots", "err", err)
	} else {
		st.Snapshots = entries(snaps)
	}

	if n, err := r.Repo.Size(ctx); err != nil {
		log.ErrorContext(ctx, "repository size", "err", err)
	} else {
		st.RepoSize = n
	}

	if r.Warning != "" {
		return finish(errors.New(r.Warning))
	}

	return finish(nil)
}

// newStatus starts the status of a run, carrying the maintenance times of
// the previous one.
func newStatus(prev Status, started time.Time) Status {
	return Status{
		Version: StatusVersion, Started: started.UTC(), Items: []ItemResult{},
		LastPrune: prev.LastPrune, LastCheck: prev.LastCheck, LastReadCheck: prev.LastReadCheck,
		ReadPart: prev.ReadPart, MaintenanceOK: true,
	}
}

// Parallel is how many items a run saves at the same time, by the number
// of sites (ADR-0008, addendum "parallel items"): every restic call opens
// the repository and loads its index again, so with many small sites the
// round trips, not the data, set the length of a run. restic allows
// several backups of one repository at the same time; forget and the
// maintenance still run alone, after all items.
func Parallel(sites int) int {
	switch {
	case sites >= 200:
		return 4
	case sites > 50:
		return 2
	default:
		return 1
	}
}

// items saves the items, Parallel of them at a time, and returns their
// results in the order of items. After ctx ends no further item starts;
// the results of the items that ran are returned.
func (r *Runner) items(ctx context.Context, items []Item, lstat func(string) (os.FileInfo, error), log *slog.Logger) []ItemResult {
	sites := map[string]bool{}

	for _, it := range items {
		if it.Site != "" {
			sites[it.Site] = true
		}
	}

	n := Parallel(len(sites))
	if r.Parallel > 0 {
		n = r.Parallel
	}

	done := make([]*ItemResult, len(items))
	next := make(chan int)

	var wg sync.WaitGroup

	for range min(n, len(items)) {
		wg.Go(func() {
			for i := range next {
				res := r.item(ctx, items[i], lstat, log)
				done[i] = &res
			}
		})
	}

	for i := range items {
		if ctx.Err() != nil {
			break
		}

		next <- i
	}

	close(next)
	wg.Wait()

	out := make([]ItemResult, 0, len(items))

	for _, res := range done {
		if res != nil {
			out = append(out, *res)
		}
	}

	return out
}

func (r *Runner) item(ctx context.Context, it Item, lstat func(string) (os.FileInfo, error), log *slog.Logger) ItemResult {
	res := ItemResult{Kind: it.Kind, Site: it.Site, Database: it.Database}

	var (
		sum resticctl.Summary
		err error
	)

	switch it.Kind {
	case KindFiles:
		// restic 0.18 exits 0 when a top-level path is missing (fixed in
		// 0.19.0), so a missing or replaced home is caught here. A symlink
		// would be stored as a link and hide that the site is gone.
		if err = checkDir(it.Paths[0], lstat); err == nil {
			sum, err = r.Repo.Backup(ctx, it.Tags(), it.Excludes, it.Paths...)
		}
	case KindDB:
		err = agentapi.ValidateDBName(it.Database)

		switch {
		case err != nil:
		case it.Err != nil:
			err = it.Err
		case it.Remote != nil:
			// An unreachable server fails only this item: the other
			// items are saved, and the run shows as needing attention.
			sum, err = r.Repo.BackupRemoteDatabase(ctx, it.Tags(), it.Database, *it.Remote)
		default:
			sum, err = r.Repo.BackupDatabase(ctx, it.Tags(), it.Database)
		}
	case KindPanel:
		// The panel copy appears only once the panel has written it, so
		// missing panel paths are left out rather than failing the item.
		var present []string

		for _, p := range it.Paths {
			if fi, err := lstat(p); err == nil && (fi.IsDir() || fi.Mode().IsRegular()) {
				present = append(present, p)
			}
		}

		if len(present) == 0 {
			err = errors.New("no panel state found")
		} else {
			sum, err = r.Repo.Backup(ctx, it.Tags(), nil, present...)
		}
	default:
		err = fmt.Errorf("unknown kind %q", it.Kind)
	}

	if errors.Is(err, resticctl.ErrPartial) {
		res.Partial, err = true, nil
	}

	if err != nil {
		res.Error = err.Error()
		log.ErrorContext(ctx, "backup item failed", "kind", it.Kind, "site", it.Site, "database", it.Database, "err", err)

		return res
	}

	res.SnapshotID, res.DataAdded, res.Files, res.Bytes = sum.SnapshotID, sum.DataAdded, sum.TotalFiles, sum.TotalBytes

	return res
}

func checkDir(p string, lstat func(string) (os.FileInfo, error)) error {
	fi, err := lstat(p)
	if err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}

	if !fi.IsDir() {
		return fmt.Errorf("%s: not a directory", p)
	}

	return nil
}

// maintain runs prune, check and the data check when they are due. Their
// failures are recorded but do not make the run's backups fail.
func (r *Runner) maintain(ctx context.Context, st *Status, now func() time.Time) {
	fail := func(step string, err error) {
		st.MaintenanceOK = false
		st.Maintenance = step + ": " + err.Error()
	}

	if t := now(); t.Sub(st.LastPrune) >= pruneEvery {
		if err := r.Repo.Prune(ctx); err != nil {
			fail("prune", err)
		} else {
			st.LastPrune = t.UTC()
		}
	}

	parts := r.Settings.ReadParts

	if t := now(); parts > 0 && t.Sub(st.LastReadCheck) >= readCheckEvery {
		part := st.ReadPart%parts + 1
		if err := r.Repo.Check(ctx, part, parts); err != nil {
			fail("check", err)
		} else {
			st.LastReadCheck, st.LastCheck, st.ReadPart = t.UTC(), t.UTC(), part
		}

		return
	}

	if t := now(); t.Sub(st.LastCheck) >= checkEvery {
		if err := r.Repo.Check(ctx, 0, 0); err != nil {
			fail("check", err)
		} else {
			st.LastCheck = t.UTC()
		}
	}
}

// removeDeleted takes the snapshots of deleted sites out of the list
// (ADR-0074): those marked by hand, and those of a deleted site whose
// newest snapshot is older than DeletedSiteDays. A snapshot of a site that
// exists is only removed by a mark with a Before time, for an earlier site
// of that name. Prune frees the space later. A failure does not fail the
// backup; it is reported in RemoveError.
func (r *Runner) removeDeleted(ctx context.Context, st *Status, now time.Time, log *slog.Logger) {
	days := r.Settings.DeletedSiteDays
	if r.Live == nil || (len(r.Marks) == 0 && days == 0) {
		return
	}

	snaps, err := r.Repo.Snapshots(ctx, nil)
	if err != nil {
		st.RemoveError = "list snapshots: " + err.Error()

		return
	}

	ids, removed := deletedSnapshots(entries(snaps), r.Live, r.Marks, days, now)

	for start := 0; start < len(ids); start += resticctl.MaxForgetIDs {
		end := min(start+resticctl.MaxForgetIDs, len(ids))
		if err := r.Repo.ForgetIDs(ctx, ids[start:end]); err != nil {
			st.RemoveError = "remove snapshots of deleted sites: " + err.Error()

			return
		}
	}

	st.Removed = removed

	for _, rm := range removed {
		log.InfoContext(ctx, "removed snapshots of a deleted site", "site", rm.Site, "snapshots", rm.Snapshots, "expired", rm.Expired)
	}
}

// deletedSnapshots picks the snapshot ids to remove and sums them per site.
func deletedSnapshots(all []SnapshotEntry, live map[string]bool, marks []agentapi.BackupForgetMark, days int, now time.Time) ([]string, []agentapi.BackupRemoved) {
	newest := map[string]time.Time{}

	for _, s := range all {
		if s.Site != "" && s.Time.After(newest[s.Site]) {
			newest[s.Site] = s.Time
		}
	}

	expired := func(site string) bool {
		return days > 0 && !live[site] && now.Sub(newest[site]) > time.Duration(days)*24*time.Hour
	}

	marked := func(s SnapshotEntry) bool {
		for _, m := range marks {
			if m.Covers(s.Site, s.Time) && (!live[s.Site] || !m.Before.IsZero()) {
				return true
			}
		}

		return false
	}

	var ids []string

	by := map[string]*agentapi.BackupRemoved{}
	order := []string{}

	for _, s := range all {
		if s.Site == "" {
			continue
		}

		exp := expired(s.Site)
		if !exp && !marked(s) {
			continue
		}

		ids = append(ids, s.ID)

		rm := by[s.Site]
		if rm == nil {
			rm = &agentapi.BackupRemoved{Site: s.Site, Expired: exp}
			by[s.Site] = rm
			order = append(order, s.Site)
		}

		rm.Snapshots++
	}

	sort.Strings(order)

	removed := make([]agentapi.BackupRemoved, 0, len(order))
	for _, site := range order {
		removed = append(removed, *by[site])
	}

	return ids, removed
}
