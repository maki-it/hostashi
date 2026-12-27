// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/store"
	"github.com/maki-it/hostashi/internal/wporg"
)

type fakeCompare struct {
	mu        sync.Mutex
	inv       map[string]agentapi.ScanInventory
	invErr    error
	asked     int
	originals []agentapi.ScanOriginalsRequest
	replaced  []agentapi.ScanReplaceRequest
	repErr    error
}

func (f *fakeCompare) ScanInventory(_ context.Context, req agentapi.ScanInventoryRequest) (agentapi.ScanInventory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.asked++

	return f.inv[req.Site], f.invErr
}

func (f *fakeCompare) ScanOriginals(_ context.Context, req agentapi.ScanOriginalsRequest) (agentapi.ScanOriginals, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.originals = append(f.originals, req)

	return agentapi.ScanOriginals{Next: req.Seq + 1}, nil
}

func (f *fakeCompare) ScanReplace(_ context.Context, req agentapi.ScanReplaceRequest) (agentapi.ScanReplaced, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.repErr != nil {
		return agentapi.ScanReplaced{}, f.repErr
	}

	f.replaced = append(f.replaced, req)

	return agentapi.ScanReplaced{Item: agentapi.QuarantineItem{ID: strings.Repeat("c", 32), Path: req.Path}, SHA256: shaB}, nil
}

// fakeOriginals has the files of some versions; err answers the others.
type fakeOriginals struct {
	files map[wporg.Version][]agentapi.OriginalFile
	err   error
	asked []wporg.Version
}

func (f *fakeOriginals) Files(_ context.Context, v wporg.Version) ([]agentapi.OriginalFile, error) {
	f.asked = append(f.asked, v)

	if files, ok := f.files[v]; ok {
		return files, nil
	}

	if f.err != nil {
		return nil, f.err
	}

	return nil, wporg.ErrUnknown
}

func (f *fakeOriginals) File(_ context.Context, v wporg.Version, name string, _ int64) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}

	if slices.ContainsFunc(f.files[v], func(o agentapi.OriginalFile) bool { return o.Path == name }) {
		return []byte("original " + name), nil
	}

	return nil, wporg.ErrNoFile
}

var (
	coreDE = wporg.Version{Version: "6.9.1", Locale: "de_DE"}
	seo    = wporg.Version{Slug: "seo", Version: "1.2"}
)

func compareService(t *testing.T) (*Service, *fakeScans, *fakeCompare, *fakeOriginals) {
	t.Helper()

	s, f := scanService(t)
	sum := func(p string) agentapi.OriginalFile {
		return agentapi.OriginalFile{Path: p, Sums: []string{shaA}}
	}
	c := &fakeCompare{inv: map[string]agentapi.ScanInventory{"blog": {Dir: "htdocs", Version: "6.9.1", Locale: "de_DE", Plugins: []agentapi.ScanPlugin{
		{Slug: "seo", Version: "1.2"}, {Slug: "pro", Version: "3.0"}, {Slug: "git", Version: "1.0", Elsewhere: true}, {Slug: "own"},
	}}}}
	o := &fakeOriginals{files: map[wporg.Version][]agentapi.OriginalFile{
		coreDE: {sum("wp-content/plugins/hello.php"), sum("wp-load.php")}, seo: {sum("seo.php")},
	}}
	s.EnableCompare(c, o)

	return s, f, c, o
}

func states(c *store.ScanCompare) string {
	if c == nil {
		return "none"
	}

	var out []string
	for _, it := range c.Items {
		out = append(out, it.Slug+"="+it.State)
	}

	return strings.Join(out, " ")
}

