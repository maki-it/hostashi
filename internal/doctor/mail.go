// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"context"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// MailQueueWarn is the number of deferred messages from which the queue
// check warns.
const MailQueueWarn = 20

// Mail reports Postfix for the email of sites (ADR-0097). ok is false
// while it is off: nothing to check then.
func Mail(st agentapi.MailEngineStatus, err error) (Check, bool) {
	const id = "service.mail"

	if err != nil {
		return warnT(id, "sitemail.error", "", P{"error": err.Error()}), true
	}

	switch st.State {
	case agentapi.ScanEngineOff, "":
		return Check{}, false
	case agentapi.ScanEngineInstalling, agentapi.ScanEngineRemoving:
		return warnT(id, "sitemail.busy", "", P{"state": st.State}), true
	case agentapi.ScanEngineFailed:
		return failT(id, "sitemail.failed", "sitemail.failed.hint", P{"error": st.Error}), true
	}

	if !st.Firewall {
		return failT(id, "sitemail.nofirewall", "sitemail.nofirewall.hint", nil), true
	}

	if !st.Running {
		return failT(id, "sitemail.down", "sitemail.down.hint", nil), true
	}

	return okT(id, "sitemail.ok", P{"version": st.Version}), true
}

// MailQueue reports the messages Postfix could not deliver yet.
func MailQueue(deferred int, err error) Check {
	const id = "service.mail.queue"

	switch {
	case err != nil:
		return warnT(id, "sitemail.error", "", P{"error": err.Error()})
	case deferred >= MailQueueWarn:
		return warnT(id, "mailq.many", "mailq.many.hint", P{"count": strconv.Itoa(deferred)})
	default:
		return okT(id, "mailq.ok", P{"count": strconv.Itoa(deferred)})
	}
}

// PTR is the reverse lookup of one public address: Names point back to
// it; Confirmed are those that resolve to the address again. Internal are
// names that resolve here only to internal addresses, as /etc/hosts
// (127.0.1.1) or a company DNS such as FreeIPA's answers for the server's
// own name: what receivers see cannot be checked from the server then.
type PTR struct {
	Addr      netip.Addr
	Names     []string
	Confirmed []string
	Internal  []string
	Err       error
}

// MailPTR reports whether each public address has a reverse name that
// resolves back to it; receivers such as Gmail and Outlook refuse mail
// from addresses without.
func MailPTR(ptrs []PTR) Check {
	const id = "service.mail.ptr"

	if len(ptrs) == 0 {
		return warnT(id, "ptr.noaddr", "ptr.noaddr.hint", nil)
	}

	var bad, good, internal []string

	for _, p := range ptrs {
		switch {
		case p.Err != nil || len(p.Names) == 0:
			bad = append(bad, p.Addr.String())
		case len(p.Confirmed) > 0:
			good = append(good, p.Addr.String()+" → "+p.Confirmed[0])
		case len(p.Internal) > 0:
			internal = append(internal, p.Addr.String()+" → "+p.Internal[0])
		default:
			bad = append(bad, p.Addr.String()+" → "+strings.Join(p.Names, ", "))
		}
	}

	switch {
	case len(bad) > 0:
		return warnT(id, "ptr.bad", "ptr.bad.hint", P{"addrs": strings.Join(bad, "; ")})
	case len(internal) > 0:
		return okT(id, "ptr.internal", P{"addrs": strings.Join(append(good, internal...), "; ")})
	}

	return okT(id, "ptr.ok", P{"addrs": strings.Join(good, "; ")})
}

// Resolver looks names and addresses up; net.DefaultResolver is one.
type Resolver interface {
	LookupAddr(ctx context.Context, addr string) ([]string, error)
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Reverse looks up the PTR names of addrs and confirms each forward.
func Reverse(ctx context.Context, r Resolver, addrs []netip.Addr) []PTR {
	out := make([]PTR, 0, len(addrs))

	for _, a := range addrs {
		p := PTR{Addr: a}

		names, err := r.LookupAddr(ctx, a.String())
		if err != nil {
			p.Err = err
			out = append(out, p)

			continue
		}

		for _, n := range names {
			n = strings.TrimSuffix(n, ".")
			p.Names = append(p.Names, n)

			ips, err := r.LookupNetIP(ctx, "ip", n)
			if err != nil {
				continue
			}

			switch {
			case slices.ContainsFunc(ips, func(ip netip.Addr) bool { return ip.Unmap() == a.Unmap() }):
				p.Confirmed = append(p.Confirmed, n)
			case len(ips) > 0 && !slices.ContainsFunc(ips, public):
				p.Internal = append(p.Internal, n)
			}
		}

		out = append(out, p)
	}

	return out
}

// public reports whether an address is reachable from the internet, not
// loopback, private or link-local.
func public(a netip.Addr) bool {
	a = a.Unmap()

	return a.IsGlobalUnicast() && !a.IsPrivate()
}
