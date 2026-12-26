// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/typo3rel"
)

type stubTYPO3 struct {
	status agentapi.TYPO3Status
	err    error
}

func (s stubTYPO3) TYPO3TaskStart(_ context.Context, req agentapi.TYPO3TaskRequest) (agentapi.TYPO3Task, error) {
	return agentapi.TYPO3Task{Kind: req.Kind, State: agentapi.DeployRunning}, s.err
}

func (s stubTYPO3) TYPO3Status(context.Context, agentapi.TYPO3StatusRequest) (agentapi.TYPO3Status, error) {
	return s.status, nil
}

func (stubTYPO3) Info(context.Context, string) (typo3rel.Info, error) {
	return typo3rel.Info{Latest: "12.4.41", Security: true, FreeUntil: time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)}, nil
}

func TestTYPO3OverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"shop","php":"8.4","domains":["shop.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	get := func(site string) (int, string) {
		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/" + site + "/typo3", cookie: c})

		return rec.Code, rec.Body.String()
	}

	if code, body := get("shop"); code != http.StatusConflict || !strings.Contains(body, "typo3_unavailable") {
		t.Fatalf("unavailable: %d %s", code, body)
	}

	stub := stubTYPO3{}
	e.sites.EnableTYPO3(stub, stub)

	if code, body := get("shop"); code != http.StatusOK || !strings.Contains(body, `"installed":false`) || strings.Contains(body, "release") {
		t.Fatalf("none: %d %s", code, body)
	}

	stub.status = agentapi.TYPO3Status{Installed: true, Mode: agentapi.TYPO3Composer, Version: "12.4.40", Scheduler: true}
	e.sites.EnableTYPO3(stub, stub)

	code, body := get("shop")
	for _, want := range []string{`"mode":"composer"`, `"version":"12.4.40"`, `"scheduler":{"installed":true,"enabled":false}`, `"latest":"12.4.41"`, `"security":true`, `"ended":true`} {
		if code != http.StatusOK || !strings.Contains(body, want) {
			t.Errorf("%s missing: %d %s", want, code, body)
		}
	}

	if strings.Contains(body, "paidUntil") {
		t.Errorf("an unknown end of paid updates is shown: %s", body)
	}

	put := func(body string) (int, string) {
		rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/shop/typo3/backend-lock", cookie: c, body: body})

		return rec.Code, rec.Body.String()
	}

	if code, body := put(`{"locked":true}`); code != http.StatusAccepted || !strings.Contains(body, `"kind":"backend-lock"`) {
		t.Errorf("lock: %d %s", code, body)
	}

	if code, _ := put(`{"locked":true,"redirect":"https://example.org"}`); code != http.StatusBadRequest {
		t.Errorf("unknown field: %d", code)
	}

	stub.err = &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "a TYPO3 task of this site is running"}
	e.sites.EnableTYPO3(stub, stub)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/typo3/cache/flush", cookie: c}); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "typo3_busy") {
		t.Errorf("busy: %d %s", rec.Code, rec.Body)
	}

	if code, _ := get("missing"); code != http.StatusNotFound {
		t.Errorf("unknown site: %d", code)
	}
}
