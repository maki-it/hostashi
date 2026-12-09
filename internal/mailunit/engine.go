// SPDX-License-Identifier: AGPL-3.0-or-later

// Package mailunit installs and reports Postfix, send-only, for the email
// of sites (ADR-0097). The fixed root unit
// hostashi-mail-install@<install|remove>.service runs the script
// mail-install, which records "state" (on or off) and "install.log" in Dir.
package mailunit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/updates"
)

const (
	// DefaultDir is the script's state directory.
	DefaultDir = "/var/lib/hostashi-agent/mail-install"
	// Install and Remove are the instances of the unit.
	Install = "install"
	Remove  = "remove"
	// PostfixUnit is the MTA's own service.
	PostfixUnit = "postfix.service"
	// maxError bounds the log tail of a failed run.
	maxError = 2000
)

// ErrBusy: an install or removal is running.
var ErrBusy = errors.New("mailunit: Postfix is being installed or removed")

// Controller starts and reads the install unit and postfix.service
// (phpctl.MailInstallUnits).
type Controller interface {
	// Start queues the unit's instance and returns.
	Start(ctx context.Context, instance string) error
	// State returns the instance's ActiveState.
	State(ctx context.Context, instance string) (string, error)
	// PostfixActive reports whether postfix.service is active.
	PostfixActive(ctx context.Context) bool
}

// Engine reports and switches Postfix. Set Ctl.
type Engine struct {
	Dir string // default DefaultDir
	Ctl Controller
	// Firewall reports whether Hostashi's firewall is on; nil: off.
	Firewall func() bool
	// DpkgStatus is dpkg's status file (default /var/lib/dpkg/status).
	DpkgStatus string
}

func (e *Engine) dir() string {
	if e.Dir == "" {
		return DefaultDir
	}

	return e.Dir
}

func (e *Engine) on() bool {
	b, err := os.ReadFile(filepath.Join(e.dir(), "state"))

	return err == nil && strings.TrimSpace(string(b)) == agentapi.ScanEngineOn
}

// Status reports Postfix (mail.engine.status).
func (e *Engine) Status(ctx context.Context) (agentapi.MailEngineStatus, error) {
	out := agentapi.MailEngineStatus{Firewall: e.Firewall != nil && e.Firewall()}

	for _, inst := range []string{Install, Remove} {
		st, err := e.Ctl.State(ctx, inst)
		if err != nil {
			return agentapi.MailEngineStatus{}, err
		}

		switch st {
		case "activating", "active", "reloading", "deactivating":
			out.State = agentapi.ScanEngineRemoving
			if inst == Install {
				out.State = agentapi.ScanEngineInstalling
			}

			return out, nil
		case "failed":
			out.State, out.Error = agentapi.ScanEngineFailed, tail(filepath.Join(e.dir(), "install.log"))

			return out, nil
		}
	}

	if !e.on() {
		out.State = agentapi.ScanEngineOff

		return out, nil
	}

	out.State = agentapi.ScanEngineOn
	if v, err := updates.Installed(e.DpkgStatus, "postfix"); err == nil {
		out.Version = clip(v, 64)
	}

	out.Running = e.Ctl.PostfixActive(ctx)

	return out, nil
}

// Set installs or removes Postfix (mail.engine.set). It returns at once;
// Status follows the unit. A failed run is started again.
func (e *Engine) Set(ctx context.Context, req agentapi.MailEngineSetRequest) (agentapi.MailEngineStatus, error) {
	cur, err := e.Status(ctx)
	if err != nil {
		return cur, err
	}

	switch cur.State {
	case agentapi.ScanEngineInstalling, agentapi.ScanEngineRemoving:
		return cur, ErrBusy
	case agentapi.ScanEngineOn:
		if req.On {
			return cur, nil
		}
	case agentapi.ScanEngineOff:
		if !req.On {
			return cur, nil
		}
	}

	inst, state := Remove, agentapi.ScanEngineRemoving
	if req.On {
		inst, state = Install, agentapi.ScanEngineInstalling
	}

	if err := e.Ctl.Start(ctx, inst); err != nil {
		return cur, err
	}

	cur.State, cur.Error, cur.Version, cur.Running = state, "", "", false

	return cur, nil
}

// tail is the end of the install log on one line.
func tail(name string) string {
	b, err := os.ReadFile(name)
	if err != nil {
		return ""
	}

	b = bytes.TrimSpace(b)
	if len(b) > maxError {
		b = b[len(b)-maxError:]
	}

	return clip(strings.Join(strings.Fields(strings.ReplaceAll(string(b), "\n", " | ")), " "), maxError)
}

func clip(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}

	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}

		return r
	}, strings.ToValidUTF8(s, ""))
}
