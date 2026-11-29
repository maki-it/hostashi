// SPDX-License-Identifier: AGPL-3.0-or-later

package wpcli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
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
