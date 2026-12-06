// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/statefile"
	"github.com/maki-it/hostashi/internal/store"
)

// instanceStepFinal is the final sync: the copy of the chosen sites runs
// again, after the old server shows their maintenance page (ADR-0094
// Decision 4 and Addendum 1). The old panel is frozen since the first
// pass, so only files and databases change.
const instanceStepFinal = "final"

// finalFile keeps the final sync's progress in the import directory, so a
// restart of the panel picks it up; maxFinalFile bounds it.
const (
	finalFile    = "final-sync.json"
	maxFinalFile = 1 << 20
)

// Errors of the final sync.
var (
	errFinalNotDue  = errors.New("the final sync runs after every site was copied once and before the close")
	errFinalRunning = errors.New("a step of the migration is running; wait until it ends")
	errFinalSite    = errors.New("the old server has no such site")
)

// finalSync is the content of finalFile: the sites the run that started
// at Started still copies, and when each site's last final sync ended.
type finalSync struct {
	Started time.Time            `json:"started,omitzero"`
	Pending []string             `json:"pending"`
	Synced  map[string]time.Time `json:"synced"`
}

// InstanceFinalStatus is the final sync as the status shows it: Total
// sites, those synced with the end of their last sync, those still to
// copy in the current run.
type InstanceFinalStatus struct {
	Total   int                  `json:"total"`
	Synced  map[string]time.Time `json:"synced"`
	Pending []string             `json:"pending"`
}

func (m RPCInstanceMigration) readFinal() (finalSync, error) {
	f := finalSync{Pending: []string{}, Synced: map[string]time.Time{}}

	raw, err := statefile.Read(m.ImportDir, finalFile, uint32(os.Geteuid()), maxFinalFile) //nolint:gosec // uids fit in uint32
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}

	if err != nil {
		return f, err
	}

	if err := json.Unmarshal(raw, &f); err != nil {
		return f, fmt.Errorf("%s: %w", finalFile, err)
	}

	if f.Pending == nil {
		f.Pending = []string{}
	}

	if f.Synced == nil {
		f.Synced = map[string]time.Time{}
	}

	return f, nil
}

func (m RPCInstanceMigration) writeFinal(f finalSync) error {
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}

	if len(raw) > maxFinalFile {
		return fmt.Errorf("%s would be larger than %d bytes", finalFile, maxFinalFile)
	}

	return statefile.Write(m.ImportDir, finalFile, raw)
}

// finalDue reports whether a final sync waits to run.
func (m RPCInstanceMigration) finalDue() bool {
	f, err := m.readFinal()

	return err == nil && len(f.Pending) > 0
}

// StartFinal implements InstanceMigration: the copy of sites, or of every
// site when sites is empty, runs again in the background. Each site is
// synced once its new copy and the loads of its databases are done.
func (m RPCInstanceMigration) StartFinal(ctx context.Context, sites []string) (InstanceImportStatus, error) {
	row, err := m.state(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if row.Role != store.InstanceTarget || row.State != store.InstanceCopied || m.Files == nil || m.Runner == nil {
		return InstanceImportStatus{}, errFinalNotDue
	}

	if m.Runner.snapshot().Running {
		return InstanceImportStatus{}, errFinalRunning
	}

	plan, err := m.copyPlan(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	names := make([]string, len(plan))
	for i, s := range plan {
		names[i] = s.site
	}

	if len(sites) == 0 {
		sites = names
	}

	for _, s := range sites {
		if !slices.Contains(names, s) {
			return InstanceImportStatus{}, fmt.Errorf("%w: %q", errFinalSite, s)
		}
	}

	f, err := m.readFinal()
	if err != nil {
		return InstanceImportStatus{}, err
	}

	for _, s := range sites {
		if !slices.Contains(f.Pending, s) {
			f.Pending = append(f.Pending, s)
		}
	}

	f.Started = time.Now()
	if err := m.writeFinal(f); err != nil {
		return InstanceImportStatus{}, err
	}

	m.startSteps()

	return m.ImportStatus(ctx)
}

// runFinal is the final sync step: a new copy of every pending site. The
// sites that went through move to Synced, also when others failed.
func (m RPCInstanceMigration) runFinal(ctx context.Context, progress hosting.MaterializeProgress) error {
	f, err := m.readFinal()
	if err != nil {
		return err
	}

	only := map[string]bool{}
	for _, s := range f.Pending {
		only[s] = true
	}

	sites, err := m.copySites(ctx, progress, only, f.Started)

	f.Pending = []string{}
	ended := time.Now()

	for _, s := range sites {
		switch {
		case s.done:
			f.Synced[s.site] = ended
		case only[s.site]:
			f.Pending = append(f.Pending, s.site)
		}
	}

	// Failed sites leave the run: Pending only holds what a restart of the
	// panel still has to do, and StartFinal tries the failed ones again.
	if err != nil && ctx.Err() == nil {
		f.Pending = []string{}
	}

	if werr := m.writeFinal(f); werr != nil {
		return errors.Join(err, werr)
	}

	return err
}

// finalStatus is the final sync for the status, once the first pass is
// done.
func (m RPCInstanceMigration) finalStatus(ctx context.Context) (*InstanceFinalStatus, error) {
	plan, err := m.copyPlan(ctx)
	if err != nil {
		return nil, err
	}

	f, err := m.readFinal()
	if err != nil {
		return nil, err
	}

	return &InstanceFinalStatus{Total: len(plan), Synced: f.Synced, Pending: f.Pending}, nil
}
