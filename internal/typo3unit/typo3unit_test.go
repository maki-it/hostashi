// SPDX-License-Identifier: AGPL-3.0-or-later

package typo3unit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maki-it/hostashi/internal/agentapi"
)

type fakeCtl struct {
	props    map[string]string
	started  []string
	stopped  int
	startErr error
}

func (f *fakeCtl) DaemonReload(context.Context) error        { return nil }
func (f *fakeCtl) ResetFailed(context.Context, string) error { return nil }

func (f *fakeCtl) Stop(context.Context, string) error {
	f.stopped++

	return nil
}

func (f *fakeCtl) StartNoBlock(_ context.Context, u string) error {
	f.started = append(f.started, u)

	return f.startErr
}

func (f *fakeCtl) Show(context.Context, string, ...string) (map[string]string, error) {
	return f.props, nil
}

type env struct {
	m          *Manager
	ctl        *fakeCtl
	base, home string
	now        time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()

	base := t.TempDir()
	e := &env{base: base, home: filepath.Join(base, "shop"), ctl: &fakeCtl{props: map[string]string{}}, now: time.Unix(2_000_000_000, 0)}

	if err := os.MkdirAll(filepath.Join(e.home, "htdocs/vendor/typo3/cms-core"), 0o755); err != nil {
		t.Fatal(err)
	}

	e.m = &Manager{
		Dir: filepath.Join(base, "state"), UnitDir: filepath.Join(base, "units"), LogDir: filepath.Join(base, "logs"),
		Site: func(s string) (Site, error) {
			if s != "shop" {
				return Site{}, errors.New("unknown site")
			}

			return Site{Home: e.home, UID: 1001, Slice: "hostashi-site-shop.slice"}, nil
		},
		Ctl: e.ctl, now: func() time.Time { return e.now },
	}

	return e
}

func request() agentapi.TYPO3TaskRequest {
	return agentapi.TYPO3TaskRequest{Site: "shop", Kind: agentapi.TYPO3CacheFlush, PHP: "8.4", WebDir: "public"}
}

func TestStart(t *testing.T) {
	e := newEnv(t)

	if l, err := e.m.Last(t.Context(), "shop"); err != nil || l != nil {
		t.Fatalf("before the first task: %+v %v", l, err)
	}

	st, err := e.m.Start(t.Context(), request())
	if err != nil || st.State != agentapi.DeployRunning || len(e.ctl.started) != 1 || e.ctl.started[0] != "hostashi-typo3-task@shop.service" {
		t.Fatalf("%+v %v %v", st, err, e.ctl.started)
	}

	b, err := os.ReadFile(filepath.Join(e.base, "units", "hostashi-typo3-task@shop.service.d", DropIn))
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"\nExecStart=\nExecStart=/usr/bin/hostashi typo3-run cache-flush 8.4 composer " + e.home + "/htdocs\n",
		"\nStandardOutput=truncate:" + e.m.LogFile("shop") + "\n",
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("drop-in lacks %q:\n%s", want, b)
		}
	}

	// Queued, then running: a second task has to wait.
	for _, state := range []string{"inactive", "activating"} {
		e.ctl.props["ActiveState"] = state

		if _, err := e.m.Start(t.Context(), request()); !errors.Is(err, ErrBusy) {
			t.Errorf("%s: %v", state, err)
		}
	}

	if err := os.WriteFile(e.m.LogFile("shop"), []byte(strings.Repeat("x", agentapi.MaxTYPO3Log)+"end\xff"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct{ active, result, state, errText string }{
		{"activating", "", agentapi.DeployRunning, ""},
		{"active", "success", agentapi.DeploySucceeded, ""},
		{"failed", "exit-code", agentapi.DeployFailed, agentapi.TYPO3CommandFailed},
		{"failed", "timeout", agentapi.DeployFailed, agentapi.TYPO3Timeout},
	} {
		e.ctl.props = map[string]string{"ActiveState": tc.active, "Result": tc.result}

		l, err := e.m.Last(t.Context(), "shop")
		if err != nil || l == nil || l.Kind != agentapi.TYPO3CacheFlush || l.State != tc.state || l.Error != tc.errText ||
			!strings.HasSuffix(l.Log, "end") || len(l.Log) > agentapi.MaxTYPO3Log {
			t.Errorf("%s %s: %+v %v", tc.active, tc.result, l, err)
		}
	}

	// A finished task makes room for the next one.
	if _, err := e.m.Start(t.Context(), request()); err != nil || e.ctl.stopped != 2 {
		t.Errorf("second task: %v, %d stops", err, e.ctl.stopped)
	}

	// Never seen running: failed after the grace time.
	e.ctl.props = map[string]string{"ActiveState": "inactive"}
	e.now = e.now.Add(startGrace + time.Second)

	if l, err := e.m.Last(t.Context(), "shop"); err != nil || l.State != agentapi.DeployFailed || l.Error != agentapi.TYPO3NotStarted {
		t.Errorf("lost start: %+v %v", l, err)
	}

	if err := e.m.Remove(t.Context(), "shop"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(e.base, "units", "hostashi-typo3-task@shop.service.d")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("drop-ins left: %v", err)
	}

	if l, err := e.m.Last(t.Context(), "shop"); err != nil || l != nil {
		t.Errorf("after Remove: %+v %v", l, err)
	}
}

func TestStartRefuses(t *testing.T) {
	e := newEnv(t)

	for name, change := range map[string]func(*agentapi.TYPO3TaskRequest){
		"kind":    func(r *agentapi.TYPO3TaskRequest) { r.Kind = "scheduler:run" },
		"php":     func(r *agentapi.TYPO3TaskRequest) { r.PHP = "8.4 -r x" },
		"web dir": func(r *agentapi.TYPO3TaskRequest) { r.WebDir = "../other" },
		"site":    func(r *agentapi.TYPO3TaskRequest) { r.Site = "Shop\n" },
		"unknown": func(r *agentapi.TYPO3TaskRequest) { r.Site = "blog" },
	} {
		r := request()
		change(&r)

		if _, err := e.m.Start(t.Context(), r); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	// A path systemd would read as more than a path.
	if _, err := e.m.DropInContent(request(), Site{Home: "/home/a b"}, agentapi.TYPO3Composer, "/home/shop/htdocs"); err == nil {
		t.Error("home with a space accepted")
	}

	// A start systemd refuses does not block the next one.
	e.ctl.startErr = errors.New("no such unit")
	if _, err := e.m.Start(t.Context(), request()); err == nil {
		t.Error("start error lost")
	}

	e.ctl.startErr = nil
	if _, err := e.m.Start(t.Context(), request()); err != nil {
		t.Errorf("after a refused start: %v", err)
	}

	if err := os.RemoveAll(filepath.Join(e.home, "htdocs")); err != nil {
		t.Fatal(err)
	}

	e.ctl.props["ActiveState"] = "active"
	if _, err := e.m.Start(t.Context(), request()); !errors.Is(err, ErrNoTYPO3) {
		t.Errorf("no TYPO3: %v", err)
	}
}
