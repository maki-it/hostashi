// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/store"
)

// Errors of the close.
var (
	errCloseNotDue = errors.New("the migration is closed after the final sync; it is not at that point")
	errNotSynced   = errors.New("some sites have had no final sync")
)

// CloseImport implements InstanceMigration: once every site went through
// the final sync, the new server takes over (ADR-0094 Decision 4, step
// 5). The backup configuration from the old server becomes this server's,
// the hold ends (certificates, cron jobs and operations emails start), and
// what the migration left is removed. A failure before the hold ends
// leaves the migration open; a failed clean-up after it is a warning.
func (m RPCInstanceMigration) CloseImport(ctx context.Context) (InstanceImportStatus, error) {
	row, err := m.state(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	if row.Role != store.InstanceTarget || row.State != store.InstanceCopied || m.Runner == nil {
		return InstanceImportStatus{}, errCloseNotDue
	}

	if m.Runner.snapshot().Running {
		return InstanceImportStatus{}, errFinalRunning
	}

	plan, err := m.copyPlan(ctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	f, err := m.readFinal()
	if err != nil {
		return InstanceImportStatus{}, err
	}

	var missing []string

	for _, s := range plan {
		if _, ok := f.Synced[s.site]; !ok || slices.Contains(f.Pending, s.site) {
			missing = append(missing, s.site)
		}
	}

	if len(missing) > 0 {
		named := missing
		if len(named) > maxNamedFailures {
			named = named[:maxNamedFailures]
		}

		return InstanceImportStatus{}, fmt.Errorf("%w: %d of %d (%s)", errNotSynced, len(missing), len(plan), strings.Join(named, ", "))
	}

	// The old server's backup target goes first: a server with a target of
	// its own stays held until the person settles it.
	if _, err := m.jobs().AdoptBackup(ctx); err != nil && !isAgentCode(err, agentrpc.CodeNotFound) {
		return InstanceImportStatus{}, fmt.Errorf("backup configuration: %w", err)
	}

	row.State, row.Error = store.InstanceClosed, ""
	if err := m.Panel.SetInstanceMigrationState(ctx, row, time.Now()); err != nil {
		return InstanceImportStatus{}, err
	}

	// From here on the migration is closed; the rest is tidying up.
	wctx := context.WithoutCancel(ctx)
	warnings := []string{}

	if m.Sites != nil {
		if err := m.Sites.SyncCron(wctx); err != nil {
			warnings = append(warnings, "cron jobs: "+err.Error())
		}
	}

	for _, s := range plan {
		if err := m.jobs().RemoveDumps(wctx, s.site); err != nil {
			warnings = append(warnings, "dumps of "+s.site+": "+err.Error())
		}
	}

	if err := m.removeImportFiles([]string{finalFile, instancemig.ManifestFile}); err != nil {
		warnings = append(warnings, "import directory: "+err.Error())
	}

	if _, err := m.jobs().DeleteSource(wctx); err != nil {
		warnings = append(warnings, "key for the old server: "+err.Error())
	}

	st, err := m.ImportStatus(wctx)
	if err != nil {
		return InstanceImportStatus{}, err
	}

	st.Warnings = warnings

	return st, nil
}

// RemoveDumps removes the dumps the copies left in a site's home.
func (j rpcImportJobs) RemoveDumps(ctx context.Context, site string) error {
	_, err := agentapi.CloudPanelLeftoversRm.Call(ctx, j.c, agentapi.CloudPanelLeftoversRemoveRequest{
		Site: site, Paths: []string{agentapi.CloudPanelImportDBDir},
	})

	return err
}

// AdoptBackup makes the fetched backup configuration this server's.
func (j rpcImportJobs) AdoptBackup(ctx context.Context) (agentapi.BackupInfo, error) {
	return agentapi.InstanceBackupAdopt.Call(ctx, j.c, agentapi.InstanceBackupAdoptRequest{})
}

// DeleteSource forgets the old server and this server's key for it.
func (j rpcImportJobs) DeleteSource(ctx context.Context) (agentapi.InstanceSourceInfo, error) {
	return agentapi.InstanceSourceDelete.Call(ctx, j.c, agentapi.InstanceSourceDeleteRequest{})
}
