// SPDX-License-Identifier: AGPL-3.0-or-later

package scanunit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/wpverify"
)

func put(t *testing.T, name, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(name, []byte(body), 0o640); err != nil {
		t.Fatal(err)
	}
}

func part(id int64, seq int, slug string) agentapi.ScanOriginalsRequest {
	return agentapi.ScanOriginalsRequest{
		Site: "blog", ID: id, Seq: seq, Slug: slug, Version: "1.0",
		Files: []agentapi.OriginalFile{{Path: "a.php", Sums: []string{sum("a")}}},
	}
}

func TestDropInCompare(t *testing.T) {
	cmp := Comparison{Exe: DefaultExe, Originals: "/var/lib/hostashi-scan/blog.originals", Log: "/var/log/hostashi/scan/blog.log"}
	content := func(c Comparison) string {
		b, err := DropInContent("blog", Site{Home: "/home/blog"}, nil, "/var/lib/clamav", "", "/var/lib/hostashi-scan/blog.list", &c)
		if err != nil {
			t.Fatal(err)
		}

		return string(b)
	}

	const compare = "/usr/bin/hostashi wp-compare /home/blog /var/lib/hostashi-scan/blog.originals\n"

	both := content(cmp)
	if !strings.Contains(both, "StandardOutput=append:/var/log/hostashi/scan/blog.log\n") ||
		!strings.Contains(both, "\nExecStartPre=-"+compare) || !strings.Contains(both, "\nExecStart=\nExecStart=/usr/bin/clamscan ") {
		t.Errorf("with ClamAV:\n%s", both)
	}

	cmp.Only = true
	if only := content(cmp); !strings.Contains(only, "\nExecStart="+compare) || strings.Contains(only, "clamscan") || strings.Contains(only, "ExecStartPre") {
		t.Errorf("without ClamAV:\n%s", only)
	}

	cmp.Originals = "/var/lib/a b"
	if _, err := DropInContent("blog", Site{Home: "/home/blog"}, nil, "/var/lib/clamav", "", "/l", &cmp); err == nil {
		t.Error("bad path accepted")
	}
}

func TestOriginals(t *testing.T) {
	ctx := context.Background()
	m, ctl, home := newManager(t)

	if _, err := m.Originals(ctx, part(1, 0, "")); !errors.Is(err, ErrNoOriginals) {
		t.Fatalf("without WordPress: %v", err)
	}

	put(t, filepath.Join(home, "htdocs/wp-includes/version.php"), "<?php\n$wp_version = '7.2';\n")

	inv, err := m.Inventory(agentapi.ScanInventoryRequest{Site: "blog"})
	if err != nil || inv.Site != "blog" || inv.Dir != "htdocs" || inv.Version != "7.2" {
		t.Fatalf("inventory %+v %v", inv, err)
	}

	// Parts come in order and belong to one run.
	for i, req := range []agentapi.ScanOriginalsRequest{part(1, 0, ""), part(1, 1, "form"), part(1, 2, "form")} {
		if out, err := m.Originals(ctx, req); err != nil || out.Next != i+1 {
			t.Fatalf("part %d: %+v %v", i, out, err)
		}
	}

	for _, req := range []agentapi.ScanOriginalsRequest{part(1, 1, ""), part(1, 4, ""), part(2, 3, "")} {
		if _, err := m.Originals(ctx, req); !errors.Is(err, ErrNoOriginals) {
			t.Errorf("part %d of run %d: %v", req.Seq, req.ID, err)
		}
	}

	b, err := os.ReadFile(m.OriginalsFile("blog"))
	if err != nil || strings.Count(string(b), "\n") != 3 {
		t.Fatalf("stored %q %v", b, err)
	}

	if fi, _ := os.Stat(m.OriginalsFile("blog")); fi.Mode().Perm() != 0o640 {
		t.Errorf("mode %v", fi.Mode())
	}

	// A run needs its own originals.
	if _, err := m.Start(ctx, agentapi.ScanStartRequest{Site: "blog", ID: 2, Compare: true}); !errors.Is(err, ErrNoOriginals) {
		t.Errorf("start with those of another run: %v", err)
	}

	if _, err := m.Start(ctx, agentapi.ScanStartRequest{Site: "blog", ID: 1, Compare: true}); err != nil {
		t.Fatal(err)
	}

	m.WaitLists()

	if _, err := m.Originals(ctx, part(2, 0, "")); !errors.Is(err, ErrBusy) {
		t.Errorf("while the scan runs: %v", err)
	}

	ctl.props = map[string]string{"ActiveState": "active"}

	if _, err := m.Originals(ctx, part(2, 0, "")); err != nil {
		t.Errorf("the next run: %v", err)
	}

	for name, req := range map[string]agentapi.ScanOriginalsRequest{
		"path":    {Site: "blog", ID: 1, Version: "1", Files: []agentapi.OriginalFile{{Path: "../a", Sums: []string{sum("a")}}}},
		"sum":     {Site: "blog", ID: 1, Version: "1", Files: []agentapi.OriginalFile{{Path: "a", Sums: []string{"zz"}}}},
		"no sum":  {Site: "blog", ID: 1, Version: "1", Files: []agentapi.OriginalFile{{Path: "a"}}},
		"empty":   {Site: "blog", ID: 1, Version: "1"},
		"plugin":  {Site: "blog", ID: 1, Slug: "../x", Version: "1", Files: part(1, 0, "").Files},
		"version": {Site: "blog", ID: 1, Version: "", Files: part(1, 0, "").Files},
	} {
		if _, err := m.Originals(ctx, req); err == nil {
			t.Errorf("bad %s accepted", name)
		}
	}
}

