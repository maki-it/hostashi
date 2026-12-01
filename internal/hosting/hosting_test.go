// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/snippet"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/web"
)

// fakeAgent keeps accounts and the live web state in memory, like the real
// agent: delete is refused while the site has a virtual host.
type fakeAgent struct {
	mu       sync.Mutex
	accounts map[string]bool
	// snippetReqs are the snippet checks the service asked for.
	snippetReqs []agentapi.SnippetCheckRequest
	web         agentapi.WebApplyRequest
	applies     int

	createErr, deleteErr, webErr, tlsErr error
	installed                            int
	ownCSR                               map[string]bool // custom CSR pending
	certDeletes                          []string
	pairs                                map[string]agentapi.TLSCertInfo // installed or uploaded pairs
	copies                               []agentapi.TLSCopyRequest
	copyErr                              error

	dbs     map[string]string // database -> site
	dbUsers map[string]string // user -> database
	dbErr   error             // returned by every db call while set
	userErr error             // returned by DBUserCreate while set
	userMax map[string]uint32 // connection limit of each created user
	jobs    map[string]agentapi.DBJob
	remote  []agentapi.DBRemoteJobRequest // db.remote.start requests

	pages     map[string]map[string][]byte // "<id>.<digest>" -> files
	uploads   int
	pageErr   error
	pageGones []string

	purges   []string
	purgeErr error
}

func newFake() *fakeAgent {
	return &fakeAgent{accounts: map[string]bool{}, dbs: map[string]string{}, dbUsers: map[string]string{}, jobs: map[string]agentapi.DBJob{}, pages: map[string]map[string][]byte{}}
}

func (f *fakeAgent) SiteCreate(_ context.Context, req agentapi.SiteCreateRequest) (agentapi.SiteInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.createErr != nil {
		return agentapi.SiteInfo{}, f.createErr
	}

	if f.accounts[req.User] {
		return agentapi.SiteInfo{}, &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "exists"}
	}

	f.accounts[req.User] = true

	return agentapi.SiteInfo{User: req.User, UID: 1001, GID: 1001, Pool: req.Pool}, nil
}

func (f *fakeAgent) SiteDelete(_ context.Context, req agentapi.SiteDeleteRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.deleteErr != nil {
		return f.deleteErr
	}

	if !f.accounts[req.User] {
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	for _, s := range f.web.Sites {
		if s.User == req.User && (!req.AccountOnly || s.Redirect == nil && s.Proxy == nil) {
			return &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "site still has a virtual host"}
		}
	}

	delete(f.accounts, req.User)

	return nil
}

func (f *fakeAgent) WebApply(_ context.Context, req agentapi.WebApplyRequest) (agentapi.WebApplyResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if err := req.Validate(); err != nil {
		return agentapi.WebApplyResponse{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	}

	for _, s := range req.Sites {
		// Redirect and reverse proxy sites need no account (ADR-0054).
		if !f.accounts[s.User] && s.Redirect == nil && s.Proxy == nil {
			return agentapi.WebApplyResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
		}

		if m := s.Maintenance; m != nil && f.pages[m.Page+"."+m.Digest] == nil {
			return agentapi.WebApplyResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "page not stored"}
		}
	}

	if f.webErr != nil {
		return agentapi.WebApplyResponse{}, f.webErr
	}

	f.applies++
	f.web = req

	return agentapi.WebApplyResponse{Generation: f.applies, Changed: true}, nil
}

// TLSCSR returns a fake request that names the domains.
func (f *fakeAgent) TLSCSR(_ context.Context, user string, domains []string) (string, error) {
	return "csr " + user + " " + strings.Join(domains, ","), nil
}

// TLSInstall accepts a fake chain from fakeIssuer.
func (f *fakeAgent) TLSInstall(_ context.Context, user, chain string) (agentapi.TLSCertInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.tlsErr != nil {
		return agentapi.TLSCertInfo{}, f.tlsErr
	}

	parts := strings.Fields(chain)
	if len(parts) != 4 || parts[0] != "cert" || parts[1] != user {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "bad chain"}
	}

	f.installed++

	info := agentapi.TLSCertInfo{Domains: strings.Split(parts[2], ","), NotAfter: time.Unix(0, 0).Add(parseDays(parts[3]))}
	f.setLive(user, info)

	return info, nil
}

