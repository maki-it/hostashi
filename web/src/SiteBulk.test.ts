// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { allowed, skipReason } from "./SiteBulk";
import type { Site } from "./sites";

const site: Site = {
  name: "blog",
  pool: "default",
  state: "active",
  php: "8.4",
  phpPrograms: false,
  phpMode: "",
  disabled: false,
  disabledPage: "",
  maintenance: { enabled: false, page: "", allowIps: [] },
  domains: ["blog.example.com"],
  tls: { enabled: true, active: true, hsts: false, domains: [], notAfter: null },
  createdAt: "",
  updatedAt: "",
};

describe("skipReason", () => {
  it("leaves out sites an action does not fit", () => {
    expect(skipReason("pagecache", site)).toBeUndefined();
    expect(skipReason("pagecache", { ...site, php: "" })).toBe("the site has no PHP");
    expect(skipReason("php", site, "8.4")).toBe("already uses PHP 8.4");
    expect(skipReason("php", site, "8.2")).toBeUndefined();
    expect(skipReason("backup", { ...site, account: false })).toBe("the site has no files");
    expect(skipReason("backup", { ...site, state: "creating" })).toBe("the site is not ready");
    expect(skipReason("maintenanceOn", { ...site, maintenance: { ...site.maintenance, enabled: true } })).toBe("maintenance is on already");
    expect(skipReason("maintenanceOff", site)).toBe("maintenance is off already");
    expect(skipReason("renew", { ...site, tls: { ...site.tls, enabled: false } })).toBe("HTTPS is off");
    expect(skipReason("disable", { ...site, disabled: true })).toBe("disabled already");
    expect(skipReason("enable", site)).toBe("enabled already");
  });
});

describe("allowed", () => {
  it("follows the roles the server checks", () => {
    expect(allowed("backup", "user")).toBe(true);
    expect(allowed("disable", "user")).toBe(false);
    expect(allowed("disable", "agency")).toBe(true);
    expect(allowed("renew", "user")).toBe(false);
    expect(allowed("preset", "agency")).toBe(false);
    expect(allowed("preset", "manager")).toBe(true);
  });
});
