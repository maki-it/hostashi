// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/backup"
	"github.com/maki-it/hostashi/internal/certs"
	"github.com/maki-it/hostashi/internal/cpimport"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/instancemig"
	"github.com/maki-it/hostashi/internal/mariadb"
	"github.com/maki-it/hostashi/internal/migratekey"
)

var errNoInstanceMigration = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "instance migration is not available on this server"}

// registerInstanceMigration serves instance.migration.* (ADR-0094) on the
// old server: one locked key line for the new server, from one address
// and with an expiry time sshd enforces.
func registerInstanceMigration(s *agentrpc.Server, keys *migratekey.Keys) {
	agentrpc.Handle(s, agentapi.InstanceMigrationAllow, func(ctx context.Context, _ agentrpc.Caller, req agentapi.InstanceMigrationAllowRequest) (agentapi.InstanceMigrationGrant, error) {
		if keys == nil {
			return agentapi.InstanceMigrationGrant{}, errNoInstanceMigration
		}

		g, err := keys.Allow(ctx, req)

		return g, mapMigrationError(err)
	})

	agentrpc.Handle(s, agentapi.InstanceMigrationGet, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.InstanceMigrationGetRequest) (agentapi.InstanceMigrationGrant, error) {
		if keys == nil {
			return agentapi.InstanceMigrationGrant{}, errNoInstanceMigration
		}

		return keys.Get(ctx)
	})

	agentrpc.Handle(s, agentapi.InstanceMigrationRevoke, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.InstanceMigrationRevokeRequest) (agentapi.InstanceMigrationGrant, error) {
		if keys == nil {
			return agentapi.InstanceMigrationGrant{}, errNoInstanceMigration
		}

		return keys.Revoke(ctx)
	})
}

func mapMigrationError(err error) error {
	if errors.Is(err, agentapi.ErrMigrationRejected) {
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	}

	return err
}

// registerInstanceSource serves instance.source.* (ADR-0094) on the new
// server: its key, the old server's address and pinned host key, kept like
// the CloudPanel source in a directory of their own. Answers carry the
// migration code (the public key) and fingerprints, never the private key.
func registerInstanceSource(s *agentrpc.Server, src *cpsource.Source) {
	agentrpc.Handle(s, agentapi.InstanceSourceGet, func(_ context.Context, _ agentrpc.Caller, _ agentapi.InstanceSourceGetRequest) (agentapi.InstanceSourceInfo, error) {
		if src == nil {
			return agentapi.InstanceSourceInfo{}, errNoInstanceMigration
		}

		return instanceSourceInfo(src.Get())
	})

	agentrpc.Handle(s, agentapi.InstanceSourceSet, func(_ context.Context, _ agentrpc.Caller, req agentapi.InstanceSourceSetRequest) (agentapi.InstanceSourceInfo, error) {
		if src == nil {
			return agentapi.InstanceSourceInfo{}, errNoInstanceMigration
		}

		return instanceSourceInfo(src.Set(agentapi.CloudPanelSource{Host: req.Host, Port: req.Port}))
	})

	agentrpc.Handle(s, agentapi.InstanceSourceHostKey, func(_ context.Context, _ agentrpc.Caller, req agentapi.InstanceSourceHostKeyRequest) (agentapi.InstanceSourceInfo, error) {
		if src == nil {
			return agentapi.InstanceSourceInfo{}, errNoInstanceMigration
		}

		return instanceSourceInfo(src.SetHostKey(req.Key))
	})

	agentrpc.Handle(s, agentapi.InstanceSourceDelete, func(_ context.Context, _ agentrpc.Caller, _ agentapi.InstanceSourceDeleteRequest) (agentapi.InstanceSourceInfo, error) {
		if src == nil {
			return agentapi.InstanceSourceInfo{}, errNoInstanceMigration
		}

		return instanceSourceInfo(src.Delete())
	})
}

func instanceSourceInfo(in agentapi.CloudPanelSourceInfo, err error) (agentapi.InstanceSourceInfo, error) {
	if err != nil {
		return agentapi.InstanceSourceInfo{}, mapCloudPanelError(err)
	}

	if in.Source == nil {
		return agentapi.InstanceSourceInfo{}, nil
	}

	code, err := agentapi.EncodeMigrationCode(in.PublicKey)
	if err != nil {
		return agentapi.InstanceSourceInfo{}, err
	}

	return agentapi.InstanceSourceInfo{
		Host: in.Source.Host, Port: in.Source.Port, Code: code, HostKey: in.HostKey, Ready: in.Ready,
	}, nil
}

