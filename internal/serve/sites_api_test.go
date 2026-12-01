// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
)

// stubAgent accepts every change and remembers the last web state.
type stubAgent struct {
	mu sync.Mutex
	// csr are the names of the last TLSCSR per site; TLSInstall returns
	// them when set (ADR-0068 tests).
	csr     map[string][]string
	web     agentapi.WebApplyRequest
	webErr  error
	deleted []string
	created []string
	pages   []agentapi.PageVersion
	purges  []string
	resets  []string
}

func (a *stubAgent) SitePermissionsReset(_ context.Context, user string) (agentapi.SitePermissionsResetResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.resets = append(a.resets, user)

	return agentapi.SitePermissionsResetResponse{
		Checked: 12, Changed: 3, Skipped: 1,
		SkippedPaths: []agentapi.PermissionsSkip{{Path: "htdocs/mnt", Reason: "on another file system"}},
	}, nil
}

func (a *stubAgent) PageCachePurge(_ context.Context, user string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.purges = append(a.purges, user)

	return nil
}

func (a *stubAgent) SiteCreate(_ context.Context, req agentapi.SiteCreateRequest) (agentapi.SiteInfo, error) {
	a.mu.Lock()
	a.created = append(a.created, req.User)
	a.mu.Unlock()

	return agentapi.SiteInfo{User: req.User, UID: 1001, GID: 1001, Pool: req.Pool}, nil
}

func (a *stubAgent) SiteDelete(_ context.Context, req agentapi.SiteDeleteRequest) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.deleted = append(a.deleted, req.User)

	return nil
}

func (a *stubAgent) WebApply(_ context.Context, req agentapi.WebApplyRequest) (agentapi.WebApplyResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.webErr != nil {
		return agentapi.WebApplyResponse{}, a.webErr
	}

	a.web = req

	return agentapi.WebApplyResponse{Generation: 2, Changed: true}, nil
}

func (a *stubAgent) PHPVersions(context.Context) ([]string, error) { return []string{"8.4"}, nil }

func (a *stubAgent) TLSCSR(_ context.Context, user string, domains []string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.csr == nil {
		a.csr = map[string][]string{}
	}

	a.csr[user] = domains

	return "csr " + user, nil
}

func (a *stubAgent) TLSInstall(_ context.Context, user, _ string) (agentapi.TLSCertInfo, error) {
	if user == agentapi.PanelCert {
		return agentapi.TLSCertInfo{Domains: []string{"panel.example.org"}, NotAfter: time.Now().Add(90 * 24 * time.Hour)}, nil
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if d := a.csr[user]; len(d) > 0 && user != "blog" {
		return agentapi.TLSCertInfo{Domains: d, NotAfter: time.Now().Add(90 * 24 * time.Hour)}, nil
	}

	return agentapi.TLSCertInfo{Domains: []string{"blog.example.org"}, NotAfter: time.Now().Add(90 * 24 * time.Hour)}, nil
}

func (a *stubAgent) TLSCustomCSR(_ context.Context, user string, _ []string) (string, error) {
	return "-----BEGIN CERTIFICATE REQUEST-----\n" + user + "\n-----END CERTIFICATE REQUEST-----\n", nil
}

// TLSUpload accepts the chain "good" for the site's domains.
func (a *stubAgent) TLSUpload(_ context.Context, req agentapi.TLSUploadRequest) (agentapi.TLSCertInfo, error) {
	if req.Chain != "good" {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "the key does not belong to the certificate"}
	}

	return agentapi.TLSCertInfo{Domains: req.Domains, NotAfter: time.Now().Add(365 * 24 * time.Hour), Issuer: "Test CA", Fingerprint: "ab12", Trusted: true}, nil
}

func (a *stubAgent) TLSInfo(context.Context, string) (agentapi.TLSInfoResponse, error) {
	return agentapi.TLSInfoResponse{Cert: &agentapi.TLSCertInfo{Domains: []string{"blog.example.org"}, Issuer: "Test CA", Fingerprint: "ab12", Trusted: true}}, nil
}

