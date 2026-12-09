// SPDX-License-Identifier: AGPL-3.0-or-later

package phpctl

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// mailInstallRe: the fixed unit of the script mail-install (ADR-0097).
var mailInstallRe = regexp.MustCompile(`^hostashi-mail-install@(?:install|remove)\.service$`)

// MailInstallUnits implements mailunit.Controller: the fixed unit
// hostashi-mail-install@<install|remove>.service and postfix.service.
type MailInstallUnits struct{}

func mailUnit(instance string) (string, error) {
	unit := "hostashi-mail-install@" + instance + ".service"
	if !mailInstallRe.MatchString(unit) {
		return "", fmt.Errorf("phpctl: refusing unit name %q", unit)
	}

	return unit, nil
}

// Start resets a failed earlier run and queues the unit (systemctl start
// --no-block): apt may run for minutes.
func (MailInstallUnits) Start(ctx context.Context, instance string) error {
	unit, err := mailUnit(instance)
	if err != nil {
		return err
	}

	for _, other := range []string{"install", "remove"} {
		u, _ := mailUnit(other)
		_ = run(ctx, Systemctl, "reset-failed", u)
	}

	return run(ctx, Systemctl, "start", "--no-block", unit)
}

// State returns the unit's ActiveState.
func (MailInstallUnits) State(ctx context.Context, instance string) (string, error) {
	unit, err := mailUnit(instance)
	if err != nil {
		return "", err
	}

	out, err := output(ctx, Systemctl, "show", "--property=ActiveState", "--value", unit)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(out), nil
}

// PostfixActive reports whether postfix.service is active.
func (MailInstallUnits) PostfixActive(ctx context.Context) bool {
	out, err := output(ctx, Systemctl, "show", "--property=ActiveState", "--value", "postfix.service")

	return err == nil && strings.TrimSpace(out) == "active"
}
