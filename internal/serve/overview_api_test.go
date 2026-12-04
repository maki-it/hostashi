// SPDX-License-Identifier: AGPL-3.0-or-later

package serve

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/store"
)

// overviewEnv has the sites alpha, beta and gamma, a user granted alpha,
// an agency granted alpha and beta, and the overview served with stub
// sources.
func overviewEnv(t *testing.T, src func(e *apiEnv) OverviewSources) (e *apiEnv, admin, user, agency *http.Cookie) {
	t.Helper()

	e, _ = newFullAPI(t)
	admin = e.adminCookie(t)

	for _, s := range []string{"alpha", "beta", "gamma"} {
		if rec := e.do(t, reqOpts{method: "POST", path: "/api/v1/sites", cookie: admin, body: `{"name":"` + s + `","php":"8.4","domains":["` + s + `.example"]}`}); rec.Code >= 300 {
			t.Fatalf("create %s: %d %s", s, rec.Code, rec.Body)
		}
	}

	user, uid := matrixLogin(t, e, admin, "gina", "user")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(uid, "/grants"), cookie: admin, body: `{"sites":["alpha"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}

	agency, aid := matrixLogin(t, e, admin, "studio", "agency")
	if rec := e.do(t, reqOpts{method: "PUT", path: userPath(aid, "/grants"), cookie: admin, body: `{"sites":["alpha","beta"]}`}); rec.Code != http.StatusOK {
		t.Fatalf("grant agency: %d %s", rec.Code, rec.Body)
	}

	full := e.h
	mux := newRouteMux()
	registerOverview(mux, authn{svc: e.svc, fail: newFail(slog.Default())}, src(e), slog.Default())

	// The overview from the stubs, everything else from the full API.
	e.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/overview/sites" {
			mux.ServeHTTP(w, r)

			return
		}

		full.ServeHTTP(w, r)
	})

	return e, admin, user, agency
}

func overviewOf(t *testing.T, e *apiEnv, o reqOpts) sitesSummaryJSON {
	t.Helper()

	o.method, o.path = "GET", "/api/v1/overview/sites"
	rec := e.do(t, o)

	var out sitesSummaryJSON
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("overview: %d %s", rec.Code, rec.Body)
	}

	if rec.Header().Get("Cache-Control") != "no-store" && len(out.Sites) > 0 {
		t.Errorf("overview is cacheable")
	}

	return out
}

func overviewNames(s sitesSummaryJSON) []string {
	out := []string{}
	for _, r := range s.Sites {
		out = append(out, r.Site)
	}

	slices.Sort(out)

	return out
}

func TestOverviewSites(t *testing.T) {
	finished := time.Date(2026, 12, 4, 3, 0, 0, 0, time.UTC)
	measured := finished.Add(-time.Minute)

	e, admin, user, agency := overviewEnv(t, func(e *apiEnv) OverviewSources {
		return OverviewSources{
			Sites: e.sites.List,
			DiskLimits: func(ctx context.Context) (map[int64]int64, error) {
				out := map[int64]int64{}

				for _, s := range must(e.sites.List(ctx)) {
					if s.Name == "alpha" {
						out[s.ID] = 10 << 30
					}
				}

				return out, nil
			},
			Deploys: func(ctx context.Context) (map[int64]store.SiteDeploy, error) {
				out := map[int64]store.SiteDeploy{}

				for _, s := range must(e.sites.List(ctx)) {
					if s.Name == "beta" {
						out[s.ID] = store.SiteDeploy{Number: 7, State: store.DeployFailed, Created: finished, Finished: finished.Add(time.Minute)}
					}
				}

				return out, nil
			},
			Traffic: func(context.Context) ([]store.SiteTotal, error) {
				return []store.SiteTotal{{Site: "alpha", HTTPRequests: 1200, HTTPOutBytes: 5 << 20}, {Site: "gamma", HTTPRequests: 9}}, nil
			},
			Disk: func(context.Context) ([]agentapi.SiteStats, error) {
				return []agentapi.SiteStats{{Name: "alpha", DiskUsedBytes: 9 << 30, DiskMeasuredAt: measured}, {Name: "beta", DiskUsedBytes: 1}}, nil
			},
			BackupStatus: func(context.Context) (agentapi.BackupStatus, error) {
				return agentapi.BackupStatus{Finished: finished, Items: []agentapi.BackupItemResult{
					{Kind: "files", Site: "alpha"},
					{Kind: "db", Site: "alpha", Database: "alpha_wp"},
					{Kind: "files", Site: "beta"},
					{Kind: "db", Site: "beta", Database: "beta_db", Error: "sftp: dial backup.example.net:23: connection refused"},
					{Kind: "panel"},
				}}, nil
			},
			BackupInfo: func(context.Context) (agentapi.BackupInfo, error) {
				return agentapi.BackupInfo{Excluded: []agentapi.BackupExclusion{{Site: "gamma", Since: finished}}}, nil
			},
		}
	})

	// The admin sees every site.
	if got := overviewNames(overviewOf(t, e, reqOpts{cookie: admin})); !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
		t.Fatalf("admin sees %v", got)
	}

	// A user sees only the granted site, with all its parts.
	raw := e.do(t, reqOpts{method: "GET", path: "/api/v1/overview/sites", cookie: user})
	if strings.Contains(raw.Body.String(), "backup.example.net") || strings.Contains(raw.Body.String(), "beta") || strings.Contains(raw.Body.String(), "gamma") {
		t.Fatalf("user overview leaks: %s", raw.Body)
	}

	got := overviewOf(t, e, reqOpts{cookie: user})
	if len(got.Sites) != 1 {
		t.Fatalf("user sees %v", overviewNames(got))
	}

	a := got.Sites[0]
	if a.Site != "alpha" || a.DiskUsedBytes == nil || *a.DiskUsedBytes != 9<<30 || a.DiskLimitBytes != 10<<30 || a.Requests != 1200 || a.OutBytes != 5<<20 ||
		a.Backup == nil || !a.Backup.OK || !a.Backup.At.Equal(finished) || a.BackupExcluded || a.Deploy != nil {
		t.Fatalf("alpha: %+v", a)
	}

	// An agency sees its two sites: beta's failed database dump fails its
	// backup without the error text, and its disk is not measured yet.
	raw = e.do(t, reqOpts{method: "GET", path: "/api/v1/overview/sites", cookie: agency})
	if strings.Contains(raw.Body.String(), "connection refused") || strings.Contains(raw.Body.String(), "gamma") {
		t.Fatalf("agency overview leaks: %s", raw.Body)
	}

	got = overviewOf(t, e, reqOpts{cookie: agency})
	if names := overviewNames(got); !slices.Equal(names, []string{"alpha", "beta"}) {
		t.Fatalf("agency sees %v", names)
	}

	for _, r := range got.Sites {
		if r.Site != "beta" {
			continue
		}

		if r.Backup == nil || r.Backup.OK || r.DiskUsedBytes != nil || r.DiskLimitBytes != 0 || r.Deploy == nil || r.Deploy.Number != 7 || r.Deploy.State != "failed" || !r.Deploy.At.Equal(finished.Add(time.Minute)) {
			t.Fatalf("beta: %+v", r)
		}
	}

	// An excluded site has no backup result.
	for _, r := range overviewOf(t, e, reqOpts{cookie: admin}).Sites {
		if r.Site == "gamma" && (!r.BackupExcluded || r.Backup != nil || r.Requests != 9) {
			t.Fatalf("gamma: %+v", r)
		}
	}

	// A token limited to alpha sees only alpha, even the admin's.
	tok := e.createToken(t, admin, `{"name":"alpha only","scopes":["sites:read"],"expiresInDays":1,"sites":["alpha"]}`)
	if names := overviewNames(overviewOf(t, e, reqOpts{header: bearerHeader(tok.Token)})); !slices.Equal(names, []string{"alpha"}) {
		t.Fatalf("site token sees %v", names)
	}

	// A token without sites:read gets 403, no login 401.
	noScope := e.createToken(t, admin, `{"name":"backups","scopes":["backups:read"],"expiresInDays":1}`)
	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/overview/sites", header: bearerHeader(noScope.Token)}); rec.Code != http.StatusForbidden {
		t.Fatalf("token without scope: %d", rec.Code)
	}

	if rec := e.do(t, reqOpts{method: "GET", path: "/api/v1/overview/sites"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
}

// A failing source leaves its part out; the sites are still listed.
func TestOverviewSitesPartsFail(t *testing.T) {
	boom := errors.New("agent gone")

	e, _, user, _ := overviewEnv(t, func(e *apiEnv) OverviewSources {
		return OverviewSources{
			Sites:        e.sites.List,
			DiskLimits:   func(context.Context) (map[int64]int64, error) { return nil, boom },
			Deploys:      func(context.Context) (map[int64]store.SiteDeploy, error) { return nil, boom },
			Traffic:      func(context.Context) ([]store.SiteTotal, error) { return nil, boom },
			Disk:         func(context.Context) ([]agentapi.SiteStats, error) { return nil, boom },
			BackupStatus: func(context.Context) (agentapi.BackupStatus, error) { return agentapi.BackupStatus{}, boom },
			BackupInfo:   func(context.Context) (agentapi.BackupInfo, error) { return agentapi.BackupInfo{}, boom },
		}
	})

	got := overviewOf(t, e, reqOpts{cookie: user})
	if len(got.Sites) != 1 || got.Sites[0].Site != "alpha" || got.Sites[0].DiskUsedBytes != nil || got.Sites[0].Backup != nil || got.Sites[0].Requests != 0 {
		t.Fatalf("overview with failed parts: %+v", got)
	}
}

// Without sources beyond the sites (no agent, no usage), the overview
// still answers.
func TestOverviewSitesNoSources(t *testing.T) {
	e, _, user, _ := overviewEnv(t, func(e *apiEnv) OverviewSources { return OverviewSources{Sites: e.sites.List} })

	if got := overviewOf(t, e, reqOpts{cookie: user}); len(got.Sites) != 1 || got.Sites[0].BackupExcluded {
		t.Fatalf("overview without sources: %+v", got)
	}
}

func TestBackupsBySite(t *testing.T) {
	if got := backupsBySite(agentapi.BackupStatus{Items: []agentapi.BackupItemResult{{Site: "alpha"}}}); len(got) != 0 {
		t.Fatalf("an unfinished run counts: %v", got)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}

	return v
}