func (a *stubAgent) TLSDelete(context.Context, string) error { return nil }

// TLSCopy has no certificate to copy, so parking orders a new one.
func (a *stubAgent) TLSCopy(context.Context, agentapi.TLSCopyRequest) (agentapi.TLSCertInfo, error) {
	return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "the site has no certificate"}
}

func (a *stubAgent) DBCreate(context.Context, string, string) error { return nil }

func (a *stubAgent) DBDelete(context.Context, string) error { return nil }

func (a *stubAgent) DBUserCreate(context.Context, string, string, string, uint32) error { return nil }

func (a *stubAgent) DBUserDelete(context.Context, string) error { return nil }

func (a *stubAgent) DBUserPassword(context.Context, string, string) error { return nil }

// stubJob is the one dump job the stub knows.
const stubJob = "00000000000000aa"

func (a *stubAgent) DBImport(_ context.Context, database, path string) (agentapi.DBJob, error) {
	return agentapi.DBJob{ID: stubJob, Kind: "import", Database: database, Path: path, State: agentapi.JobRunning}, nil
}

func (a *stubAgent) DBLoad(_ context.Context, database, path string) (agentapi.DBJob, error) {
	return agentapi.DBJob{ID: stubJob, Kind: "import", Database: database, Path: path, AsOwner: true, State: agentapi.JobRunning}, nil
}

func (a *stubAgent) DBExport(_ context.Context, database, path string) (agentapi.DBJob, error) {
	if path == "exists.sql.gz" {
		return agentapi.DBJob{}, &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "the file exists"}
	}

	return agentapi.DBJob{ID: stubJob, Kind: "export", Database: database, Path: path, State: agentapi.JobRunning}, nil
}

func (a *stubAgent) DBJob(_ context.Context, id string) (agentapi.DBJob, error) {
	if id != stubJob {
		return agentapi.DBJob{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown job"}
	}

	return agentapi.DBJob{ID: stubJob, Kind: "import", Database: "shop_wp", Path: "dump.sql", State: agentapi.JobDone}, nil
}

func (a *stubAgent) DBRemoteStart(_ context.Context, req agentapi.DBRemoteJobRequest) (agentapi.DBJob, error) {
	return agentapi.DBJob{ID: stubJob, Kind: req.Kind, Database: req.Database, Path: req.Path, State: agentapi.JobRunning}, nil
}

func (a *stubAgent) DBRemoteJob(ctx context.Context, id string) (agentapi.DBJob, error) {
	return a.DBJob(ctx, id)
}

func (a *stubAgent) PageList(context.Context) ([]agentapi.PageVersion, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	return append([]agentapi.PageVersion{}, a.pages...), nil
}

func (a *stubAgent) PageUpload(_ context.Context, id string, files map[string][]byte, digest string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if agentapi.PageDigest(files) != digest {
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "digest"}
	}

	a.pages = append(a.pages, agentapi.PageVersion{ID: id, Digest: digest})

	return nil
}

func (a *stubAgent) PageDelete(context.Context, string) error { return nil }

// SnippetCheck rejects every snippet that contains "listen" on its first
// line and accepts the rest.
func (a *stubAgent) SnippetCheck(_ context.Context, req agentapi.SnippetCheckRequest) (agentapi.SnippetCheckResponse, error) {
	res := agentapi.SnippetCheckResponse{Server: []agentapi.SnippetProblem{}, Root: []agentapi.SnippetProblem{}, Home: "/home/" + req.User, WebRoot: "/home/" + req.User + "/htdocs"}
	if req.PHP {
		res.PHPSocket = "/run/hostashi-php/" + req.User + "/php-fpm.sock"
	}

	if strings.HasPrefix(req.Snippets.Server, "listen") {
		res.Server = append(res.Server, agentapi.SnippetProblem{Line: 1, Msg: `"listen" is not allowed in custom snippets`})
	}

	return res, nil
}

