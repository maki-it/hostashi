// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { decodePunycode, suggestSiteName, suggestTitle } from "./siteSuggest";

describe("decodePunycode", () => {
  it("decodes labels from RFC 3492 and common IDNs", () => {
    expect(decodePunycode("mller-kva")).toBe("müller");
    expect(decodePunycode("bcher-kva")).toBe("bücher");
    expect(decodePunycode("strae-oqa")).toBe("straße");
    expect(decodePunycode("ihqwcrb4cv8a8dqg056pqjye")).toBe("他们为什么不说中文");
  });

  it("returns an empty string for broken input", () => {
    expect(decodePunycode("mller-")).toBe("mller");
    expect(decodePunycode("mller-k!a")).toBe("");
    expect(decodePunycode("ä-kva")).toBe("");
    expect(decodePunycode("mller-99999999999")).toBe("");
  });
});

describe("suggestSiteName", () => {
  it.each([
    ["example.com", "example"],
    ["www.example.com", "example"],
    ["Example.COM\nwww.example.com", "example"],
    ["shop.example.com", "shop-example"],
    ["www.shop.example.com", "shop-example"],
    ["*.example.com", "example"],
    ["example.co.uk", "example"],
    ["shop.example.com.au", "shop-example"],
    ["maj-immobilien.de", "maj-immobilien"],
    ["my_site.example.org", "my-site-example"],
    ["xn--mller-kva.de", "mueller"],
    ["xn--strae-oqa.at", "strasse"],
    ["xn--caf-dma.fr", "cafe"],
    ["1und1.de", "site-1und1"],
    ["123.example.com", "site-123-example"],
    ["x.de", "x-de"],
    ["nginx.org", "nginx-org"],
    ["root.example", "root-example"],
    ["systemd-foo.de", "site-systemd-foo"],
    ["www.com", "www"],
  ])("%s → %s", (domains, want) => {
    expect(suggestSiteName(domains)).toBe(want);
  });

  it("keeps a long name within 32 characters", () => {
    const v = suggestSiteName("a-really-long-customer-name-for-testing-purposes.example.com");
    expect(v).toBe("a-really-long-customer-name-for");
    expect(v.length).toBeLessThanOrEqual(32);
    expect(suggestSiteName("abcdefghijklmnopqrstuvwxyz0123456-x.de")).toBe("abcdefghijklmnopqrstuvwxyz012345");
  });

  it("avoids names already taken", () => {
    expect(suggestSiteName("example.com", ["example"])).toBe("example-com");
    expect(suggestSiteName("example.com", ["example", "example-com"])).toBe("example-2");
    expect(suggestSiteName("example.com", ["example", "example-com", "example-2"])).toBe("example-3");
    const long = "abcdefghijklmnopqrstuvwxyz012345";
    expect(suggestSiteName(long + ".de", [long, long + "-de"])).toBe("abcdefghijklmnopqrstuvwxyz0123-2");
  });

  it("suggests nothing without a usable domain", () => {
    expect(suggestSiteName("")).toBe("");
    expect(suggestSiteName("  \n ,")).toBe("");
    expect(suggestSiteName("*.")).toBe("");
    expect(suggestSiteName("---.de")).toBe("de");
  });
});

describe("suggestTitle", () => {
  it.each([
    ["example.com", "example.com"],
    ["www.example.com\nexample.com", "example.com"],
    ["Shop.Example.com", "shop.example.com"],
    ["*.example.com", "example.com"],
    ["xn--mller-kva.de", "müller.de"],
    ["xn--broken!.de", "xn--broken!.de"],
    ["", ""],
  ])("%s → %s", (domains, want) => {
    expect(suggestTitle(domains)).toBe(want);
  });

  it("stays within 64 characters", () => {
    expect(suggestTitle("a".repeat(63) + ".example.com")).toHaveLength(64);
  });
});
