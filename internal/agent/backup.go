// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/resticctl"
)

// openBackup builds the backup side with the fixed paths of a server.
func openBackup() *backup.Agent {
	h, _ := os.Hostname()

	return &backup.Agent{Units: resticctl.Units{}, Host: strings.ToLower(h)}
}

var errNoBackup = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "backups are not available on this server"}

func registerBackup(s *agentrpc.Server, b *backup.Agent) {
	agentrpc.Handle(s, agentapi.BackupGet, func(_ context.Context, _ agentrpc.Caller, _ agentapi.BackupGetRequest) (agentapi.BackupInfo, error) {
		if b == nil {
			return agentapi.BackupInfo{}, errNoBackup
		}

		info, err := b.Get()

		return info, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupSet, func(ctx context.Context, _ agentrpc.Caller, req agentapi.BackupSetRequest) (agentapi.BackupInfo, error) {
		if b == nil {
			return agentapi.BackupInfo{}, errNoBackup
		}

		info, err := b.Set(ctx, req.Settings)

		return info, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupHostKey, func(ctx context.Context, _ agentrpc.Caller, req agentapi.BackupHostKeyRequest) (agentapi.BackupInfo, error) {
		if b == nil {
			return agentapi.BackupInfo{}, errNoBackup
		}

		info, err := b.SetHostKey(ctx, req.Key)

		return info, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupTestStart, func(ctx context.Context, _ agentrpc.Caller, req agentapi.BackupTestRequest) (agentapi.BackupTest, error) {
		if b == nil {
			return agentapi.BackupTest{}, errNoBackup
		}

		st, err := b.StartTest(ctx, req.Target)

		return st, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupTestGet, func(_ context.Context, _ agentrpc.Caller, _ agentapi.BackupTestGetRequest) (agentapi.BackupTest, error) {
		if b == nil {
			return agentapi.BackupTest{}, errNoBackup
		}

		st, err := b.TestResult()

		return st, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupRun, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.BackupRunRequest) (agentapi.BackupRunResponse, error) {
		if b == nil {
			return agentapi.BackupRunResponse{}, errNoBackup
		}

		return agentapi.BackupRunResponse{}, mapBackupError(b.StartRun(ctx))
	})

	agentrpc.Handle(s, agentapi.BackupSiteRunStart, func(ctx context.Context, _ agentrpc.Caller, req agentapi.BackupSiteRunRequest) (agentapi.BackupSiteRun, error) {
		if b == nil {
			return agentapi.BackupSiteRun{}, errNoBackup
		}

		r, err := b.StartSiteRun(ctx, req)

		return r, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupSiteRunGet, func(_ context.Context, _ agentrpc.Caller, req agentapi.BackupSiteRunGetRequest) (agentapi.BackupSiteRun, error) {
		if b == nil {
			return agentapi.BackupSiteRun{}, errNoBackup
		}

		r, err := b.GetSiteRun(req.ID)

		return r, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupStatusGet, func(_ context.Context, _ agentrpc.Caller, _ agentapi.BackupStatusRequest) (agentapi.BackupStatus, error) {
		if b == nil {
			return agentapi.BackupStatus{}, errNoBackup
		}

		st, err := b.Status()

		return st, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupSnapshots, func(_ context.Context, _ agentrpc.Caller, req agentapi.BackupSnapshotsRequest) (agentapi.BackupSnapshotsResponse, error) {
		if b == nil {
			return agentapi.BackupSnapshotsResponse{}, errNoBackup
		}

		snaps, err := b.Snapshots(req.Site)

		return agentapi.BackupSnapshotsResponse{Snapshots: snaps}, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupSites, func(_ context.Context, _ agentrpc.Caller, _ agentapi.BackupSitesRequest) (agentapi.BackupSitesResponse, error) {
		if b == nil {
			return agentapi.BackupSitesResponse{}, errNoBackup
		}

		all, err := b.SnapshotSites()
		if err != nil {
			return agentapi.BackupSitesResponse{}, mapBackupError(err)
		}

		marks, err := b.Marks()

		return agentapi.BackupSitesResponse{Sites: all, Marks: marks}, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupForget, func(_ context.Context, _ agentrpc.Caller, req agentapi.BackupForgetRequest) (agentapi.BackupForgetResponse, error) {
		if b == nil {
			return agentapi.BackupForgetResponse{}, errNoBackup
		}

		marks, err := b.Forget(req)

		return agentapi.BackupForgetResponse{Marks: marks}, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupExclude, func(_ context.Context, _ agentrpc.Caller, req agentapi.BackupExcludeRequest) (agentapi.BackupExcludeResponse, error) {
		if b == nil {
			return agentapi.BackupExcludeResponse{}, errNoBackup
		}

		x, err := b.Exclude(req)

		return agentapi.BackupExcludeResponse{Excluded: x}, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupRestoreStart, func(ctx context.Context, _ agentrpc.Caller, req agentapi.BackupRestoreRequest) (agentapi.BackupRestore, error) {
		if b == nil {
			return agentapi.BackupRestore{}, errNoBackup
		}

		r, err := b.StartRestoreRequest(ctx, req)

		return r, mapBackupError(err)
	})

	agentrpc.Handle(s, agentapi.BackupRestoreGet, func(_ context.Context, _ agentrpc.Caller, req agentapi.BackupRestoreGetRequest) (agentapi.BackupRestore, error) {
		if b == nil {
			return agentapi.BackupRestore{}, errNoBackup
		}

		r, err := b.GetRestore(req.ID)

		return r, mapBackupError(err)
	})
}

// mapBackupError gives the caller fixed messages; details stay in the log.
func mapBackupError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, backup.ErrInvalid):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	case errors.Is(err, backup.ErrBadHostKey):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "host key must be one Ed25519, ECDSA or RSA (3072 bits or more) public key"}
	case errors.Is(err, backup.ErrNotReady):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "set a backup target and confirm its host key first"}
	case errors.Is(err, backup.ErrRunning):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "a backup run is in progress"}
	case errors.Is(err, backup.ErrTestRunning):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "a connection test is in progress"}
	case errors.Is(err, backup.ErrRestoreBusy):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "a restore is in progress"}
	case errors.Is(err, backup.ErrSiteNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no such site"}
	case errors.Is(err, backup.ErrSnapshotNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no such snapshot of this site in the last run's list"}
	case errors.Is(err, backup.ErrSourceExists):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "the snapshot's site still exists; restore it into that site"}
	case errors.Is(err, backup.ErrTargetNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no such site to restore into"}
	case errors.Is(err, backup.ErrReplaceExternal):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: agentapi.ReplaceExternalMessage}
	case errors.Is(err, backup.ErrNotOneBackup):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: agentapi.NotOneBackupMessage}
	case errors.Is(err, backup.ErrNoSpace):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: err.Error()}
	case errors.Is(err, backup.ErrSiteExcluded):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: agentapi.SiteExcludedMessage}
	case errors.Is(err, backup.ErrSiteRunBusy):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "a backup of a site is in progress"}
	case errors.Is(err, backup.ErrSiteRunNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no such backup of a site"}
	case tooSoon(err) != nil:
		// The panel reads the time after the prefix.
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: agentapi.SiteRunTooSoonPrefix + tooSoon(err).Next.UTC().Format(time.RFC3339)}
	case errors.Is(err, backup.ErrRestoreNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no such restore"}
	default:
		return err
	}
}

func tooSoon(err error) *backup.TooSoonError {
	var ts *backup.TooSoonError
	if errors.As(err, &ts) {
		return ts
	}

	return nil
}
