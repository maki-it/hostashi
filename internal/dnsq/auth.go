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

// ErrNoZone is a name whose zone has no name servers that answer for it.
var ErrNoZone = errors.New("dnsq: no name servers found for the zone")

// maxNameServers bounds the name servers of a zone that are asked.
const maxNameServers = 4

// Authoritative returns the A and AAAA addresses of name as the name
// servers of its zone answer them, without a cache between (ADR-0031
// Addendum 1). c, a recursive resolver, finds the zone and its name
// servers. A CNAME to another zone is followed at that zone's servers. A
// name without any address is ErrNotFound.
func (c *Client) Authoritative(ctx context.Context, name string) (Result, error) {
	var out Result

	name = fqdn(name)

	for range maxCNAMEs + 1 {
		servers, err := c.zoneServers(ctx, name)
		if err != nil {
			return Result{}, err
		}

		auth := &Client{Servers: servers, Dial: c.Dial, noRecursion: true}

		r, alias, err := auth.addresses(ctx, name)
		out.TTL = max(out.TTL, r.TTL)

		switch {
		case err == nil:
			out.Addrs = r.Addrs

			return out, nil
		case errors.Is(err, ErrNotFound) && alias != "":
			name = alias
		default:
			return Result{}, err
		}
	}

	return Result{}, ErrNotFound
}

// zoneServers finds the zone of name, the closest enclosing name that has
// NS records, and the addresses of its name servers, IPv4 first.
func (c *Client) zoneServers(ctx context.Context, name string) ([]netip.AddrPort, error) {
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")

	// A top-level domain is never a site's zone; its servers do not
	// answer for the names below it.
	for i := range len(labels) - 1 {
		zone := strings.Join(labels[i:], ".") + "."

		hosts, err := c.nameServers(ctx, zone)
		if errors.Is(err, ErrNotFound) {
			continue
		}

		if err != nil {
			return nil, err
		}

		var out []netip.AddrPort

		for _, h := range hosts[:min(len(hosts), maxNameServers)] {
			r, err := c.Lookup(ctx, h)
			if err != nil {
				continue
			}

			for _, a := range r.Addrs {
				out = append(out, netip.AddrPortFrom(a, 53))
			}
		}

		if len(out) == 0 {
			return nil, fmt.Errorf("%w: no address for the name servers of %s", ErrNoZone, zone)
		}

		slices.SortStableFunc(out, func(a, b netip.AddrPort) int {
			switch {
			case a.Addr().Is4() == b.Addr().Is4():
				return 0
			case a.Addr().Is4():
				return -1
			default:
				return 1
			}
		})

		return out, nil
	}

	return nil, fmt.Errorf("%w: %s", ErrNoZone, name)
}

// nameServers returns the NS records of zone, ErrNotFound if it has none.
func (c *Client) nameServers(ctx context.Context, zone string) ([]string, error) {
	n, err := dnsmessage.NewName(zone)
	if err != nil {
		return nil, fmt.Errorf("dnsq: %w", err)
	}

	m, err := c.query(ctx, n, dnsmessage.TypeNS)
	if err != nil {
		return nil, err
	}

	var out []string

	for _, a := range m.Answers {
		ns, ok := a.Body.(*dnsmessage.NSResource)
		if ok && strings.EqualFold(a.Header.Name.String(), zone) {
			out = append(out, ns.NS.String())
		}
	}

	if len(out) == 0 {
		return nil, ErrNotFound
	}

	slices.Sort(out)

	return slices.Compact(out), nil
}
