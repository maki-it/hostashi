// SPDX-License-Identifier: AGPL-3.0-or-later

package agentapi

import "github.com/maki-it/hostashi/internal/agentrpc"

// Email from sites (ADR-0097): Postfix, send-only, installed when the
// first site turns mail on. It is not removed by itself: its queue may
// still hold mail.

// The mail operations.
var (
	MailEngineStatusOp = agentrpc.Op[MailEngineStatusRequest, MailEngineStatus]{Name: "mail.engine.status"}
	MailEngineSet      = agentrpc.Op[MailEngineSetRequest, MailEngineStatus]{Name: "mail.engine.set"}
)

// MailEngineStatusRequest asks for the state of Postfix.
type MailEngineStatusRequest struct{}

// Validate implements agentrpc's request check.
func (MailEngineStatusRequest) Validate() error { return nil }

// MailEngineSetRequest installs (On) or removes Postfix.
type MailEngineSetRequest struct {
	On bool `json:"on"`
}

// Validate implements agentrpc's request check.
func (MailEngineSetRequest) Validate() error { return nil }

// MailEngineStatus is the state of Postfix on the server, with the words
// of ScanEngineStatus (off, installing, removing, on, failed).
type MailEngineStatus struct {
	State string `json:"state"`
	// Version is Postfix's package version, "" while not installed.
	Version string `json:"version,omitempty"`
	// Error is the end of the install log when State is failed.
	Error string `json:"error,omitempty"`
	// Firewall is false when Hostashi's firewall is off (--no-firewall):
	// then nothing keeps local users off Postfix's port, and the panel
	// sends no mail.
	Firewall bool `json:"firewall"`
	// Running reports whether postfix.service is active.
	Running bool `json:"running,omitempty"`
}
