// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { dnsDomains } from "./sitemail";

describe("dnsDomains", () => {
  it("leaves out www. names when the bare domain is there", () => {
    expect(
      dnsDomains([
        "shop.example",
        "www.shop.example",
        "www.only.example",
        "other.example",
      ]),
    ).toEqual(["shop.example", "www.only.example", "other.example"]);
  });
});
