// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/maki-it/hostashi/internal/web"
)

// wpLoginFile is the file whose failed logins the WordPress login jail
// counts (ADR-0021 addendum 1).
const wpLoginFile = "wp-login.php"

// wpLoginLogs returns the access logs of the sites whose hardening
// rate-limits wp-login.php and that run PHP, because only there nginx
// limits it and WordPress answers it. Without per-site logs there is none.
func wpLoginLogs(d web.Desired, logDir string) []string {
	if logDir == "" {
		return nil
	}

	var out []string

	for _, s := range d.Sites {
		if s.PHPSocket == "" || !slices.Contains(s.Hardening.LimitFiles, wpLoginFile) {
			continue
		}

		out = append(out, filepath.Join(logDir, s.User, "access.log"))
	}

	return out
}

// syncWPLoginJail writes fail2ban's WordPress login jail for the live
// sites. The web change is already live, so a failure is only logged; the
// next web.apply tries again.
func (h *siteOps) syncWPLoginJail(ctx context.Context, d web.Desired) {
	if h.wplogin == nil || h.web == nil {
		return
	}

	logs := wpLoginLogs(d, h.web.Driver.SiteLogDir)

	if changed, err := h.wplogin.Sync(ctx, logs); err != nil {
		h.log.ErrorContext(ctx, "fail2ban WordPress login jail", "err", err)
	} else if changed {
		h.log.InfoContext(ctx, "fail2ban WordPress login jail updated", "sites", len(logs))
	}
}
