// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/auth"
	"github.com/maki-it/hostashi/internal/cpmigrate"
	"github.com/maki-it/hostashi/internal/openapi"
)

// collectTimeout bounds reading a report from the agent in chunks: a
// report of the 16 MiB limit takes some 400 agent calls.
const collectTimeout = 2 * time.Minute

// cloudPanelScanRequest starts a scan of the old server.
type cloudPanelScanRequest struct {
	// SkipUsage leaves out measuring each site's home, which reads every
	// directory below it.
	SkipUsage bool `json:"skipUsage,omitempty"`
}

func cpScanFail(log *slog.Logger, w http.ResponseWriter, err error, what string) {
	var ae *agentrpc.Error

	switch {
	case errors.Is(err, cpmigrate.ErrNoScanner):
		writeError(w, http.StatusNotImplemented, "unavailable", "scanning the old server is not available on this panel")
	case errors.Is(err, cpmigrate.ErrNotFound), errors.As(err, &ae) && ae.Code == agentrpc.CodeNotFound:
		writeError(w, http.StatusNotFound, "not_found", "no such scan")
	case errors.Is(err, cpmigrate.ErrScanState):
		writeError(w, http.StatusConflict, "scan_not_done", "the scan has not finished or its report was already collected")
	case errors.Is(err, cpmigrate.ErrScanReport):
		writeError(w, http.StatusUnprocessableEntity, "invalid_report", err.Error())
	case errors.Is(err, cpmigrate.ErrTooMany):
		writeError(w, http.StatusConflict, "too_many_reports", err.Error())
	case errors.As(err, &ae) && ae.Code == agentrpc.CodeConflict:
		writeError(w, http.StatusConflict, "scan_running", ae.Message)
	case errors.As(err, &ae) && ae.Code == agentrpc.CodePrecondition:
		writeError(w, http.StatusConflict, "no_source", ae.Message)
	default:
		siteFail(log, w, err, what)
	}
}

// registerCloudPanelScans adds the routes that let the panel scan the old
// server over the locked SSH key (ADR-0026 Addendum 1). The finished
// report is stored like an upload; responses never carry it.
func registerCloudPanelScans(mux *routeMux, a authn, svc *cpmigrate.Service, log *slog.Logger) {
	const base = "/api/v1/migrations/cloudpanel/scans"

	mux.Op("POST "+base, openapi.Operation{
		ID: "startCloudPanelScan", Tag: "migrations", Summary: "Scan the old server over SSH from this server",
		In: cloudPanelScanRequest{}, Out: agentapi.CloudPanelScan{}, Status: http.StatusAccepted,
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		var in cloudPanelScanRequest
		if !decodeJSON(w, r, &in) {
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		sc, err := svc.StartScan(ctx, p.User.ID, in.SkipUsage)
		if err != nil {
			cpScanFail(log, w, err, "start cloudpanel scan")

			return
		}

		writeJSON(w, http.StatusAccepted, sc)
	}))

	// The import page asks for the scans when it opens, so that a scan
	// started before a reload shows its progress again.
	mux.Op("GET "+base, openapi.Operation{
		ID: "listCloudPanelScans", Tag: "migrations", Summary: "List the scans of the old server, newest first", Out: agentapi.CloudPanelScans{},
	}, a.allow("migrations:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		all, err := svc.Scans(ctx)
		if err != nil {
			cpScanFail(log, w, err, "list cloudpanel scans")

			return
		}

		writeJSON(w, http.StatusOK, agentapi.CloudPanelScans{Scans: all})
	}))

	mux.Op("GET "+base+"/{id}", openapi.Operation{
		ID: "getCloudPanelScan", Tag: "migrations", Summary: "Get a scan of the old server", Out: agentapi.CloudPanelScan{},
	}, a.allow("migrations:read", func(w http.ResponseWriter, r *http.Request, _ auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), agentTimeout)
		defer cancel()

		sc, err := svc.Scan(ctx, r.PathValue("id"))
		if err != nil {
			cpScanFail(log, w, err, "read cloudpanel scan")

			return
		}

		writeJSON(w, http.StatusOK, sc)
	}))

	// Collecting moves the report from the agent into the panel's report
	// list (sealed like an upload) and removes the agent's copy.
	mux.Op("POST "+base+"/{id}/report", openapi.Operation{
		ID: "collectCloudPanelScan", Tag: "migrations", Summary: "Store the report of a finished scan", Out: cloudPanelReportJSON{}, Status: http.StatusCreated,
	}, a.allow("migrations:write", func(w http.ResponseWriter, r *http.Request, p auth.Principal) {
		ctx, cancel := context.WithTimeout(r.Context(), collectTimeout)
		defer cancel()

		rep, err := svc.CollectScan(ctx, p.User.ID, r.PathValue("id"))
		if err != nil {
			cpScanFail(log, w, err, "collect cloudpanel scan")

			return
		}

		writeJSON(w, http.StatusCreated, toReportJSON(rep))
	}))
}

// RPCCloudPanelScans runs the scans through the agent.
type RPCCloudPanelScans struct{ C *agentrpc.Client }

// Start implements cpmigrate.Scanner.
func (c RPCCloudPanelScans) Start(ctx context.Context, req agentapi.CloudPanelScanRequest) (agentapi.CloudPanelScan, error) {
	return agentapi.CloudPanelScanStart.Call(ctx, c.C, req)
}

// Get implements cpmigrate.Scanner.
func (c RPCCloudPanelScans) Get(ctx context.Context, id string) (agentapi.CloudPanelScan, error) {
	return agentapi.CloudPanelScanGet.Call(ctx, c.C, agentapi.CloudPanelScanGetRequest{ID: id})
}

// Read implements cpmigrate.Scanner.
func (c RPCCloudPanelScans) Read(ctx context.Context, id string, off int64) (agentapi.CloudPanelScanChunk, error) {
	return agentapi.CloudPanelScanRead.Call(ctx, c.C, agentapi.CloudPanelScanReadRequest{ID: id, Offset: off})
}

// List implements cpmigrate.Scanner.
func (c RPCCloudPanelScans) List(ctx context.Context) ([]agentapi.CloudPanelScan, error) {
	l, err := agentapi.CloudPanelScanList.Call(ctx, c.C, agentapi.CloudPanelScanListRequest{})

	return l.Scans, err
}

// Remove implements cpmigrate.Scanner.
func (c RPCCloudPanelScans) Remove(ctx context.Context, id string) (agentapi.CloudPanelScan, error) {
	return agentapi.CloudPanelScanRemove.Call(ctx, c.C, agentapi.CloudPanelScanGetRequest{ID: id})
}
