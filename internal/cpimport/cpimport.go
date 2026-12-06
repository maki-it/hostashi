// SPDX-License-Identifier: AGPL-3.0-or-later

// Package cpimport runs the file part of the CloudPanel migration
// (ADR-0026 Part 3). The agent records an import and starts
// hostashi-import@<id>.service; that job reads the SSH key as root, opens
// the SFTP session to the old server, then drops to the site's user and
// group and only then writes. It mirrors the old document root into
// <home>/cloudpanel-import; a second run for the same site is the final
// sync. Replacing the web root and the databases come in later steps.
package cpimport

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/mariadb"
	"github.com/maki-it/hostashi/internal/sites"
	"github.com/maki-it/hostashi/internal/statefile"
)

// Import is one import as the agent and the job see it.
type Import = agentapi.CloudPanelImport

// Units starts the import job. resticctl.Units implements it.
type Units interface {
	Reload(ctx context.Context) error
	StartImport(ctx context.Context, id string) error
}

// Errors.
var (
	ErrInvalid  = errors.New("cpimport: invalid request")
	ErrNotReady = errors.New("cpimport: the old server is not set up")
	ErrNoSite   = errors.New("cpimport: no such site on this server")
	ErrBusy     = errors.New("cpimport: an import of this site is in progress")
	ErrNotFound = errors.New("cpimport: no such import")
	// ErrNoDBUser: databases were asked for before the dump user's
	// password was generated.
	ErrNoDBUser   = errors.New("cpimport: generate the database user for the old server first")
	ErrNoDatabase = errors.New("cpimport: not a database of this site")
)

// Fixed paths.
const (
	// UnitDir is where the per-import drop-ins go.
	UnitDir     = "/etc/systemd/system"
	keepImports = 50
	maxRecord   = 64 << 10
)

var (
	importFileRe = regexp.MustCompile(`^import-([0-9a-f]{16})\.json$`)
	// The home lands in a systemd drop-in line; only plain paths qualify.
	unitPathRe = regexp.MustCompile(`^/[A-Za-z0-9._/-]{1,1000}$`)
)

func importFile(id string) string { return "import-" + id + ".json" }

func owner() uint32 { return uint32(os.Geteuid()) } //nolint:gosec // uids fit in uint32

// Agent is the agent's side: it checks a request, records it and starts
// the job.
type Agent struct {
	Dir      string // import records, root-owned 0700 (StateDir/cloudpanel/imports)
	StateDir string // the site registry
	UnitDir  string // default UnitDir
	Source   *cpsource.Source
	Units    Units
	// Unit is the job's template, default "hostashi-import@".
	Unit string
	// Keep is how many records stay, default 50; an instance migration
	// keeps one per site.
	Keep int

	mu sync.Mutex
}

func (a *Agent) unitDir() string {
	if a.UnitDir == "" {
		return UnitDir
	}

	return a.UnitDir
}

func (a *Agent) dropIn(id string) string {
	return filepath.Join(a.unitDir(), cmp.Or(a.Unit, "hostashi-import@")+id+".service.d", "home.conf")
}

