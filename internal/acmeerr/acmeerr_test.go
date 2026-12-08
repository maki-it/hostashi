// SPDX-License-Identifier: AGPL-3.0-or-later

package acmeerr

import "testing"

// Real lego v5 messages (domains and addresses changed); the same cases
// as web/src/certProblem.test.ts.
func TestExplain(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, raw string
		want      Problem
	}{
		{
			"another server",
			"acme: resolver: one or more domains had a problem: [example.de: invalid authorization: acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: 95.130.253.13: Invalid response from http://lewcl3.other-host.de/letsencrypt/well-known/acme-challenge/Q5ik_wi7GH: 404]",
			Problem{Kind: Elsewhere, Domain: "example.de", IP: "95.130.253.13", Host: "lewcl3.other-host.de", Status: "404"},
		},
		{
			"404 from the domain itself",
			"acme: resolver: one or more domains had a problem: [www.example.de: invalid authorization: acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: 2a01:4f8:1c1c::1: Invalid response from http://example.de/.well-known/acme-challenge/abc: 404]",
			Problem{Kind: NotFound, Domain: "www.example.de", IP: "2a01:4f8:1c1c::1", Status: "404"},
		},
		{
			"no DNS record",
			"acme: resolver: one or more domains had a problem: [new.example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for new.example.de - check that a DNS record exists for this domain]",
			Problem{Kind: DNS, Domain: "new.example.de"},
		},
		{
			"connection timeout",
			"acme: resolver: one or more domains had a problem: [example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:connection :: 203.0.113.7: Fetching http://example.de/.well-known/acme-challenge/x: Timeout during connect (likely firewall problem)]",
			Problem{Kind: Connection, Domain: "example.de", IP: "203.0.113.7"},
		},
		{
			"several names",
			"acme: resolver: one or more domains had a problem: [a.example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for a.example.de] [b.example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for b.example.de]",
			Problem{Kind: DNS, Domain: "a.example.de", More: 1},
		},
		{
			"rate limit",
			"acme: error: 429 :: POST :: https://acme-v02.api.letsencrypt.org/acme/new-order :: urn:ietf:params:acme:error:rateLimited :: too many certificates (5) already issued",
			Problem{Kind: RateLimited},
		},
		{"CAA", "[example.de: acme: error: 403 :: urn:ietf:params:acme:error:caa :: CAA record for example.de prevents issuance]", Problem{Kind: CAA, Domain: "example.de"}},
		{"refused name", "acme: error: 400 :: POST :: https://x/new-order :: urn:ietf:params:acme:error:rejectedIdentifier :: Invalid identifiers requested", Problem{Kind: Rejected}},
		{
			"DNS-01 propagation",
			"acme: resolver: one or more domains had a problem: [*.example.de: propagation: time limit exceeded: last error: NS ns1.example.net. did not return the expected TXT record]",
			Problem{Kind: TXT, Domain: "*.example.de"},
		},
		{
			"DNS-01 wrong record",
			`[example.de: invalid authorization: acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: Incorrect TXT record "abc" found at _acme-challenge.example.de]`,
			Problem{Kind: TXT, Domain: "example.de"},
		},
		{
			"Let's Encrypt out of reach",
			`acme: get directory at 'https://acme-v02.api.letsencrypt.org/directory': Get "https://acme-v02.api.letsencrypt.org/directory": dial tcp: i/o timeout`,
			Problem{Kind: Unreachable},
		},
		{"other", "agent: write certificate: no space left on device", Problem{Kind: Other}},
		{"empty", "", Problem{Kind: Other}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			if got := Explain(c.raw); got != c.want {
				t.Errorf("Explain = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestShort(t *testing.T) {
	t.Parallel()

	cases := []struct {
		p      Problem
		en, de string
	}{
		{Problem{Kind: Elsewhere, IP: "198.51.100.13"}, "the domain points to another server (198.51.100.13)", "die Domain zeigt auf einen anderen Server (198.51.100.13)"},
		{Problem{Kind: NotFound, IP: "198.51.100.13", Status: "404"}, "check file not found (404, 198.51.100.13)", "Prüfdatei nicht gefunden (404, 198.51.100.13)"},
		{Problem{Kind: Connection}, "no connection on port 80", "keine Verbindung auf Port 80"},
		{Problem{Kind: DNS, IP: "198.51.100.13"}, "no DNS record", "kein DNS-Eintrag"},
		{Problem{Kind: "unknown"}, "no certificate was issued", "es wurde kein Zertifikat ausgestellt"},
	}
	for _, c := range cases {
		if got := c.p.Short(false); got != c.en {
			t.Errorf("Short(%+v, en) = %q, want %q", c.p, got, c.en)
		}

		if got := c.p.Short(true); got != c.de {
			t.Errorf("Short(%+v, de) = %q, want %q", c.p, got, c.de)
		}
	}
}
