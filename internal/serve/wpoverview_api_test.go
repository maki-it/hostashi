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
	"github.com/maki-it/hostashi/internal/agentrpc"
)

type stubWPTask struct {
	starts int
	last   agentapi.WPTaskRequest
	err    error
	status agentapi.WPTaskStatus
	dumps  []agentapi.WPDump
}

func (s *stubWPTask) WPDumps(_ context.Context, _ agentapi.WPTaskStatusRequest) (agentapi.WPDumpList, error) {
	return agentapi.WPDumpList{Dumps: s.dumps}, nil
}

func (s *stubWPTask) WPTaskStart(_ context.Context, req agentapi.WPTaskRequest) (agentapi.WPTaskStatus, error) {
	if s.err != nil {
		return agentapi.WPTaskStatus{}, s.err
	}

	s.starts++
	s.last = req

	return agentapi.WPTaskStatus{Site: req.Site, Kind: req.Kind, State: agentapi.DeployRunning}, nil
}

func (s *stubWPTask) WPTaskStatus(_ context.Context, req agentapi.WPTaskStatusRequest) (agentapi.WPTaskStatus, error) {
	st := s.status
	st.Site = req.Site

	return st, nil
}

func TestWordPressOverviewOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","php":"8.4","domains":["blog.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/wordpress/overview", cookie: c}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "wordpress_unavailable") {
		t.Fatalf("unavailable: %d %s", rec.Code, rec.Body)
	}

	stub := &stubWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}}
	e.sites.EnableWordPressTasks(stub)

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/wordpress/overview", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"stale":true`) || strings.Contains(rec.Body.String(), `"overview"`) {
		t.Fatalf("empty: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/overview/refresh", cookie: c}); rec.Code != http.StatusAccepted ||
		stub.starts != 1 || !strings.Contains(rec.Body.String(), `"state":"running"`) {
		t.Fatalf("refresh: %d %s", rec.Code, rec.Body)
	}

	stub.status = agentapi.WPTaskStatus{
		Kind: agentapi.WPTaskInspect, State: agentapi.DeploySucceeded, Started: time.Now().Add(-time.Minute), Log: "WordPress 7.1.4",
		Overview: &agentapi.WPOverview{
			Version: "7.1.4", CoreUpdate: "7.1.5",
			Plugins: []agentapi.WPPlugin{{Name: "akismet", Status: "active", Version: "5.3", Update: "5.4"}},
			Themes:  []agentapi.WPPlugin{},
		},
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/wordpress/overview", cookie: c})
	if rec.Code != http.StatusOK {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body)
	}

	var got wordPressOverviewJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}

	if got.Overview == nil || got.Updates != 2 || got.Stale || got.Checked == nil || got.Task.State != agentapi.DeploySucceeded || got.Overview.Plugins[0].Update != "5.4" {
		t.Fatalf("%+v", got)
	}

	// Another run of the site is going on.
	stub.err = &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "busy"}
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/overview/refresh", cookie: c}); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "wordpress_busy") {
		t.Fatalf("busy: %d %s", rec.Code, rec.Body)
	}

	// No WordPress in the document root.
	stub.err = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "wpunit: the site has no WordPress"}
	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/overview/refresh", cookie: c}); rec.Code != http.StatusConflict {
		t.Fatalf("no WordPress: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/missing/wordpress/overview", cookie: c}); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown site: %d %s", rec.Code, rec.Body)
	}
}

func TestWordPressUpdateOverHTTP(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","php":"8.4","domains":["blog.example.com"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	stub := &stubWPTask{status: agentapi.WPTaskStatus{State: agentapi.WPNone}, dumps: []agentapi.WPDump{
		{Name: "20261129T100000Z-before-update.sql", Time: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC), Size: 1234},
	}}
	e.sites.EnableWordPressTasks(stub)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/update", cookie: c, body: `{}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("nothing: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/update", cookie: c, body: `{"core":true,"plugins":["all"]}`})
	if rec.Code != http.StatusAccepted || stub.last.Kind != agentapi.WPTaskUpdate || !stub.last.Core || stub.last.Plugins[0] != "all" {
		t.Fatalf("update: %d %s %+v", rec.Code, rec.Body, stub.last)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites/blog/wordpress/auto-updates", cookie: c, body: `{"plugins":["akismet"],"enable":true}`})
	if rec.Code != http.StatusAccepted || stub.last.Kind != agentapi.WPTaskAutoUpdates || !stub.last.Enable || stub.last.Plugins[0] != "akismet" {
		t.Fatalf("auto-updates: %d %s %+v", rec.Code, rec.Body, stub.last)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/wordpress/dumps", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"20261129T100000Z-before-update.sql","time":"2026-11-29T10:00:00Z","size":1234`) {
		t.Fatalf("dumps: %d %s", rec.Code, rec.Body)
	}

	restore := "/api/v1/sites/blog/wordpress/dumps/20261129T100000Z-before-update.sql/restore"
	if rec := e.do(t, reqOpts{method: "POST", path: restore, cookie: c, body: `{"confirm":"nope"}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unconfirmed: %d %s", rec.Code, rec.Body)
	}

	// A token needs databases:delete as well.
	tok := bearerHeader(e.createToken(t, c, `{"name":"w","scopes":["sites:write"]}`).Token)
	if rec := e.do(t, reqOpts{method: "POST", path: restore, header: tok, body: `{"confirm":"blog"}`}); rec.Code != http.StatusForbidden {
		t.Fatalf("token without databases:delete: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: restore, cookie: c, body: `{"confirm":"blog"}`})
	if rec.Code != http.StatusAccepted || stub.last.Kind != agentapi.WPTaskRestore || stub.last.Dump != "20261129T100000Z-before-update.sql" {
		t.Fatalf("restore: %d %s %+v", rec.Code, rec.Body, stub.last)
	}
}