func TestStatusCompared(t *testing.T) {
	ctx := context.Background()
	m, ctl, home := newManager(t)

	put(t, filepath.Join(home, "htdocs/wp-includes/version.php"), "<?php\n$wp_version = '7.2';\n")
	put(t, filepath.Join(home, "htdocs/wp-includes/load.php"), "changed")
	put(t, filepath.Join(home, "htdocs/wp-includes/new.php"), "new")
	put(t, filepath.Join(home, "htdocs/wp-includes/other.php"), "other")

	on := true
	m.Scanner = func() bool { return on }

	run := func(id int64, exit, log string) agentapi.ScanStatus {
		t.Helper()

		if _, err := m.Originals(ctx, part(id, 0, "")); err != nil {
			t.Fatal(err)
		}

		if _, err := m.Start(ctx, agentapi.ScanStartRequest{Site: "blog", ID: id, Compare: true}); err != nil {
			t.Fatal(err)
		}

		m.WaitLists()

		if err := os.WriteFile(m.LogFile("blog"), []byte(log), 0o600); err != nil {
			t.Fatal(err)
		}

		ctl.props = map[string]string{"ActiveState": "active", "Result": "success", "ExecMainStatus": exit}

		st, err := m.Status(ctx, agentapi.ScanStatusRequest{Site: "blog", ID: id})
		if err != nil {
			t.Fatal(err)
		}

		return st
	}

	const (
		lines = wpverify.Prefix + `{"path":"htdocs/wp-includes/load.php"}` + "\n" +
			wpverify.Prefix + `{"path":"htdocs/wp-includes/new.php","added":true}` + "\n" +
			wpverify.Prefix + `{"path":"htdocs/wp-includes/other.php","added":true}` + "\n" +
			wpverify.Prefix + `{"path":"../../etc/passwd","added":true}` + "\n" +
			wpverify.Prefix + `{"path":"htdocs/gone.php"}` + "\n"
		done = wpverify.Prefix + `{"done":{"components":[{"version":"7.2","result":"compared"}]}}` + "\n"
	)

	names := func(st agentapi.ScanStatus) map[string]string {
		out := map[string]string{}
		for _, f := range st.Findings {
			out[filepath.Base(f.Path)] = f.Signature
		}

		return out
	}

	// ClamAV flagged two of the three: the changed file counts as changed,
	// the added one keeps ClamAV's name.
	clam := home + "/htdocs/wp-includes/load.php: Php.Shell-1 FOUND\n" + home + "/htdocs/wp-includes/new.php: Php.Shell-2 FOUND\n"
	st := run(1, "1", lines+done+clam)

	want := map[string]string{"load.php": agentapi.SignatureModified, "new.php": "Php.Shell-2", "other.php": agentapi.SignatureAdded}
	if got := names(st); st.State != agentapi.ScanSucceeded || !reflect.DeepEqual(got, want) || st.Dropped != 2 || st.CompareOnly ||
		st.Compared == nil || len(st.Compared.Components) != 1 {
		t.Errorf("with ClamAV: %+v", st)
	}

	// The comparison broke off: ClamAV's findings are still there.
	if st := run(2, "1", lines+clam); st.State != agentapi.ScanSucceeded || len(st.Findings) != 2 || st.Compared != nil {
		t.Errorf("broken off: %+v", st)
	}

	on = false

	if _, err := m.Start(ctx, agentapi.ScanStartRequest{Site: "blog", ID: 3}); !errors.Is(err, ErrEngineOff) {
		t.Errorf("nothing to do: %v", err)
	}

	if st := run(4, "0", lines+done); st.State != agentapi.ScanSucceeded || !st.CompareOnly || len(st.Findings) != 3 {
		t.Errorf("without ClamAV: %+v", st)
	}

	if st := run(5, "1", lines+"hostashi wp-compare: broken\n"); st.State != agentapi.ScanFailed || !strings.HasSuffix(st.Error, "did not finish: hostashi wp-compare: broken") {
		t.Errorf("broken off without ClamAV: %+v", st)
	}

	// Deleting the site takes the originals along.
	if err := m.Remove(ctx, "blog"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(m.OriginalsFile("blog")); !os.IsNotExist(err) {
		t.Errorf("originals of a deleted site: %v", err)
	}
}

func TestReplaceAndBack(t *testing.T) {
	ctx := context.Background()
	m, _, home := newManager(t)
	p := filepath.Join(home, "wp/load.php")
	put(t, p, "evil")

	req := agentapi.ScanReplaceRequest{Site: "blog", Path: "wp/load.php", SHA256: sum("other"), Content: []byte("good")}
	if _, err := m.Replace(ctx, req); !errors.Is(err, ErrChanged) {
		t.Fatalf("changed since the scan: %v", err)
	}

	req.SHA256 = sum("evil")

	out, err := m.Replace(ctx, req)
	if err != nil || out.SHA256 != sum("good") || out.Item.SHA256 != sum("evil") {
		t.Fatalf("replace: %+v %v", out, err)
	}

	read := func() string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}

		return string(b)
	}

	if fi, _ := os.Stat(p); read() != "good" || fi.Mode().Perm() != 0o640 {
		t.Errorf("replaced by %q, mode %v", read(), fi.Mode())
	}

	if es, _ := os.ReadDir(filepath.Dir(p)); len(es) != 1 {
		t.Errorf("left behind: %v", es)
	}

	// Back only over the original.
	back := agentapi.ScanRestoreRequest{Site: "blog", ID: out.Item.ID}
	if _, err := m.Restore(ctx, back); !errors.Is(err, ErrExists) {
		t.Errorf("over an unnamed file: %v", err)
	}

	put(t, p, "newer")

	back.Replaces = sum("good")
	if _, err := m.Restore(ctx, back); !errors.Is(err, ErrExists) || read() != "newer" {
		t.Errorf("over a newer file: %v", err)
	}

	put(t, p, "good")

	if _, err := m.Restore(ctx, back); err != nil || read() != "evil" {
		t.Errorf("back: %v, %q", err, read())
	}

	req.Content = make([]byte, agentapi.MaxReplaceSize+1)
	if _, err := m.Replace(ctx, req); err == nil {
		t.Error("too large a file accepted")
	}
}
