// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/store"
)

// scanAgent is a stub agent with ClamAV that can be switched on.
type scanAgent struct {
	stubAgent

	mu sync.Mutex
	on bool
}

func (a *scanAgent) ScanEngineStatus(context.Context) (agentapi.ScanEngineStatus, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.on {
		return agentapi.ScanEngineStatus{State: agentapi.ScanEngineOn, Version: "1.4.6"}, nil
	}

	return agentapi.ScanEngineStatus{State: agentapi.ScanEngineOff}, nil
}

func (a *scanAgent) ScanEngineSet(_ context.Context, req agentapi.ScanEngineSetRequest) (agentapi.ScanEngineStatus, error) {
	if req.Realtime != nil {
		return agentapi.ScanEngineStatus{State: agentapi.ScanEngineOn, Realtime: agentapi.ScanEngineInstalling}, nil
	}

	a.mu.Lock()
	a.on = req.On
	a.mu.Unlock()

	if req.On {
		return agentapi.ScanEngineStatus{State: agentapi.ScanEngineInstalling}, nil
	}

	return agentapi.ScanEngineStatus{State: agentapi.ScanEngineRemoving}, nil
}

func (*scanAgent) ScanStart(_ context.Context, req agentapi.ScanStartRequest) (agentapi.ScanStatus, error) {
	return agentapi.ScanStatus{Site: req.Site, ID: req.ID, State: agentapi.ScanRunning}, nil
}

func (*scanAgent) ScanStatus(_ context.Context, req agentapi.ScanStatusRequest) (agentapi.ScanStatus, error) {
	return agentapi.ScanStatus{Site: req.Site, ID: req.ID, State: agentapi.ScanRunning}, nil
}

func (*scanAgent) ScanQuarantine(context.Context, agentapi.ScanQuarantineRequest) (agentapi.QuarantineItem, error) {
	return agentapi.QuarantineItem{}, nil
}

func (*scanAgent) ScanRealtimePoll(context.Context, agentapi.ScanRealtimePollRequest) (agentapi.ScanRealtimeFindings, error) {
	return agentapi.ScanRealtimeFindings{}, nil
}

func (*scanAgent) ScanRestore(context.Context, agentapi.ScanRestoreRequest) (agentapi.ScanRestored, error) {
	return agentapi.ScanRestored{}, nil
}

func TestMalwareScanOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &scanAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["blog.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/malware-scan", cookie: c}); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"off"`) {
		t.Fatalf("engine: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/malware-scans", cookie: c}); rec.Code != http.StatusConflict || errCode(t, rec) != "scan_off" {
		t.Fatalf("scan while off: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/malware-scan", cookie: c, body: `{}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("engine without on: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/malware-scan", cookie: c, body: `{"on":true,"realtime":true}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("both: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/malware-scan", cookie: c, body: `{"realtime":true}`}); rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"realtime":"installing"`) {
		t.Fatalf("real-time on: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/malware-scan", cookie: c, body: `{"on":true}`}); rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"state":"installing"`) {
		t.Fatalf("engine on: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/malware-scan", cookie: c, body: `{"schedule":"hourly"}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad schedule: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/malware-scan", cookie: c, body: `{"schedule":"daily"}`}); rec.Code != http.StatusNoContent {
		t.Fatalf("schedule: %d %s", rec.Code, rec.Body)
	}

	for body, code := range map[string]int{`{"paths":["../x"]}`: http.StatusUnprocessableEntity, `{"paths":["a","a"]}`: http.StatusUnprocessableEntity, `{"files":["a"]}`: http.StatusBadRequest} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/malware-scans", cookie: c, body: body}); rec.Code != code {
			t.Fatalf("scan %s: %d %s", body, rec.Code, rec.Body)
		}
	}

	// A scan of the file manager's selection.
	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/malware-scans", cookie: c, body: `{"paths":["htdocs/up","htdocs/index.php"]}`})

	var run scanRunJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &run); rec.Code != http.StatusAccepted || err != nil || run.State != "queued" || run.Source != "panel" ||
		!slices.Equal(run.Paths, []string{"htdocs/up", "htdocs/index.php"}) {
		t.Fatalf("scan: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/malware-scans", cookie: c}); rec.Code != http.StatusConflict || errCode(t, rec) != "scan_running" {
		t.Fatalf("second scan: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/malware-scan", cookie: c})

	var v siteScanJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &v); rec.Code != http.StatusOK || err != nil || v.Engine != "on" || v.Schedule != "daily" ||
		v.NextScheduled == "" || len(v.Runs) != 1 || v.Runs[0].ID != run.ID || v.Findings == nil {
		t.Fatalf("site scan: %d %s", rec.Code, rec.Body)
	}

	for _, path := range []string{"quarantine", "original", "restore", "ignore", "reopen"} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/malware-findings/99/" + path, cookie: c}); rec.Code != http.StatusNotFound || errCode(t, rec) != "finding_not_found" {
			t.Fatalf("%s unknown finding: %d %s", path, rec.Code, rec.Body)
		}
	}

	if !strings.Contains(rec.Body.String(), `"wordpress":false`) {
		t.Fatalf("WordPress: %s", rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/malware-findings/x/ignore", cookie: c}); rec.Code != http.StatusNotFound {
		t.Fatalf("bad id: %d %s", rec.Code, rec.Body)
	}
}

func TestScanRunJSONCompare(t *testing.T) {
	// A site without WordPress says nothing about it.
	if j := toScanRunJSON(store.ScanRun{Compare: &store.ScanCompare{}}); j.WordPress != nil {
		t.Fatalf("without WordPress: %+v", j.WordPress)
	}

	j := toScanRunJSON(store.ScanRun{Compare: &store.ScanCompare{Dir: "htdocs", Only: true, Skipped: 2, Items: []store.CompareItem{
		{Version: "6.9.1", State: store.CompareDone}, {Slug: "pro", Version: "2.0", State: store.CompareUnknown},
	}}})
	if j.WordPress == nil || !j.WordPress.Only || j.WordPress.Skipped != 2 || !slices.Equal(j.WordPress.Items, []scanCompareItem{
		{Version: "6.9.1", State: "compared"}, {Plugin: "pro", Version: "2.0", State: "unknown"},
	}) {
		t.Fatalf("compare: %+v", j.WordPress)
	}
}

func TestScanFailOriginal(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{hosting.ErrNotModified, http.StatusConflict, "finding_not_modified"},
		{hosting.ErrNoOriginal, http.StatusConflict, "no_original"},
		{hosting.ErrOriginalSize, http.StatusConflict, "original_too_large"},
		{hosting.ErrWordPressOrg, http.StatusBadGateway, "wordpress_org_unreachable"},
	} {
		rec := httptest.NewRecorder()
		scanFail(slog.New(slog.DiscardHandler), rec, tc.err, "test")

		if rec.Code != tc.status || errCode(t, rec) != tc.code {
			t.Errorf("%v: %d %s", tc.err, rec.Code, rec.Body)
		}
	}
}
