// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { FileEntry } from "./files";
import { FileManager } from "./Files";
import type { Site } from "./sites";

// jsdom does not lay out text; CodeMirror measures ranges.
Range.prototype.getClientRects = () => Object.assign([], { item: () => null }) as unknown as DOMRectList;
Range.prototype.getBoundingClientRect = () => new DOMRect();

const site = { name: "blog" } as Site;
const svg = '<svg xmlns="http://www.w3.org/2000/svg"/>\n';
const entries: FileEntry[] = [{ name: "icon.svg", type: "file", size: svg.length, modified: "2026-12-13T10:00:00Z", mode: "0644", version: "v1" }];

afterEach(() => vi.unstubAllGlobals());

describe("file dialog", () => {
  it("switches an SVG between preview and editor in one window, loading it once", async () => {
    URL.createObjectURL = vi.fn(() => "blob:test");
    URL.revokeObjectURL = vi.fn();
    const content = vi.fn(() => new Response(svg, { headers: { "X-Hostashi-Version": "v1" } }));
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string) => {
        if (input.includes("/files/content")) return content();
        if (input.includes("/scan")) return Response.json({ enabled: false });
        return Response.json({ path: "", entries, truncated: false, unnamed: 0 });
      }),
    );
    render(<FileManager site={site} path="" onPath={() => undefined} />);

    await userEvent.click(await screen.findByRole("button", { name: "View icon.svg" }));
    await screen.findByRole("img", { name: "Preview of icon.svg" });
    const dialog = document.querySelector("dialog");
    expect(dialog).not.toBeNull();

    await userEvent.click(within(dialog!).getByRole("button", { name: "Edit" }));
    await waitFor(() => expect(document.querySelector(".cm-content")?.textContent).toContain("<svg"));
    expect(document.querySelector("dialog")).toBe(dialog);
    expect(screen.queryByText("Loading…")).toBeNull();

    await userEvent.click(within(dialog!).getByRole("button", { name: "Preview" }));
    expect(screen.getByRole("img", { name: "Preview of icon.svg" })).toBeInTheDocument();
    expect(document.querySelector("dialog")).toBe(dialog);
    expect(content).toHaveBeenCalledTimes(1);

    await userEvent.click(within(dialog!).getAllByRole("button", { name: "Close" })[1]!);
    await waitFor(() => expect(document.querySelector("dialog")).toBeNull());
  });
});
