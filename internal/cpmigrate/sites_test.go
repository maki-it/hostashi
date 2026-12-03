// SPDX-License-Identifier: AGPL-3.0-or-later

package cpmigrate_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/cloudpanel/plan"
	"github.com/maki-it/hostashi/internal/cloudpanel/scan"
	"github.com/maki-it/hostashi/internal/cpmigrate"
)

type fakeImporter struct {
	got []agentapi.CloudPanelImportRequest
}

func (f *fakeImporter) Start(_ context.Context, r agentapi.CloudPanelImportRequest) (agentapi.CloudPanelImport, error) {
	f.got = append(f.got, r)

	return agentapi.CloudPanelImport{ID: "0123456789abcdef", Site: r.Site, State: agentapi.ImportQueued}, nil
}

func (f *fakeImporter) List(_ context.Context, site string) ([]agentapi.CloudPanelImport, error) {
	return []agentapi.CloudPanelImport{{ID: "0123456789abcdef", Site: site}}, nil
}

func (f *fakeImporter) Activate(_ context.Context, site string) (agentapi.CloudPanelActivated, error) {
	if site == "empty" {
		return agentapi.CloudPanelActivated{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "import the site's files first"}
	}

	return agentapi.CloudPanelActivated{Site: site, Previous: "htdocs-before-import-20261119-120000"}, nil
}

func (f *fakeImporter) Get(_ context.Context, id string) (agentapi.CloudPanelImport, error) {
	return agentapi.CloudPanelImport{ID: id}, nil
}

func (f *fakeImporter) Leftovers(_ context.Context, _ string) ([]agentapi.CloudPanelLeftover, error) {
	return []agentapi.CloudPanelLeftover{{Path: agentapi.CloudPanelImportDBDir, Kind: agentapi.LeftoverDumps, Bytes: 10, Files: 1}}, nil
}

// RemoveLeftovers removes all but "cloudpanel-import", which fails.
func (f *fakeImporter) RemoveLeftovers(_ context.Context, _ string, paths []string) ([]string, error) {
	var out []string

	for _, p := range paths {
		if p == agentapi.CloudPanelImportDir {
			return out, &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "an import is in progress"}
		}

		out = append(out, p)
	}

	return out, nil
}

func sitesReport(t *testing.T) []byte {
	t.Helper()

	site := func(user, typ string, st scan.Status, php string, extra func(*scan.Site)) scan.Site {
		s := scan.Site{
			Name: user + ".example.com", User: user, Type: typ, Status: st,
			Domains: []string{user + ".example.com"}, DocRoot: "/home/" + user + "/htdocs/" + user + ".example.com",
			Sources: []string{"/etc/nginx/sites-enabled/" + user + ".conf"},
		}
		if php != "" {
			s.Pool = &scan.Pool{User: user, Version: php}
		}

		if extra != nil {
			extra(&s)
		}

		return s
	}

	b, err := json.Marshal(scan.Report{Format: scan.Format, Sites: []scan.Site{
		site("alpha", "php", scan.StatusClean, "8.4", func(s *scan.Site) {
			s.RedirectFrom = []string{"www.alpha.example.com"}
			s.Usage = &scan.Usage{Bytes: 12 << 30, Inodes: 700_000}
			s.Cron = []scan.CronJob{{Schedule: "*/5 * * * *", Command: "php wp-cron.php", Line: 1}, {Schedule: "@reboot", Command: "x", Line: 2}}
			s.SSHKeys = []scan.SSHKey{{Public: edKey(t), Comment: "kim@laptop"}, {Public: "ssh-dss AAAA", Comment: "old"}}
			s.ObjectCache = true
			s.Pool.Settings = map[string]string{"php_admin_value[memory_limit]": "512M", "php_admin_value[open_basedir]": "/home/alpha/"}
		}),
		site("beta", "php", scan.StatusClean, "8.1", nil),
		site("gamma", "ruby", scan.StatusClean, "", nil),
		{Name: "x", Status: scan.StatusBlocked, Findings: []scan.Finding{{Severity: scan.SevBlocker, Code: "path_escape", Msg: "no"}}},
	}})
	if err != nil {
		t.Fatal(err)
	}

	return b
}