// setLive remembers the live pair of a name; f.mu is held.
func (f *fakeAgent) setLive(user string, info agentapi.TLSCertInfo) {
	if f.pairs == nil {
		f.pairs = map[string]agentapi.TLSCertInfo{}
	}

	f.pairs[user] = info
}

// TLSCopy copies a live pair the agent knows, like the agent checks it.
func (f *fakeAgent) TLSCopy(_ context.Context, req agentapi.TLSCopyRequest) (agentapi.TLSCertInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.copyErr != nil {
		return agentapi.TLSCertInfo{}, f.copyErr
	}

	info, ok := f.pairs[req.From]
	if !ok {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "the site has no certificate"}
	}

	if m := agentapi.MissingNames(info.Domains, req.Domains); len(m) > 0 {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the certificate does not cover " + strings.Join(m, ", ")}
	}

	f.copies = append(f.copies, req)
	f.setLive(req.To, info)

	return info, nil
}

// TLSCustomCSR remembers a pending custom key.
func (f *fakeAgent) TLSCustomCSR(_ context.Context, user string, domains []string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.ownCSR == nil {
		f.ownCSR = map[string]bool{}
	}

	f.ownCSR[user] = true

	return "owncsr " + user + " " + strings.Join(domains, ","), nil
}

// TLSUpload accepts "own <names> <day> [untrusted]" with key "key", or
// without a key after TLSCustomCSR, and checks the names like the agent.
func (f *fakeAgent) TLSUpload(_ context.Context, req agentapi.TLSUploadRequest) (agentapi.TLSCertInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	parts := strings.Fields(req.Chain)
	if len(parts) < 3 || parts[0] != "own" {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "bad chain"}
	}

	switch {
	case req.Key == "" && !f.ownCSR[req.User]:
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "no key given and no pending CSR"}
	case req.Key != "" && req.Key != "key":
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "the key does not belong to the certificate"}
	}

	names := strings.Split(parts[1], ",")
	if m := agentapi.MissingNames(names, req.Domains); len(m) > 0 {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the certificate does not cover " + strings.Join(m, ", ")}
	}

	trusted := len(parts) < 4
	if !trusted && !req.AllowUntrusted {
		return agentapi.TLSCertInfo{}, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the chain is not publicly trusted"}
	}

	if req.Key == "" {
		delete(f.ownCSR, req.User)
	}

	info := agentapi.TLSCertInfo{Domains: names, NotAfter: time.Unix(0, 0).Add(parseDays(parts[2])), Issuer: "Test CA", Fingerprint: "ab12", Trusted: trusted}
	f.setLive(req.User, info)

	return info, nil
}

func (f *fakeAgent) TLSInfo(_ context.Context, user string) (agentapi.TLSInfoResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	res := agentapi.TLSInfoResponse{}
	if f.ownCSR[user] {
		res.CSR = "owncsr " + user
	}

	return res, nil
}

func (f *fakeAgent) TLSDelete(_ context.Context, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.certDeletes = append(f.certDeletes, user)

	return nil
}

func parseDays(s string) time.Duration {
	n, _ := strconv.Atoi(s)

	return time.Duration(n) * 24 * time.Hour
}

func (f *fakeAgent) PHPVersions(context.Context) ([]string, error) {
	return []string{"8.3", "8.4"}, nil
}

// live returns "user=domain,domain" for every site in the live web state.
func (f *fakeAgent) live() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	var out []string

	for _, s := range f.web.Sites {
		entry := fmt.Sprintf("%s=%v", s.User, s.Domains)
		if s.PHP != "" {
			entry += "+php" + s.PHP
		}

		if s.TLS {
			entry += "+tls"
		}

		if s.Disabled {
			entry += "+disabled"
		}

		if p := s.DisabledPage; p != nil {
			entry += "(" + p.Page + ")"
		}

		if m := s.Maintenance; m != nil {
			entry += fmt.Sprintf("+maint(%s%v)", m.Page, m.AllowIPs)
		}

		out = append(out, entry)
	}

	sort.Strings(out)

	return fmt.Sprint(out)
}

