// SPDX-License-Identifier: AGPL-3.0-or-later

import { describe, expect, it } from "vitest";
import { looksLikeImage, sniffImage } from "./image";

const bytes = (...parts: (string | number[])[]) =>
  new Uint8Array(parts.flatMap((p) => (typeof p === "string" ? [...p].map((c) => c.charCodeAt(0)) : p)));

const pad = (b: Uint8Array, n = 32) => {
  const out = new Uint8Array(Math.max(n, b.length));
  out.set(b);
  return out;
};

describe("sniffImage", () => {
  it.each([
    ["png", pad(bytes([0x89], "PNG", [0x0d, 0x0a, 0x1a, 0x0a])), "image/png"],
    ["jpeg", pad(bytes([0xff, 0xd8, 0xff, 0xe0])), "image/jpeg"],
    ["gif87", pad(bytes("GIF87a")), "image/gif"],
    ["gif89", pad(bytes("GIF89a")), "image/gif"],
    ["webp", pad(bytes("RIFF", [1, 2, 3, 4], "WEBPVP8 ")), "image/webp"],
    ["avif", pad(bytes([0, 0, 0, 0x1c], "ftypavif")), "image/avif"],
    ["bmp", pad(bytes("BM")), "image/bmp"],
    ["ico", pad(bytes([0, 0, 1, 0, 1, 0])), "image/x-icon"],
    ["svg", bytes('<svg xmlns="http://www.w3.org/2000/svg"/>'), "image/svg+xml"],
    ["svg with prolog", bytes([0xef, 0xbb, 0xbf], '<?xml version="1.0"?>\n<!-- logo -->\n<!DOCTYPE svg>\n<svg>'), "image/svg+xml"],
  ])("knows %s", (_, b, want) => {
    expect(sniffImage(b)).toBe(want);
  });

  it.each([
    ["empty", new Uint8Array()],
    ["html", bytes("<html><svg></svg></html>")],
    ["php", bytes("<?php echo '<svg>';")],
    ["svg later in text", bytes("hello\n<svg>")],
    ["svgfoo element", bytes("<svgfoo>")],
    ["short bmp", bytes("BM")],
    ["zip", pad(bytes("PK", [3, 4]))],
    ["riff wave", pad(bytes("RIFF", [1, 2, 3, 4], "WAVEfmt "))],
    ["mp4", pad(bytes([0, 0, 0, 0x18], "ftypisom"))],
  ])("refuses %s", (_, b) => {
    expect(sniffImage(b)).toBe("");
  });
});

describe("looksLikeImage", () => {
  it.each(["a.png", "B.JPG", "x.jpeg", "y.svg", "z.webp", "favicon.ico", "p.avif", "g.gif"])("%s", (n) => {
    expect(looksLikeImage(n)).toBe(true);
  });
  it.each(["index.php", "png", "a.png.txt", "style.css", "svg"])("not %s", (n) => {
    expect(looksLikeImage(n)).toBe(false);
  });
});
