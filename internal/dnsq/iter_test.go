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

	"golang.org/x/net/dns/dnsmessage"
)

// zoneServer is a fake authoritative server for one zone: it answers the
// records it has and refers names below a delegated child to its servers.
type zoneServer struct {
	records  []rr
	children map[string]map[string]string // child zone → NS host → address (glue, may be "")
}

func (z *zoneServer) answer(q dnsmessage.Message) dnsmessage.Message {
	resp := dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID, Response: true}, Questions: q.Questions}
	qu := q.Questions[0]
	name := strings.ToLower(qu.Name.String())

	for child, hosts := range z.children {
		if name != child && !strings.HasSuffix(name, "."+child) {
			continue
		}

		for h, addr := range hosts {
			resp.Authorities = append(resp.Authorities, dnsmessage.Resource{
				Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(child), Type: dnsmessage.TypeNS, Class: dnsmessage.ClassINET},
				Body:   &dnsmessage.NSResource{NS: dnsmessage.MustNewName(h)},
			})

			if addr != "" {
				resp.Additionals = append(resp.Additionals, dnsmessage.Resource{
					Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(h), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
					Body:   &dnsmessage.AResource{A: netip.MustParseAddr(addr).As4()},
				})
			}
		}

		return resp
	}

	f := &fake{records: z.records}
	a := f.answer(dnsmessage.Message{Header: dnsmessage.Header{ID: q.ID}, Questions: q.Questions})
	resp.Answers, resp.RCode = a.Answers, a.RCode

	return resp
}

// serveZone runs z on a local UDP port.
func serveZone(t *testing.T, z *zoneServer) string {
	t.Helper()

	pc, err := (&net.ListenConfig{}).ListenPacket(t.Context(), "udp", "127.0.0.1:0")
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

			a := z.answer(q)
			if b, err := a.Pack(); err == nil {
				_, _ = pc.WriteTo(b, from)
			}
		}
	}()

	return pc.LocalAddr().String()
}

func TestIterative(t *testing.T) {
	// The public view: root → de. → maki.example.de. (no glue for its
	// server, which lives in another zone) → the host's public addresses.
	root := &zoneServer{children: map[string]map[string]string{
		"de.":      {"ns.de.": "192.0.2.2"},
		"example.": {"ns.example.": "192.0.2.4"},
	}}
	de := &zoneServer{children: map[string]map[string]string{
		"maki.example.de.": {"ns1.dns.example.": ""},
	}}
	ex := &zoneServer{records: []rr{{"ns1.dns.example.", dnsmessage.TypeA, "192.0.2.3", 300}}}
	maki := &zoneServer{records: []rr{
		{"web.prod.maki.example.de.", dnsmessage.TypeA, "203.0.113.5", 300},
		{"web.prod.maki.example.de.", dnsmessage.TypeAAAA, "2001:db8::5", 300},
		{"www.maki.example.de.", dnsmessage.TypeCNAME, "web.prod.maki.example.de.", 300},
	}}

	addrs := map[string]string{
		"192.0.2.1:53": serveZone(t, root),
		"192.0.2.2:53": serveZone(t, de),
		"192.0.2.3:53": serveZone(t, maki),
		"192.0.2.4:53": serveZone(t, ex),
	}

	var asked []string

	c := &Client{
		Servers: []netip.AddrPort{netip.MustParseAddrPort("192.0.2.1:53")},
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			asked = append(asked, addr)

			return (&net.Dialer{}).DialContext(ctx, network, addrs[addr])
		},
	}

	r, err := c.Iterative(t.Context(), "web.prod.maki.example.de")
	if err != nil || !slices.Equal(r.Addrs, []netip.Addr{netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("2001:db8::5")}) {
		t.Fatalf("iterative: %+v %v (asked %v)", r, err, asked)
	}

	if r, err := c.Iterative(t.Context(), "www.maki.example.de"); err != nil || len(r.Addrs) != 2 {
		t.Fatalf("cname: %+v %v", r, err)
	}

	if _, err := c.Iterative(t.Context(), "nope.maki.example.de"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