func newService(t *testing.T) (*Service, *fakeAgent, *store.Store) {
	t.Helper()

	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = st.Close() })

	u, err := st.CreateFirstUser(t.Context(), "kim", "hash")
	if err != nil || u.ID != 1 {
		t.Fatal(err)
	}

	ag := newFake()

	return New(st, ag, nil), ag, st
}

var errDown = errors.New("agent unavailable")

func TestCreateChangeDelete(t *testing.T) {
	s, ag, st := newService(t)
	ctx := t.Context()

	site, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{" Blog.Example.com ", "www.blog.example.com"}})
	if err != nil {
		t.Fatal(err)
	}

	if site.State != store.SiteActive || site.Pool != "default" || fmt.Sprint(site.Domains) != "[blog.example.com www.blog.example.com]" {
		t.Fatalf("site %+v", site)
	}

	if got := ag.live(); got != "[blog=[blog.example.com www.blog.example.com]]" {
		t.Fatalf("live %s", got)
	}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"x.example.com"}}); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate: %v", err)
	}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "shop", Domains: []string{"www.blog.example.com"}}); !errors.Is(err, ErrDomainTaken) {
		t.Fatalf("taken domain: %v", err)
	}

	if ag.accounts["shop"] {
		t.Fatal("account created for a rejected site")
	}

	if _, err := s.SetDomains(ctx, 1, "blog", []string{"blog.example.org"}); err != nil {
		t.Fatal(err)
	}

	if got := ag.live(); got != "[blog=[blog.example.org]]" {
		t.Fatalf("live %s", got)
	}

	if err := s.Delete(ctx, 1, "blog"); err != nil {
		t.Fatal(err)
	}

	if ag.accounts["blog"] || ag.live() != "[]" {
		t.Fatalf("after delete: accounts %v live %s", ag.accounts, ag.live())
	}

	if _, err := s.Get(ctx, "blog"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}

	var n int
	if err := st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE target = ?`, "blog", &n); err != nil || n != 3 {
		t.Fatalf("audit entries %d %v", n, err)
	}
}

func TestCreateRejectsBadInputWithoutCallingTheAgent(t *testing.T) {
	s, ag, _ := newService(t)

	for name, req := range map[string]CreateRequest{
		"bad name":       {Name: "../etc", Domains: []string{"a.example.com"}},
		"reserved name":  {Name: "root", Domains: []string{"a.example.com"}},
		"bad pool":       {Name: "blog", Pool: "/etc", Domains: []string{"a.example.com"}},
		"no domain":      {Name: "blog"},
		"bad domain":     {Name: "blog", Domains: []string{"a.example.com;"}},
		"twice":          {Name: "blog", Domains: []string{"a.example.com", "A.example.com"}},
		"control domain": {Name: "blog", Domains: []string{"_hostashi_control"}},
		"bad php":        {Name: "blog", PHP: "8.0", Domains: []string{"a.example.com"}},
	} {
		if _, err := s.Create(t.Context(), 1, req); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if len(ag.accounts) != 0 || ag.applies != 0 {
		t.Fatal("the agent was called")
	}
}

func TestCreateFailuresLeaveNothing(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	ag.createErr = errDown
	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); !errors.Is(err, errDown) {
		t.Fatalf("err %v", err)
	}

	if _, err := s.Get(ctx, "blog"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("row stayed: %v", err)
	}

	// nginx refuses: the account is removed again.
	ag.createErr = nil
	ag.webErr = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "nginx rejected the configuration"}

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); !isCode(err, agentrpc.CodePrecondition) {
		t.Fatalf("err %v", err)
	}

	if ag.accounts["blog"] {
		t.Fatal("account stayed")
	}

	if _, err := s.Get(ctx, "blog"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("row stayed: %v", err)
	}

	// Afterwards the same site can be created.
	ag.webErr = nil

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}
}

func TestFailedDomainChangeKeepsTheOldDomains(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	ag.webErr = errDown

	if _, err := s.SetDomains(ctx, 1, "blog", []string{"new.example.com"}); !errors.Is(err, errDown) {
		t.Fatalf("err %v", err)
	}

	site, err := s.Get(ctx, "blog")
	if err != nil || fmt.Sprint(site.Domains) != "[blog.example.com]" {
		t.Fatalf("site %+v %v", site, err)
	}

	if _, err := s.SetDomains(ctx, 1, "nope", []string{"a.example.com"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}
}

func TestDeleteCanBeRepeatedAfterAFailure(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	// The web server change fails: the site stays active and served.
	ag.webErr = errDown
	if err := s.Delete(ctx, 1, "blog"); !errors.Is(err, errDown) {
		t.Fatalf("err %v", err)
	}

	if site, _ := s.Get(ctx, "blog"); site.State != store.SiteActive {
		t.Fatalf("state %s", site.State)
	}

	// The account cannot be removed (processes running): the virtual host
	// is gone, the site waits in state deleting.
	ag.webErr = nil
	ag.deleteErr = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "site user still has running processes"}

	if err := s.Delete(ctx, 1, "blog"); !isCode(err, agentrpc.CodePrecondition) {
		t.Fatalf("err %v", err)
	}

	if site, _ := s.Get(ctx, "blog"); site.State != store.SiteDeleting || ag.live() != "[]" {
		t.Fatalf("state %s live %s", site.State, ag.live())
	}

	// A domain change is refused meanwhile, the retry finishes the job.
	if _, err := s.SetDomains(ctx, 1, "blog", []string{"a.example.com"}); !errors.Is(err, ErrState) {
		t.Fatalf("set domains while deleting: %v", err)
	}

	ag.deleteErr = nil

	if err := s.Delete(ctx, 1, "blog"); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Get(ctx, "blog"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("row stayed: %v", err)
	}
}

func TestPHPVersionChange(t *testing.T) {
	s, ag, st := newService(t)
	ctx := t.Context()

	site, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}})
	if err != nil || site.PHP != "8.4" {
		t.Fatalf("%+v %v", site, err)
	}

	if got := ag.live(); got != "[blog=[blog.example.com]+php8.4]" {
		t.Fatalf("live %s", got)
	}

	if site, err = s.SetPHP(ctx, 1, "blog", "8.3"); err != nil || site.PHP != "8.3" || ag.live() != "[blog=[blog.example.com]+php8.3]" {
		t.Fatalf("%+v %v live %s", site, err, ag.live())
	}

	// The agent refuses: the stored version stays the previous one.
	ag.webErr = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the requested PHP version is not installed"}

	if _, err := s.SetPHP(ctx, 1, "blog", "8.5"); !isCode(err, agentrpc.CodePrecondition) {
		t.Fatalf("err %v", err)
	}

	if got, _ := s.Get(ctx, "blog"); got.PHP != "8.3" {
		t.Fatalf("stored %q", got.PHP)
	}

	ag.webErr = nil

	// "" turns PHP off.
	if _, err := s.SetPHP(ctx, 1, "blog", ""); err != nil || ag.live() != "[blog=[blog.example.com]]" {
		t.Fatalf("%v live %s", err, ag.live())
	}

	for _, v := range []string{"8.0", "8", "../8.4"} {
		if _, err := s.SetPHP(ctx, 1, "blog", v); !errors.Is(err, ErrInvalid) {
			t.Errorf("%q: %v", v, err)
		}
	}

	if _, err := s.SetPHP(ctx, 1, "nope", "8.4"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	if v, err := s.PHPVersions(ctx); err != nil || fmt.Sprint(v) != "[8.3 8.4]" {
		t.Fatalf("versions %v %v", v, err)
	}

	var n int
	if err := st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE action = ?`, "site.php", &n); err != nil || n != 2 {
		t.Fatalf("audit entries %d %v", n, err)
	}
}

