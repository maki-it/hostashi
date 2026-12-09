// SPDX-License-Identifier: AGPL-3.0-or-later

package sitemail

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func TestCheckDNS(t *testing.T) {
	server := []netip.Addr{netip.MustParseAddr("203.0.113.5"), netip.MustParseAddr("2001:db8::5")}
	dkim := []Record{
		{Name: "hostashi._domainkey.shop.example", Value: "v=DKIM1; k=rsa; p=AAAA"},
		{Name: "hostashi-ed._domainkey.shop.example", Value: "v=DKIM1; k=ed25519; p=BBBB"},
	}

	run := func(zone map[string][]string) map[string]DNSCheck {
		lookup := func(_ context.Context, name string) ([]string, error) {
			if name == "fail.shop.example" {
				return nil, errors.New("timeout")
			}

			return zone[name], nil
		}

		out := map[string]DNSCheck{}
		for _, c := range CheckDNS(t.Context(), lookup, "shop.example", dkim, server) {
			out[c.Name] = c
		}

		return out
	}

	// Nothing published.
	got := run(map[string][]string{})
	if got["shop.example"].Status != DNSMissing || got["shop.example"].Want != "v=spf1 ip4:203.0.113.5 ip6:2001:db8::5 ~all" ||
		got["_dmarc.shop.example"].Status != DNSMissing || got["hostashi._domainkey.shop.example"].Status != DNSMissing {
		t.Fatalf("empty zone: %+v", got)
	}

	// All fine: DKIM with spaces in p=, SPF covers the server through a
	// prefix, DMARC present.
	got = run(map[string][]string{
		"hostashi._domainkey.shop.example":    {"v=DKIM1; k=rsa; p=AA AA"},
		"hostashi-ed._domainkey.shop.example": {"v=DKIM1; k=ed25519; p=BBBB"},
		"shop.example":                        {"google-site-verification=x", "v=spf1 ip4:203.0.113.0/24 ip6:2001:db8::/32 -all"},
		"_dmarc.shop.example":                 {"v=DMARC1; p=reject"},
	})

	for name, c := range got {
		if c.Status != DNSOK || c.Blocking {
			t.Errorf("%s: %+v", name, c)
		}
	}

	// SPF -all without the server, DMARC reject, DKIM wrong: blocked.
	got = run(map[string][]string{
		"hostashi._domainkey.shop.example": {"v=DKIM1; k=rsa; p=OTHER"},
		"shop.example":                     {"v=spf1 ip4:198.51.100.1 -all"},
		"_dmarc.shop.example":              {"v=DMARC1; p=reject; rua=mailto:x@shop.example"},
	})

	spf := got["shop.example"]
	if spf.Status != DNSWrong || !spf.Blocking || spf.Want != "v=spf1 ip4:203.0.113.5 ip6:2001:db8::5 ip4:198.51.100.1 -all" {
		t.Fatalf("spf: %+v", spf)
	}

	if got["hostashi._domainkey.shop.example"].Status != DNSWrong || !got["_dmarc.shop.example"].Blocking {
		t.Fatalf("dkim/dmarc: %+v", got)
	}

	// include: may cover the server: Hostashi cannot tell.
	got = run(map[string][]string{"shop.example": {"v=spf1 include:_spf.example.net ~all"}})
	if got["shop.example"].Status != DNSUnknown {
		t.Fatalf("include: %+v", got["shop.example"])
	}

	// Two SPF records are an error.
	got = run(map[string][]string{"shop.example": {"v=spf1 -all", "v=spf1 ~all"}})
	if got["shop.example"].Status != DNSWrong {
		t.Fatalf("two records: %+v", got["shop.example"])
	}
}
