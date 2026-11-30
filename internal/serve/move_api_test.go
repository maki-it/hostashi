// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/hosting"
	"github.com/maki-it/hostashi/internal/store"
)

// stubMoves starts passes that stay running.
type stubMoves struct{}

func (stubMoves) SiteMoveCopy(_ context.Context, req agentapi.SiteMoveCopyRequest) (agentapi.SiteHomeCopyJob, error) {
	return agentapi.SiteHomeCopyJob{ID: "0123456789abcdef", Source: req.Site, Pool: req.Pool, State: agentapi.JobRunning}, nil
}

func (stubMoves) SiteHomeCopyStatus(_ context.Context, id string) (agentapi.SiteHomeCopyJob, error) {
	return agentapi.SiteHomeCopyJob{ID: id, State: agentapi.JobRunning, Files: 12, Bytes: 3456}, nil
}

func (stubMoves) SiteMoveCommit(context.Context, string, string) (agentapi.SiteMoveCommitResponse, error) {
	return agentapi.SiteMoveCommitResponse{}, nil
}

func (stubMoves) SiteMoveRevert(context.Context, string, string) error { return nil }

func (stubMoves) SiteMoveAbort(context.Context, string, string) error { return nil }

func (stubMoves) SiteMoveRetire(context.Context, string, string) (agentapi.SiteMoveRetireResponse, error) {
	return agentapi.SiteMoveRetireResponse{}, nil
}

func (stubMoves) PoolList(context.Context) ([]agentapi.PoolInfo, error) {
	return []agentapi.PoolInfo{{Name: agentapi.DefaultPool, Available: true, Quota: "enforced"}, {Name: "vol2", Available: true, Quota: "off"}}, nil
}

func (stubMoves) SiteList(context.Context) ([]agentapi.SiteInfo, error) { return nil, nil }

func (stubMoves) PoolMovedList(context.Context) ([]agentapi.MovedHome, error) {
	return []agentapi.MovedHome{{Pool: "default", Name: "shop-20261130T080000Z", Site: "shop", MovedAt: time.Date(2026, 11, 30, 8, 0, 0, 0, time.UTC)}}, nil
}

func (stubMoves) PoolMovedDelete(context.Context, string, string) error { return nil }

func TestMoveOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"shop","php":"8.4","domains":["shop.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	const body = `{"pool":"vol2"}`

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/move", cookie: c, body: body}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "move_unavailable") {
		t.Fatalf("unavailable: %d %s", rec.Code, rec.Body)
	}

	e.sites.EnableMoves(stubMoves{})

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/shop/move", cookie: c}); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "no_move") {
		t.Fatalf("never moved: %d %s", rec.Code, rec.Body)
	}

	// A manager may not move a site; a token needs system:write.
	manager, _ := matrixLogin(t, e, c, "mona", "manager")
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/move", cookie: manager, body: body}); rec.Code != http.StatusForbidden {
		t.Fatalf("manager: %d %s", rec.Code, rec.Body)
	}

	tok := e.createToken(t, c, `{"name":"move","scopes":["sites:read","sites:write"]}`)
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/move", header: bearerHeader(tok.Token), body: body}); rec.Code != http.StatusForbidden {
		t.Fatalf("token scope: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/move", cookie: c, body: body})

	var got moveJSON
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Phase != "copying" || got.FromPool != agentapi.DefaultPool || got.ToPool != "vol2" || !got.Running || got.Stopped {
		t.Fatalf("move: %d %s", rec.Code, rec.Body)
	}

	for name, tc := range map[string]struct {
		method, path, body, code string
		status                   int
	}{
		"second move":     {"POST", "/api/v1/sites/shop/move", body, "move_running", http.StatusConflict},
		"unknown field":   {"POST", "/api/v1/sites/shop/move", `{"pool":"vol2","fast":true}`, "", http.StatusBadRequest},
		"unknown site":    {"POST", "/api/v1/sites/none/move", body, "not_found", http.StatusNotFound},
		"permissions":     {"POST", "/api/v1/sites/shop/permissions/reset", "", "site_moving", http.StatusConflict},
		"cancel no move":  {"POST", "/api/v1/sites/none/move/cancel", "", "not_found", http.StatusNotFound},
		"get unknown":     {"GET", "/api/v1/sites/none/move", "", "not_found", http.StatusNotFound},
		"cancel by token": {"POST", "/api/v1/sites/shop/move/cancel", "", "", http.StatusForbidden},
	} {
		o := reqOpts{method: tc.method, path: tc.path, cookie: c, body: tc.body}
		if name == "cancel by token" {
			o = reqOpts{method: tc.method, path: tc.path, header: bearerHeader(tok.Token)}
		}

		if rec := e.do(t, o); rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/shop/move/cancel", cookie: c})
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &got) != nil || !got.CancelRequested {
		t.Fatalf("cancel: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/shop/move", cookie: c})
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || !got.Running || got.Pass != nil {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}

	if n := e.auditCount(t, "site.move.start"); n != 1 {
		t.Errorf("audit start %d", n)
	}

	if n := e.auditCount(t, "site.move.cancel"); n != 1 {
		t.Errorf("audit cancel %d", n)
	}
}

func TestToMoveJSON(t *testing.T) {
	v := hosting.MoveView{
		SiteMove: store.SiteMove{FromPool: "default", ToPool: "vol2", Phase: store.MoveSyncing},
		Pass:     &agentapi.SiteHomeCopyJob{Sync: true, Files: 12, Bytes: 3456, Dirs: 3},
	}

	got := toMoveJSON(v)
	if !got.Running || !got.Stopped || got.Pass == nil || !got.Pass.Final || got.Pass.Files != 12 || got.Pass.Bytes != 3456 || got.FinishedAt != nil {
		t.Fatalf("syncing %+v %+v", got, got.Pass)
	}

	v.Phase, v.Pass, v.FinishedAt, v.OldCopy = store.MoveDone, nil, time.Unix(1_700_000_000, 0), "shop-x"
	if got := toMoveJSON(v); got.Running || got.Stopped || got.Pass != nil || got.FinishedAt == nil || got.OldCopy != "shop-x" {
		t.Fatalf("done %+v", got)
	}
}

func TestMovedHomesOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/pools/moved", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"homes":[]`) {
		t.Fatalf("no moves: %d %s", rec.Code, rec.Body)
	}

	e.sites.EnableMoves(stubMoves{})

	var got movedHomeListJSON

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/pools/moved", cookie: c})
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || len(got.Homes) != 1 ||
		!got.Homes[0].ExpiresAt.Equal(got.Homes[0].MovedAt.Add(7*24*time.Hour)) {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/pools/default/moved/bad..name", cookie: c}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("bad name: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/pools/default/moved/shop-20261130T080000Z", cookie: c}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}

	if n := e.auditCount(t, "pool.moved.delete"); n != 1 {
		t.Errorf("audit delete %d", n)
	}
}