func TestDisableKeepsTheSiteButStopsPHP(t *testing.T) {
	s, ag, st := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", PHP: "8.4", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	site, err := s.SetDisabled(ctx, 1, "blog", true, "")
	if err != nil || !site.Disabled || site.PHP != "8.4" || ag.live() != "[blog=[blog.example.com]+disabled(builtin-maintenance)]" {
		t.Fatalf("%+v %v live %s", site, err, ag.live())
	}

	// Other changes keep the site disabled and its PHP off.
	if _, err := s.SetPHP(ctx, 1, "blog", "8.3"); err != nil || ag.live() != "[blog=[blog.example.com]+disabled(builtin-maintenance)]" {
		t.Fatalf("%v live %s", err, ag.live())
	}

	// The agent refuses: the site stays disabled.
	ag.webErr = &agentrpc.Error{Code: agentrpc.CodeInternal, Message: "nginx down"}

	if _, err := s.SetDisabled(ctx, 1, "blog", false, ""); err == nil {
		t.Fatal("enable succeeded although the agent refused")
	}

	if got, _ := s.Get(ctx, "blog"); !got.Disabled {
		t.Fatal("failed enable was stored")
	}

	ag.webErr = nil

	if site, err := s.SetDisabled(ctx, 1, "blog", false, ""); err != nil || site.Disabled || ag.live() != "[blog=[blog.example.com]+php8.3]" {
		t.Fatalf("%+v %v live %s", site, err, ag.live())
	}

	if _, err := s.SetDisabled(ctx, 1, "nope", true, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown site: %v", err)
	}

	var n int
	if err := st.RawCount(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE ?`, "site.%able", &n); err != nil || n != 2 {
		t.Fatalf("audit entries %d %v", n, err)
	}
}

// fakeIssuer signs fake requests; the certificate is valid until day
// validDays after the Unix epoch.
type fakeIssuer struct {
	mu        sync.Mutex
	calls     int
	err       error
	validDays int
	before    func() // runs before each signature
}

func (i *fakeIssuer) Obtain(_ context.Context, csr []byte) ([]byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()

	i.calls++

	if i.before != nil {
		i.before()
	}

	if i.err != nil {
		return nil, i.err
	}

	p := strings.Fields(string(csr)) // "csr user domains"

	return []byte(fmt.Sprintf("cert %s %s %d", p[1], p[2], i.validDays)), nil
}

func TestTLSLifecycle(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	day := func(d int) time.Time { return time.Unix(0, 0).Add(time.Duration(d) * 24 * time.Hour) }
	now := day(1000)
	s.now = func() time.Time { return now }

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetTLS(ctx, 1, "blog", true); !errors.Is(err, ErrNoTLS) {
		t.Fatalf("without issuer: %v", err)
	}

	iss := &fakeIssuer{validDays: 1090}
	s.EnableTLS(iss)

	site, err := s.SetTLS(ctx, 1, "blog", true)
	if err != nil || !site.TLS || ag.live() != "[blog=[blog.example.com]]" {
		t.Fatalf("tls on: %+v %v live %s", site, err, ag.live())
	}

	s.RenewDue(ctx)

	if got := ag.live(); got != "[blog=[blog.example.com]+tls]" || iss.calls != 1 {
		t.Fatalf("after issue: live %s, calls %d", got, iss.calls)
	}

	if got, _ := s.Get(ctx, "blog"); !s.TLSActive(got) {
		t.Fatalf("not active after the web server switch: %+v", got)
	}

	// Still valid for 90 days: nothing to do.
	s.RenewDue(ctx)

	if iss.calls != 1 {
		t.Fatalf("renewed a fresh certificate: %d", iss.calls)
	}

	// A new domain waits for its certificate (ADR-0068): the site stays
	// on HTTPS with the old domains until the new one is there.
	if _, err := s.SetDomains(ctx, 1, "blog", []string{"blog.example.com", "www.blog.example.com"}); err != nil {
		t.Fatal(err)
	}

	if got := ag.live(); got != "[blog=[blog.example.com]+tls]" {
		t.Fatalf("after domain change: %s", got)
	}

	if c, err := s.DomainChange(ctx, "blog"); err != nil || c == nil || fmt.Sprint(c.Domains) != "[blog.example.com www.blog.example.com]" {
		t.Fatalf("pending: %+v %v", c, err)
	}

	s.RenewDue(ctx)

	if c, err := s.DomainChange(ctx, "blog"); err != nil || c != nil {
		t.Fatalf("pending after the switch: %+v %v", c, err)
	}

	if got := ag.live(); got != "[blog=[blog.example.com www.blog.example.com]+tls]" || iss.calls != 2 {
		t.Fatalf("after reissue: %s, calls %d", got, iss.calls)
	}

	// 70 days later the renewal fails: the error is kept, the old
	// certificate keeps serving, and the next try waits RetryAfter.
	now = day(1070)
	iss.err = errors.New("acme: error: 400 :: urn:ietf:params:acme:error:dns :: NXDOMAIN")

	s.RenewDue(ctx)

	site, _ = s.Get(ctx, "blog")
	if !strings.Contains(site.TLSError, "NXDOMAIN") || !site.TLSFailedAt.Equal(now) || ag.live() != "[blog=[blog.example.com www.blog.example.com]+tls]" {
		t.Fatalf("after failure: %+v live %s", site, ag.live())
	}

	s.RenewDue(ctx)

	if iss.calls != 3 {
		t.Fatalf("retried within RetryAfter: %d calls", iss.calls)
	}

	now = now.Add(RetryAfter + time.Minute)
	iss.err = nil
	iss.validDays = 1160

	s.RenewDue(ctx)

	site, _ = s.Get(ctx, "blog")
	if iss.calls != 4 || site.TLSError != "" || !site.TLSNotAfter.Equal(day(1160)) {
		t.Fatalf("after retry: calls %d site %+v", iss.calls, site)
	}

	// Expired without renewal: back to HTTP.
	now = day(1200)
	iss.err = errors.New("down")

	s.RenewDue(ctx)

	if err := s.Sync(ctx); err != nil || ag.live() != "[blog=[blog.example.com www.blog.example.com]]" {
		t.Fatalf("expired: %v live %s", err, ag.live())
	}

	// Off: no more attempts.
	if site, err := s.SetTLS(ctx, 1, "blog", false); err != nil || site.TLS {
		t.Fatalf("off: %+v %v", site, err)
	}

	calls := iss.calls
	now = now.Add(2 * RetryAfter)

	s.RenewDue(ctx)

	if iss.calls != calls {
		t.Fatal("certificate requested for a site without TLS")
	}
}

// The API must not report HTTPS before nginx serves it: the certificate is
// stored first, the web server switch comes after.
func TestTLSNotActiveWhenSwitchFails(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	// The fake certificate counts its days from 1970.
	s.now = func() time.Time { return time.Unix(0, 0).Add(1000 * 24 * time.Hour) }
	s.EnableTLS(&fakeIssuer{validDays: 1090})

	if _, err := s.SetTLS(ctx, 1, "blog", true); err != nil {
		t.Fatal(err)
	}

	ag.mu.Lock()
	ag.webErr = errors.New("agent down")
	ag.mu.Unlock()

	s.RenewDue(ctx)

	got, err := s.Get(ctx, "blog")
	if err != nil || got.TLSNotAfter.IsZero() || s.TLSActive(got) {
		t.Fatalf("certificate stored %v, active %v: %v", got.TLSNotAfter, s.TLSActive(got), err)
	}

	ag.mu.Lock()
	ag.webErr = nil
	ag.mu.Unlock()

	if err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	if got, _ := s.Get(ctx, "blog"); !s.TLSActive(got) {
		t.Fatal("not active after the switch went through")
	}
}

func TestTLSInstallFailureIsRecorded(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	s.now = func() time.Time { return time.Unix(0, 0).Add(1000 * 24 * time.Hour) }
	s.EnableTLS(&fakeIssuer{validDays: 1090})

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SetTLS(ctx, 1, "blog", true); err != nil {
		t.Fatal(err)
	}

	ag.tlsErr = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "the certificate does not belong to the pending key of this site"}

	s.RenewDue(ctx)

	site, _ := s.Get(ctx, "blog")
	if !strings.Contains(site.TLSError, "pending key") || len(site.TLSDomains) != 0 || ag.live() != "[blog=[blog.example.com]]" {
		t.Fatalf("%+v live %s", site, ag.live())
	}
}

func TestCreateWithTLS(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}, TLS: true}); !errors.Is(err, ErrNoTLS) {
		t.Fatalf("without issuer: %v", err)
	}

	if _, err := s.Get(ctx, "blog"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("refused create left a row: %v", err)
	}

	s.now = func() time.Time { return time.Unix(0, 0).Add(1000 * 24 * time.Hour) }
	s.EnableTLS(&fakeIssuer{validDays: 1090})

	site, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}, TLS: true, HSTS: true})
	if err != nil || !site.TLS || !site.HSTS || s.TLSActive(site) || site.State != store.SiteActive {
		t.Fatalf("create: %+v %v", site, err)
	}

	s.RenewDue(ctx)

	if got := ag.live(); got != "[blog=[blog.example.com]+tls]" {
		t.Fatalf("after issue: %s", got)
	}

	ag.mu.Lock()
	hsts := ag.web.Sites[0].HSTS
	ag.mu.Unlock()

	if !hsts {
		t.Fatal("HSTS not sent")
	}
}

func (f *fakeAgent) DBCreate(_ context.Context, site, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.dbErr != nil {
		return f.dbErr
	}

	if !f.accounts[site] {
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
	}

	if _, ok := f.dbs[name]; ok {
		return &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "exists"}
	}

	f.dbs[name] = site

	return nil
}

func (f *fakeAgent) DBDelete(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.dbErr != nil {
		return f.dbErr
	}

	if _, ok := f.dbs[name]; !ok {
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown database"}
	}

	for u, d := range f.dbUsers {
		if d == name {
			delete(f.dbUsers, u)
		}
	}

	delete(f.dbs, name)

	return nil
}

func (f *fakeAgent) DBUserCreate(_ context.Context, database, user, password string, maxConn uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.dbErr != nil {
		return f.dbErr
	}

	if f.userErr != nil {
		return f.userErr
	}

	if agentapi.ValidateDBPassword(password) != nil {
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "bad password"}
	}

	if _, ok := f.dbs[database]; !ok {
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown database"}
	}

	f.dbUsers[user] = database

	if f.userMax == nil {
		f.userMax = map[string]uint32{}
	}

	f.userMax[user] = maxConn

	return nil
}

func (f *fakeAgent) DBUserDelete(_ context.Context, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.dbErr != nil {
		return f.dbErr
	}

	if _, ok := f.dbUsers[user]; !ok {
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown user"}
	}

	delete(f.dbUsers, user)

	return nil
}

func (f *fakeAgent) DBUserPassword(_ context.Context, user, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.dbErr != nil {
		return f.dbErr
	}

	if _, ok := f.dbUsers[user]; !ok {
		return &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown user"}
	}

	return nil
}

func (f *fakeAgent) DBImport(_ context.Context, database, path string) (agentapi.DBJob, error) {
	return f.startJob("import", database, path)
}

func (f *fakeAgent) DBLoad(_ context.Context, database, path string) (agentapi.DBJob, error) {
	return f.startJob("load", database, path)
}

func (f *fakeAgent) DBExport(_ context.Context, database, path string) (agentapi.DBJob, error) {
	return f.startJob("export", database, path)
}

func (f *fakeAgent) startJob(kind, database, path string) (agentapi.DBJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.dbErr != nil {
		return agentapi.DBJob{}, f.dbErr
	}

	if _, ok := f.dbs[database]; !ok {
		return agentapi.DBJob{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown database"}
	}

	j := agentapi.DBJob{ID: fmt.Sprintf("%016x", len(f.jobs)+1), Kind: kind, Database: database, Path: path, State: agentapi.JobRunning}
	f.jobs[j.ID] = j

	return j, nil
}

func (f *fakeAgent) DBJob(_ context.Context, id string) (agentapi.DBJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	j, ok := f.jobs[id]
	if !ok {
		return agentapi.DBJob{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown job"}
	}

	return j, nil
}

func (f *fakeAgent) DBRemoteStart(_ context.Context, req agentapi.DBRemoteJobRequest) (agentapi.DBJob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.dbErr != nil {
		return agentapi.DBJob{}, f.dbErr
	}

	if err := req.Validate(); err != nil {
		return agentapi.DBJob{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	}

	f.remote = append(f.remote, req)
	j := agentapi.DBJob{ID: fmt.Sprintf("%016x", len(f.jobs)+1), Kind: req.Kind, Database: req.Database, Path: req.Path, State: agentapi.JobRunning}
	f.jobs[j.ID] = j

	return j, nil
}

func (f *fakeAgent) DBRemoteJob(ctx context.Context, id string) (agentapi.DBJob, error) {
	return f.DBJob(ctx, id)
}

func (f *fakeAgent) PageList(context.Context) ([]agentapi.PageVersion, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.pageErr != nil {
		return nil, f.pageErr
	}

	out := []agentapi.PageVersion{}

	for k := range f.pages {
		id, digest, _ := strings.Cut(k, ".")
		out = append(out, agentapi.PageVersion{ID: id, Digest: digest})
	}

	return out, nil
}

func (f *fakeAgent) PageUpload(_ context.Context, id string, files map[string][]byte, digest string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.pageErr != nil {
		return f.pageErr
	}

	if agentapi.PageDigest(files) != digest {
		return &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: "digest"}
	}

	f.uploads++
	f.pages[id+"."+digest] = files

	return nil
}

func (f *fakeAgent) PageDelete(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.pageGones = append(f.pageGones, id)

	return nil
}

// SnippetCheck runs the real allowlist check with a home below /home.
func (f *fakeAgent) SnippetCheck(_ context.Context, req agentapi.SnippetCheckRequest) (agentapi.SnippetCheckResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.snippetReqs = append(f.snippetReqs, req)

	res := agentapi.SnippetCheckResponse{Server: []agentapi.SnippetProblem{}, Root: []agentapi.SnippetProblem{}}

	var home, socket string

	if req.Proxy == nil {
		if !f.accounts[req.User] {
			return agentapi.SnippetCheckResponse{}, &agentrpc.Error{Code: agentrpc.CodeNotFound, Message: "unknown site"}
		}

		home = "/home/" + req.User
		if req.PHP {
			socket = "/run/hostashi-php/" + req.User + "/php-fpm.sock"
		}

		res.Home, res.WebRoot, res.PHPSocket = home, home+"/htdocs", socket
	}

	site, err := web.SnippetSite(home, socket, req.Proxy, req.Domains, req.App)
	if err != nil {
		return agentapi.SnippetCheckResponse{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: err.Error()}
	}

	for _, c := range []struct {
		src  string
		slot snippet.Slot
		out  *[]agentapi.SnippetProblem
	}{{req.Snippets.Server, snippet.SlotServer, &res.Server}, {req.Snippets.Root, snippet.SlotRoot, &res.Root}} {
		var se *snippet.Error
		if _, err := snippet.Check(c.src, c.slot, site); errors.As(err, &se) {
			for _, p := range se.Problems {
				*c.out = append(*c.out, agentapi.SnippetProblem{Line: p.Line, Msg: p.Msg})
			}
		}
	}

	return res, nil
}

func (f *fakeAgent) PageCachePurge(_ context.Context, user string) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.purgeErr != nil {
		return f.purgeErr
	}

	f.purges = append(f.purges, user)

	return nil
}

// TestSyncAtStart sends the stored state when the panel starts, so a new
// release's nginx config is live after an upgrade, and waits for an agent
// that is not up yet.
func TestSyncAtStart(t *testing.T) {
	s, ag, _ := newService(t)
	ctx := t.Context()

	if _, err := s.Create(ctx, 1, CreateRequest{Name: "blog", Domains: []string{"blog.example.com"}}); err != nil {
		t.Fatal(err)
	}

	tries, pause := syncAtStartTries, syncAtStartPause

	t.Cleanup(func() { syncAtStartTries, syncAtStartPause = tries, pause })

	syncAtStartTries, syncAtStartPause = 3, time.Millisecond

	// Up: one apply.
	ag.mu.Lock()
	before := ag.applies
	ag.mu.Unlock()

	s.SyncAtStart(ctx)

	ag.mu.Lock()
	if ag.applies != before+1 {
		t.Fatalf("applies %d, want %d", ag.applies, before+1)
	}

	// Down for good: gives up after the tries, nothing applied.
	ag.webErr = errDown
	before = ag.applies
	ag.mu.Unlock()

	s.SyncAtStart(ctx)

	ag.mu.Lock()
	if ag.applies != before {
		t.Fatalf("applied while down: %d", ag.applies)
	}
	ag.mu.Unlock()

	// Down at first, then up: it keeps trying.
	syncAtStartTries, syncAtStartPause = 1000, time.Millisecond
	done := make(chan struct{})

	go func() {
		s.SyncAtStart(ctx)
		close(done)
	}()

	time.Sleep(20 * time.Millisecond)

	ag.mu.Lock()
	ag.webErr = nil
	ag.mu.Unlock()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("SyncAtStart did not finish after the agent came up")
	}

	ag.mu.Lock()
	applies := ag.applies
	ag.mu.Unlock()

	if live := ag.live(); applies != before+1 || live != "[blog=[blog.example.com]]" {
		t.Fatalf("applies %d live %s", applies, live)
	}
}