func TestCreateSiteAndImport(t *testing.T) {
	var existing []string

	target := func(context.Context) (plan.Target, error) {
		return plan.Target{Sites: existing, PHP: []string{"8.4"}}, nil
	}

	svc, _ := newService(t, target)

	rep, err := svc.Upload(t.Context(), 1, bytes.NewReader(sitesReport(t)))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{}); !errors.Is(err, cpmigrate.ErrNoImporter) {
		t.Fatalf("not connected: %v", err)
	}

	var created []cpmigrate.NewSite

	imp := &fakeImporter{}
	svc.Connect(func(_ context.Context, _ int64, s cpmigrate.NewSite) (cpmigrate.Created, error) {
		created = append(created, s)
		existing = append(existing, s.Name)

		return cpmigrate.Created{Cron: len(s.Cron), SSHKeys: len(s.SSHKeys), ObjectCache: s.ObjectCache, PHPSettings: s.PHPSettings != nil}, nil
	}, imp)

	// The redirect host makes alpha a review site.
	var pe *cpmigrate.PlanError
	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{}); !errors.Is(err, cpmigrate.ErrNeedsReview) || !errors.As(err, &pe) || len(pe.Reasons) == 0 {
		t.Fatalf("unreviewed: %v", err)
	}

	ps, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{Reviewed: true})
	if err != nil {
		t.Fatal(err)
	}

	// The new site's limits start from the old home's use (ADR-0015).
	if u := created[0].Usage; u == nil || u.Bytes != 12<<30 || u.Inodes != 700_000 || ps.HomeBytes != 12<<30 || ps.HomeInodes != 700_000 {
		t.Fatalf("usage %+v, plan %d bytes %d inodes", u, ps.HomeBytes, ps.HomeInodes)
	}

	if len(created[0].SSHKeys) != 1 || created[0].SSHKeys[0].Label != "kim@laptop" || ps.SSHImport != 1 || ps.SSHKeys != 1 {
		t.Fatalf("ssh keys %+v, plan %d/%d", created[0].SSHKeys, ps.SSHKeys, ps.SSHImport)
	}

	// The old site's object cache becomes its own (ADR-0045).
	if !created[0].ObjectCache || !ps.ObjectCache || !ps.ObjectCacheOn || !slices.ContainsFunc(pe.Reasons, func(r plan.Reason) bool { return r.Code == "object_cache" }) {
		t.Fatalf("object cache %v, plan %v/%v, reasons %+v", created[0].ObjectCache, ps.ObjectCache, ps.ObjectCacheOn, pe.Reasons)
	}

	// The pool's allowlisted PHP settings come along (ADR-0049).
	if p := created[0].PHPSettings; p == nil || p.MemoryLimit != 512<<20 || ps.PHPSettings != 1 || !ps.PHPSettingsOn {
		t.Fatalf("php settings %+v, plan %d/%v", p, ps.PHPSettings, ps.PHPSettingsOn)
	}

	if len(created[0].Cron) != 1 || created[0].Cron[0].Line != 1 || ps.CronImport != 1 {
		t.Fatalf("cron %+v %d", created[0].Cron, ps.CronImport)
	}

	if len(created) != 1 || created[0].Name != "alpha" || created[0].PHP != "8.4" ||
		!slices.Equal(created[0].Domains, []string{"alpha.example.com", "www.alpha.example.com"}) || ps.Name != "alpha" {
		t.Fatalf("created %+v", created)
	}

	// PHP 8.1 is not installed: review, with another version.
	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "beta", cpmigrate.CreateOptions{Reviewed: true, PHP: "7.0"}); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("bad php: %v", err)
	}

	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "beta", cpmigrate.CreateOptions{Reviewed: true, PHP: "8.4"}); err != nil || created[1].PHP != "8.4" || created[1].PHPSettings != nil {
		t.Fatalf("beta: %v %+v", err, created)
	}

	for name, want := range map[string]error{"gamma": cpmigrate.ErrSkipped, "x": cpmigrate.ErrNoSite, "nobody": cpmigrate.ErrNoSite, "alpha": cpmigrate.ErrSkipped} {
		if _, err := svc.CreateSite(t.Context(), 1, rep.ID, name, cpmigrate.CreateOptions{Reviewed: true}); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}

	if _, err := svc.CreateSite(t.Context(), 1, "00000000000000000000000000000000", "alpha", cpmigrate.CreateOptions{}); !errors.Is(err, cpmigrate.ErrNotFound) {
		t.Fatalf("unknown report: %v", err)
	}

	// The import takes the remote user and document root from the report.
	dbs := []agentapi.CloudPanelDBMap{{From: "alpha_wp", To: "alpha_db"}}

	got, err := svc.StartImport(t.Context(), 1, rep.ID, "alpha", dbs)
	if err != nil || got.ID != "0123456789abcdef" {
		t.Fatalf("import: %+v %v", got, err)
	}

	want := agentapi.CloudPanelImportRequest{Site: "alpha", RemoteUser: "alpha", DocRoot: "/home/alpha/htdocs/alpha.example.com", Databases: dbs}
	if len(imp.got) != 1 || imp.got[0].DocRoot != want.DocRoot || imp.got[0].RemoteUser != want.RemoteUser || imp.got[0].Databases[0] != dbs[0] {
		t.Fatalf("request %+v", imp.got)
	}

	if _, err := svc.StartImport(t.Context(), 1, rep.ID, "alpha", []agentapi.CloudPanelDBMap{{From: "a", To: "mysql"}}); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("bad database: %v", err)
	}

	if _, err := svc.StartImport(t.Context(), 1, rep.ID, "x", nil); !errors.Is(err, cpmigrate.ErrNoSite) {
		t.Fatalf("blocked site: %v", err)
	}

	if l, err := svc.Imports(t.Context(), "alpha"); err != nil || len(l) != 1 {
		t.Fatalf("list: %v %v", l, err)
	}

	if _, err := svc.Imports(t.Context(), "Bad"); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("list bad site: %v", err)
	}

	if r, err := svc.Activate(t.Context(), 1, "alpha"); err != nil || r.Previous == "" {
		t.Fatalf("activate: %+v %v", r, err)
	}

	if _, err := svc.Activate(t.Context(), 1, "../x"); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("activate bad site: %v", err)
	}

	if l, err := svc.Leftovers(t.Context(), "alpha"); err != nil || len(l) != 1 {
		t.Fatalf("leftovers: %v %v", l, err)
	}

	if _, err := svc.Leftovers(t.Context(), "../x"); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("leftovers bad site: %v", err)
	}

	if _, err := svc.RemoveLeftovers(t.Context(), 1, "alpha", []string{agentapi.CloudPanelImportDBDir}, "beta"); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("remove with the wrong name: %v", err)
	}

	if _, err := svc.RemoveLeftovers(t.Context(), 1, "alpha", []string{"htdocs"}, "alpha"); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("remove the web root: %v", err)
	}

	// A failure after the first path still reports and audits what went.
	if r, err := svc.RemoveLeftovers(t.Context(), 1, "alpha", []string{agentapi.CloudPanelImportDBDir, agentapi.CloudPanelImportDir}, "alpha"); err == nil ||
		len(r) != 1 || r[0] != agentapi.CloudPanelImportDBDir {
		t.Fatalf("remove: %v %v", r, err)
	}

	if _, err := svc.Import(t.Context(), "nope"); !errors.Is(err, cpmigrate.ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}

	if g, err := svc.Import(t.Context(), "0123456789abcdef"); err != nil || g.ID != "0123456789abcdef" {
		t.Fatalf("get: %v", err)
	}
}

