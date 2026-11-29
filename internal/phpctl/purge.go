// SPDX-License-Identifier: AGPL-3.0-or-later

package phpctl

import (
	"context"
	"fmt"
	"regexp"
)

// The page cache purge units of WordPress sites (ADR-0080 part 4) go
// through the same exception as the PHP units: systemctl by absolute path,
// fixed verbs, and path unit names that match purgeUnitRe.
var purgeUnitRe = regexp.MustCompile(`^hostashi-pagecache-purge@[a-z][a-z0-9_-]{1,31}\.path$`)

// PurgeController implements purgeunit.Controller.
type PurgeController struct{}

// DaemonReload makes systemd read changed drop-ins.
func (PurgeController) DaemonReload(ctx context.Context) error {
	return run(ctx, Systemctl, "daemon-reload")
}

// Start enables the path unit and starts it now.
func (PurgeController) Start(ctx context.Context, unit string) error {
	return purgectl(ctx, unit, "enable", "--now")
}

// Stop stops the path unit now and disables it.
func (PurgeController) Stop(ctx context.Context, unit string) error {
	return purgectl(ctx, unit, "disable", "--now")
}

func purgectl(ctx context.Context, unit string, args ...string) error {
	if !purgeUnitRe.MatchString(unit) {
		return fmt.Errorf("phpctl: refusing unit name %q", unit)
	}

	return run(ctx, Systemctl, append(args, unit)...)
}
