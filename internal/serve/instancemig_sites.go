// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/store"
)

// errSitesNotDue: the sites are built only between the import and the
// point where they are ready.
var errSitesNotDue = errors.New("the sites are built after the import of the panel state and before they are ready")

// InstanceSites builds the imported sites on this server
// (hosting.Service).
type InstanceSites interface {
	MaterializeImported(ctx context.Context, progress hosting.MaterializeProgress) error
}

// InstanceSitesProgress is the run that builds the imported sites.
type InstanceSitesProgress struct {
	Running bool   `json:"running"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Site    string `json:"site,omitempty"`
}

// InstanceRunner runs the steps after the import in the background, one
// at a time, for as long as Ctx lives (the panel's lifetime).
type InstanceRunner struct {
	Ctx context.Context //nolint:containedctx // the panel's lifetime, not a request's
	Log *slog.Logger

	mu       sync.Mutex
	progress InstanceSitesProgress
	wg       sync.WaitGroup
}

func (r *InstanceRunner) snapshot() InstanceSitesProgress {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.progress
}

// start runs fn unless a run is going; false when one is.
func (r *InstanceRunner) start(fn func(ctx context.Context, progress hosting.MaterializeProgress) error, done func(error)) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.progress.Running {
		return false
	}

	r.progress = InstanceSitesProgress{Running: true}
	r.wg.Add(1)

	go func() {
		defer r.wg.Done()

		err := fn(r.Ctx, func(d, t int, site string) {
			r.mu.Lock()
			r.progress.Done, r.progress.Total, r.progress.Site = d, t, site
			r.mu.Unlock()
		})

		done(err)

		r.mu.Lock()
		r.progress.Running = false
		r.mu.Unlock()
	}()

	return true
}

// BuildSites implements InstanceMigration: it starts building the
// imported sites, or answers the run that is going.
func (m RPCInstanceMigration) BuildSites(ctx context.Context) (InstanceImportStatus, error) {
	row, err := m.state(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if row.Role != store.InstanceTarget || row.State != store.InstanceImported || m.Sites == nil || m.Runner == nil {
		return InstanceImportStatus{}, errSitesNotDue
	}

	m.startSites() //nolint:contextcheck // the run outlives the request and runs under the panel context

	return m.ImportStatus(ctx)
}

// ResumeSites starts building the sites when the panel starts between the
// import and the end of that step, for example after a restart.
func (m RPCInstanceMigration) ResumeSites(ctx context.Context) {
	row, err := m.state(ctx)
	if err != nil || row.Role != store.InstanceTarget || row.State != store.InstanceImported || m.Sites == nil || m.Runner == nil {
		return
	}

	m.startSites() //nolint:contextcheck // the run outlives the start and runs under the panel context
}

// startSites takes the fetched certificates over if any still wait, then
// builds the sites, and records the outcome in the migration row.
func (m RPCInstanceMigration) startSites() {
	m.Runner.start(func(ctx context.Context, progress hosting.MaterializeProgress) error {
		if _, err := m.adoptCerts(ctx); err != nil && !isAgentCode(err, agentrpc.CodeNotFound) {
			return err
		}

		return m.Sites.MaterializeImported(ctx, progress)
	}, func(err error) {
		ctx := context.WithoutCancel(m.Runner.Ctx)

		row, rerr := m.state(ctx)
		if rerr != nil || row.Role != store.InstanceTarget || row.State != store.InstanceImported {
			return
		}

		row.Error = ""
		if err != nil {
			row.Error = "sites: " + err.Error()
			if m.Runner.Log != nil {
				m.Runner.Log.ErrorContext(ctx, "build the imported sites", "err", err)
			}
		} else {
			row.State = store.InstanceSitesReady
		}

		if serr := m.Panel.SetInstanceMigrationState(ctx, row, time.Now()); serr != nil && m.Runner.Log != nil {
			m.Runner.Log.ErrorContext(ctx, "record the imported sites", "err", serr)
		}
	})
}

func isAgentCode(err error, code string) bool {
	var ae *agentrpc.Error

	return errors.As(err, &ae) && ae.Code == code
}
