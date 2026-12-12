// SPDX-License-Identifier: AGPL-3.0-or-later

// Image preview of the file manager (ADR-0040). The type comes from the
// file's first bytes, never from its name or a server header: a file named
// "logo.png" that holds HTML is not shown. The bytes are shown only through
// an <img> element from a blob: address, so an SVG cannot run scripts or
// load anything (browsers treat images as static documents), and the
// address is never opened as a page.

/** maxPreviewBytes is the largest file the preview loads into the browser. */
export const maxPreviewBytes = 20 << 20;

// Names that suggest an image. Only a hint for which dialog opens; the
// content decides what is shown.
const imageExt = /\.(png|apng|jpe?g|jfif|gif|webp|avif|bmp|ico|svgz?)$/i;

/** looksLikeImage tells from the name whether a file is probably an image. */
export const looksLikeImage = (name: string) => imageExt.test(name);

const startsWith = (b: Uint8Array, sig: number[], at = 0) =>
  b.length >= at + sig.length && sig.every((v, i) => b[at + i] === v);

const ascii = (b: Uint8Array, from: number, to: number) =>
  String.fromCharCode(...b.subarray(from, Math.min(to, b.length)));

// An SVG document: XML declaration, comments and doctype, then the <svg>
// root element. TextDecoder drops a byte order mark.
const svgStart =
  /^\s*(<\?xml[^>]*\?>\s*)?(<!--[\s\S]*?-->\s*|<!DOCTYPE[^>]*>\s*)*<svg[\s>/]/i;

/** sniffImage returns the MIME type of an image the browser can show, or
 *  "" when the bytes are not one. */
export function sniffImage(b: Uint8Array): string {
  if (startsWith(b, [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) return "image/png";
  if (startsWith(b, [0xff, 0xd8, 0xff])) return "image/jpeg";
  if (ascii(b, 0, 6) === "GIF87a" || ascii(b, 0, 6) === "GIF89a") return "image/gif";
  if (ascii(b, 0, 4) === "RIFF" && ascii(b, 8, 12) === "WEBP") return "image/webp";
  if (ascii(b, 4, 8) === "ftyp" && ["avif", "avis"].includes(ascii(b, 8, 12))) return "image/avif";
  if (ascii(b, 0, 2) === "BM" && b.length >= 26) return "image/bmp";
  if (startsWith(b, [0x00, 0x00, 0x01, 0x00]) && b.length >= 22) return "image/x-icon";
  // SVG is text: look at the start only, decoded leniently.
  const head = new TextDecoder("utf-8").decode(b.subarray(0, 4096));
  if (svgStart.test(head)) return "image/svg+xml";
  return "";
}
