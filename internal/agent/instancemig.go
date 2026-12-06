// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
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
