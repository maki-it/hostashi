// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/cpimport"
	"github.com/maki-it/hostashi/internal/cpscan"
	"github.com/maki-it/hostashi/internal/cpsource"
)

var errNoCloudPanel = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the CloudPanel import is not available on this server"}

// registerCloudPanel serves cloudpanel.source.* (ADR-0026). The private key
// stays in the agent; answers carry only the public key and fingerprints.
func registerCloudPanel(s *agentrpc.Server, src *cpsource.Source, imp *cpimport.Agent, sc *cpscan.Agent) {
	agentrpc.Handle(s, agentapi.CloudPanelSourceGet, func(_ context.Context, _ agentrpc.Caller, _ agentapi.CloudPanelSourceGetRequest) (agentapi.CloudPanelSourceInfo, error) {
		if src == nil {
			return agentapi.CloudPanelSourceInfo{}, errNoCloudPanel
		}

		info, err := src.Get()

		return info, mapCloudPanelError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelSourceSet, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelSourceSetRequest) (agentapi.CloudPanelSourceInfo, error) {
		if src == nil {
			return agentapi.CloudPanelSourceInfo{}, errNoCloudPanel
		}

		info, err := src.Set(req.Source)

		return info, mapCloudPanelError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelHostKey, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelHostKeyRequest) (agentapi.CloudPanelSourceInfo, error) {
		if src == nil {
			return agentapi.CloudPanelSourceInfo{}, errNoCloudPanel
		}

		info, err := src.SetHostKey(req.Key)

		return info, mapCloudPanelError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelSourceDelete, func(_ context.Context, _ agentrpc.Caller, _ agentapi.CloudPanelSourceDeleteRequest) (agentapi.CloudPanelSourceInfo, error) {
		if src == nil {
			return agentapi.CloudPanelSourceInfo{}, errNoCloudPanel
		}

		info, err := src.Delete()

		return info, mapCloudPanelError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelSourceDB, func(_ context.Context, _ agentrpc.Caller, _ agentapi.CloudPanelDBRequest) (agentapi.CloudPanelDBCredentials, error) {
		if src == nil {
			return agentapi.CloudPanelDBCredentials{}, errNoCloudPanel
		}

		c, err := src.GenerateDB()

		return c, mapCloudPanelError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelImportStart, func(ctx context.Context, _ agentrpc.Caller, req agentapi.CloudPanelImportRequest) (agentapi.CloudPanelImport, error) {
		if imp == nil {
			return agentapi.CloudPanelImport{}, errNoCloudPanel
		}

		r, err := imp.Start(ctx, req)

		return r, mapImportError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelImportList, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelImportListRequest) (agentapi.CloudPanelImports, error) {
		if imp == nil {
			return agentapi.CloudPanelImports{}, errNoCloudPanel
		}

		list, err := imp.List(req.Site)

		return agentapi.CloudPanelImports{Imports: list}, mapImportError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelActivate, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelActivateRequest) (agentapi.CloudPanelActivated, error) {
		if imp == nil {
			return agentapi.CloudPanelActivated{}, errNoCloudPanel
		}

		r, err := imp.Activate(req.Site)

		return r, mapImportError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelLeftovers, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelLeftoversRequest) (agentapi.CloudPanelLeftoverList, error) {
		if imp == nil {
			return agentapi.CloudPanelLeftoverList{}, errNoCloudPanel
		}

		l, err := imp.Leftovers(req.Site)

		return agentapi.CloudPanelLeftoverList{Leftovers: l}, mapImportError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelLeftoversRm, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelLeftoversRemoveRequest) (agentapi.CloudPanelLeftoversRemoved, error) {
		if imp == nil {
			return agentapi.CloudPanelLeftoversRemoved{}, errNoCloudPanel
		}

		r, err := imp.RemoveLeftovers(req.Site, req.Paths)

		return agentapi.CloudPanelLeftoversRemoved{Removed: r}, mapImportError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelImportGet, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelImportGetRequest) (agentapi.CloudPanelImport, error) {
		if imp == nil {
			return agentapi.CloudPanelImport{}, errNoCloudPanel
		}

		r, err := imp.Get(req.ID)

		return r, mapImportError(err)
	})

	registerCloudPanelScan(s, sc)
}

func mapImportError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, cpimport.ErrInvalid):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	case errors.Is(err, cpimport.ErrNotReady):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "set up the old server and confirm its host key first"}
	case errors.Is(err, cpimport.ErrNothingImported):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "import the site's files first"}
	case errors.Is(err, cpimport.ErrNoDBUser):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: err.Error()}
	case errors.Is(err, cpimport.ErrNoSite), errors.Is(err, cpimport.ErrNotFound), errors.Is(err, cpimport.ErrNoDatabase):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: err.Error()}
	case errors.Is(err, cpimport.ErrBusy):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "an import is in progress"}
	default:
		return mapCloudPanelError(err)
	}
}

