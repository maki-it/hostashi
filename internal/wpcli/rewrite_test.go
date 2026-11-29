// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

func rewriteJob(home string) TaskJob {
	return TaskJob{Kind: TaskRewrite, PHP: "8.4", Path: filepath.Join(home, "htdocs"), Home: home, From: "old.example.com", URL: "https://new.example.com"}
}

func TestRewriteSteps(t *testing.T) {
	var got []string
	for _, s := range RewriteSteps("/home/blog/htdocs", "old.example.com", "https://new.example.com") {
		got = append(got, strings.Join(s.Args[:3], " "))

		if s.Args[0] == "search-replace" && !strings.Contains(strings.Join(s.Args, " "), "--all-tables-with-prefix --skip-columns=guid --skip-plugins --skip-themes") {
			t.Fatalf("options: %v", s.Args)
		}
	}

	want := []string{
		"search-replace //old.example.com //new.example.com",
		`search-replace \/\/old.example.com \/\/new.example.com`,
		"search-replace //www.old.example.com //new.example.com",
		`search-replace \/\/www.old.example.com \/\/new.example.com`,
		"search-replace http://new.example.com https://new.example.com",
		`search-replace http:\/\/new.example.com https:\/\/new.example.com`,
		"cache flush --path=/home/blog/htdocs",
	}

	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("steps:\n%s", strings.Join(got, "\n"))
	}
}

func TestRunTaskRewrite(t *testing.T) {
	home := t.TempDir()

	var (
		calls []call
		out   bytes.Buffer
	)

	// Dump, six replacements, flush, then the overview.
	outs := []string{"Success: Exported.\n", "", "", "", "", "", "", "Success: The cache was flushed.\n", "7.1.5\n", "[]", plugins, themes}
	r := taskRunner(&calls, outs, 0)
	r.Out = &out

	if err := r.RunTask(t.Context(), rewriteJob(home)); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 12 || !strings.Contains(joined(calls[0]), "db export") || !strings.Contains(joined(calls[1]), "search-replace //old.example.com //new.example.com") {
		t.Fatalf("%d calls, first %s", len(calls), joined(calls[0]))
	}

	res, err := ParseUpdateLog(strings.NewReader(out.String()))
	if err != nil || agentapi.ValidateWPDumpName(res.Dump) != nil {
		t.Fatalf("dump line: %+v %v", res, err)
	}

	// A failed replacement fails the task; the dump stays for a restore.
	calls = nil

	if err := taskRunner(&calls, nil, 3).RunTask(t.Context(), rewriteJob(t.TempDir())); err == nil || len(calls) != 3 {
		t.Fatalf("failed step: %v, %d calls", err, len(calls))
	}

	left, _ := os.ReadDir(filepath.Join(home, agentapi.WPDumpDir))
	if len(left) != 1 {
		t.Fatalf("%d dumps", len(left))
	}
}

func TestTaskJobValidateRewrite(t *testing.T) {
	ok := rewriteJob("/home/blog")
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}

	for name, mut := range map[string]func(*TaskJob){
		"no from":      func(j *TaskJob) { j.From = "" },
		"same domain":  func(j *TaskJob) { j.From = "new.example.com" },
		"path in url":  func(j *TaskJob) { j.URL = "https://new.example.com/x" },
		"other scheme": func(j *TaskJob) { j.URL = "ftp://new.example.com" },
		"with dump":    func(j *TaskJob) { j.Dump = "20261101T000000Z-before-update.sql" },
		"on inspect":   func(j *TaskJob) { j.Kind = TaskInspect },
	} {
		j := ok
		mut(&j)

		if j.Validate() == nil {
			t.Errorf("%s accepted", name)
		}
	}
}
