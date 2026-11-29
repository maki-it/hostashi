// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

const (
	plugins = `PHP Notice: something a plugin printed
[{"name":"akismet","title":"Akismet Anti-spam","status":"active","version":"5.3","update":"available","update_version":"5.4","auto_update":"off"},` +
		`{"name":"hello","title":"Hello Dolly\u0007","status":"inactive","version":"1.7.2","update":"none","update_version":"","auto_update":"on"},` +
		`{"name":"../etc","title":"x","status":"active","version":"1","update":"none","update_version":"","auto_update":"off"},` +
		`{"name":"odd","title":"x","status":"weird","version":"1","update":"none","update_version":"","auto_update":"off"}]`
	themes = `[{"name":"twentytwentysix","title":"Twenty Twenty-Six","status":"active","version":"1.1","update":"available","update_version":"1.2; rm -rf","auto_update":"off"}]`
)

// taskRunner answers each step with the given output.
func taskRunner(calls *[]call, outputs []string, failAt int) *Runner {
	return &Runner{Euid: 1001, Phar: phar, start: func(_ context.Context, bin string, args, env []string, stdin io.Reader, out io.Writer) error {
		b, _ := io.ReadAll(stdin)
		*calls = append(*calls, call{bin, args, env, string(b)})
		n := len(*calls)

		if n <= len(outputs) {
			_, _ = io.WriteString(out, outputs[n-1])
		}

		if n == failAt {
			_, _ = io.WriteString(out, "Error: This does not seem to be a WordPress installation.\n")

			return errors.New("exit status 1")
		}

		return nil
	}}
}

