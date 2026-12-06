// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/statefile"
	"github.com/maki-it/hostashi/internal/store"
)

// States of the new server in migration 0087's row.
const (
	instanceImporting = store.InstanceImporting
	instanceImported  = store.InstanceImported
)

// Errors of the import on the new server.
var (
	errInstanceImported = errors.New("this server already holds the old server's panel state")
	errImportNotDone    = errors.New("the import job has not finished; start it, wait for it, or start it again after a failure")
	errPreflight        = errors.New("the old server does not fit this one")
)

// InstancePanel is the panel database as the import needs it.
type InstancePanel interface {
	Sites(ctx context.Context) ([]store.Site, error)
	Databases(ctx context.Context, site string) ([]store.Database, error)
	InstanceMigrationState(ctx context.Context) (store.InstanceMigration, error)
	SetInstanceMigrationState(ctx context.Context, m store.InstanceMigration, now time.Time) error
	DeleteInstanceMigrationState(ctx context.Context) error
	ImportInstance(ctx context.Context, path string) error
}

// InstanceImportJobs is the agent's side of the import: the job, the old
// server's address and what this server offers the sites.
type InstanceImportJobs interface {
	StartImport(ctx context.Context) (agentapi.InstanceImport, error)
	ImportJob(ctx context.Context) (agentapi.InstanceImport, error)
	Source(ctx context.Context) (agentapi.InstanceSourceInfo, error)
	// Offers returns the storage pools and the installed PHP versions.
	Offers(ctx context.Context) (pools, php []string, err error)
	AdoptCerts(ctx context.Context, names []string) (agentapi.InstanceCertsAdopted, error)
	// AdoptBackup, RemoveDumps and DeleteSource are the close: the old
	// server's backup target becomes this one's, the copies' dumps go,
	// and so do the key and address of the old server.
	AdoptBackup(ctx context.Context) (agentapi.BackupInfo, error)
	RemoveDumps(ctx context.Context, site string) error
	DeleteSource(ctx context.Context) (agentapi.InstanceSourceInfo, error)
}

// InstanceCerts is the certificate state of the imported panel
// (hosting.Service).
type InstanceCerts interface {
	InstanceCertNames(ctx context.Context) ([]string, error)
	ForgetCerts(ctx context.Context, names []string) error
}

// InstanceCertsResult tells how many of the old server's certificates are
// live here. Missing and Failed name those that are not, with the reason
// for Failed; their sites go without HTTPS until the renewal after the
// close or an upload.
type InstanceCertsResult struct {
	Adopted int                  `json:"adopted"`
	Missing []string             `json:"missing"`
	Failed  []InstanceCertFailed `json:"failed"`
}

// InstanceCertFailed is a certificate the agent refused.
type InstanceCertFailed struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// InstanceImportStatus is the new server's view of the import: its state
// (empty before the first start), the job's record, and once the job is
// done the old server's manifest with every reason not to import it.
type InstanceImportStatus struct {
	State    string                   `json:"state,omitempty"`
	Job      *agentapi.InstanceImport `json:"job,omitempty"`
	Manifest *instancemig.Manifest    `json:"manifest,omitempty"`
	Problems []instancemig.Problem    `json:"problems"`
	// Error is the last step after the import that failed.
	Error string `json:"error,omitempty"`
	// Certs is set in the answer of the apply.
	Certs *InstanceCertsResult `json:"certs,omitempty"`
	// Run is the step after the import that runs, or ran last since the
	// panel started.
	Run *InstanceRunProgress `json:"run,omitempty"`
	// Final is the final sync, once every site was copied once.
	Final *InstanceFinalStatus `json:"final,omitempty"`
	// Warnings are set in the answer of the close: what it could not
	// tidy up after the new server took over.
	Warnings []string `json:"warnings,omitempty"`
}

// rpcImportJobs is InstanceImportJobs over the agent socket.
type rpcImportJobs struct{ c *agentrpc.Client }

func (j rpcImportJobs) StartImport(ctx context.Context) (agentapi.InstanceImport, error) {
	return agentapi.InstanceImportStart.Call(ctx, j.c, agentapi.InstanceImportStartRequest{})
}

func (j rpcImportJobs) ImportJob(ctx context.Context) (agentapi.InstanceImport, error) {
	return agentapi.InstanceImportGet.Call(ctx, j.c, agentapi.InstanceImportGetRequest{})
}

func (j rpcImportJobs) Source(ctx context.Context) (agentapi.InstanceSourceInfo, error) {
	return agentapi.InstanceSourceGet.Call(ctx, j.c, agentapi.InstanceSourceGetRequest{})
}

