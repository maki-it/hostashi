// SPDX-License-Identifier: AGPL-3.0-or-later

package dnsq

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	"golang.org/x/net/dns/dnsmessage"
)

// RootServers are addresses of the DNS root servers (root-servers.org).
// Iterative starts at them.
var RootServers = []netip.AddrPort{
	netip.MustParseAddrPort("198.41.0.4:53"),            // a
	netip.MustParseAddrPort("170.247.170.2:53"),         // b
	netip.MustParseAddrPort("192.33.4.12:53"),           // c
	netip.MustParseAddrPort("199.7.91.13:53"),           // d
	netip.MustParseAddrPort("192.5.5.241:53"),           // f
	netip.MustParseAddrPort("193.0.14.129:53"),          // k
	netip.MustParseAddrPort("[2001:503:ba3e::2:30]:53"), // a
	netip.MustParseAddrPort("[2001:7fd::1]:53"),         // k
}

// maxReferrals bounds the delegations followed for one name.
const maxReferrals = 16

// maxDepth bounds the name server names resolved on the way, which
// resolve their own name servers in turn.
const maxDepth = 4

// Iterative returns the A and AAAA addresses of name as the public DNS
// answers them: it starts at c's servers (RootServers) and follows the
// delegations itself, without any resolver between. A server whose
// resolver answers for some zones from its own view (split DNS,
// /etc/hosts) still learns what the internet sees. A name without any
// address is ErrNotFound.
func (c *Client) Iterative(ctx context.Context, name string) (Result, error) {
	var out Result

	for _, t := range []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA} {
		r, err := c.iterate(ctx, fqdn(name), t, 0)
		if errors.Is(err, ErrNotFound) {
			continue
		}

		if err != nil {
			return Result{}, err
		}

		out.Addrs = append(out.Addrs, r.Addrs...)
		out.TTL = max(out.TTL, r.TTL)
	}

	if len(out.Addrs) == 0 {
		return out, ErrNotFound
	}

	slices.SortFunc(out.Addrs, netip.Addr.Compare)
	out.Addrs = slices.Compact(out.Addrs)

	return out, nil
}

// iterate resolves one type of name from c's servers down.
func (c *Client) iterate(ctx context.Context, name string, t dnsmessage.Type, depth int) (Result, error) {
	if depth > maxDepth {
		return Result{}, fmt.Errorf("dnsq: %s: name servers nested too deep", name)
	}

	servers := c.Servers

	for range maxReferrals {
		n, err := dnsmessage.NewName(name)
		if err != nil {
			return Result{}, fmt.Errorf("dnsq: %w", err)
		}

		one := &Client{Servers: servers, Dial: c.Dial, noRecursion: true}

		m, err := one.query(ctx, n, t)
		if err != nil {
			return Result{}, err
		}

		r, next := parse(m, n, t)
		if len(r.Addrs) > 0 {
			return r, nil
		}

		if next != "" {
			// A CNAME to a name the server has no records for: start
			// again at the root for it.
			name, servers = next, c.Servers

			continue
		}

		hosts, glue := referral(m, name)
		if len(hosts) == 0 {
			// The zone answered and has no such record.
			return Result{}, ErrNotFound
		}

		if servers, err = c.nameServerAddrs(ctx, hosts, glue, depth); err != nil {
			return Result{}, err
		}
	}

	return Result{}, fmt.Errorf("dnsq: %s: too many referrals", name)
}

// referral returns the name servers an answer delegates name to and the
// addresses it gives for them.
func referral(m *dnsmessage.Message, name string) ([]string, map[string][]netip.Addr) {
	var hosts []string

	for _, a := range m.Authorities {
		ns, ok := a.Body.(*dnsmessage.NSResource)
		owner := strings.ToLower(a.Header.Name.String())

		if ok && (owner == "." || owner == strings.ToLower(name) || strings.HasSuffix(strings.ToLower(name), "."+owner)) {
			hosts = append(hosts, strings.ToLower(ns.NS.String()))
		}
	}

	glue := map[string][]netip.Addr{}

	for _, a := range m.Additionals {
		h := strings.ToLower(a.Header.Name.String())

		switch b := a.Body.(type) {
		case *dnsmessage.AResource:
			glue[h] = append(glue[h], netip.AddrFrom4(b.A))
		case *dnsmessage.AAAAResource:
			glue[h] = append(glue[h], netip.AddrFrom16(b.AAAA))
		}
	}

	slices.Sort(hosts)

	return slices.Compact(hosts), glue
}

// nameServerAddrs returns the addresses of the name servers, IPv4 first,
// from the glue or, without glue, by resolving their names from the root.
func (c *Client) nameServerAddrs(ctx context.Context, hosts []string, glue map[string][]netip.Addr, depth int) ([]netip.AddrPort, error) {
	var v4, v6 []netip.AddrPort

	add := func(a netip.Addr) {
		if a.Unmap().Is4() {
			v4 = append(v4, netip.AddrPortFrom(a.Unmap(), 53))
		} else {
			v6 = append(v6, netip.AddrPortFrom(a, 53))
		}
	}

	for _, h := range hosts[:min(len(hosts), maxNameServers)] {
		for _, a := range glue[h] {
			add(a)
		}
	}

	if len(v4)+len(v6) == 0 {
		for _, h := range hosts[:min(len(hosts), maxNameServers)] {
			r, err := c.iterate(ctx, h, dnsmessage.TypeA, depth+1)
			if err != nil {
				continue
			}

			for _, a := range r.Addrs {
				add(a)
			}

			break
		}
	}

	if len(v4)+len(v6) == 0 {
		return nil, fmt.Errorf("%w: no address for %s", ErrNoZone, strings.Join(hosts, ", "))
	}

	return append(v4, v6...), nil
}