// TestCreatePythonSite: a Python site gets the newest installed line or the
// chosen one (ADR-0061).
func TestCreatePythonSite(t *testing.T) {
	svc, _ := newService(t, func(context.Context) (plan.Target, error) {
		return plan.Target{Python: []string{"3.12", "3.13"}}, nil
	})

	b, err := json.Marshal(scan.Report{Format: scan.Format, Sites: []scan.Site{{
		Name: "blog.example.com", User: "blog", Type: "python", Status: scan.StatusClean, Upstream: "http://127.0.0.1:8000", Project: "requirements.txt",
		Domains: []string{"blog.example.com"}, DocRoot: "/home/blog/htdocs/blog.example.com", Sources: []string{"/etc/nginx/sites-enabled/blog.conf"},
	}}})
	if err != nil {
		t.Fatal(err)
	}

	rep, err := svc.Upload(t.Context(), 1, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}

	var created []cpmigrate.NewSite

	svc.Connect(func(_ context.Context, _ int64, s cpmigrate.NewSite) (cpmigrate.Created, error) {
		created = append(created, s)

		return cpmigrate.Created{}, nil
	}, &fakeImporter{})

	for _, o := range []cpmigrate.CreateOptions{{Reviewed: true, Python: "3.8"}, {Reviewed: true, Node: "24"}} {
		if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "blog", o); !errors.Is(err, cpmigrate.ErrBadRequest) {
			t.Errorf("%+v: %v", o, err)
		}
	}

	ps, err := svc.CreateSite(t.Context(), 1, rep.ID, "blog", cpmigrate.CreateOptions{Reviewed: true, Python: "3.12"})
	if err != nil || ps.Python != "3.12" || len(created) != 1 || created[0].Python != "3.12" || created[0].Node != "" || created[0].PHP != "" {
		t.Fatalf("python: %+v %+v %v", ps, created, err)
	}
}