// Start records an import and starts its job. Imports of different sites
// run side by side, up to the source's number of parallel imports; the
// job of a further one waits for a free slot (ADR-0026 Addendum 2). A site
// has one import at a time.
func (a *Agent) Start(ctx context.Context, req agentapi.CloudPanelImportRequest) (Import, error) {
	if err := req.Validate(); err != nil {
		return Import{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return a.start(ctx, req, nil)
}

// StartHome records a copy of a site's whole home from another Hostashi
// server, req.Home there, into the site's home here, with its databases
// and the password hashes of their users (ADR-0094), and starts its job;
// a second one is the final sync.
func (a *Agent) StartHome(ctx context.Context, req agentapi.InstanceFilesRequest) (Import, error) {
	if err := req.Validate(); err != nil {
		return Import{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if err := checkRemoteHome(req.Site, req.Home); err != nil {
		return Import{}, err
	}

	r := agentapi.CloudPanelImportRequest{Site: req.Site, RemoteUser: req.Site, DocRoot: req.Home}
	for _, d := range req.Databases {
		r.Databases = append(r.Databases, agentapi.CloudPanelDBMap{From: d, To: d})
	}

	// Not nil: that marks a whole-home copy.
	return a.start(ctx, r, append([]agentapi.InstanceDBUser{}, req.Users...))
}

// checkRemoteHome accepts a plain absolute path ending in the site's name.
func checkRemoteHome(site, p string) error {
	if !unitPathRe.MatchString(p) || filepath.Clean(p) != p || filepath.Base(p) != site || strings.Contains(p, "..") {
		return fmt.Errorf("%w: home %q on the old server", ErrInvalid, p)
	}

	return nil
}

// start records and starts an import; users is not nil (maybe empty) for
// a copy of a whole home from another Hostashi server.
func (a *Agent) start(ctx context.Context, req agentapi.CloudPanelImportRequest, users []agentapi.InstanceDBUser) (Import, error) {
	wholeHome := users != nil

	a.mu.Lock()
	defer a.mu.Unlock()

	info, err := a.Source.Get()
	if err != nil {
		return Import{}, err
	}

	if !info.Ready {
		return Import{}, ErrNotReady
	}

	home, err := siteHome(a.StateDir, req.Site, owner())
	if err != nil {
		return Import{}, err
	}

	if err := a.checkDatabases(req, !wholeHome); err != nil {
		return Import{}, err
	}

	if err := ensureDir(a.Dir); err != nil {
		return Import{}, err
	}

	all, err := a.imports()
	if err != nil {
		return Import{}, err
	}

	if siteBusy(a.Dir, req.Site, all, time.Now()) {
		return Import{}, ErrBusy
	}

	a.prune(all)

	id := make([]byte, 8)
	_, _ = rand.Read(id)

	r := Import{
		ID: hex.EncodeToString(id), Site: req.Site, RemoteUser: req.RemoteUser, DocRoot: req.DocRoot, Databases: req.Databases,
		Dir: agentapi.CloudPanelImportDir, State: agentapi.ImportQueued, Created: time.Now().UTC(),
	}
	if wholeHome {
		r.Dir, r.Home, r.Users = ".", true, users
	}

	if err := writeRecord(a.Dir, r); err != nil {
		return Import{}, err
	}

	if err := writeUnitFile(a.dropIn(r.ID), dropIn(home.Path)); err != nil {
		return Import{}, err
	}

	if err := a.Units.Reload(ctx); err != nil {
		return Import{}, err
	}

	if err := a.Units.StartImport(ctx, r.ID); err != nil {
		return Import{}, err
	}

	return r, nil
}

// checkDatabases: every target is a database of the site here, and, with
// localPassword, the dump user's password exists here (a copy from
// another Hostashi server reads it there).
func (a *Agent) checkDatabases(req agentapi.CloudPanelImportRequest, localPassword bool) error {
	if len(req.Databases) == 0 {
		return nil
	}

	if localPassword {
		if _, err := a.Source.DBPassword(); err != nil {
			if errors.Is(err, cpsource.ErrNoDB) {
				return ErrNoDBUser
			}

			return err
		}
	}

	dbs, err := mariadb.ReadDatabases(a.StateDir, owner())
	if err != nil {
		return fmt.Errorf("database registry: %w", err)
	}

	ours := map[string]bool{}

	for _, d := range dbs {
		if d.Site == req.Site {
			ours[d.Name] = true
		}
	}

	for _, d := range req.Databases {
		if !ours[d.To] {
			return fmt.Errorf("%w: %s", ErrNoDatabase, d.To)
		}
	}

	return nil
}

// Get returns one import.
func (a *Agent) Get(id string) (Import, error) {
	if err := (agentapi.CloudPanelImportGetRequest{ID: id}).Validate(); err != nil {
		return Import{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	return readRecord(a.Dir, id, owner())
}

// List returns the kept imports newest first, of one site or of all. A
// missing records directory means none.
func (a *Agent) List(site string) ([]Import, error) {
	if err := (agentapi.CloudPanelImportListRequest{Site: site}).Validate(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalid, err)
	}

	if _, err := os.Lstat(a.Dir); errors.Is(err, os.ErrNotExist) {
		return []Import{}, nil
	}

	if err := statefile.CheckDir(a.Dir, owner()); err != nil {
		return nil, err
	}

	all, err := a.imports()
	if err != nil {
		return nil, err
	}

	out := make([]Import, 0, len(all))

	for _, r := range all {
		if site == "" || r.Site == site {
			r.SkippedPaths = nil
			out = append(out, r)
		}
	}

	return out, nil
}

// dropIn opens the site's home, and nothing else, for writing to one job.
func dropIn(home string) string {
	return "# Written by the Hostashi agent for one CloudPanel import.\n[Unit]\nRequiresMountsFor=" + home + "\n[Service]\nReadWritePaths=" + home + "\n"
}

// siteHome looks the site up in the registry.
func siteHome(stateDir, site string, ownerUID uint32) (sites.Home, error) {
	homes, err := sites.ReadHomes(stateDir, ownerUID)
	if err != nil {
		return sites.Home{}, fmt.Errorf("site registry: %w", err)
	}

	h, ok := homes[site]
	if !ok {
		return sites.Home{}, ErrNoSite
	}

	if !unitPathRe.MatchString(h.Path) || strings.Contains(h.Path, "..") || h.UID == 0 || h.GID == 0 {
		return sites.Home{}, fmt.Errorf("cpimport: home %q cannot be imported into", h.Path)
	}

	return h, nil
}

func ensureDir(dir string) error {
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("cpimport: %w", err)
	}

	return statefile.CheckDir(dir, owner())
}

// imports reads every record, newest first.
func (a *Agent) imports() ([]Import, error) { return readImports(a.Dir) }

func sortNewest(out []Import) {
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
}

// prune removes the drop-ins of earlier imports and the records beyond
// Keep, but not those of imports that run or wait. Errors only
// leave files behind.
func (a *Agent) prune(all []Import) {
	now := time.Now()

	for i, r := range all {
		if active(a.Dir, r, now) {
			continue
		}

		_ = os.RemoveAll(filepath.Dir(a.dropIn(r.ID)))

		if i >= cmp.Or(a.Keep, keepImports)-1 {
			_ = os.Remove(filepath.Join(a.Dir, accountsFile(r.ID)))
			_ = os.Remove(filepath.Join(a.Dir, importFile(r.ID)))
		}
	}
}

// readRecord reads an import's record. The job rewrites it while it runs,
// and its last write empties the file first, so a damaged read is tried
// again a few times.
func readRecord(dir, id string, ownerUID uint32) (r Import, err error) {
	for range 3 {
		if r, err = readRecordOnce(dir, id, ownerUID); err == nil || !errors.Is(err, errDamaged) {
			return r, err
		}

		time.Sleep(20 * time.Millisecond)
	}

	return r, err
}

var errDamaged = errors.New("cpimport: import record is damaged")

func readRecordOnce(dir, id string, ownerUID uint32) (Import, error) {
	raw, err := statefile.Read(dir, importFile(id), ownerUID, maxRecord)

	switch {
	case errors.Is(err, os.ErrNotExist):
		return Import{}, ErrNotFound
	case err != nil:
		return Import{}, err
	}

	var r Import

	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&r); err != nil || r.ID != id {
		return Import{}, fmt.Errorf("%w: %s", errDamaged, id)
	}

	return r, nil
}

func writeRecord(dir string, r Import) error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}

	return statefile.Write(dir, importFile(r.ID), append(b, '\n'))
}

// writeUnitFile writes a world-readable systemd file atomically.
func writeUnitFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("cpimport: unit drop-in: %w", err)
	}

	tmp := path + ".tmp"
	_ = os.Remove(tmp)

	if err := os.WriteFile(tmp, []byte(content), 0o644); err != nil { //nolint:gosec // systemd files are world-readable like the packaged ones
		return fmt.Errorf("cpimport: unit drop-in: %w", err)
	}

	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)

		return fmt.Errorf("cpimport: unit drop-in: %w", err)
	}

	return nil
}

func lock(path string) (func(), error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_CREAT|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("cpimport: lock file: %w", err)
	}

	if err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = unix.Close(fd)

		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}

		return nil, fmt.Errorf("cpimport: lock: %w", err)
	}

	return func() { _ = unix.Close(fd) }, nil
}

func held(path string) bool {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return false
	}
	defer unix.Close(fd)

	if err := unix.Flock(fd, unix.LOCK_SH|unix.LOCK_NB); err != nil {
		return errors.Is(err, unix.EWOULDBLOCK)
	}

	_ = unix.Flock(fd, unix.LOCK_UN)

	return false
}