// The whole way without ClamAV: scan, changed file, original, back again.
func TestScanCompareWithoutClamAV(t *testing.T) {
	s, f, c, _ := compareService(t)
	ctx := t.Context()

	if v, err := s.SiteScan(ctx, "blog"); err != nil || !v.WordPress {
		t.Fatalf("blog: %+v %v", v, err)
	}

	if v, err := s.SiteScan(ctx, "shop"); err != nil || v.WordPress {
		t.Fatalf("shop: %+v %v", v, err)
	}

	if _, err := s.StartScan(ctx, 1, "shop", store.ScanSourcePanel, nil); !errors.Is(err, ErrScanEngineOff) {
		t.Fatalf("site without WordPress: %v", err)
	}

	if _, err := s.StartScan(ctx, 1, "blog", store.ScanSourcePanel, []string{"htdocs"}); !errors.Is(err, ErrScanEngineOff) {
		t.Fatalf("selection: %v", err)
	}

	r, err := s.StartScan(ctx, 1, "blog", store.ScanSourcePanel, nil)
	if err != nil {
		t.Fatal(err)
	}

	s.pollScans(ctx)

	if len(f.started) != 1 || !f.started[0].Compare || f.started[0].ID != r.ID {
		t.Fatalf("started %+v", f.started)
	}

	if len(c.originals) != 2 || c.originals[0].Slug != "" || c.originals[0].Seq != 0 || c.originals[0].ID != r.ID || len(c.originals[0].Files) != 2 ||
		c.originals[1].Slug != "seo" || c.originals[1].Seq != 1 || c.originals[1].Version != "1.2" {
		t.Fatalf("originals %+v", c.originals)
	}

	v, _ := s.SiteScan(ctx, "blog")
	if got := states(v.Runs[0].Compare); got != "=failed seo=failed pro=unknown git=elsewhere own=noversion" {
		t.Fatalf("while it runs: %s", got)
	}

	f.finish(r.ID, agentapi.ScanStatus{State: agentapi.ScanSucceeded, CompareOnly: true, Compared: &agentapi.ScanCompared{Skipped: 1, Components: []agentapi.ComparedComponent{
		{Version: "6.9.1", Result: agentapi.CompareDone}, {Slug: "seo", Version: "1.2", Result: agentapi.CompareDiffers}, {Slug: "pro", Version: "3.0", Result: agentapi.CompareDone},
	}}, Findings: []agentapi.ScanFinding{
		{Path: "htdocs/wp-load.php", Signature: agentapi.SignatureModified, SHA256: shaA, Size: 3},
		{Path: "htdocs/wp-admin/x.php", Signature: agentapi.SignatureAdded, SHA256: shaB, Size: 4},
	}})
	s.pollScans(ctx)

	v, _ = s.SiteScan(ctx, "blog")
	// What was never handed to the agent stays as it was.
	if got := states(v.Runs[0].Compare); got != "=compared seo=differs pro=unknown git=elsewhere own=noversion" || !v.Runs[0].Compare.Only || v.Runs[0].Compare.Skipped != 1 {
		t.Fatalf("finished: %s %+v", got, v.Runs[0].Compare)
	}

	by := map[string]store.ScanFinding{}
	for _, x := range v.Findings {
		by[x.Signature] = x
	}

	if _, err := s.OriginalFinding(ctx, 1, "blog", by[agentapi.SignatureAdded].ID); !errors.Is(err, ErrNotModified) {
		t.Fatalf("added file: %v", err)
	}

	mod := by[agentapi.SignatureModified]

	got, err := s.OriginalFinding(ctx, 1, "blog", mod.ID)
	if err != nil || got.State != store.FindingQuarantined || got.Original != shaB || got.QuarantineID != strings.Repeat("c", 32) {
		t.Fatalf("original: %+v %v", got, err)
	}

	if len(c.replaced) != 1 || c.replaced[0].Path != "htdocs/wp-load.php" || c.replaced[0].SHA256 != shaA || string(c.replaced[0].Content) != "original wp-load.php" {
		t.Fatalf("replace %+v", c.replaced)
	}

	if _, err := s.OriginalFinding(ctx, 1, "blog", mod.ID); !errors.Is(err, ErrFindingState) {
		t.Fatalf("twice: %v", err)
	}

	// Putting it back tells the agent what it may overwrite.
	if got, err := s.RestoreFinding(ctx, 1, "blog", mod.ID); err != nil || got.State != store.FindingRestored || len(f.restored) != 1 || f.restored[0].Replaces != shaB {
		t.Fatalf("restore: %+v %v %+v", got, err, f.restored)
	}
}

func TestScanCompareFailures(t *testing.T) {
	s, f, c, o := compareService(t)
	ctx := t.Context()

	run := func() store.ScanRun {
		t.Helper()

		if _, err := s.StartScan(ctx, 1, "blog", store.ScanSourcePanel, nil); err != nil {
			t.Fatal(err)
		}

		s.pollScans(ctx)

		v, err := s.SiteScan(ctx, "blog")
		if err != nil {
			t.Fatal(err)
		}

		return v.Runs[0]
	}

	// Nobody answers: asked once, not once per plugin, and nothing starts.
	files := o.files
	o.files, o.err = nil, &url.Error{Op: "Get", URL: "x", Err: errors.New("no route to host")}

	if r := run(); r.State != store.ScanFailed || r.Error != "WordPress.org could not be reached" || len(o.asked) != 1 || len(f.started) != 0 {
		t.Fatalf("unreachable: %+v asked %v", r, o.asked)
	}

	// One broken answer does not stop the others.
	o.files, o.err = map[wporg.Version][]agentapi.OriginalFile{seo: files[seo]}, errors.New("bad JSON")

	r := run()
	if r.State != store.ScanRunning || len(c.originals) != 1 || c.originals[0].Slug != "seo" || c.originals[0].Seq != 0 {
		t.Fatalf("one broken: %+v %+v", r, c.originals)
	}

	f.finish(r.ID, agentapi.ScanStatus{State: agentapi.ScanFailed, Error: "x"})
	s.pollScans(ctx)

	// WordPress.org knows nothing of it.
	o.files, o.err = nil, nil

	if r := run(); r.State != store.ScanFailed || r.Error != "WordPress.org knows neither this WordPress nor its plugins" {
		t.Fatalf("unknown: %+v", r)
	}

	// With ClamAV the scan runs anyway and says what was not compared.
	f.engine = agentapi.ScanEngineOn
	o.err = &url.Error{Op: "Get", URL: "x", Err: errors.New("no route to host")}

	if r = run(); r.State != store.ScanRunning || f.started[len(f.started)-1].Compare || !strings.HasPrefix(states(r.Compare), "=unreachable seo=unreachable") {
		t.Fatalf("with ClamAV: %+v %s", r, states(r.Compare))
	}

	f.finish(r.ID, agentapi.ScanStatus{State: agentapi.ScanSucceeded})
	s.pollScans(ctx)

	// So does one whose WordPress the agent cannot look at.
	c.invErr = errors.New("agent")

	if r = run(); r.State != store.ScanRunning || r.Compare != nil {
		t.Fatalf("no inventory: %+v", r)
	}
}

