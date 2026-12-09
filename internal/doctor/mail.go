// SPDX-License-Identifier: AGPL-3.0-or-later

package doctor

import (
	"context"
	"net/netip"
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
// it; Confirmed are those that resolve to the address again.
type PTR struct {
	Addr      netip.Addr
	Names     []string
	Confirmed []string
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

	var bad, good []string

	for _, p := range ptrs {
		switch {
		case p.Err != nil || len(p.Names) == 0:
			bad = append(bad, p.Addr.String())
		case len(p.Confirmed) == 0:
			bad = append(bad, p.Addr.String()+" → "+strings.Join(p.Names, ", "))
		default:
			good = append(good, p.Addr.String()+" → "+p.Confirmed[0])
		}
	}

	if len(bad) > 0 {
		return warnT(id, "ptr.bad", "ptr.bad.hint", P{"addrs": strings.Join(bad, "; ")})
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

			for _, ip := range ips {
				if ip.Unmap() == a.Unmap() {
					p.Confirmed = append(p.Confirmed, n)

					break
				}
			}
		}

		out = append(out, p)
	}

	return out
}