func mapCloudPanelError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, agentapi.ErrSourceInvalid):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	case errors.Is(err, cpsource.ErrBadHostKey):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "host key must be one Ed25519, ECDSA or RSA (3072 bits or more) public key"}
	case errors.Is(err, cpsource.ErrNotSet), errors.Is(err, cpsource.ErrNotReady):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "set the old server's address first"}
	default:
		return err
	}
}

// registerCloudPanelScan serves cloudpanel.scan.* (ADR-0026 Addendum 1).
// The report can hold passwords from the old server; it leaves the agent
// only through cloudpanel.scan.read, to the panel, which stores it like an
// upload and then removes it here.
func registerCloudPanelScan(s *agentrpc.Server, sc *cpscan.Agent) {
	agentrpc.Handle(s, agentapi.CloudPanelScanStart, func(ctx context.Context, _ agentrpc.Caller, req agentapi.CloudPanelScanRequest) (agentapi.CloudPanelScan, error) {
		if sc == nil {
			return agentapi.CloudPanelScan{}, errNoCloudPanel
		}

		r, err := sc.Start(ctx, req)

		return r, mapCloudPanelScanError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelScanGet, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelScanGetRequest) (agentapi.CloudPanelScan, error) {
		if sc == nil {
			return agentapi.CloudPanelScan{}, errNoCloudPanel
		}

		r, err := sc.Get(req.ID)

		return r, mapCloudPanelScanError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelScanRead, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelScanReadRequest) (agentapi.CloudPanelScanChunk, error) {
		if sc == nil {
			return agentapi.CloudPanelScanChunk{}, errNoCloudPanel
		}

		c, err := sc.Read(req.ID, req.Offset)

		return c, mapCloudPanelScanError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelScanRemove, func(_ context.Context, _ agentrpc.Caller, req agentapi.CloudPanelScanGetRequest) (agentapi.CloudPanelScan, error) {
		if sc == nil {
			return agentapi.CloudPanelScan{}, errNoCloudPanel
		}

		r, err := sc.Remove(req.ID)

		return r, mapCloudPanelScanError(err)
	})

	agentrpc.Handle(s, agentapi.CloudPanelScanList, func(_ context.Context, _ agentrpc.Caller, _ agentapi.CloudPanelScanListRequest) (agentapi.CloudPanelScans, error) {
		if sc == nil {
			return agentapi.CloudPanelScans{}, errNoCloudPanel
		}

		all, err := sc.List()

		return agentapi.CloudPanelScans{Scans: all}, mapCloudPanelScanError(err)
	})
}

func mapCloudPanelScanError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, cpscan.ErrInvalid):
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	case errors.Is(err, cpscan.ErrNotReady):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "set up the old server and confirm its host key first"}
	case errors.Is(err, cpscan.ErrNoReport):
		return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: err.Error()}
	case errors.Is(err, cpscan.ErrNotFound):
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: err.Error()}
	case errors.Is(err, cpscan.ErrBusy):
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "a scan is in progress"}
	default:
		return mapCloudPanelError(err)
	}
}