func TestOriginalFindingErrors(t *testing.T) {
	s, f, c, o := compareService(t)
	ctx := t.Context()

	r, err := s.StartScan(ctx, 1, "blog", store.ScanSourcePanel, nil)
	if err != nil {
		t.Fatal(err)
	}

	s.pollScans(ctx)
	f.finish(r.ID, agentapi.ScanStatus{State: agentapi.ScanSucceeded, Findings: []agentapi.ScanFinding{
		{Path: "htdocs/wp-load.php", Signature: agentapi.SignatureModified, SHA256: shaA, Size: 3},
		{Path: "htdocs/wp-content/plugins/gone/a.php", Signature: agentapi.SignatureModified, SHA256: shaA, Size: 3},
	}})
	s.pollScans(ctx)

	v, _ := s.SiteScan(ctx, "blog")
	id := map[string]int64{}

	for _, x := range v.Findings {
		id[x.Path] = x.ID
	}

	if _, err := s.OriginalFinding(ctx, 1, "blog", id["htdocs/wp-content/plugins/gone/a.php"]); !errors.Is(err, ErrNoOriginal) {
		t.Fatalf("plugin gone: %v", err)
	}

	load := id["htdocs/wp-load.php"]

	for _, tc := range []struct{ from, want error }{
		{wporg.ErrTooLarge, ErrOriginalSize}, {wporg.ErrNoFile, ErrNoOriginal}, {wporg.ErrUnknown, ErrNoOriginal}, {errors.New("503"), ErrWordPressOrg},
	} {
		o.err = tc.from
		if _, err := s.OriginalFinding(ctx, 1, "blog", load); !errors.Is(err, tc.want) {
			t.Errorf("%v: %v", tc.from, err)
		}
	}

	// The file changed since the scan.
	o.err, c.repErr = nil, &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "changed"}

	if _, err := s.OriginalFinding(ctx, 1, "blog", load); err == nil {
		t.Fatal("changed file replaced")
	}

	v, _ = s.SiteScan(ctx, "blog")
	if i := slices.IndexFunc(v.Findings, func(x store.ScanFinding) bool { return x.ID == load }); v.Findings[i].State != store.FindingGone {
		t.Fatalf("changed: %+v", v.Findings[i])
	}
}

// Without ClamAV only sites with WordPress are scanned at night, and the
// others are asked once per slot.
func TestScanCompareSchedule(t *testing.T) {
	s, f, c, _ := compareService(t)
	ctx := t.Context()

	for _, n := range []string{"blog", "shop"} {
		if err := s.SetScanSchedule(ctx, 1, n, store.ScanScheduleDaily); err != nil {
			t.Fatal(err)
		}
	}

	at := lastScanSlot("blog", store.ScanScheduleDaily, time.Now())
	if b := lastScanSlot("shop", store.ScanScheduleDaily, time.Now()); b.After(at) {
		at = b
	}

	s.now = func() time.Time { return at.Add(time.Minute) }

	s.pollScans(ctx)

	if len(f.started) != 1 || f.started[0].Site != "blog" || !f.started[0].Compare {
		t.Fatalf("started %+v", f.started)
	}

	if v, _ := s.SiteScan(ctx, "shop"); len(v.Runs) != 0 {
		t.Fatalf("shop %+v", v.Runs)
	}

	asked := c.asked

	s.pollScans(ctx)

	if c.asked != asked {
		t.Fatalf("asked again: %d, before %d", c.asked, asked)
	}
}

func TestSplitOriginals(t *testing.T) {
	files := make([]agentapi.OriginalFile, agentapi.MaxOriginalFiles+5)
	for i := range files {
		files[i] = agentapi.OriginalFile{Path: "a", Sums: []string{shaA}}
	}

	if got := splitOriginals(files); len(got) != 2 || len(got[0]) != agentapi.MaxOriginalFiles || len(got[1]) != 5 {
		t.Fatalf("by count: %d parts", len(got))
	}

	big := []agentapi.OriginalFile{{Path: strings.Repeat("x", maxOriginalsBytes/2)}, {Path: strings.Repeat("y", maxOriginalsBytes/2)}, {Path: "z"}}
	if got := splitOriginals(big); len(got) != 2 || len(got[0]) != 1 || len(got[1]) != 2 {
		t.Fatalf("by size: %d parts", len(got))
	}

	if got := splitOriginals(files[:1]); len(got) != 1 || len(got[0]) != 1 {
		t.Fatalf("one: %v", got)
	}
}