// TestCreateNodeAndProxySites: a Node.js site gets the newest installed
// line or the chosen one, a reverse proxy site only its target (ADR-0054).
func TestCreateNodeAndProxySites(t *testing.T) {
	var existing []string

	svc, _ := newService(t, func(context.Context) (plan.Target, error) {
		return plan.Target{Sites: existing, PHP: []string{"8.4"}, Node: []string{"22", "24"}}, nil
	})

	site := func(user, typ, upstream string) scan.Site {
		return scan.Site{
			Name: user + ".example.com", User: user, Type: typ, Status: scan.StatusClean, Upstream: upstream,
			Domains: []string{user + ".example.com"}, DocRoot: "/home/" + user + "/htdocs/" + user + ".example.com",
			Sources: []string{"/etc/nginx/sites-enabled/" + user + ".conf"},
			Cron:    []scan.CronJob{{Schedule: "@daily", Command: "true", Line: 1}},
			Usage:   &scan.Usage{Bytes: 1 << 20, Inodes: 10},
		}
	}

	b, err := json.Marshal(scan.Report{Format: scan.Format, Sites: []scan.Site{
		site("api", "nodejs", "http://127.0.0.1:3000"), site("web", "nodejs", "http://127.0.0.1:3001"),
		site("portal", "proxy", "http://10.0.0.5:8080"), site("local", "proxy", "http://127.0.0.1:8080"),
	}})
	if err != nil {
		t.Fatal(err)
	}

	rep, err := svc.Upload(t.Context(), 1, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}

	var created []cpmigrate.NewSite

	imp := &fakeImporter{}
	svc.Connect(func(_ context.Context, _ int64, s cpmigrate.NewSite) (cpmigrate.Created, error) {
		created = append(created, s)
		existing = append(existing, s.Name)

		return cpmigrate.Created{Cron: len(s.Cron)}, nil
	}, imp)

	ps, err := svc.CreateSite(t.Context(), 1, rep.ID, "api", cpmigrate.CreateOptions{Reviewed: true})
	if err != nil || ps.Node != "24" || created[0].Node != "24" || created[0].PHP != "" || created[0].Proxy != "" || len(created[0].Cron) != 1 {
		t.Fatalf("node: %+v %+v %v", ps, created, err)
	}

	for _, o := range []cpmigrate.CreateOptions{{Reviewed: true, Node: "19"}, {Reviewed: true, PHP: "8.4"}} {
		if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "web", o); !errors.Is(err, cpmigrate.ErrBadRequest) {
			t.Errorf("%+v: %v", o, err)
		}
	}

	if ps, err := svc.CreateSite(t.Context(), 1, rep.ID, "web", cpmigrate.CreateOptions{Reviewed: true, Node: "22"}); err != nil || ps.Node != "22" || created[1].Node != "22" {
		t.Fatalf("chosen line: %+v %v", ps, err)
	}

	// A reverse proxy site: no pool, no home, no cron jobs, no files.
	for _, o := range []cpmigrate.CreateOptions{{Reviewed: true, Pool: "vol1"}, {Reviewed: true, Node: "24"}} {
		if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "portal", o); !errors.Is(err, cpmigrate.ErrBadRequest) {
			t.Errorf("proxy %+v: %v", o, err)
		}
	}

	ps, err = svc.CreateSite(t.Context(), 1, rep.ID, "portal", cpmigrate.CreateOptions{Reviewed: true})
	if c := created[2]; err != nil || c.Proxy != "http://10.0.0.5:8080" || c.Usage != nil || len(c.Cron) != 0 || c.Node != "" || ps.CronImport != 0 {
		t.Fatalf("proxy: %+v %+v %v", ps, created, err)
	}

	if _, err := svc.StartImport(t.Context(), 1, rep.ID, "portal", nil); !errors.Is(err, cpmigrate.ErrBadRequest) || len(imp.got) != 0 {
		t.Fatalf("import of a proxy: %v %v", err, imp.got)
	}

	if _, err := svc.ReportSite(t.Context(), rep.ID, "portal"); !errors.Is(err, cpmigrate.ErrBadRequest) {
		t.Fatalf("snippets of a proxy: %v", err)
	}

	// A proxy to this server is skipped.
	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "local", cpmigrate.CreateOptions{Reviewed: true}); !errors.Is(err, cpmigrate.ErrSkipped) {
		t.Fatalf("local proxy: %v", err)
	}
}

