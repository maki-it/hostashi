// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func TestScanRunSees(t *testing.T) {
	c := &ScanCompare{Dir: "htdocs", Items: []CompareItem{
		{Version: "6.9.1", State: CompareDone}, {Slug: "seo", State: CompareDone}, {Slug: "forms", State: CompareUnreachable},
	}}
	only := *c
	only.Only = true
	core := &ScanCompare{Dir: "htdocs", Items: []CompareItem{{State: CompareFailed}, {Slug: "seo", State: CompareDone}}}

	for _, tc := range []struct {
		name, path, sig string
		run             ScanRun
		want            bool
	}{
		{"ClamAV", "htdocs/a.php", "Php.Shell-1", ScanRun{}, true},
		{"ClamAV next to a comparison", "htdocs/a.php", "Php.Shell-1", ScanRun{Compare: c}, true},
		{"ClamAV was off", "htdocs/a.php", "Php.Shell-1", ScanRun{Compare: &only}, false},
		{"upload while ClamAV was off", "htdocs/wp-content/uploads/a.php", agentapi.SignatureUploadPHP, ScanRun{Compare: &only}, true},
		{"outside the selection", "htdocs/a.php", "Php.Shell-1", ScanRun{Paths: []string{"other"}}, false},
		{"changed, not compared at all", "htdocs/wp-load.php", agentapi.SignatureModified, ScanRun{}, false},
		{"changed in WordPress", "htdocs/wp-load.php", agentapi.SignatureModified, ScanRun{Compare: c}, true},
		{"changed in WordPress, broken off", "htdocs/wp-load.php", agentapi.SignatureModified, ScanRun{Compare: core}, false},
		{"hello.php belongs to WordPress", "htdocs/wp-content/plugins/hello.php", agentapi.SignatureModified, ScanRun{Compare: core}, false},
		{"changed in a plugin", "htdocs/wp-content/plugins/seo/a.php", agentapi.SignatureModified, ScanRun{Compare: core}, true},
		{"added in a plugin not compared", "htdocs/wp-content/plugins/forms/a.php", agentapi.SignatureAdded, ScanRun{Compare: c}, false},
		{"plugin removed", "htdocs/wp-content/plugins/old/a.php", agentapi.SignatureAdded, ScanRun{Compare: c}, true},
	} {
		if got := tc.run.Sees(tc.path, tc.sig); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
}

func TestScanCompareAndOriginal(t *testing.T) {
	s := open(t, dbPath(t))
	ctx := t.Context()
	now := time.Unix(1_790_000_000, 0).UTC()

	created, err := s.CreateSite(ctx, "blog", "default", "8.4", []string{"blog.example.com"}, now)
	if err != nil {
		t.Fatal(err)
	}

	site := created.ID
	sha, orig, qid := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 32)

	run := func(state string, files ...FoundFile) {
		t.Helper()

		r, err := s.CreateScanRun(ctx, site, ScanSourcePanel, 0, nil, now)
		if err != nil {
			t.Fatal(err)
		}

		r.Compare = &ScanCompare{Dir: "htdocs", Items: []CompareItem{{Version: "6.9.1", State: CompareFailed}}}
		if err := s.StartScanRun(ctx, r.ID, r.Compare, now); err != nil {
			t.Fatal(err)
		}

		if got, err := s.ScanRuns(ctx, site, 1); err != nil || got[0].Compare == nil || got[0].Compare.Items[0].State != CompareFailed {
			t.Fatalf("running: %+v %v", got, err)
		}

		r.Compare.Items[0].State = state
		if _, err := s.FinishScanRun(ctx, r, files, now); err != nil {
			t.Fatal(err)
		}

		got, err := s.ScanRuns(ctx, site, 1)
		if err != nil || got[0].Compare == nil || got[0].Compare.Dir != "htdocs" || got[0].Compare.Items[0] != (CompareItem{Version: "6.9.1", State: state}) {
			t.Fatalf("finished: %+v %v", got, err)
		}
	}

	finding := func() ScanFinding {
		t.Helper()

		fs, err := s.ScanFindings(ctx, site)
		if err != nil || len(fs) != 1 {
			t.Fatalf("findings %+v %v", fs, err)
		}

		return fs[0]
	}

	mod := FoundFile{Path: "htdocs/wp-load.php", Signature: agentapi.SignatureModified, SHA256: sha, Size: 3}
	run(CompareDone, mod)

	// A run that could not compare says nothing about the file.
	run(CompareUnreachable)

	f := finding()
	if f.State != FindingOpen {
		t.Fatalf("not compared: %+v", f)
	}

	if err := s.ReplaceScanFinding(ctx, site, f.ID, FindingOpen, qid, orig, 0, now); err != nil {
		t.Fatal(err)
	}

	if f = finding(); f.State != FindingQuarantined || f.Original != orig || f.QuarantineID != qid {
		t.Fatalf("replaced: %+v", f)
	}

	// Only once, and only from the state it had.
	if err := s.ReplaceScanFinding(ctx, site, f.ID, FindingOpen, qid, orig, 0, now); err == nil {
		t.Fatal("replaced twice")
	}

	if err := s.SetScanFindingState(ctx, site, f.ID, FindingQuarantined, FindingRestored, "", 0, now); err != nil {
		t.Fatal(err)
	}

	if f = finding(); f.State != FindingRestored || f.Original != "" {
		t.Fatalf("put back: %+v", f)
	}
}
