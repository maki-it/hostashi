// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { certProblem } from "./certProblem";

// Real lego v5 messages (the domains and addresses changed).
const elsewhere =
  "acme: resolver: one or more domains had a problem: [example.de: invalid authorization: acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: 95.130.253.13: Invalid response from http://lewcl3.other-host.de/letsencrypt/well-known/acme-challenge/Q5ik_wi7GH: 404]";

describe("certProblem", () => {
  it("names a domain that answers from another server", () => {
    expect(certProblem(elsewhere)).toEqual({ kind: "elsewhere", domain: "example.de", ip: "95.130.253.13", host: "lewcl3.other-host.de", status: "404", more: 0 });
  });

  it("calls a 404 from the domain itself a missing check file", () => {
    const p = certProblem(
      "acme: resolver: one or more domains had a problem: [www.example.de: invalid authorization: acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: 2a01:4f8:1c1c::1: Invalid response from http://example.de/.well-known/acme-challenge/abc: 404]",
    );
    expect(p).toMatchObject({ kind: "notFound", domain: "www.example.de", ip: "2a01:4f8:1c1c::1", host: "", status: "404" });
  });

  it("reads a missing DNS record", () => {
    const p = certProblem(
      "acme: resolver: one or more domains had a problem: [new.example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for new.example.de - check that a DNS record exists for this domain]",
    );
    expect(p).toMatchObject({ kind: "dns", domain: "new.example.de", ip: "" });
  });

  it("reads a connection timeout", () => {
    const p = certProblem(
      "acme: resolver: one or more domains had a problem: [example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:connection :: 203.0.113.7: Fetching http://example.de/.well-known/acme-challenge/x: Timeout during connect (likely firewall problem)]",
    );
    expect(p).toMatchObject({ kind: "connection", domain: "example.de", ip: "203.0.113.7" });
  });

  it("counts the other names of the same attempt", () => {
    const p = certProblem(
      "acme: resolver: one or more domains had a problem: [a.example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for a.example.de] [b.example.de: invalid authorization: acme: error: 400 :: urn:ietf:params:acme:error:dns :: DNS problem: NXDOMAIN looking up A for b.example.de]",
    );
    expect(p).toMatchObject({ kind: "dns", domain: "a.example.de", more: 1 });
  });

  it("reads rate limits, CAA and refused names", () => {
    expect(
      certProblem("acme: error: 429 :: POST :: https://acme-v02.api.letsencrypt.org/acme/new-order :: urn:ietf:params:acme:error:rateLimited :: too many certificates (5) already issued").kind,
    ).toBe("rateLimited");
    expect(certProblem("[example.de: acme: error: 403 :: urn:ietf:params:acme:error:caa :: CAA record for example.de prevents issuance]").kind).toBe("caa");
    expect(certProblem("acme: error: 400 :: POST :: https://x/new-order :: urn:ietf:params:acme:error:rejectedIdentifier :: Invalid identifiers requested").kind).toBe("rejected");
  });

  it("reads DNS-01 failures", () => {
    expect(certProblem("acme: resolver: one or more domains had a problem: [*.example.de: propagation: time limit exceeded: last error: NS ns1.example.net. did not return the expected TXT record]").kind).toBe("txt");
    expect(
      certProblem("[example.de: invalid authorization: acme: error: 403 :: urn:ietf:params:acme:error:unauthorized :: Incorrect TXT record \"abc\" found at _acme-challenge.example.de]").kind,
    ).toBe("txt");
  });

  it("knows when Let's Encrypt itself was out of reach", () => {
    expect(certProblem('acme: get directory at \'https://acme-v02.api.letsencrypt.org/directory\': Get "https://acme-v02.api.letsencrypt.org/directory": dial tcp: i/o timeout').kind).toBe("unreachable");
  });

  it("leaves anything else as other", () => {
    expect(certProblem("agent: write certificate: no space left on device")).toEqual({ kind: "other", domain: "", ip: "", host: "", status: "", more: 0 });
    expect(certProblem("").kind).toBe("other");
  });
});
