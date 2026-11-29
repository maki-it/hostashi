// SPDX-License-Identifier: AGPL-3.0-or-later

package wpunit

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/wpcli"
)

// taskEnv is an env whose manager runs tasks, with the install manager
// of the same site as its peer.
func taskEnv(t *testing.T) (*env, *Manager) {
	t.Helper()

	e := newEnv(t)
	install := e.m

	tasks := &Manager{
		Dir: filepath.Join(e.base, "state-tasks"), UnitDir: install.UnitDir, CredDir: filepath.Join(e.base, "creds-tasks"),
		LogDir: install.LogDir, Site: install.Site, Ctl: install.Ctl, now: install.now, Tasks: true, Peer: install,
	}
	install.Peer = tasks
	e.m = tasks

	if err := os.WriteFile(filepath.Join(e.home, "htdocs", "wp-config.php"), []byte("<?php\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	return e, install
}

func taskRequest() agentapi.WPTaskRequest {
	return agentapi.WPTaskRequest{Site: "blog", Kind: agentapi.WPTaskInspect, PHP: "8.4"}
}

func TestStartTask(t *testing.T) {
	e, _ := taskEnv(t)

	st, err := e.m.StartTask(t.Context(), taskRequest())
	if err != nil {
		t.Fatal(err)
	}

	if st.State != agentapi.DeployRunning || st.Kind != agentapi.WPTaskInspect || len(e.ctl.started) != 1 || e.ctl.started[0] != "hostashi-wp-task@blog.service" {
		t.Fatalf("%+v %v", st, e.ctl.started)
	}

	// Only the job is a credential; it names the task and the document root.
	entries, err := os.ReadDir(filepath.Join(e.base, "creds-tasks", "blog"))
	if err != nil || len(entries) != 1 || entries[0].Name() != wpcli.CredJob {
		t.Fatalf("%v %v", entries, err)
	}

	raw, _ := os.ReadFile(filepath.Join(e.base, "creds-tasks", "blog", wpcli.CredJob))

	var j wpcli.Job
	if err := json.Unmarshal(raw, &j); err != nil || j.Task == nil || j.Task.Path != filepath.Join(e.home, "htdocs") || j.Task.Kind != "inspect" {
		t.Fatalf("%s %v", raw, err)
	}

	dropIn, err := os.ReadFile(filepath.Join(e.base, "units", "hostashi-wp-task@blog.service.d", DropIn))
	if err != nil {
		t.Fatal(err)
	}

	if d := string(dropIn); !strings.Contains(d, "ADR-0080") || strings.Contains(d, wpcli.CredDBPass) ||
		!strings.Contains(d, "StandardOutput=truncate:"+filepath.Join(e.base, "logs", "blog", TaskLogName)) {
		t.Fatalf("drop-in:\n%s", d)
	}
}

func TestStartTaskRefuses(t *testing.T) {
	e, _ := taskEnv(t)

	// Busy: the install unit of the same site runs.
	e.ctl.units = map[string]map[string]string{"hostashi-wp@blog.service": {"ActiveState": "activating"}}
	if _, err := e.m.StartTask(t.Context(), taskRequest()); !errors.Is(err, ErrBusy) {
		t.Fatalf("peer running: %v", err)
	}

	e.ctl.units = nil

	bad := taskRequest()
	bad.Kind = "update"

	if _, err := e.m.StartTask(t.Context(), bad); err == nil {
		t.Fatal("unknown kind accepted")
	}

	if err := os.Remove(filepath.Join(e.home, "htdocs", "wp-config.php")); err != nil {
		t.Fatal(err)
	}

	if _, err := e.m.StartTask(t.Context(), taskRequest()); !errors.Is(err, ErrNoWordPress) {
		t.Fatalf("no WordPress: %v", err)
	}

	if len(e.ctl.started) != 0 {
		t.Fatalf("started %v", e.ctl.started)
	}

	// The install manager does not run tasks.
	plain := newEnv(t)
	if _, err := plain.m.StartTask(t.Context(), taskRequest()); !errors.Is(err, ErrNotTasks) {
		t.Fatalf("install manager: %v", err)
	}
}

func TestInstallWaitsForTask(t *testing.T) {
	e, install := taskEnv(t)

	if _, err := e.m.StartTask(t.Context(), taskRequest()); err != nil {
		t.Fatal(err)
	}

	// The task was queued a moment ago and its unit is not active yet:
	// it counts as running, so the reinstall waits.
	req := request()
	req.Reinstall = true

	if _, err := install.Start(t.Context(), req); !errors.Is(err, ErrBusy) {
		t.Fatalf("install while task runs: %v", err)
	}
}

func writeTaskLog(t *testing.T, e *env, content string) {
	t.Helper()

	p := filepath.Join(e.base, "logs", "blog", TaskLogName)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTaskStatus(t *testing.T) {
	e, _ := taskEnv(t)

	st, err := e.m.TaskStatus(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"})
	if err != nil || st.State != agentapi.WPNone {
		t.Fatalf("%+v %v", st, err)
	}

	if _, err := e.m.StartTask(t.Context(), taskRequest()); err != nil {
		t.Fatal(err)
	}

	writeTaskLog(t, e, "$ wp core version\nWordPress 7.1.4, 1 plugins, 0 themes, 1 updates\n"+
		wpcli.OverviewMarker+`{"version":"7.1.4","plugins":[{"name":"akismet","status":"active","version":"5.3","update":"5.4"}],"themes":[]}`+"\n")

	e.ctl.props = map[string]string{"ActiveState": "active", "Result": "success"}

	st, err = e.m.TaskStatus(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"})
	if err != nil {
		t.Fatal(err)
	}

	if st.State != agentapi.DeploySucceeded || st.Kind != agentapi.WPTaskInspect || st.Overview == nil || st.Overview.Version != "7.1.4" ||
		st.Overview.Plugins[0].Update != "5.4" || st.Started.IsZero() {
		t.Fatalf("%+v", st)
	}

	if strings.Contains(st.Log, wpcli.OverviewMarker) || !strings.Contains(st.Log, "1 updates") {
		t.Fatalf("log: %q", st.Log)
	}

	// The credentials are gone once the run finished.
	if _, err := os.Stat(filepath.Join(e.base, "creds-tasks", "blog")); !os.IsNotExist(err) {
		t.Fatalf("credentials left: %v", err)
	}

	// A succeeded run without an overview line counts as failed.
	writeTaskLog(t, e, "nothing\n")

	st, err = e.m.TaskStatus(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"})
	if err != nil || st.State != agentapi.DeployFailed || st.Overview != nil || st.Error == "" {
		t.Fatalf("%+v %v", st, err)
	}

	e.ctl.props = map[string]string{"ActiveState": "failed", "Result": "exit-code"}

	st, err = e.m.TaskStatus(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"})
	if err != nil || st.State != agentapi.DeployFailed || st.Error != "a step failed, see the log" {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestRemoveTasks(t *testing.T) {
	e, _ := taskEnv(t)

	if _, err := e.m.StartTask(t.Context(), taskRequest()); err != nil {
		t.Fatal(err)
	}

	if err := e.m.Remove(t.Context(), "blog"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(e.base, "units", "hostashi-wp-task@blog.service.d")); !os.IsNotExist(err) {
		t.Fatalf("drop-ins left: %v", err)
	}

	k, err := e.m.loadKinds()
	if err != nil || len(k) != 0 {
		t.Fatalf("%v %v", k, err)
	}
}

func TestTaskStatusUpdate(t *testing.T) {
	e, _ := taskEnv(t)

	req := taskRequest()
	req.Kind, req.Core, req.Plugins = agentapi.WPTaskUpdate, true, []string{"akismet"}

	if _, err := e.m.StartTask(t.Context(), req); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(filepath.Join(e.base, "creds-tasks", "blog", wpcli.CredJob))
	if !strings.Contains(string(raw), `"core":true,"plugins":["akismet"]`) {
		t.Fatalf("job: %s", raw)
	}

	// A failed update with one failed item still reports its result and
	// the overview it read at the end.
	writeTaskLog(t, e, "$ wp db export\n"+
		wpcli.UpdateMarker+`{"dump":"20261129T100000Z-before-update.sql","items":[{"kind":"plugin","name":"akismet","error":"Download failed."}]}`+"\n"+
		wpcli.OverviewMarker+`{"version":"7.1.5","plugins":[],"themes":[]}`+"\n")

	e.ctl.props = map[string]string{"ActiveState": "failed", "Result": "exit-code"}

	st, err := e.m.TaskStatus(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"})
	if err != nil {
		t.Fatal(err)
	}

	if st.State != agentapi.DeployFailed || st.Update == nil || st.Update.Dump != "20261129T100000Z-before-update.sql" ||
		st.Update.Items[0].Error != "Download failed." || st.Overview == nil || st.Overview.Version != "7.1.5" {
		t.Fatalf("%+v", st)
	}

	if strings.Contains(st.Log, wpcli.UpdateMarker) || strings.Contains(st.Log, wpcli.OverviewMarker) {
		t.Fatalf("log: %q", st.Log)
	}
}

func TestDumps(t *testing.T) {
	e, _ := taskEnv(t)

	l, err := e.m.Dumps(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"})
	if err != nil || len(l.Dumps) != 0 {
		t.Fatalf("%+v %v", l, err)
	}

	dir := filepath.Join(e.home, agentapi.WPDumpDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	for n, body := range map[string]string{
		"20261128T100000Z-before-update.sql": "ab",
		"20261129T100000Z-before-update.sql": "abcd",
		"mine.sql":                           "x",
	} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	// A link with a dump's name is not a dump.
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "20261127T100000Z-before-update.sql")); err != nil {
		t.Fatal(err)
	}

	l, err = e.m.Dumps(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"})
	if err != nil {
		t.Fatal(err)
	}

	if len(l.Dumps) != 2 || l.Dumps[0].Name != "20261129T100000Z-before-update.sql" || l.Dumps[0].Size != 4 || l.Dumps[1].Size != 2 ||
		l.Dumps[0].Time.Day() != 29 {
		t.Fatalf("%+v", l)
	}

	// A folder that is a link out of the home is not followed.
	if err := os.RemoveAll(filepath.Join(e.home, ".hostashi")); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(e.home, ".hostashi"), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(e.base, filepath.Join(e.home, ".hostashi", "wordpress")); err != nil {
		t.Fatal(err)
	}

	if l, err := e.m.Dumps(t.Context(), agentapi.WPTaskStatusRequest{Site: "blog"}); err == nil && len(l.Dumps) != 0 {
		t.Fatalf("followed a link: %+v", l)
	}
}

func TestWPTaskRequestValidate(t *testing.T) {
	ok := []agentapi.WPTaskRequest{
		taskRequest(),
		{Site: "blog", Kind: agentapi.WPTaskUpdate, PHP: "8.4", Themes: []string{"all"}},
		{Site: "blog", Kind: agentapi.WPTaskRestore, PHP: "8.4", Dump: "20261129T100000Z-before-update.sql"},
		{Site: "blog", Kind: agentapi.WPTaskAutoUpdates, PHP: "8.4", Plugins: []string{"akismet"}, Enable: true},
		{Site: "blog", Kind: agentapi.WPTaskRewrite, PHP: "8.4", From: "old.example.com", URL: "https://blog.example.com"},
	}
	for _, r := range ok {
		if err := r.Validate(); err != nil {
			t.Errorf("%+v: %v", r, err)
		}
	}

	bad := []agentapi.WPTaskRequest{
		{Site: "blog", Kind: agentapi.WPTaskUpdate, PHP: "8.4"},
		{Site: "blog", Kind: agentapi.WPTaskInspect, PHP: "8.4", Core: true},
		{Site: "blog", Kind: agentapi.WPTaskUpdate, PHP: "8.4", Core: true, Dump: "20261129T100000Z-before-update.sql"},
		{Site: "blog", Kind: agentapi.WPTaskRestore, PHP: "8.4", Dump: "x.sql"},
		{Site: "blog", Kind: agentapi.WPTaskUpdate, PHP: "8.4", Plugins: []string{"--exec=x"}},
		{Site: "blog", Kind: agentapi.WPTaskAutoUpdates, PHP: "8.4", Plugins: []string{"all"}},
		{Site: "blog", Kind: agentapi.WPTaskAutoUpdates, PHP: "8.4"},
		{Site: "blog", Kind: agentapi.WPTaskUpdate, PHP: "8.4", Core: true, Enable: true},
		{Site: "blog", Kind: agentapi.WPTaskRewrite, PHP: "8.4", From: "old.example.com"},
		{Site: "blog", Kind: agentapi.WPTaskRewrite, PHP: "8.4", From: "x'.example.com", URL: "https://blog.example.com"},
		{Site: "blog", Kind: agentapi.WPTaskRewrite, PHP: "8.4", From: "blog.example.com", URL: "http://blog.example.com"},
		{Site: "blog", Kind: agentapi.WPTaskInspect, PHP: "8.4", From: "old.example.com", URL: "https://blog.example.com"},
	}
	for _, r := range bad {
		if r.Validate() == nil {
			t.Errorf("%+v accepted", r)
		}
	}
}
