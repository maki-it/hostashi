// SPDX-License-Identifier: AGPL-3.0-or-later

package mailunit

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/maki-it/hostashi/internal/agentapi"
)

type fakeCtl struct {
	states  map[string]string
	started []string
	active  bool
}

func (f *fakeCtl) Start(_ context.Context, inst string) error {
	f.started = append(f.started, inst)
	f.states[inst] = "activating"

	return nil
}

func (f *fakeCtl) State(_ context.Context, inst string) (string, error) { return f.states[inst], nil }

func (f *fakeCtl) PostfixActive(context.Context) bool { return f.active }

func TestEngine(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	ctl := &fakeCtl{states: map[string]string{Install: "inactive", Remove: "inactive"}}
	fw := false
	e := &Engine{Dir: dir, Ctl: ctl, Firewall: func() bool { return fw }, DpkgStatus: filepath.Join(dir, "status")}

	st, err := e.Status(ctx)
	if err != nil || st.State != agentapi.ScanEngineOff || st.Firewall {
		t.Fatalf("off: %+v %v", st, err)
	}

	// Off and asked off: nothing starts.
	if _, err := e.Set(ctx, agentapi.MailEngineSetRequest{}); err != nil || len(ctl.started) != 0 {
		t.Fatalf("off to off: %v %v", ctl.started, err)
	}

	st, err = e.Set(ctx, agentapi.MailEngineSetRequest{On: true})
	if err != nil || st.State != agentapi.ScanEngineInstalling || len(ctl.started) != 1 {
		t.Fatalf("install: %+v %v", st, err)
	}

	if _, err := e.Set(ctx, agentapi.MailEngineSetRequest{On: false}); !errors.Is(err, ErrBusy) {
		t.Fatalf("while installing: %v", err)
	}

	// The run failed: the log's end is the error, and a new install starts.
	ctl.states[Install] = "failed"

	if err := os.WriteFile(filepath.Join(dir, "install.log"), []byte("mail-install: cannot install\nE: no network\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	st, err = e.Status(ctx)
	if err != nil || st.State != agentapi.ScanEngineFailed || st.Error != "mail-install: cannot install | E: no network" {
		t.Fatalf("failed: %+v %v", st, err)
	}

	ctl.states[Install] = "inactive"
	fw, ctl.active = true, true

	if err := os.WriteFile(filepath.Join(dir, "state"), []byte("on\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(dir, "status"), []byte("Package: postfix\nStatus: install ok installed\nVersion: 3.10.13-0+deb13u1\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	st, err = e.Status(ctx)
	if err != nil || st.State != agentapi.ScanEngineOn || !st.Running || !st.Firewall || st.Version != "3.10.13-0+deb13u1" {
		t.Fatalf("on: %+v %v", st, err)
	}
}
