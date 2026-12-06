// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/cpsource"
	"github.com/maki-it/hostashi/internal/migratekey"
)

var errNoInstanceMigration = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "instance migration is not available on this server"}

// registerInstanceMigration serves instance.migration.* (ADR-0094) on the
// old server: one locked key line for the new server, from one address
// and with an expiry time sshd enforces.
func registerInstanceMigration(s *agentrpc.Server, keys *migratekey.Keys) {
	agentrpc.Handle(s, agentapi.InstanceMigrationAllow, func(_ context.Context, _ agentrpc.Caller, req agentapi.InstanceMigrationAllowRequest) (agentapi.InstanceMigrationGrant, error) {
		if keys == nil {
			return agentapi.InstanceMigrationGrant{}, errNoInstanceMigration
		}

		g, err := keys.Allow(req)

		return g, mapMigrationError(err)
	})

	agentrpc.Handle(s, agentapi.InstanceMigrationGet, func(_ context.Context, _ agentrpc.Caller, _ agentapi.InstanceMigrationGetRequest) (agentapi.InstanceMigrationGrant, error) {
		if keys == nil {
			return agentapi.InstanceMigrationGrant{}, errNoInstanceMigration
		}

		return keys.Get()
	})

	agentrpc.Handle(s, agentapi.InstanceMigrationRevoke, func(_ context.Context, _ agentrpc.Caller, _ agentapi.InstanceMigrationRevokeRequest) (agentapi.InstanceMigrationGrant, error) {
		if keys == nil {
			return agentapi.InstanceMigrationGrant{}, errNoInstanceMigration
		}

		return keys.Revoke()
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