func (j rpcImportJobs) AdoptCerts(ctx context.Context, names []string) (agentapi.InstanceCertsAdopted, error) {
	return agentapi.InstanceCertsAdopt.Call(ctx, j.c, agentapi.InstanceCertsAdoptRequest{Names: names})
}

func (j rpcImportJobs) Offers(ctx context.Context) ([]string, []string, error) {
	pl, err := agentapi.PoolList.Call(ctx, j.c, agentapi.PoolListRequest{})
	if err != nil {
		return nil, nil, err
	}

	php, err := agentapi.PHPVersionsList.Call(ctx, j.c, agentapi.PHPVersionsRequest{})
	if err != nil {
		return nil, nil, err
	}

	pools := make([]string, 0, len(pl.Pools))
	for _, p := range pl.Pools {
		pools = append(pools, p.Name)
	}

	return pools, php.Installed, nil
}

func (m RPCInstanceMigration) jobs() InstanceImportJobs {
	if m.Jobs != nil {
		return m.Jobs
	}

	return rpcImportJobs{c: m.C}
}

// snapshotFiles hold the prepared panel state; importFiles are everything
// the job leaves in the import directory. The manifest stays after the
// import: the copies of the sites' homes read it.
var (
	snapshotFiles = []string{instancemig.SnapshotFile, instancemig.SnapshotFile + ".tmp", instancemig.SnapshotFile + "-journal"}
	importFiles   = append(slices.Clone(snapshotFiles), instancemig.ManifestFile)
)

