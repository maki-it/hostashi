// SPDX-License-Identifier: AGPL-3.0-or-later

package dnsq

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// rr is one record of a fake server: an address, a CNAME or an NS.
type rr struct {
	name  string
	typ   dnsmessage.Type
	value string
	ttl   uint32
}

// fake answers from its records only, like an authoritative server: no
// recursion, a CNAME to a name it has no records for ends the answer.
// recursive marks a resolver, which refuses nothing; an authoritative one
// refuses a query that asks for recursion, so the test sees the flag.
type fake struct {
	records   []rr
	recursive bool
}

func (f *fake) answer(q dnsmessage.Message) dnsmessage.Message {
	resp := dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID, Response: true, Authoritative: !f.recursive}, Questions: q.Questions}

	if !f.recursive && q.RecursionDesired {
		resp.RCode = dnsmessage.RCodeRefused

		return resp
	}

	qu := q.Questions[0]
	name, found := strings.ToLower(qu.Name.String()), false

	for range 10 {
		next := ""

		for _, r := range f.records {
			if r.name != name {
				continue
			}

			found = true
			h := dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(r.name), Type: r.typ, Class: dnsmessage.ClassINET, TTL: r.ttl}

			switch {
			case r.typ == dnsmessage.TypeCNAME:
				resp.Answers = append(resp.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.CNAMEResource{CNAME: dnsmessage.MustNewName(r.value)}})
				next = r.value
			case r.typ != qu.Type:
			case r.typ == dnsmessage.TypeNS:
				resp.Answers = append(resp.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.NSResource{NS: dnsmessage.MustNewName(r.value)}})
			case r.typ == dnsmessage.TypeA:
				resp.Answers = append(resp.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AResource{A: netip.MustParseAddr(r.value).As4()}})
			case r.typ == dnsmessage.TypeAAAA:
				resp.Answers = append(resp.Answers, dnsmessage.Resource{Header: h, Body: &dnsmessage.AAAAResource{AAAA: netip.MustParseAddr(r.value).As16()}})
			}
		}

		if next == "" {
			break
		}

		name = next
	}

	if !found {
		resp.RCode = dnsmessage.RCodeNameError
	}

	return resp
}

// serveFake runs f on a local UDP port.
func serveFake(t *testing.T, f *fake) string {
	t.Helper()

	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = pc.Close() })

	go func() {
		buf := make([]byte, 4096)

		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}

			var q dnsmessage.Message
			if q.Unpack(buf[:n]) != nil {
				continue
			}

			a := f.answer(q)
			if b, err := a.Pack(); err == nil {
				_, _ = pc.WriteTo(b, from)
			}
		}
	}()

	return pc.LocalAddr().String()
}

func TestAuthoritative(t *testing.T) {
	t.Parallel()

	const (
		ns1 = "192.0.2.53" // name server of example.com
		ns2 = "192.0.2.54" // name server of example.org
	)

	// The resolver still has the old address of www in its cache.
	resolver := &fake{recursive: true, records: []rr{
		{"www.example.com.", dnsmessage.TypeA, "198.51.100.1", 3000},
		{"example.com.", dnsmessage.TypeNS, "ns1.example.net.", 86400},
		{"example.org.", dnsmessage.TypeNS, "ns.example.org.", 86400},
		{"ns1.example.net.", dnsmessage.TypeA, ns1, 86400},
		{"ns.example.org.", dnsmessage.TypeA, ns2, 86400},
		{"ns.example.org.", dnsmessage.TypeAAAA, "2001:db8::54", 86400},
	}}
	zoneCom := &fake{records: []rr{
		{"example.com.", dnsmessage.TypeA, "203.0.113.7", 300},
		{"www.example.com.", dnsmessage.TypeA, "203.0.113.7", 300},
		{"www.example.com.", dnsmessage.TypeAAAA, "2001:db8::7", 600},
		{"shop.example.com.", dnsmessage.TypeCNAME, "www.example.com.", 900},
		{"cdn.example.com.", dnsmessage.TypeCNAME, "edge.example.org.", 1200},
	}}
	zoneOrg := &fake{records: []rr{{"edge.example.org.", dnsmessage.TypeA, "203.0.113.9", 60}}}

	addr := map[string]string{
		"127.0.0.53:53": serveFake(t, resolver),
		ns1 + ":53":     serveFake(t, zoneCom),
		ns2 + ":53":     serveFake(t, zoneOrg),
	}

	var asked []string

	dial := func(ctx context.Context, network, a string) (net.Conn, error) {
		asked = append(asked, a)

		to, ok := addr[a]
		if !ok {
			return nil, errors.New("unreachable")
		}

		var d net.Dialer

		return d.DialContext(ctx, network, to)
	}
	c := &Client{Servers: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.53:53")}, Dial: dial}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	// The zone's answer wins over the cached one.
	r, err := c.Authoritative(ctx, "www.example.com")
	if err != nil || !slices.Equal(r.Addrs, addrs("203.0.113.7", "2001:db8::7")) || r.TTL != 10*time.Minute {
		t.Fatalf("www: %+v %v", r, err)
	}

	if old, err := c.Lookup(ctx, "www.example.com"); err != nil || !slices.Equal(old.Addrs, addrs("198.51.100.1")) {
		t.Fatalf("the resolver should still answer from its cache: %+v %v", old, err)
	}

	r, err = c.Authoritative(ctx, "example.com.")
	if err != nil || !slices.Equal(r.Addrs, addrs("203.0.113.7")) {
		t.Fatalf("apex: %+v %v", r, err)
	}

	// A CNAME inside the zone is resolved in the same answer.
	r, err = c.Authoritative(ctx, "shop.example.com")
	if err != nil || !slices.Equal(r.Addrs, addrs("203.0.113.7", "2001:db8::7")) || r.TTL != 15*time.Minute {
		t.Fatalf("shop: %+v %v", r, err)
	}

	// A CNAME to another zone is followed at that zone's servers, IPv4
	// first; the CNAME's TTL counts.
	asked = nil

	r, err = c.Authoritative(ctx, "cdn.example.com")
	if err != nil || !slices.Equal(r.Addrs, addrs("203.0.113.9")) || r.TTL != 20*time.Minute {
		t.Fatalf("cdn: %+v %v", r, err)
	}

	if slices.Contains(asked, "[2001:db8::54]:53") {
		t.Errorf("asked the IPv6 server although the IPv4 one answered: %v", asked)
	}

	if _, err := c.Authoritative(ctx, "nothing.example.com"); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown name: %v", err)
	}

	// No zone above the name: example.net has no NS records here.
	if _, err := c.Authoritative(ctx, "a.example.net"); !errors.Is(err, ErrNoZone) {
		t.Errorf("no zone: %v", err)
	}
}

func TestAuthoritativeServersUnreachable(t *testing.T) {
	t.Parallel()

	resolver := &fake{recursive: true, records: []rr{
		{"example.com.", dnsmessage.TypeNS, "ns1.example.net.", 86400},
		{"ns1.example.net.", dnsmessage.TypeA, "192.0.2.53", 86400},
	}}
	to := serveFake(t, resolver)
	dial := func(ctx context.Context, network, a string) (net.Conn, error) {
		if a != "127.0.0.53:53" {
			return nil, errors.New("unreachable")
		}

		var d net.Dialer

		return d.DialContext(ctx, network, to)
	}
	c := &Client{Servers: []netip.AddrPort{netip.MustParseAddrPort("127.0.0.53:53")}, Dial: dial}

	_, err := c.Authoritative(t.Context(), "www.example.com")
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("unreachable servers: %v", err)
	}
}
