// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/mailunit"
)

var (
	errNoMail   = &agentrpc.Error{Code: agentrpc.CodePrecondition, Message: "email from sites is not available on this server"}
	errMailBusy = &agentrpc.Error{Code: agentrpc.CodeConflict, Message: "Postfix is being installed or removed"}
)

// registerMail serves mail.engine.* (ADR-0097).
func registerMail(s *agentrpc.Server, e *mailunit.Engine) {
	agentrpc.Handle(s, agentapi.MailEngineStatusOp, func(ctx context.Context, _ agentrpc.Caller, _ agentapi.MailEngineStatusRequest) (agentapi.MailEngineStatus, error) {
		if e == nil {
			return agentapi.MailEngineStatus{}, errNoMail
		}

		return e.Status(ctx)
	})

	agentrpc.Handle(s, agentapi.MailEngineSet, func(ctx context.Context, _ agentrpc.Caller, req agentapi.MailEngineSetRequest) (agentapi.MailEngineStatus, error) {
		if e == nil {
			return agentapi.MailEngineStatus{}, errNoMail
		}

		st, err := e.Set(ctx, req)
		if errors.Is(err, mailunit.ErrBusy) {
			return st, errMailBusy
		}

		return st, err
	})
}