func TestImportRefusesTwinUsers(t *testing.T) {
	svc, _ := newService(t, nil)
	svc.Connect(func(context.Context, int64, cpmigrate.NewSite) (cpmigrate.Created, error) {
		return cpmigrate.Created{}, nil
	}, &fakeImporter{})

	s := scan.Site{Name: "a", User: "alpha", Type: "static", Status: scan.StatusClean, Domains: []string{"a.example.com"}, DocRoot: "/home/alpha/htdocs/a"}
	s2 := s
	s2.Domains, s2.DocRoot = []string{"b.example.com"}, "/home/alpha/htdocs/b"

	b, _ := json.Marshal(scan.Report{Format: scan.Format, Sites: []scan.Site{s, s2}})

	rep, err := svc.Upload(t.Context(), 1, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.StartImport(t.Context(), 1, rep.ID, "alpha", nil); !errors.Is(err, cpmigrate.ErrSkipped) {
		t.Fatalf("twin users: %v", err)
	}
}

func edKey(t *testing.T) string {
	t.Helper()

	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}

	pk, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}

	return strings.TrimSuffix(string(ssh.MarshalAuthorizedKey(pk)), "\n")
}

func TestCreateSiteWithPageCache(t *testing.T) {
	var existing []string

	svc, _ := newService(t, func(context.Context) (plan.Target, error) {
		return plan.Target{Sites: existing, PHP: []string{"8.4"}}, nil
	})

	site := func(user string) scan.Site {
		return scan.Site{
			Name: user + ".example.com", User: user, Type: "wordpress", Status: scan.StatusReview,
			Domains: []string{user + ".example.com"}, DocRoot: "/home/" + user + "/htdocs/" + user + ".example.com",
			Pool:     &scan.Pool{User: user, Version: "8.4"},
			Sources:  []string{"/etc/nginx/sites-enabled/" + user + ".conf"},
			Findings: []scan.Finding{{Severity: scan.SevReview, Code: "vhost_cache_tier", Msg: "cache"}},
		}
	}

	b, err := json.Marshal(scan.Report{Format: scan.Format, Sites: []scan.Site{site("alpha"), site("beta")}})
	if err != nil {
		t.Fatal(err)
	}

	rep, err := svc.Upload(t.Context(), 1, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	svc.Connect(func(_ context.Context, _ int64, s cpmigrate.NewSite) (cpmigrate.Created, error) {
		got = append(got, s.PageCache)
		existing = append(existing, s.Name)

		return cpmigrate.Created{PageCache: s.PageCache != ""}, nil
	}, &fakeImporter{})

	ps, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{Reviewed: true})
	if err != nil || ps.PageCache != agentapi.PageCacheWordPress {
		t.Fatalf("proposed cache: %+v %v", ps, err)
	}

	off := false

	ps, err = svc.CreateSite(t.Context(), 1, rep.ID, "beta", cpmigrate.CreateOptions{Reviewed: true, PageCache: &off})
	if err != nil || ps.PageCache != "" {
		t.Fatalf("cache left off: %+v %v", ps, err)
	}

	if !slices.Equal(got, []string{agentapi.PageCacheWordPress, ""}) {
		t.Fatalf("created with %q", got)
	}
}

