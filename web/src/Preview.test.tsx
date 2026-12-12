// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { FileEntry } from "./files";
import PreviewDialog from "./Preview";

const png = new Uint8Array([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0x0d]);
const entry = (name: string, size = 12): FileEntry => ({ name, type: "file", size, modified: "2026-12-12T10:00:00Z", mode: "0644" });

let blobs: Blob[] = [];

function stubFetch(body: Uint8Array | string, status = 200) {
  const fetch = vi.fn(async () =>
    status === 200
      ? new Response(typeof body === "string" ? body : (body.buffer as ArrayBuffer))
      : Response.json({ error: { code: "files_not_found", message: "gone" } }, { status }),
  );
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

beforeEach(() => {
  blobs = [];
  URL.createObjectURL = vi.fn((b: Blob) => {
    blobs.push(b);
    return "blob:test/" + String(blobs.length);
  });
  URL.revokeObjectURL = vi.fn();
});
afterEach(() => vi.unstubAllGlobals());

describe("PreviewDialog", () => {
  it("shows an image with the type from its bytes", async () => {
    const fetch = stubFetch(png);
    const onClose = vi.fn();
    const { unmount } = render(<PreviewDialog site="blog" path="htdocs/img/logo.png" entry={entry("logo.png")} onClose={onClose} />);

    const img = await screen.findByRole("img", { name: "Preview of logo.png" });
    expect(img).toHaveAttribute("src", "blob:test/1");
    expect(blobs[0]?.type).toBe("image/png");
    expect(fetch).toHaveBeenCalledWith("/api/v1/sites/blog/files/content?path=htdocs%2Fimg%2Flogo.png", expect.anything());
    expect(screen.getByText("PNG")).toBeInTheDocument();
    expect(screen.getByText("12 B")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Download" })).toHaveAttribute("href", "/api/v1/sites/blog/files/content?path=htdocs%2Fimg%2Flogo.png");
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();

    await userEvent.click(screen.getAllByRole("button", { name: "Close" })[1]!);
    expect(onClose).toHaveBeenCalled();
    unmount();
    expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:test/1");
  });

  it("shows an SVG only as an image and offers the editor", async () => {
    stubFetch('<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>');
    const onEdit = vi.fn();
    render(<PreviewDialog site="blog" path="icon.svg" entry={entry("icon.svg")} onClose={() => undefined} onEdit={onEdit} />);

    const img = await screen.findByRole("img", { name: "Preview of icon.svg" });
    expect(img.tagName).toBe("IMG");
    expect(blobs[0]?.type).toBe("image/svg+xml");
    expect(document.querySelector("svg script, iframe, object, embed")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Edit" }));
    expect(onEdit).toHaveBeenCalled();
  });

  it("refuses a file whose bytes are not an image, whatever its name", async () => {
    stubFetch("<html><script>alert(1)</script></html>");
    render(<PreviewDialog site="blog" path="fake.png" entry={entry("fake.png")} onClose={() => undefined} />);
    expect(await screen.findByText(/not an image the browser can show/)).toBeInTheDocument();
    expect(screen.queryByRole("img")).toBeNull();
    expect(URL.createObjectURL).not.toHaveBeenCalled();
  });

  it("explains errors of the file manager", async () => {
    stubFetch("", 404);
    render(<PreviewDialog site="blog" path="gone.png" entry={entry("gone.png")} onClose={() => undefined} />);
    expect(await screen.findByText(/not there any more/)).toBeInTheDocument();
  });
});
