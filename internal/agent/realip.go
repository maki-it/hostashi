// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/maki-it/hostashi/internal/agentapi"
	"github.com/maki-it/hostashi/internal/agentrpc"
	"github.com/maki-it/hostashi/internal/web"
)

// realIPFor sets the site's real client address setting (ADR-0059) after
// checking that no trusted range holds an address of this server: every
// site user can connect to those with any header.
func (h *siteOps) realIPFor(site *web.Site, r *agentapi.WebRealIP) error {
	v, err := h.checkRealIP("site "+site.User, r)
	if err != nil {
		return err
	}

	site.RealIP = v

	return nil
}

// checkRealIP returns the setting to render, or an invalid-argument error
// naming what when a trusted range holds an address of this server.
func (h *siteOps) checkRealIP(what string, r *agentapi.WebRealIP) (agentapi.WebRealIP, error) {
	if r == nil || r.IsZero() {
		return agentapi.WebRealIP{}, nil
	}

	localAddrs := h.localAddrs
	if localAddrs == nil {
		localAddrs = systemLocalAddrs
	}

	local, err := localAddrs()
	if err != nil {
		return agentapi.WebRealIP{}, fmt.Errorf("addresses of this server: %w", err)
	}

	if err := r.CheckOwn(local); err != nil {
		return agentapi.WebRealIP{}, &agentrpc.Error{Code: agentrpc.CodeInvalidArgument, Message: what + ": " + err.Error()}
	}

	return *r, nil
}

// syncProxyIgnore writes fail2ban's never-ban list from the trusted
// proxies of the live sites and the panel and the admin's never-block list
// (ADR-0078 addendum 2, checked with the request). The web change is
// already live, so a failure is only logged; the next web.apply tries again.
func (h *siteOps) syncProxyIgnore(ctx context.Context, d web.Desired, neverBan []string) {
	if h.f2b == nil {
		return
	}

	var ps []netip.Prefix
	for _, s := range d.Sites {
		ps = append(ps, s.RealIP.Prefixes()...)
	}

	if d.Panel != nil {
		ps = append(ps, d.Panel.RealIP.Prefixes()...)
	}

	never, err := agentapi.NeverBanPrefixes(neverBan)
	if err != nil {
		// web.apply validated the request; this cannot happen.
		h.log.ErrorContext(ctx, "fail2ban never-block list", "err", err)

		return
	}

	if changed, err := h.f2b.Sync(ctx, ps, never); err != nil {
		h.log.ErrorContext(ctx, "fail2ban never-ban list", "err", err)
	} else if changed {
		h.log.InfoContext(ctx, "fail2ban never-ban list updated", "proxies", len(ps), "neverBlock", len(never))
	}
}