type stubIssuer struct{}

func (stubIssuer) Obtain(context.Context, []byte) ([]byte, error) { return []byte("chain"), nil }

func TestSiteLifecycleOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["blog.example.com","www.blog.example.com"]}`})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	var site siteJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &site); err != nil || site.State != "active" || site.Pool != "default" || len(site.Domains) != 2 {
		t.Fatalf("site %+v %v", site, err)
	}

	if len(ag.web.Sites) != 1 || ag.web.Sites[0].User != "blog" {
		t.Fatalf("web state %+v", ag.web)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["x.example.com"]}`})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "site_exists" {
		t.Fatalf("duplicate: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"shop","domains":["www.blog.example.com"]}`})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "domain_taken" {
		t.Fatalf("taken: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/domains", cookie: c, body: `{"domains":["blog.example.org"]}`})
	if rec.Code != http.StatusOK || ag.web.Sites[0].Domains[0] != "blog.example.org" {
		t.Fatalf("set domains: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php", cookie: c, body: `{"php":"8.4"}`})
	if rec.Code != http.StatusOK || ag.web.Sites[0].PHP != "8.4" {
		t.Fatalf("set php: %d %s", rec.Code, rec.Body)
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &site); err != nil || site.PHP != "8.4" || site.Type != "php" {
		t.Fatalf("site %+v %v", site, err)
	}

	for body, code := range map[string]int{`{"php":"8.0"}`: http.StatusUnprocessableEntity, `{}`: http.StatusUnprocessableEntity, `{"php":8.4}`: http.StatusBadRequest} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php", cookie: c, body: body}); rec.Code != code {
			t.Errorf("set php %s: %d %s", body, rec.Code, rec.Body)
		}
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/php/versions", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"installed":["8.4"]`) || !strings.Contains(rec.Body.String(), `"legacy":["7.4","8.1","8.2"]`) {
		t.Fatalf("versions: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites", cookie: c})

	var list struct {
		Sites []siteJSON `json:"sites"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &list) != nil || len(list.Sites) != 1 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "DELETE", path: "/api/v1/sites/blog", cookie: c})
	if rec.Code != http.StatusNoContent || len(ag.deleted) != 1 || len(ag.web.Sites) != 0 {
		t.Fatalf("delete: %d %s, deleted %v", rec.Code, rec.Body, ag.deleted)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog", cookie: c})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("get deleted: %d", rec.Code)
	}
}

func TestSiteInputAndAgentErrorsOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	for _, body := range []string{
		`{"name":"../etc","domains":["a.example.com"]}`,
		`{"name":"blog","domains":[]}`,
		`{"name":"blog","domains":["a.example.com;"]}`,
		`{"name":"blog","php":"5.6","domains":["a.example.com"]}`,
	} {
		rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: body})
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}

	// A root path or uid is not a request field.
	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["a.example.com"],"root":"/etc"}`})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: %d", rec.Code)
	}

	ag.webErr = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "nginx rejected the configuration, nothing was changed"}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["a.example.com"]}`})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "agent_failed_precondition" {
		t.Fatalf("agent refused: %d %s", rec.Code, rec.Body)
	}

	ag.webErr = errors.New("dial unix /run/hostashi/agent.sock: connect: no such file or directory")

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/web/sync", cookie: c})
	if rec.Code != http.StatusServiceUnavailable || errCode(t, rec) != "agent_unavailable" {
		t.Fatalf("agent down: %d %s", rec.Code, rec.Body)
	}

	if body := rec.Body.String(); strings.Contains(body, "/run/hostashi") || strings.Contains(body, "dial") {
		t.Fatalf("internal detail leaked: %s", body)
	}
}

func TestSiteRoutesNeedScopes(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)

	read := e.createToken(t, c, `{"name":"ro","scopes":["sites:read"]}`)
	write := e.createToken(t, c, `{"name":"rw","scopes":["sites:read","sites:write"]}`)

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites", header: bearerHeader(read.Token)})
	if rec.Code != http.StatusOK {
		t.Fatalf("read token list: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", header: bearerHeader(read.Token), body: `{"name":"blog","domains":["a.example.com"]}`})
	if rec.Code != http.StatusForbidden || errCode(t, rec) != "insufficient_scope" {
		t.Fatalf("read token create: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", header: bearerHeader(write.Token), body: `{"name":"blog","domains":["a.example.com"]}`})
	if rec.Code != http.StatusCreated {
		t.Fatalf("write token create: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php", header: bearerHeader(read.Token), body: `{"php":"8.4"}`})
	if rec.Code != http.StatusForbidden || errCode(t, rec) != "insufficient_scope" {
		t.Fatalf("read token set php: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/php/versions", header: bearerHeader(read.Token)})
	if rec.Code != http.StatusOK {
		t.Fatalf("read token versions: %d %s", rec.Code, rec.Body)
	}

	// Deleting needs the high-risk scope by name.
	rec = e.do(t, reqOpts{method: "DELETE", path: "/api/v1/sites/blog", header: bearerHeader(write.Token)})
	if rec.Code != http.StatusForbidden || errCode(t, rec) != "insufficient_scope" {
		t.Fatalf("write token delete: %d %s", rec.Code, rec.Body)
	}
}

func TestSiteTLSOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["blog.example.org"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/tls", cookie: c, body: `{"enabled":true}`})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "tls_unavailable" {
		t.Fatalf("without issuer: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"shop","domains":["shop.example.org"],"tls":true}`})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "tls_unavailable" {
		t.Fatalf("create with tls, no issuer: %d %s", rec.Code, rec.Body)
	}

	e.sites.EnableTLS(stubIssuer{})

	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"shop","domains":["shop.example.org"],"tls":true,"hsts":true}`})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"tls":{"enabled":true,"active":false,"hsts":true`) {
		t.Fatalf("create with tls: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "DELETE", path: "/api/v1/sites/shop", cookie: c}); rec.Code != http.StatusNoContent {
		t.Fatalf("delete shop: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/tls", cookie: c, body: `{"enabled":true}`})
	if rec.Code != http.StatusAccepted || !strings.Contains(rec.Body.String(), `"tls":{"enabled":true,"active":false,"hsts":false,"domains":[],"notAfter":null,"source":"letsencrypt","certSource":"","trusted":true,"renewPending":false,"challenge":"http"}`) {
		t.Fatalf("tls on: %d %s", rec.Code, rec.Body)
	}

	e.sites.RenewDue(t.Context())

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"enabled":true,"active":true,"hsts":false,"domains":["blog.example.org"]`) || !ag.web.Sites[0].TLS {
		t.Fatalf("after issue: %d %s", rec.Code, rec.Body)
	}

	for _, body := range []string{`{}`, `{"enabled":"yes"}`} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/tls", cookie: c, body: body}); rec.Code < 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/hsts", cookie: c, body: `{"enabled":true}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hsts":true`) || !ag.web.Sites[0].HSTS {
		t.Fatalf("hsts on: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/hsts", cookie: c, body: `{}`}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("hsts without enabled: %d", rec.Code)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/nope/hsts", cookie: c, body: `{"enabled":true}`}); rec.Code != http.StatusNotFound {
		t.Errorf("hsts of a missing site: %d", rec.Code)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/tls", cookie: c, body: `{"enabled":false}`})
	if rec.Code != http.StatusOK || ag.web.Sites[0].TLS {
		t.Fatalf("tls off: %d %s", rec.Code, rec.Body)
	}
}

func TestSiteDisableOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","php":"8.4","domains":["blog.example.org"]}`}); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"disabled":false`) {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/disabled", cookie: c, body: `{"disabled":true}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"php":"8.4","disabled":true`) || !ag.web.Sites[0].Disabled || ag.web.Sites[0].PHP != "" {
		t.Fatalf("disable: %d %s %+v", rec.Code, rec.Body, ag.web.Sites)
	}

	if !strings.Contains(rec.Body.String(), `"disabledPage":"builtin-maintenance"`) || ag.web.Sites[0].DisabledPage == nil || ag.web.Sites[0].DisabledPage.Page != "builtin-maintenance" {
		t.Fatalf("disabled page: %s %+v", rec.Body, ag.web.Sites[0].DisabledPage)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/disabled", cookie: c, body: `{"disabled":true,"page":"p99"}`}); rec.Code != http.StatusNotFound {
		t.Errorf("unknown page: %d %s", rec.Code, rec.Body)
	}

	for _, body := range []string{`{}`, `{"disabled":"yes"}`, `{"disabled":true,"page":7}`} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/disabled", cookie: c, body: body}); rec.Code < 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/nope/disabled", cookie: c, body: `{"disabled":true}`}); rec.Code != http.StatusNotFound {
		t.Errorf("missing site: %d", rec.Code)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/disabled", cookie: c, body: `{"disabled":false}`})
	if rec.Code != http.StatusOK || ag.web.Sites[0].Disabled || ag.web.Sites[0].PHP != "8.4" {
		t.Fatalf("enable: %d %s %+v", rec.Code, rec.Body, ag.web.Sites)
	}
}

func TestSitePHPProgramsOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","php":"8.4","domains":["blog.example.org"]}`})
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"phpPrograms":false`) || ag.web.Sites[0].PHPPrograms {
		t.Fatalf("create: programs must be off by default: %d %s %+v", rec.Code, rec.Body, ag.web.Sites)
	}

	read := e.createToken(t, c, `{"name":"ro","scopes":["sites:read"]}`)
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php-programs", header: bearerHeader(read.Token), body: `{"enabled":true}`}); rec.Code != http.StatusForbidden {
		t.Errorf("read token: %d", rec.Code)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php-programs", cookie: c, body: `{"enabled":true}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"phpPrograms":true`) || !ag.web.Sites[0].PHPPrograms {
		t.Fatalf("allow: %d %s %+v", rec.Code, rec.Body, ag.web.Sites)
	}

	for _, body := range []string{`{}`, `{"enabled":"yes"}`} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php-programs", cookie: c, body: body}); rec.Code < 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/nope/php-programs", cookie: c, body: `{"enabled":true}`}); rec.Code != http.StatusNotFound {
		t.Errorf("missing site: %d", rec.Code)
	}

	// A disabled site sends no PHP, and with it no programs switch; the
	// setting comes back with PHP.
	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/disabled", cookie: c, body: `{"disabled":true}`}); rec.Code != http.StatusOK || ag.web.Sites[0].PHPPrograms {
		t.Fatalf("disabled site: %d %+v", rec.Code, ag.web.Sites)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/disabled", cookie: c, body: `{"disabled":false}`}); rec.Code != http.StatusOK || !ag.web.Sites[0].PHPPrograms {
		t.Fatalf("enabled again: %d %+v", rec.Code, ag.web.Sites)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php-programs", cookie: c, body: `{"enabled":false}`})
	if rec.Code != http.StatusOK || ag.web.Sites[0].PHPPrograms {
		t.Fatalf("forbid: %d %s %+v", rec.Code, rec.Body, ag.web.Sites)
	}
}

func TestPanelTLSOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/panel/tls", cookie: c})
	if rec.Code != http.StatusOK || rec.Body.String() != `{"enabled":false,"domain":"","active":false,"domains":[],"notAfter":null,"source":"letsencrypt","certSource":"","trusted":true,"renewPending":false,"challenge":"http"}`+"\n" {
		t.Fatalf("without a panel name: %d %s", rec.Code, rec.Body)
	}

	if err := e.sites.EnablePanel("panel.example.org"); err != nil {
		t.Fatal(err)
	}

	e.sites.EnableTLS(stubIssuer{})
	e.sites.RenewDue(t.Context())

	rec = e.do(t, reqOpts{method: "GET", path: "/api/v1/panel/tls", cookie: c})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `{"enabled":true,"domain":"panel.example.org","active":true,"domains":["panel.example.org"],"notAfter":"`) ||
		ag.web.Panel == nil || !ag.web.Panel.TLS {
		t.Fatalf("after issue: %d %s", rec.Code, rec.Body)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/panel/tls"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("without login: %d", rec.Code)
	}

	// The panel's name is reserved (ADR-0042).
	rec = e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["panel.example.org"]}`})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "domain_reserved" {
		t.Fatalf("site on the panel's name: %d %s", rec.Code, rec.Body)
	}

	rec = e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/panel.example.org", cookie: c, body: `{}`})
	if rec.Code != http.StatusConflict || errCode(t, rec) != "domain_reserved" {
		t.Fatalf("parked panel name: %d %s", rec.Code, rec.Body)
	}
}

func TestPanelNameOwner(t *testing.T) {
	e := newAPIWithAgent(t, &stubAgent{})
	c := e.adminCookie(t)
	ctx := t.Context()

	if owner, err := panelNameOwner(ctx, e.sites, "cp.example.org"); err != nil || owner != "" {
		t.Fatalf("no sites: %q %v", owner, err)
	}

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","domains":["blog.example.org","cp.example.org"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	if owner, err := panelNameOwner(ctx, e.sites, "cp.example.org"); err != nil || owner != "site blog" {
		t.Fatalf("site: %q %v", owner, err)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/parked-domains/old.example.org", cookie: c, body: `{"tls":false}`}); rec.Code != http.StatusOK {
		t.Fatalf("park: %d %s", rec.Code, rec.Body)
	}

	if owner, err := panelNameOwner(ctx, e.sites, "old.example.org"); err != nil || owner != "the parked domain old.example.org" {
		t.Fatalf("parked: %q %v", owner, err)
	}
}

func TestSitePHPModeOverHTTP(t *testing.T) {
	ag := &stubAgent{}
	e := newAPIWithAgent(t, ag)
	c := e.adminCookie(t)

	if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: c, body: `{"name":"blog","php":"8.4","domains":["blog.example.org"]}`}); rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}

	get := func() string {
		t.Helper()

		rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/blog/php-mode", cookie: c})
		if rec.Code != http.StatusOK {
			t.Fatalf("get: %d %s", rec.Code, rec.Body)
		}

		return strings.TrimSpace(rec.Body.String())
	}

	if got := get(); got != `{"mode":"","serverOnDemand":false,"onDemand":false}` {
		t.Fatalf("default: %s", got)
	}

	if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/settings/php-on-demand", cookie: c, body: `{"onDemand":true}`}); rec.Code != http.StatusOK || !ag.web.Sites[0].PHPOnDemand {
		t.Fatalf("server on: %d %s", rec.Code, rec.Body)
	}

	if got := get(); got != `{"mode":"","serverOnDemand":true,"onDemand":true}` {
		t.Fatalf("server on: %s", got)
	}

	rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php-mode", cookie: c, body: `{"mode":"always"}`})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"phpMode":"always"`) || ag.web.Sites[0].PHPOnDemand {
		t.Fatalf("always: %d %s", rec.Code, rec.Body)
	}

	if got := get(); got != `{"mode":"always","serverOnDemand":true,"onDemand":false}` {
		t.Fatalf("always: %s", got)
	}

	for _, body := range []string{`{}`, `{"mode":"sometimes"}`} {
		if rec := e.do(t, reqOpts{method: "PUT", path: "/api/v1/sites/blog/php-mode", cookie: c, body: body}); rec.Code < 400 {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/sites/nope/php-mode", cookie: c}); rec.Code != http.StatusNotFound {
		t.Errorf("missing site: %d", rec.Code)
	}
}
