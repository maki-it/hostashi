// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
)

// SiteMemory implements SiteMemoryReader: one PHP worker, or the error
// set on the stub; ghost has no account on the server.
func (a *stubServerAgent) SiteMemory(_ context.Context, site string) (agentapi.SiteMemoryResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.err != nil {
		return agentapi.SiteMemoryResponse{}, a.err
	}

	if site == "ghost" {
		return agentapi.SiteMemoryResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	parts := agentapi.MemoryParts{Processes: 30 << 20, Shared: 10 << 20, Cache: 5 << 20, Kernel: 1 << 20}

	return agentapi.SiteMemoryResponse{
		MemoryParts: parts, InUse: 46 << 20, Reclaimable: 7 << 20,
		Units:       []agentapi.MemoryUnit{{MemoryParts: parts, Kind: agentapi.MemoryUnitPHP, Unit: "hostashi-php-8.4@" + site + ".service", InUse: 46 << 20}},
		ProcessList: []agentapi.MemoryProcess{{PID: 42, Kind: agentapi.MemoryUnitPHP, Role: agentapi.MemoryRoleWorker, Name: "php-fpm8.4", Private: 20 << 20}},
	}, nil
}

func TestSiteMemoryAPI(t *testing.T) {
	e, _ := newFullAPI(t)
	c := e.adminCookie(t)
	e.sites.EnableLimits(&stubLimits{slices: map[string]agentapi.SiteLimits{}, quotas: map[string][2]uint64{}})

	for _, s := range []string{"alpha", "ghost"} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"` + s + `","php":"8.4","domains":["` + s + `.example"]}`}); rec.Code >= 300 {
			t.Fatalf("create %s: %d %s", s, rec.Code, rec.Body)
		}
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/alpha/limits", cookie: c, body: `{"custom":{"memoryBytes":1073741824,"phpWorkers":8,"tasks":256,"cpuPriority":"normal"}}`}); rec.Code != http.StatusOK {
		t.Fatalf("limits: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/alpha/memory", cookie: c})

	var got siteMemoryJSON
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("memory: %d %s", rec.Code, rec.Body)
	}

	if got.Site != "alpha" || got.Limit != 1<<30 || got.InUse != 46<<20 || got.MemoryParts.Processes != 30<<20 || len(got.Units) != 1 || len(got.ProcessList) != 1 {
		t.Fatalf("memory body %s", rec.Body)
	}

	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || raw["processList"] == nil || raw["processes"] == nil {
		t.Fatalf("want processes (bytes) and processList: %s", rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/nope/memory", cookie: c}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown site: %d", rec.Code)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/ghost/memory", cookie: c}); rec.Code != http.StatusNotFound {
		t.Fatalf("site without account: %d %s", rec.Code, rec.Body)
	}

	e.srvAgent.err = errors.New("agent down")

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/alpha/memory", cookie: c}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("agent down: %d %s", rec.Code, rec.Body)
	}
}