func taskJob() TaskJob {
	return TaskJob{Kind: TaskInspect, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog"}
}

func TestRunTaskInspect(t *testing.T) {
	var (
		calls []call
		out   bytes.Buffer
	)

	r := taskRunner(&calls, []string{"7.1.4\n", `[{"version":"7.1.5","update_type":"minor","package_url":"x"}]`, plugins, themes}, 0)
	r.Out = &out

	if err := r.RunTask(t.Context(), taskJob()); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 4 {
		t.Fatalf("%d calls", len(calls))
	}

	for i, want := range []string{"core version", "core check-update", "plugin list", "theme list"} {
		args := strings.Join(calls[i].args, " ")
		if !strings.Contains(args, want) || !strings.Contains(args, "--path=/home/blog/htdocs") || !strings.Contains(args, "--skip-plugins --skip-themes") {
			t.Fatalf("call %d: %s", i, args)
		}
	}

	// The JSON of the steps stays out of the log, only the summary and
	// the marker line are there.
	log := out.String()
	if strings.Contains(log, "PHP Notice") || !strings.Contains(log, "WordPress 7.1.4, 2 plugins, 1 themes, 2 updates") {
		t.Fatalf("log:\n%s", log)
	}

	o, err := ParseOverviewLog(strings.NewReader(log))
	if err != nil {
		t.Fatal(err)
	}

	if o.Version != "7.1.4" || o.CoreUpdate != "7.1.5" || len(o.Plugins) != 2 || len(o.Themes) != 1 || o.Skipped != 2 {
		t.Fatalf("%+v", o)
	}

	if p := o.Plugins[0]; p.Name != "akismet" || p.Update != "5.4" || p.AutoUpdate {
		t.Fatalf("%+v", p)
	}

	if p := o.Plugins[1]; p.Title != "Hello Dolly" || !p.AutoUpdate || p.Update != "" {
		t.Fatalf("%+v", p)
	}

	// A malformed offered version is dropped, the theme stays.
	if th := o.Themes[0]; th.Update != "" || th.Version != "1.1" {
		t.Fatalf("%+v", th)
	}
}

func TestRunTaskFailure(t *testing.T) {
	var (
		calls []call
		out   bytes.Buffer
	)

	r := taskRunner(&calls, nil, 1)
	r.Out = &out

	if err := r.RunTask(t.Context(), taskJob()); err == nil {
		t.Fatal("no error")
	}

	// The error of a quiet step reaches the log.
	if !strings.Contains(out.String(), "does not seem to be a WordPress installation") || strings.Contains(out.String(), OverviewMarker) {
		t.Fatalf("log:\n%s", out.String())
	}

	if _, err := ParseOverviewLog(&out); err == nil {
		t.Fatal("overview from a failed run")
	}
}

func TestRunTaskRefuses(t *testing.T) {
	var calls []call

	ok := taskRunner(&calls, nil, 0)

	root := taskRunner(&calls, nil, 0)
	root.Euid = 0

	badPhar := taskRunner(&calls, nil, 0)
	badPhar.Phar = "/home/blog/wp-cli.phar"

	cases := map[string]struct {
		r *Runner
		j TaskJob
	}{
		"root":         {root, taskJob()},
		"phar":         {badPhar, taskJob()},
		"kind":         {ok, TaskJob{Kind: "update", PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog"}},
		"php":          {ok, TaskJob{Kind: TaskInspect, PHP: "8.4; id", Path: "/home/blog/htdocs", Home: "/home/blog"}},
		"outside home": {ok, TaskJob{Kind: TaskInspect, PHP: "8.4", Path: "/home/other/htdocs", Home: "/home/blog"}},
		"relative":     {ok, TaskJob{Kind: TaskInspect, PHP: "8.4", Path: "htdocs", Home: "/home/blog"}},
	}

	for name, tc := range cases {
		if err := tc.r.RunTask(t.Context(), tc.j); err == nil {
			t.Errorf("%s: no error", name)
		}
	}

	if len(calls) != 0 {
		t.Fatalf("%d calls", len(calls))
	}
}

func TestParseOverviewLogRechecks(t *testing.T) {
	// The site user can write a forged marker line through its own
	// WordPress; the values are checked again, the last line wins.
	log := OverviewMarker + `{"version":"1.0","plugins":[],"themes":[]}` + "\n" +
		OverviewMarker + `{"version":"7.1.5 <script>","coreUpdate":"7.2","plugins":[{"name":"--exec=id","status":"active"},{"name":"ok","status":"active","update":"2.0\n"}],"themes":[]}` + "\n"

	o, err := ParseOverviewLog(strings.NewReader(log))
	if err != nil {
		t.Fatal(err)
	}

	if o.Version != "" || o.CoreUpdate != "7.2" || len(o.Plugins) != 1 || o.Plugins[0].Name != "ok" || o.Plugins[0].Update != "" || o.Skipped != 1 {
		t.Fatalf("%+v", o)
	}

	if _, err := ParseOverviewLog(strings.NewReader(OverviewMarker + "{not json\n")); err == nil {
		t.Fatal("broken JSON accepted")
	}
}

func updateJob(home string) TaskJob {
	return TaskJob{Kind: TaskUpdate, PHP: "8.4", Path: home + "/htdocs", Home: home, Core: true, Plugins: []string{"akismet", "hello"}, Themes: []string{"all"}}
}

func TestRunTaskUpdate(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, agentapi.WPDumpDir)

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	for _, n := range []string{"20261101T000000Z-before-update.sql", "20261102T000000Z-before-update.sql", "20261103T000000Z-before-update.sql", "mine.sql"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var (
		calls []call
		out   bytes.Buffer
	)

	r := taskRunner(&calls, []string{
		"Success: Exported to 'x'.\n",
		"7.1.4\n",
		"Success: WordPress updated successfully.\n",
		"Success: WordPress database upgraded successfully.\n",
		"7.1.5\n",
		`[{"name":"akismet","old_version":"5.3","new_version":"5.4","status":"Updated"}]` + "\n",
		"[]\nSuccess: Theme already updated.\n",
		"Success: The cache was flushed.\n",
		"7.1.5\n", "[]", plugins, themes,
	}, 6)
	r.Out = &out
	r.now = func() time.Time { return time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC) }

	err := r.RunTask(t.Context(), updateJob(home))
	if err == nil || !strings.Contains(err.Error(), "1 of 3 updates failed") {
		t.Fatalf("err = %v\n%s", err, out.String())
	}

	want := []string{
		"db export " + dir + "/20261129T100000Z-before-update.sql",
		"core version", "core update", "core update-db", "core version",
		"plugin update akismet hello --format=json",
		"theme update --all --format=json",
		"cache flush",
		"core version", "core check-update", "plugin list", "theme list",
	}
	if len(calls) != len(want) {
		t.Fatalf("%d calls", len(calls))
	}

	for i, w := range want {
		args := strings.Join(calls[i].args, " ")
		if !strings.Contains(args, w+" --path="+home+"/htdocs --skip-plugins --skip-themes") && !strings.Contains(args, w+" --path=") {
			t.Fatalf("call %d: %s, want %s", i, args, w)
		}
	}

	fi, err := os.Stat(filepath.Join(dir, "20261129T100000Z-before-update.sql"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("dump: %v %v", fi, err)
	}

	left, _ := os.ReadDir(dir)

	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}

	if strings.Join(names, " ") != "20261102T000000Z-before-update.sql 20261103T000000Z-before-update.sql 20261129T100000Z-before-update.sql mine.sql" {
		t.Fatalf("dumps left: %v", names)
	}

	res, err := ParseUpdateLog(strings.NewReader(out.String()))
	if err != nil {
		t.Fatal(err)
	}

	if res.Dump != "20261129T100000Z-before-update.sql" || len(res.Items) != 3 {
		t.Fatalf("%+v", res)
	}

	core, akismet, hello := res.Items[0], res.Items[1], res.Items[2]
	if core.OldVersion != "7.1.4" || core.NewVersion != "7.1.5" || core.Error != "" {
		t.Fatalf("core %+v", core)
	}

	if akismet.NewVersion != "5.4" || akismet.Error != "" {
		t.Fatalf("akismet %+v", akismet)
	}

	if hello.Name != "hello" || hello.Error != "This does not seem to be a WordPress installation." {
		t.Fatalf("hello %+v", hello)
	}

	if _, err := ParseOverviewLog(strings.NewReader(out.String())); err != nil {
		t.Fatalf("no overview after the update: %v", err)
	}
}

func TestRunTaskUpdateStopsWhenTheDumpFails(t *testing.T) {
	home := t.TempDir()

	var calls []call

	r := taskRunner(&calls, nil, 1)

	if err := r.RunTask(t.Context(), updateJob(home)); err == nil {
		t.Fatal("no error")
	}

	if len(calls) != 1 {
		t.Fatalf("%d calls after a failed dump", len(calls))
	}

	left, _ := os.ReadDir(filepath.Join(home, agentapi.WPDumpDir))
	if len(left) != 0 {
		t.Fatalf("the failed dump stays: %v", left)
	}
}

func TestRunTaskRestore(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, agentapi.WPDumpDir)
	name := "20261129T100000Z-before-update.sql"

	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	j := TaskJob{Kind: TaskRestore, PHP: "8.4", Path: home + "/htdocs", Home: home, Dump: name}

	var calls []call

	// A link in place of the dump is refused.
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}

	if err := taskRunner(&calls, nil, 0).RunTask(t.Context(), j); err == nil || len(calls) != 0 {
		t.Fatalf("link accepted: %v, %d calls", err, len(calls))
	}

	if err := os.Remove(filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer

	r := taskRunner(&calls, []string{"Success: Imported.\n", "Success.\n", "7.1.4\n", "[]", plugins, themes}, 0)
	r.Out = &out

	if err := r.RunTask(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	if args := strings.Join(calls[0].args, " "); !strings.Contains(args, "db import "+filepath.Join(dir, name)+" --path=") {
		t.Fatalf("call 0: %s", args)
	}

	if len(calls) != 6 {
		t.Fatalf("%d calls", len(calls))
	}
}

func TestTaskJobValidateUpdate(t *testing.T) {
	ok := updateJob("/home/blog")
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}

	for name, j := range map[string]TaskJob{
		"nothing":     {Kind: TaskUpdate, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog"},
		"bad slug":    {Kind: TaskUpdate, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Plugins: []string{"--require=x"}},
		"all and one": {Kind: TaskUpdate, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Themes: []string{"all", "x"}},
		"bad dump":    {Kind: TaskRestore, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Dump: "../../etc/passwd"},
		"other dump":  {Kind: TaskRestore, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Dump: "mine.sql"},
		"auto all":    {Kind: TaskAutoUpdates, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Plugins: []string{"all"}},
		"auto core":   {Kind: TaskAutoUpdates, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Core: true},
		"auto none":   {Kind: TaskAutoUpdates, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Enable: true},
	} {
		if j.Validate() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRunTaskAutoUpdates(t *testing.T) {
	var (
		calls []call
		out   bytes.Buffer
	)

	j := TaskJob{Kind: TaskAutoUpdates, PHP: "8.4", Path: "/home/blog/htdocs", Home: "/home/blog", Plugins: []string{"akismet", "hello"}, Themes: []string{"twentytwentyfive"}, Enable: true}

	r := taskRunner(&calls, []string{"Success.\n", "Success.\n", "7.1.4\n", "[]", plugins, themes}, 0)
	r.Out = &out

	if err := r.RunTask(t.Context(), j); err != nil {
		t.Fatal(err)
	}

	if len(calls) != 6 {
		t.Fatalf("%d calls", len(calls))
	}

	if args := strings.Join(calls[0].args, " "); !strings.Contains(args, "plugin auto-updates enable akismet hello --path=/home/blog/htdocs --skip-plugins") {
		t.Fatalf("call 0: %s", args)
	}

	if args := strings.Join(calls[1].args, " "); !strings.Contains(args, "theme auto-updates enable twentytwentyfive --path=") {
		t.Fatalf("call 1: %s", args)
	}

	if !strings.Contains(out.String(), OverviewMarker) {
		t.Fatalf("no overview: %s", out.String())
	}

	// A failed change still reads the overview, and the task fails.
	calls = nil
	j.Themes, j.Enable = nil, false

	out.Reset()

	r = taskRunner(&calls, []string{"", "7.1.4\n", "[]", plugins, themes}, 1)
	r.Out = &out

	if err := r.RunTask(t.Context(), j); err == nil || len(calls) != 5 || !strings.Contains(strings.Join(calls[0].args, " "), "plugin auto-updates disable") {
		t.Fatalf("%v %d", err, len(calls))
	}

	if !strings.Contains(out.String(), OverviewMarker) {
		t.Fatalf("no overview after a failure: %s", out.String())
	}
}