func (m RPCInstanceMigration) removeImportFiles(names []string) error {
	var errs []error

	for _, name := range names {
		if err := os.Remove(filepath.Join(m.ImportDir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// state returns this server's migration state, empty when there is none.
func (m RPCInstanceMigration) state(ctx context.Context) (store.InstanceMigration, error) {
	st, err := m.Panel.InstanceMigrationState(ctx)
	if errors.Is(err, store.ErrNotFound) {
		return store.InstanceMigration{}, nil
	}

	return st, err
}

// StartImport implements InstanceMigration: the import directory is made
// empty and the job started. Only an empty panel imports.
func (m RPCInstanceMigration) StartImport(ctx context.Context, actor string) (InstanceImportStatus, error) {
	st, err := m.state(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if st.Role == store.InstanceTarget && st.State != instanceImporting {
		return InstanceImportStatus{}, errInstanceImported
	}

	sites, err := m.Panel.Sites(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if len(sites) > 0 {
		return InstanceImportStatus{}, store.ErrInstanceNotEmpty
	}

	src, err := m.jobs().Source(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if err := os.MkdirAll(m.ImportDir, 0o700); err != nil {
		return InstanceImportStatus{}, err
	}

	if err := m.removeImportFiles(importFiles); err != nil {
		return InstanceImportStatus{}, err
	}

	job, err := m.jobs().StartImport(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	st = store.InstanceMigration{Role: store.InstanceTarget, State: instanceImporting, Peer: src.Host, Actor: actor}
	if err := m.Panel.SetInstanceMigrationState(ctx, st, time.Now()); err != nil {
		return InstanceImportStatus{}, err
	}

	return InstanceImportStatus{State: st.State, Job: &job, Problems: []instancemig.Problem{}}, nil
}

// ImportStatus implements InstanceMigration.
func (m RPCInstanceMigration) ImportStatus(ctx context.Context) (InstanceImportStatus, error) {
	st, err := m.state(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	out := InstanceImportStatus{State: st.State, Error: st.Error, Problems: []instancemig.Problem{}}
	if st.Role == store.InstanceSource {
		out.State, out.Error = "", ""
	}

	if m.Runner != nil {
		if p := m.Runner.snapshot(); p.Step != "" {
			out.Run = &p
		}
	}

	if st.Role == store.InstanceTarget && st.State == store.InstanceCopied {
		f, err := m.finalStatus(ctx)
		if err != nil {
			return InstanceImportStatus{}, err
		}

		out.Final = f
	}

	job, err := m.jobs().ImportJob(ctx)

	var ae *agentrpc.Error

	switch {
	case errors.As(err, &ae) && ae.Code == agentrpc.CodeNotFound:
		return out, nil
	case err != nil:
		return InstanceImportStatus{}, err
	}

	out.Job = &job

	if job.State != agentapi.ImportDone || out.State != instanceImporting {
		return out, nil
	}

	man, problems, err := m.preflight(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	out.Manifest, out.Problems = &man, problems

	return out, nil
}

// preflight reads the manifest the job left and checks it against this
// server.
func (m RPCInstanceMigration) preflight(ctx context.Context) (instancemig.Manifest, []instancemig.Problem, error) {
	raw, err := statefile.Read(m.ImportDir, instancemig.ManifestFile, uint32(os.Geteuid()), instancemig.MaxManifestSize) //nolint:gosec // uids fit in uint32
	if err != nil {
		return instancemig.Manifest{}, nil, fmt.Errorf("the old server's manifest: %w", err)
	}

	man, err := instancemig.ParseManifest(raw)
	if err != nil {
		return instancemig.Manifest{}, nil, err
	}

	schema, err := store.SchemaVersion()
	if err != nil {
		return instancemig.Manifest{}, nil, err
	}

	sites, err := m.Panel.Sites(ctx)
	if err != nil {
		return instancemig.Manifest{}, nil, err
	}

	pools, php, err := m.jobs().Offers(ctx)
	if err != nil {
		return instancemig.Manifest{}, nil, err
	}

	problems := instancemig.Preflight(man, instancemig.Target{
		Version: m.Version, Schema: schema, Sites: len(sites), Pools: pools, PHP: php,
	})
	if problems == nil {
		problems = []instancemig.Problem{}
	}

	return man, problems, nil
}

// ApplyImport implements InstanceMigration: the prepared snapshot replaces
// this panel's state. Every session ends, also the caller's; the accounts
// are the old server's from now on.
func (m RPCInstanceMigration) ApplyImport(ctx context.Context) (InstanceImportStatus, error) {
	st, err := m.ImportStatus(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if st.State == instanceImported {
		return InstanceImportStatus{}, errInstanceImported
	}

	if st.Job == nil || st.Job.State != agentapi.ImportDone || st.Manifest == nil {
		return InstanceImportStatus{}, errImportNotDone
	}

	if len(st.Problems) > 0 {
		codes := make([]string, len(st.Problems))
		for i, p := range st.Problems {
			codes[i] = p.Code
		}

		return st, fmt.Errorf("%w: %s", errPreflight, strings.Join(codes, ", "))
	}

	row, err := m.state(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if err := m.Panel.ImportInstance(ctx, filepath.Join(m.ImportDir, instancemig.SnapshotFile)); err != nil {
		return InstanceImportStatus{}, err
	}

	row.State, row.Error = instanceImported, ""
	if err := m.Panel.SetInstanceMigrationState(ctx, row, time.Now()); err != nil {
		return InstanceImportStatus{}, err
	}

	// The prepared copy holds every secret, sealed with this server's key;
	// it is not needed any more.
	if err := m.removeImportFiles(snapshotFiles); err != nil {
		return InstanceImportStatus{}, err
	}

	st.State = instanceImported

	// The panel state is in; a failure from here on is recorded, not
	// answered, and the certificates wait on the agent for another try.
	certs, err := m.adoptCerts(ctx)
	if err != nil {
		row.Error = "certificates: " + err.Error()
		if serr := m.Panel.SetInstanceMigrationState(context.WithoutCancel(ctx), row, time.Now()); serr != nil {
			return st, errors.Join(err, serr)
		}

		st.Error = row.Error
	}

	st.Certs = certs

	// The sites are built and their files copied in the background; the
	// status follows the run.
	if m.Sites != nil && m.Runner != nil {
		m.startSteps()

		if p := m.Runner.snapshot(); p.Step != "" {
			st.Run = &p
		}
	}

	return st, nil
}

// adoptCerts makes the certificates the job fetched live for the names
// the imported state expects, and forgets those that did not come.
func (m RPCInstanceMigration) adoptCerts(ctx context.Context) (*InstanceCertsResult, error) {
	if m.Certs == nil {
		return nil, nil
	}

	names, err := m.Certs.InstanceCertNames(ctx)
	if err != nil {
		return nil, err
	}

	got, err := m.jobs().AdoptCerts(ctx, names)
	if err != nil {
		return nil, err
	}

	res := &InstanceCertsResult{Missing: []string{}, Failed: []InstanceCertFailed{}}
	gone := []string{}

	for _, c := range got.Certs {
		switch {
		case c.Missing:
			res.Missing = append(res.Missing, c.Name)
			gone = append(gone, c.Name)
		case c.Error != "":
			res.Failed = append(res.Failed, InstanceCertFailed{Name: c.Name, Error: c.Error})
			gone = append(gone, c.Name)
		default:
			res.Adopted++
		}
	}

	if err := m.Certs.ForgetCerts(ctx, gone); err != nil {
		return res, err
	}

	return res, nil
}