// registerInstanceImport serves instance.import.* (ADR-0094) on the new
// server: start the job that fetches the old panel's state and seals its
// secrets again, and read its record; and instance.certs.adopt, which
// makes the certificate pairs the job fetched live.
func registerInstanceImport(s *agentrpc.Server, imp *instancemig.ImportAgent, st *certs.Store, b *backup.Agent) {
	agentrpc.Handle(s, agentapi.InstanceBackupAdopt, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.InstanceBackupAdoptRequest) (agentapi.BackupInfo, error) {
		if imp == nil || b == nil {
			return agentapi.BackupInfo{}, errNoInstanceMigration
		}

		var info agentapi.BackupInfo

		err := imp.AdoptBackup(func(dir string) error {
			var err error

			info, err = b.Adopt(ctx, dir)

			return err
		})

		switch {
		case errors.Is(err, backup.ErrConfigured):
			return agentapi.BackupInfo{}, &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "this server has a backup target of its own; the old server's configuration is kept apart"}
		case errors.Is(err, backup.ErrInvalid):
			return agentapi.BackupInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the old server's backup settings do not pass the checks of this version"}
		case err != nil:
			return agentapi.BackupInfo{}, mapInstanceImportError(err)
		}

		return info, nil
	})

	agentrpc.Handle(s, agentapi.InstanceCertsAdopt, func(_ context.Context, _ agentrpc.Caller, req agentapi.InstanceCertsAdoptRequest) (agentapi.InstanceCertsAdopted, error) {
		if imp == nil || st == nil {
			return agentapi.InstanceCertsAdopted{}, errNoInstanceMigration
		}

		r, err := imp.AdoptCerts(st, req.Names)

		return r, mapInstanceImportError(err)
	})

	agentrpc.Handle(s, agentapi.InstanceImportStart, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.InstanceImportStartRequest) (agentapi.InstanceImport, error) {
		if imp == nil {
			return agentapi.InstanceImport{}, errNoInstanceMigration
		}

		r, err := imp.Start(ctx)

		return r, mapInstanceImportError(err)
	})

	agentrpc.Handle(s, agentapi.InstanceImportGet, func(_ context.Context, _ agentrpc.Caller, _ agentapi.InstanceImportGetRequest) (agentapi.InstanceImport, error) {
		if imp == nil {
			return agentapi.InstanceImport{}, errNoInstanceMigration
		}

		r, err := imp.Get()

		return r, mapInstanceImportError(err)
	})
}

func mapInstanceImportError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, instancemig.ErrNotReady):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "pair this server with the old one first: its address and host key are missing"}
	case errors.Is(err, instancemig.ErrBusy):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "an import is in progress"}
	case errors.Is(err, instancemig.ErrNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no import has run yet"}
	case errors.Is(err, instancemig.ErrNoBackup):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no backup configuration fetched from the old server waits"}
	case errors.Is(err, instancemig.ErrNoCerts):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "no certificates fetched from the old server wait"}
	default:
		return err
	}
}

// instanceFilesKeep keeps a record per site and run: the first copy and
// the final sync of up to 2000 sites.
const instanceFilesKeep = 4096

// registerInstanceFiles serves instance.files.* (ADR-0094) on the new
// server: copy a site's whole home and databases from the old server,
// and list the copies; and instance.db.adopt, which gives the site's
// database users here the password hashes a copy read there.
func registerInstanceFiles(s *agentrpc.Server, imp *cpimport.Agent, db *mariadb.Manager) {
	agentrpc.Handle(s, agentapi.InstanceDBAdopt, func(ctx context.Context, _ agentrpc.Caller, req agentapi.InstanceDBAdoptRequest) (agentapi.InstanceDBAdopted, error) {
		if imp == nil || db == nil {
			return agentapi.InstanceDBAdopted{}, errNoInstanceMigration
		}

		users, err := imp.AdoptAccounts(req.Site, func(a agentapi.InstanceDBAccount) error {
			return db.AdoptUser(ctx, req.Site, a)
		})
		if errors.Is(err, cpimport.ErrNoAccounts) {
			return agentapi.InstanceDBAdopted{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: err.Error()}
		}

		if err != nil {
			return agentapi.InstanceDBAdopted{Users: users}, mapDBError(err)
		}

		return agentapi.InstanceDBAdopted{Users: users}, nil
	})

	agentrpc.Handle(s, agentapi.InstanceFilesStart, func(ctx context.Context, _ agentrpc.Caller, req agentapi.InstanceFilesRequest) (agentapi.CloudPanelImport, error) {
		if imp == nil {
			return agentapi.CloudPanelImport{}, errNoInstanceMigration
		}

		r, err := imp.StartHome(ctx, req)

		return r, mapImportError(err)
	})

	agentrpc.Handle(s, agentapi.InstanceFilesList, func(_ context.Context, _ agentrpc.Caller, _ agentapi.InstanceFilesListRequest) (agentapi.InstanceFilesCopies, error) {
		if imp == nil {
			return agentapi.InstanceFilesCopies{}, errNoInstanceMigration
		}

		list, err := imp.List("")

		return agentapi.InstanceFilesCopies{Copies: list}, mapImportError(err)
	})
}