// TestCreateSiteOnPool: the import puts a site on the chosen pool, after
// checking that the pool exists, is mounted and has room for the old home
// (ADR-0016, spike S9 finding 8).
func TestCreateSiteOnPool(t *testing.T) {
	var existing []string

	svc, _ := newService(t, func(context.Context) (plan.Target, error) {
		return plan.Target{Sites: existing, PHP: []string{"8.4"}}, nil
	})

	rep, err := svc.Upload(t.Context(), 1, bytes.NewReader(sitesReport(t)))
	if err != nil {
		t.Fatal(err)
	}

	var pools []string

	svc.Connect(func(_ context.Context, _ int64, s cpmigrate.NewSite) (cpmigrate.Created, error) {
		pools = append(pools, s.Pool)
		existing = append(existing, s.Name)

		return cpmigrate.Created{}, nil
	}, &fakeImporter{})

	listErr := error(nil)

	svc.ConnectPools(func(context.Context) ([]agentapi.PoolInfo, error) {
		return []agentapi.PoolInfo{
			{Name: "default", Path: "/home", Available: true, FreeBytes: 5 << 30, TotalBytes: 38 << 30},
			{Name: "vol1", Path: "/srv/vol1", Available: true, FreeBytes: 180 << 30, TotalBytes: 200 << 30},
			{Name: "gone", Path: "/srv/gone"},
		}, listErr
	})

	// alpha uses 12 GiB on the old server.
	for pool, want := range map[string]error{
		"default": cpmigrate.ErrPool, // 5 GiB free
		"gone":    cpmigrate.ErrPool, // volume missing
		"nosuch":  cpmigrate.ErrPool,
		"Bad/X":   cpmigrate.ErrBadRequest,
	} {
		if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{Reviewed: true, Pool: pool}); !errors.Is(err, want) {
			t.Errorf("pool %s: %v, want %v", pool, err, want)
		}
	}

	listErr = errors.New("agent down")

	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{Reviewed: true, Pool: "vol1"}); err == nil {
		t.Error("created without the pool list")
	}

	listErr = nil

	if len(pools) != 0 {
		t.Fatalf("created despite refusals: %v", pools)
	}

	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{Reviewed: true, Pool: "vol1"}); err != nil {
		t.Fatal(err)
	}

	// beta has no measured use; the default pool takes it unchecked.
	if _, err := svc.CreateSite(t.Context(), 1, rep.ID, "beta", cpmigrate.CreateOptions{Reviewed: true}); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(pools, []string{"vol1", ""}) {
		t.Fatalf("pools %q", pools)
	}
}

func TestCreateSiteTakesTheProfile(t *testing.T) {
	var existing []string

	svc, _ := newService(t, func(context.Context) (plan.Target, error) {
		return plan.Target{Sites: existing, PHP: []string{"8.3", "8.4"}}, nil
	})

	site := func(user, typ string) scan.Site {
		return scan.Site{
			Name: user + ".example.com", User: user, Type: typ, Status: scan.StatusClean,
			Domains: []string{user + ".example.com"}, DocRoot: "/home/" + user + "/htdocs/" + user + ".example.com",
			Pool:    &scan.Pool{User: user, Version: "8.4"},
			Sources: []string{"/etc/nginx/sites-enabled/" + user + ".conf"},
		}
	}

	b, err := json.Marshal(scan.Report{Format: scan.Format, Sites: []scan.Site{site("alpha", "wordpress"), site("beta", "wordpress"), site("gamma", "php")}})
	if err != nil {
		t.Fatal(err)
	}

	rep, err := svc.Upload(t.Context(), 1, bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	svc.Connect(func(_ context.Context, _ int64, s cpmigrate.NewSite) (cpmigrate.Created, error) {
		got = append(got, s.Profile)
		existing = append(existing, s.Name)

		return cpmigrate.Created{}, nil
	}, &fakeImporter{})

	ps, err := svc.CreateSite(t.Context(), 1, rep.ID, "alpha", cpmigrate.CreateOptions{})
	if err != nil || ps.Profile != "wordpress" {
		t.Fatalf("WordPress site: %+v %v", ps, err)
	}

	// The PHP version chosen for the import decides, like the plan's.
	ps, err = svc.CreateSite(t.Context(), 1, rep.ID, "beta", cpmigrate.CreateOptions{PHP: "8.3"})
	if err != nil || ps.Profile != "wordpress" || ps.PHP != "8.3" {
		t.Fatalf("WordPress on PHP 8.3: %+v %v", ps, err)
	}

	ps, err = svc.CreateSite(t.Context(), 1, rep.ID, "gamma", cpmigrate.CreateOptions{})
	if err != nil || ps.Profile != "" {
		t.Fatalf("plain PHP site: %+v %v", ps, err)
	}

	if !slices.Equal(got, []string{"wordpress", "wordpress", ""}) {
		t.Fatalf("created with %q", got)
	}
}
