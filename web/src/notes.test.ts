// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { noteKinds, noteParts } from "./notes";

describe("noteParts", () => {
  it("links http(s) addresses and email addresses only", () => {
    expect(noteParts("Contact jane@example.com, see https://example.com/a?b=1.")).toEqual([
      { text: "Contact " },
      { text: "jane@example.com", href: "mailto:jane@example.com" },
      { text: ", see " },
      { text: "https://example.com/a?b=1", href: "https://example.com/a?b=1" },
      { text: "." },
    ]);
  });

  it("leaves other schemes as text", () => {
    for (const s of ["javascript:alert(1)", "ftp://example.com", "data:text/html,x", "<script>x</script>"]) {
      expect(noteParts(s)).toEqual([{ text: s }]);
    }
  });

  it("keeps line breaks and a link in parentheses", () => {
    expect(noteParts("a\n(https://example.com/x)\nb")).toEqual([
      { text: "a\n(" },
      { text: "https://example.com/x", href: "https://example.com/x" },
      { text: ")\nb" },
    ]);
    expect(noteParts("https://en.wikipedia.org/wiki/Foo_(bar)")[0]?.href).toBe("https://en.wikipedia.org/wiki/Foo_(bar)");
  });

  it("gives nothing for an empty note", () => {
    expect(noteParts("")).toEqual([]);
  });
});

describe("noteKinds", () => {
  it("follows the roles of ADR-0099", () => {
    expect(noteKinds("admin")).toEqual(["internal", "agency"]);
    expect(noteKinds("manager")).toEqual(["internal", "agency"]);
    expect(noteKinds("agency")).toEqual(["agency"]);
    expect(noteKinds("user")).toEqual([]);
  });
});
