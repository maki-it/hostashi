// SPDX-License-Identifier: AGPL-3.0-or-later

package dnsq

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"golang.org/x/net/dns/dnsmessage"
)

// Errors of an authoritative lookup.
var (
	// ErrNoZone is a name whose zone has no name servers that answer for it.
	ErrNoZone = errors.New("dnsq: no name servers found for the zone")
	// ErrDisagree is a name the zone's name servers answer differently
	// for: one has addresses, another none or a CNAME elsewhere. A
	// secondary that has not taken the change yet answers so.
	ErrDisagree = errors.New("dnsq: the zone's name servers do not agree yet")
)

// maxNameServers bounds the name servers of a zone that are asked.
const maxNameServers = 4

// Authoritative returns the A and AAAA addresses of name as the name
// servers of its zone answer them, without a cache between (ADR-0031
// Addendum 1). c, a recursive resolver, finds the zone and its name
// servers. Every server that answers is asked and the addresses are those
// of all of them, so a server that still has the old address keeps it in
// the result; a server that cannot be reached cannot hand it out either
// and is left out. A CNAME to another zone is followed at that zone's
// servers. A name without any address is ErrNotFound.
func (c *Client) Authoritative(ctx context.Context, name string) (Result, error) {
	var out Result

	name = fqdn(name)

	for range maxCNAMEs + 1 {
		servers, err := c.zoneServers(ctx, name)
		if err != nil {
			return Result{}, err
		}

		r, alias, err := c.askAll(ctx, servers, name)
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

// askAll asks every server for the addresses of name and joins the
// answers. Answers that differ in more than the addresses are
// ErrDisagree; when no server answers, the last error is returned.
func (c *Client) askAll(ctx context.Context, servers []netip.AddrPort, name string) (Result, string, error) {
	var (
		out      Result
		alias    string
		answered int
		found    int
		last     error
	)

	// The servers are asked at the same time: one that does not answer
	// must not use up the time of the others.
	type answer struct {
		r     Result
		alias string
		err   error
	}

	answers := make([]answer, len(servers))

	var wg sync.WaitGroup

	for i, s := range servers {
		wg.Go(func() {
			one := &Client{Servers: []netip.AddrPort{s}, Dial: c.Dial, noRecursion: true}
			answers[i].r, answers[i].alias, answers[i].err = one.addresses(ctx, name)
		})
	}

	wg.Wait()

	for _, a := range answers {
		if a.err != nil && !errors.Is(a.err, ErrNotFound) {
			last = a.err

			continue
		}

		if answered > 0 && a.alias != alias {
			return Result{}, "", ErrDisagree
		}

		answered++
		alias = a.alias
		out.TTL = max(out.TTL, a.r.TTL)

		if a.err == nil {
			found++

			out.Addrs = append(out.Addrs, a.r.Addrs...)
		}
	}

	switch {
	case answered == 0 && last != nil:
		return Result{}, "", last
	case answered == 0:
		return Result{}, "", ErrNoServer
	case found == 0:
		return out, alias, ErrNotFound
	case found < answered:
		return Result{}, "", ErrDisagree
	}

	slices.SortFunc(out.Addrs, netip.Addr.Compare)
	out.Addrs = slices.Compact(out.Addrs)

	return out, "", nil
}

// zoneServers finds the zone of name, the closest enclosing name that has
// NS records, and the addresses of its name servers.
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
