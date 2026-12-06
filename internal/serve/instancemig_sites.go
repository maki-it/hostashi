// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/store"
)

// The steps after the import of the panel state (ADR-0094), in order; a
// step's name is also the prefix of its error in the migration row.
const (
	instanceStepSites = "sites"
	instanceStepFiles = "files"
)

// errStepsNotDue: the steps after the import run between the import of
// the panel state and the close.
var errStepsNotDue = errors.New("no step of the migration waits to run: the steps run between the import of the panel state and the close")

// InstanceSites builds the imported sites on this server
// (hosting.Service).
type InstanceSites interface {
	MaterializeImported(ctx context.Context, progress hosting.MaterializeProgress) error
	// SyncCron sends every site's cron jobs again; after the close they
	// run as set.
	SyncCron(ctx context.Context) error
}

// InstanceRunProgress is the step that runs, or ran last, after the
// import: Done of Total sites, Site the one last begun.
type InstanceRunProgress struct {
	Step    string `json:"step"`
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
	// Poll is how often a step that waits on agent jobs looks at them,
	// default 5 seconds.
	Poll time.Duration

	mu       sync.Mutex
	running  bool
	progress InstanceRunProgress
	wg       sync.WaitGroup
}

func (r *InstanceRunner) snapshot() InstanceRunProgress {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.progress
}

func (r *InstanceRunner) poll() time.Duration { return cmp.Or(r.Poll, 5*time.Second) }

// begin starts reporting a step.
func (r *InstanceRunner) begin(step string) hosting.MaterializeProgress {
	r.mu.Lock()
	r.progress = InstanceRunProgress{Step: step, Running: true}
	r.mu.Unlock()

	return func(d, t int, site string) {
		r.mu.Lock()
		r.progress.Done, r.progress.Total, r.progress.Site = d, t, site
		r.mu.Unlock()
	}
}

// start runs fn unless a run is going; false when one is.
func (r *InstanceRunner) start(fn func(ctx context.Context)) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.running {
		return false
	}

	r.running = true
	r.wg.Add(1)

	go func() {
		defer r.wg.Done()

		fn(r.Ctx)

		r.mu.Lock()
		r.running, r.progress.Running = false, false
		r.mu.Unlock()
	}()

	return true
}

// Resume implements InstanceMigration: it starts the steps after the
// import again where they stopped, or answers the run that is going.
func (m RPCInstanceMigration) Resume(ctx context.Context) (InstanceImportStatus, error) {
	row, err := m.state(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if !m.stepsDue(row) {
		return InstanceImportStatus{}, errStepsNotDue
	}

	m.startSteps()

	return m.ImportStatus(ctx)
}

// ResumeSteps continues the steps after the import when the panel starts
// in the middle of them, for example after a restart.
func (m RPCInstanceMigration) ResumeSteps(ctx context.Context) {
	if row, err := m.state(ctx); err == nil && m.stepsDue(row) {
		m.startSteps()
	}
}

func (m RPCInstanceMigration) stepsDue(row store.InstanceMigration) bool {
	if row.Role != store.InstanceTarget || m.Sites == nil || m.Runner == nil {
		return false
	}

	switch row.State {
	case store.InstanceImported:
		return true
	case store.InstanceSitesReady:
		return m.Files != nil
	case store.InstanceCopied:
		return m.Files != nil && m.finalDue()
	}

	return false
}

// startSteps runs the steps the migration row is due for, one after the
// other, and records each outcome in the row. A failed step stops the run
// with its error in the row; Resume starts it again.
func (m RPCInstanceMigration) startSteps() {
	m.Runner.start(func(ctx context.Context) {
		for m.runStep(ctx) {
		}
	})
}

// runStep runs the step the row is due for; true when it went through and
// the next one may follow.
func (m RPCInstanceMigration) runStep(ctx context.Context) bool {
	row, err := m.state(ctx)
	if err != nil || !m.stepsDue(row) {
		return false
	}

	name, next, step := instanceStepSites, store.InstanceSitesReady, m.buildSites

	switch row.State {
	case store.InstanceSitesReady:
		name, next, step = instanceStepFiles, store.InstanceCopied, m.copyFiles
	case store.InstanceCopied:
		name, next, step = instanceStepFinal, store.InstanceCopied, m.runFinal
	}

	err = step(ctx, m.Runner.begin(name))

	// The record goes in also when the panel stops during the step.
	wctx := context.WithoutCancel(ctx)

	now, rerr := m.state(wctx)
	if rerr != nil || now.Role != store.InstanceTarget || now.State != row.State {
		return false
	}

	now.Error = ""
	if err != nil {
		now.Error = rowError(name + ": " + err.Error())

		if m.Runner.Log != nil {
			m.Runner.Log.ErrorContext(wctx, "instance migration step failed", "step", name, "err", err)
		}
	} else {
		now.State = next
	}

	if serr := m.Panel.SetInstanceMigrationState(wctx, now, time.Now()); serr != nil {
		if m.Runner.Log != nil {
			m.Runner.Log.ErrorContext(wctx, "record the instance migration step", "step", name, "err", serr)
		}

		return false
	}

	return err == nil && ctx.Err() == nil
}

// buildSites takes the fetched certificates over if any still wait, then
// builds the sites.
func (m RPCInstanceMigration) buildSites(ctx context.Context, progress hosting.MaterializeProgress) error {
	if _, err := m.adoptCerts(ctx); err != nil && !isAgentCode(err, agentrpc.CodeNotFound) {
		return err
	}

	return m.Sites.MaterializeImported(ctx, progress)
}

// maxRowError keeps an error within the column (migration 0087).
const maxRowError = 2000

func rowError(s string) string {
	if len(s) <= maxRowError {
		return s
	}

	cut := maxRowError
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}

	return s[:cut] + "…"
}

func isAgentCode(err error, code string) bool {
	var ae *agentrpc.Error

	return errors.As(err, &ae) && ae.Code == code
}
