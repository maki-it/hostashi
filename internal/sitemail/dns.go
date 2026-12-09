// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
)

// The states of a DNS record of a sender domain (ADR-0097 point 8). They
// only warn: missing records never stop the mail.
const (
	DNSOK      = "ok"
	DNSMissing = "missing"
	DNSWrong   = "wrong"
	// DNSUnknown: a record exists that Hostashi cannot judge (SPF with
	// include:, a or mx), or the lookup failed.
	DNSUnknown = "unknown"
)

// DNSCheck is one record to publish and what DNS shows for it.
type DNSCheck struct {
	// Kind is dkim, spf or dmarc.
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Want is the value to publish: for SPF the existing record with the
	// server's addresses added.
	Want   string   `json:"want"`
	Found  []string `json:"found"`
	Status string   `json:"status"`
	// Blocking: receivers will reject the mail as the records stand (SPF
	// -all without the server and DMARC quarantine or reject).
	Blocking bool `json:"blocking,omitempty"`
}

// LookupTXT returns the TXT records of a name; a name without records
// returns none and no error.
type LookupTXT func(ctx context.Context, name string) ([]string, error)

// SystemTXT looks up with the server's resolvers.
func SystemTXT(ctx context.Context, name string) ([]string, error) {
	out, err := net.DefaultResolver.LookupTXT(ctx, name)

	var de *net.DNSError
	if errors.As(err, &de) && de.IsNotFound {
		return nil, nil
	}

	return out, err
}

// CheckDNS checks the DKIM, SPF and DMARC records of a sender domain
// against the domain's keys and the server's public addresses.
func CheckDNS(ctx context.Context, lookup LookupTXT, domain string, dkim []Record, server []netip.Addr) []DNSCheck {
	out := make([]DNSCheck, 0, len(dkim)+2)

	for _, r := range dkim {
		c := DNSCheck{Kind: "dkim", Name: r.Name, Want: r.Value, Found: []string{}}

		found, err := lookup(ctx, r.Name)

		switch {
		case err != nil:
			c.Status = DNSUnknown
		case len(found) == 0:
			c.Status = DNSMissing
		case dkimKey(found[0]) == dkimKey(r.Value) && len(found) == 1:
			c.Status = DNSOK
		default:
			c.Status = DNSWrong
		}

		if found != nil {
			c.Found = found
		}

		out = append(out, c)
	}

	spf := checkSPF(ctx, lookup, domain, server)
	out = append(out, spf)

	dmarc := DNSCheck{Kind: "dmarc", Name: "_dmarc." + domain, Want: "v=DMARC1; p=none", Found: []string{}}

	found, err := lookup(ctx, dmarc.Name)

	var recs []string

	for _, f := range found {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(f)), "v=dmarc1") {
			recs = append(recs, f)
		}
	}

	switch {
	case err != nil:
		dmarc.Status = DNSUnknown
	case len(recs) == 0:
		dmarc.Status = DNSMissing
	case len(recs) > 1:
		dmarc.Status, dmarc.Found = DNSWrong, recs
	default:
		dmarc.Status, dmarc.Found, dmarc.Want = DNSOK, recs, recs[0]

		// DMARC passes with SPF or DKIM; with neither, a strict policy
		// sends the mail to spam or back.
		p := strings.ToLower(tagValue(recs[0], "p"))
		dmarc.Blocking = (p == "quarantine" || p == "reject") && spf.Status == DNSWrong && !allOK(out[:len(dkim)])
	}

	return append(out, dmarc)
}

func allOK(cs []DNSCheck) bool {
	for _, c := range cs {
		if c.Status != DNSOK {
			return false
		}
	}

	return true
}

// dkimKey is the p= of a DKIM record, without spaces.
func dkimKey(rec string) string {
	return strings.ReplaceAll(tagValue(rec, "p"), " ", "")
}

// tagValue reads tag=value from a ;-separated record, lower-cased key.
func tagValue(rec, tag string) string {
	for _, part := range strings.Split(rec, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && strings.EqualFold(strings.TrimSpace(k), tag) {
			return strings.TrimSpace(v)
		}
	}

	return ""
}

// checkSPF judges the domain's SPF record: ok when ip4:/ip6: mechanisms
// cover every server address; unknown when only include:, a, mx or
// similar could cover them.
func checkSPF(ctx context.Context, lookup LookupTXT, domain string, server []netip.Addr) DNSCheck {
	c := DNSCheck{Kind: "spf", Name: domain, Found: []string{}}

	var mech []string

	for _, a := range server {
		if a.Is4() {
			mech = append(mech, "ip4:"+a.String())
		} else {
			mech = append(mech, "ip6:"+a.String())
		}
	}

	c.Want = "v=spf1 " + strings.Join(append(append([]string{}, mech...), "~all"), " ")

	found, err := lookup(ctx, domain)
	if err != nil {
		c.Status = DNSUnknown

		return c
	}

	var recs []string

	for _, f := range found {
		if f == "v=spf1" || strings.HasPrefix(strings.ToLower(f), "v=spf1 ") {
			recs = append(recs, f)
		}
	}

	switch len(recs) {
	case 0:
		c.Status = DNSMissing

		return c
	case 1:
	default:
		// Two SPF records are a permanent error for receivers.
		c.Status, c.Found = DNSWrong, recs

		return c
	}

	rec := recs[0]
	c.Found = recs

	terms := strings.Fields(rec)[1:]
	covered, other, hardFail := map[netip.Addr]bool{}, false, false

	for _, t := range terms {
		lt := strings.ToLower(t)
		q := strings.TrimLeft(lt, "+")

		switch {
		case strings.HasPrefix(q, "ip4:") || strings.HasPrefix(q, "ip6:"):
			p, err := parsePrefix(q[4:])
			if err != nil {
				continue
			}

			for _, a := range server {
				if p.Contains(a) {
					covered[a] = true
				}
			}
		case lt == "-all":
			hardFail = true
		case strings.HasSuffix(lt, "all"), strings.HasPrefix(lt, "-"), strings.HasPrefix(lt, "~"), strings.HasPrefix(lt, "?"),
			strings.HasPrefix(lt, "exp="):
		default:
			// include:, a, mx, redirect=, exists: may cover the server.
			other = true
		}
	}

	missing := mech[:0:0]

	for i, a := range server {
		if !covered[a] {
			missing = append(missing, mech[i])
		}
	}

	// The record to publish: the existing one with the missing addresses
	// right after v=spf1.
	c.Want = strings.Join(append(append([]string{"v=spf1"}, missing...), terms...), " ")

	switch {
	case len(server) == 0:
		c.Status = DNSUnknown
	case len(missing) == 0:
		c.Status = DNSOK
	case other:
		c.Status = DNSUnknown
	default:
		c.Status = DNSWrong
		c.Blocking = hardFail
	}

	return c
}

func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		return netip.ParsePrefix(s)
	}

	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}

	return netip.PrefixFrom(a, a.BitLen()), nil
}
