// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
)

// SitePHPRequests implements SitePHPRequestsReader: one heavy request, or
// the error set on the stub; ghost has no account on the server.
func (a *stubServerAgent) SitePHPRequests(_ context.Context, site string, windowSeconds int64) (agentapi.PHPRequestsResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.err != nil {
		return agentapi.PHPRequestsResponse{}, a.err
	}

	if site == "ghost" {
		return agentapi.PHPRequestsResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	return agentapi.PHPRequestsResponse{
		WindowSeconds: windowSeconds, Count: 3, MedianBytes: 4 << 20, MaxBytes: 180 << 20,
		Top: []agentapi.PHPRequest{{At: time.Unix(1_800_000_000, 0).UTC(), Method: "GET", Path: "/export", Status: 200, DurationMicros: 2_500_000, MemoryBytes: 180 << 20, CPUPercent: 95}},
	}, nil
}

func TestSitePHPRequestsAPI(t *testing.T) {
	e, _ := newFullAPI(t)
	c := e.adminCookie(t)

	for _, s := range []string{"alpha", "ghost"} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"` + s + `","php":"8.4","domains":["` + s + `.example"]}`}); rec.Code >= 300 {
			t.Fatalf("create %s: %d %s", s, rec.Code, rec.Body)
		}
	}

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/alpha/php-requests", cookie: c})

	var got sitePHPRequestsJSON
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("php requests: %d %s", rec.Code, rec.Body)
	}

	// The default window is an hour; the limit is the panel's default.
	if got.Site != "alpha" || got.WindowSeconds != 3600 || got.MemoryLimit != agentapi.DefaultPHPSettings().MemoryLimit || len(got.Top) != 1 || got.Top[0].Path != "/export" {
		t.Fatalf("body %s", rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/alpha/php/settings", cookie: c, body: `{"memoryLimit":536870912}`}); rec.Code != http.StatusOK {
		t.Fatalf("php settings: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/alpha/php-requests?window=24h", cookie: c})
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.WindowSeconds != 86400 || got.MemoryLimit != 512<<20 {
		t.Fatalf("24h: %d %s", rec.Code, rec.Body)
	}

	for path, want := range map[string]int{
		"/api/v1/sites/alpha/php-requests?window=7d": http.StatusBadRequest,
		"/api/v1/sites/nope/php-requests":            http.StatusNotFound,
		"/api/v1/sites/ghost/php-requests":           http.StatusNotFound,
	} {
		if rec := e.do(t, reqOpts{method: "GET", path: path, cookie: c}); rec.Code != want {
			t.Errorf("%s: %d, want %d: %s", path, rec.Code, want, rec.Body)
		}
	}

	e.srvAgent.err = errors.New("agent down")

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/alpha/php-requests", cookie: c}); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("agent down: %d %s", rec.Code, rec.Body)
	}
}
