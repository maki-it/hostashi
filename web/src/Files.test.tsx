// SPDX-License-Identifier: AGPL-3.0-or-later

import { act, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import {
  cleanPath,
  formatSize,
  modeProblem,
  nameProblem,
  newPath,
  newPathProblem,
  zipUrl,
  type FileEntry,
} from "./files";
import { FileManager, symbolicMode } from "./Files";
import type { Site } from "./sites";
import { setLanguage } from "./i18n";
import { mockFetch } from "./test-utils";

const site: Site = {
  name: "blog",
  pool: "default",
  state: "active",
  php: "8.4",
  phpPrograms: false,
  phpMode: "",
  disabled: false,
  disabledPage: "builtin-maintenance",
  maintenance: { enabled: false, page: "builtin-maintenance", allowIps: [] },
  domains: ["blog.example.com"],
  tls: {
    enabled: false,
    active: false,
    hsts: false,
    domains: [],
    notAfter: null,
  },
  createdAt: "2026-11-19T08:00:00Z",
  updatedAt: "2026-11-19T08:00:00Z",
};

const at = "2026-11-20T10:00:00Z";
const entries: FileEntry[] = [
  {
    name: "index.php",
    type: "file",
    size: 2048,
    modified: at,
    mode: "0644",
    version: "v1",
  },
  { name: "wp-content", type: "dir", size: 4096, modified: at, mode: "0755" },
  {
    name: "current",
    type: "symlink",
    size: 7,
    modified: at,
    mode: "0777",
    target: "../release",
  },
  { name: "site.zip", type: "file", size: 10, modified: at, mode: "0644" },
];

const api = "/api/v1/sites/blog/files";
const list = (path: string) =>
  "GET " + api + "?" + new URLSearchParams({ path }).toString();
const listing = (
  path: string,
  more: Partial<{ truncated: boolean; unnamed: number }> = {},
) => ({
  body: { path, entries, truncated: false, unnamed: 0, ...more },
});

describe("FileManager", () => {
  it("lists a folder, folders first, symlinks shown but not opened", async () => {
    mockFetch({ [list("htdocs")]: listing("htdocs") });
    const onPath = vi.fn();
    render(<FileManager site={site} path="htdocs" onPath={onPath} />);

    const table = await screen.findByRole("table", { name: "Files in htdocs" });
    const rows = within(table).getAllByRole("row").slice(1);
    expect(
      rows.map(
        (r) =>
          within(r).getAllByRole("cell")[1]!.querySelector(".ui-files-name")
            ?.textContent,
      ),
    ).toEqual(["wp-content", "current→ ../release", "index.php", "site.zip"]);
    expect(within(table).getByText("2.0 KiB")).toBeInTheDocument();
    expect(
      within(table).getByRole("link", { name: "Download index.php" }),
    ).toHaveAttribute("href", api + "/content?path=htdocs%2Findex.php");
    expect(
      within(table).getByRole("link", { name: "Download wp-content as ZIP" }),
    ).toHaveAttribute("href", api + "/zip?path=htdocs%2Fwp-content");
    await userEvent.click(
      within(table).getByRole("button", { name: "More actions for site.zip" }),
    );
    expect(
      screen.getByRole("menuitem", { name: "Extract…" }),
    ).toBeInTheDocument();
    await userEvent.keyboard("{Escape}");
    expect(
      within(table).queryByRole("button", { name: "Extract index.php" }),
    ).toBeNull();
    expect(within(table).queryByRole("button", { name: "current" })).toBeNull();
    expect(
      within(table).getByRole("button", { name: "Edit index.php" }),
    ).toBeInTheDocument();
    expect(
      within(table).queryByRole("button", { name: "Edit wp-content" }),
    ).toBeNull();

    await userEvent.click(
      within(table).getByRole("button", { name: "wp-content" }),
    );
    expect(onPath).toHaveBeenCalledWith("htdocs/wp-content");

    const crumbs = screen.getByRole("navigation", { name: "Folder" });
    await userEvent.click(within(crumbs).getByRole("button", { name: "blog" }));
    expect(onPath).toHaveBeenLastCalledWith("");
    expect(
      within(crumbs).getByRole("button", { name: "htdocs" }),
    ).toHaveAttribute("aria-current", "page");
  });

  it("opens images in the preview and offers to edit only SVG", async () => {
    const pics: FileEntry[] = [
      { name: "logo.png", type: "file", size: 5 << 20, modified: at, mode: "0644" },
      { name: "icon.svg", type: "file", size: 300, modified: at, mode: "0644" },
      { name: "huge.jpg", type: "file", size: 30 << 20, modified: at, mode: "0644" },
    ];
    mockFetch({
      [list("")]: { body: { path: "", entries: pics, truncated: false, unnamed: 0 } },
    });
    render(<FileManager site={site} path="" onPath={() => undefined} />);

    const table = await screen.findByRole("table");
    expect(within(table).getByRole("button", { name: "View logo.png" })).toBeInTheDocument();
    expect(within(table).getByRole("button", { name: "View icon.svg" })).toBeInTheDocument();
    expect(within(table).queryByRole("button", { name: "View huge.jpg" })).toBeNull();

    await userEvent.click(within(table).getByRole("button", { name: "More actions for logo.png" }));
    expect(screen.getByRole("menuitem", { name: "View" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Edit" })).toBeNull();
    await userEvent.keyboard("{Escape}");

    await userEvent.click(within(table).getByRole("button", { name: "More actions for icon.svg" }));
    expect(screen.getByRole("menuitem", { name: "View" })).toBeInTheDocument();
    expect(screen.getByRole("menuitem", { name: "Edit" })).toBeInTheDocument();
  });

  it("opens a symlink target inside the home, and leaves outside or broken targets as text", async () => {
    const links: FileEntry[] = [
      {
        name: "htdocs",
        type: "symlink",
        size: 20,
        modified: at,
        mode: "0777",
        target: ".deploy/releases/44",
        link: { status: "inside", path: ".deploy/releases/44", type: "dir" },
      },
      {
        name: "up",
        type: "symlink",
        size: 10,
        modified: at,
        mode: "0777",
        target: "..",
        link: { status: "inside", path: "", type: "dir" },
      },
      {
        name: "conf",
        type: "symlink",
        size: 12,
        modified: at,
        mode: "0777",
        target: "shared/wp.php",
        link: { status: "inside", path: "shared/wp.php", type: "file" },
      },
      {
        name: "here",
        type: "symlink",
        size: 9,
        modified: at,
        mode: "0777",
        target: "index.php",
        link: { status: "inside", path: "index.php", type: "file" },
      },
      {
        name: "index.php",
        type: "file",
        size: 10,
        modified: at,
        mode: "0644",
        version: "v1",
      },
      {
        name: "etc",
        type: "symlink",
        size: 4,
        modified: at,
        mode: "0777",
        target: "/etc",
        link: { status: "outside", path: "" },
      },
      {
        name: "gone",
        type: "symlink",
        size: 4,
        modified: at,
        mode: "0777",
        target: "missing",
        link: { status: "broken", path: "" },
      },
    ];
    const wp: FileEntry[] = [
      {
        name: "a.php",
        type: "file",
        size: 1,
        modified: at,
        mode: "0644",
        version: "v1",
      },
      {
        name: "wp.php",
        type: "file",
        size: 1,
        modified: at,
        mode: "0644",
        version: "v1",
      },
    ];
    mockFetch({
      [list("")]: {
        body: { path: "", entries: links, truncated: false, unnamed: 0 },
      },
      [list("shared")]: {
        body: { path: "shared", entries: wp, truncated: false, unnamed: 0 },
      },
    });
    const onPath = vi.fn();
    const { rerender } = render(
      <FileManager site={site} path="" onPath={onPath} />,
    );
    const table = await screen.findByRole("table", {
      name: "Files in the home folder",
    });

    await userEvent.click(
      within(table).getByRole("button", {
        name: "Open the folder .deploy/releases/44",
      }),
    );
    expect(onPath).toHaveBeenLastCalledWith(".deploy/releases/44");
    await userEvent.click(
      within(table).getByRole("button", { name: "Open the home folder" }),
    );
    expect(onPath).toHaveBeenLastCalledWith("");

    expect(within(table).getByText("(outside the site)")).toBeInTheDocument();
    expect(within(table).getByText("(target missing)")).toBeInTheDocument();
    expect(
      within(table).queryByRole("button", { name: /\/etc|missing/ }),
    ).toBeNull();

    // A file in the same folder is selected in place.
    await userEvent.click(
      within(table).getByRole("button", {
        name: "Show index.php in its folder",
      }),
    );
    expect(
      within(table).getByRole("checkbox", { name: "Select index.php" }),
    ).toBeChecked();

    // A file elsewhere opens its folder with the file selected.
    await userEvent.click(
      within(table).getByRole("button", {
        name: "Show shared/wp.php in its folder",
      }),
    );
    expect(onPath).toHaveBeenLastCalledWith("shared");
    rerender(<FileManager site={site} path="shared" onPath={onPath} />);
    const shared = await screen.findByRole("table", {
      name: "Files in shared",
    });
    expect(
      await within(shared).findByRole("checkbox", { name: "Select wp.php" }),
    ).toBeChecked();
    expect(
      within(shared).getByRole("checkbox", { name: "Select a.php" }),
    ).not.toBeChecked();
  });

  it("keeps toolbar, filter and selection in a bar that turns compact once stuck", async () => {
    let observe:
      | ((e: Partial<IntersectionObserverEntry>[]) => void)
      | undefined;
    vi.stubGlobal(
      "IntersectionObserver",
      class {
        constructor(cb: (e: Partial<IntersectionObserverEntry>[]) => void) {
          observe = cb;
        }
        observe() {}
        disconnect() {}
      },
    );
    try {
      mockFetch({ [list("htdocs")]: listing("htdocs") });
      const { container } = render(
        <FileManager site={site} path="htdocs" onPath={() => undefined} />,
      );
      const table = await screen.findByRole("table", {
        name: "Files in htdocs",
      });
      const bar = container.querySelector<HTMLElement>(".ui-files-bar")!;
      expect(bar).toHaveAttribute("data-stuck", "false");
      expect(
        within(bar).getByRole("toolbar", { name: "Files" }),
      ).toBeInTheDocument();
      expect(
        within(bar).getByRole("searchbox", { name: "Filter files" }),
      ).toBeInTheDocument();

      await userEvent.click(
        within(table).getByRole("checkbox", { name: "Select index.php" }),
      );
      expect(
        within(bar).getByRole("region", { name: "Selection" }),
      ).toHaveTextContent("1 selected");

      // The sentinel above the bar scrolled out at the top: stuck.
      act(() =>
        observe!([
          {
            isIntersecting: false,
            boundingClientRect: { top: -5 } as DOMRectReadOnly,
          },
        ]),
      );
      expect(bar).toHaveAttribute("data-stuck", "true");
      // Out at the bottom (the page is scrolled up) is not stuck.
      act(() =>
        observe!([
          {
            isIntersecting: false,
            boundingClientRect: { top: 900 } as DOMRectReadOnly,
          },
        ]),
      );
      expect(bar).toHaveAttribute("data-stuck", "false");
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("warns about entries it cannot show and explains errors", async () => {
    mockFetch({
      [list("")]: listing("", { truncated: true, unnamed: 2 }),
      [list("gone")]: {
        status: 404,
        body: {
          error: { code: "files_not_found", message: "files: not found" },
        },
      },
    });
    const { rerender } = render(
      <FileManager site={site} path="" onPath={() => undefined} />,
    );
    expect(
      await screen.findByText(/more entries than the panel shows/),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/2 entries have names that are not valid UTF-8/),
    ).toBeInTheDocument();

    rerender(<FileManager site={site} path="gone" onPath={() => undefined} />);
    expect(
      await screen.findByText("It is not there any more. Reload the folder."),
    ).toBeInTheDocument();
  });

  it("renames in the row and asks before deleting below it", async () => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/rename"]: { body: {} },
      ["POST " + api + "/delete"]: { body: {} },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    const table = await screen.findByRole("table", { name: "Files in htdocs" });

    await userEvent.click(
      within(table).getByRole("button", { name: "More actions for index.php" }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Rename" }));
    const field = within(table).getByRole<HTMLInputElement>("textbox", {
      name: "New name",
    });
    expect([field.selectionStart, field.selectionEnd]).toEqual([0, 5]);
    await userEvent.keyboard("{Escape}");
    expect(
      within(table).queryByRole("textbox", { name: "New name" }),
    ).toBeNull();

    await userEvent.click(
      within(table).getByRole("button", { name: "More actions for index.php" }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Rename" }));
    await userEvent.keyboard("home{Enter}");
    expect(await screen.findByText("Renamed to home.php.")).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/rename"))?.body).toEqual({
      from: "htdocs/index.php",
      to: "htdocs/home.php",
    });

    await userEvent.click(
      within(table).getByRole("button", { name: "More actions for site.zip" }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Delete…" }));
    const ask = within(
      within(table).getByRole("alertdialog", { name: "Delete site.zip?" }),
    );
    await userEvent.click(ask.getByRole("button", { name: "Delete" }));
    expect(await screen.findByText("site.zip deleted.")).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/delete"))?.body).toEqual({
      paths: ["htdocs/site.zip"],
    });
  });

  it("copies one entry under a new name", async () => {
    let answer: { status?: number; body: unknown } = {
      status: 409,
      body: { error: { code: "files_exists", message: "exists" } },
    };
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/copy"]: () => answer,
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    const table = await screen.findByRole("table", { name: "Files in htdocs" });
    await userEvent.click(
      within(table).getByRole("button", { name: "More actions for index.php" }),
    );
    // Switching from another step in the same row starts with fresh fields.
    await userEvent.click(screen.getByRole("menuitem", { name: "Move…" }));
    await userEvent.click(
      within(table).getByRole("button", { name: "More actions for index.php" }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Copy…" }));

    const form = within(screen.getByRole("dialog", { name: "Copy index.php" }));
    const name = form.getByRole<HTMLInputElement>("textbox", {
      name: "Copy to",
    });
    expect(name).toHaveValue("~/htdocs/index.php");
    expect(name).toHaveFocus();
    expect([name.selectionStart, name.selectionEnd]).toEqual([9, 14]);

    // Unchanged in the same folder: explained without asking the server.
    await userEvent.keyboard("{Enter}");
    expect(
      form.getByText("Change the name or the folder: the original is already there."),
    ).toBeInTheDocument();
    expect(calls.some((c) => c.path.endsWith("/copy"))).toBe(false);

    await userEvent.keyboard("config{Enter}");
    expect(
      await form.findByText("An entry with this name exists already."),
    ).toBeInTheDocument();
    expect(name).toHaveAttribute("aria-invalid", "true");

    answer = { body: { skipped: 0 } };
    await userEvent.click(form.getByRole("button", { name: "Copy" }));
    expect(
      await screen.findByText("Copied as config.php."),
    ).toBeInTheDocument();
    expect(calls.filter((c) => c.path.endsWith("/copy")).at(-1)?.body).toEqual({
      paths: ["htdocs/index.php"],
      to: "htdocs",
      name: "config.php",
      parents: true,
    });
  });

  it.each([
    ["~/backup/old.php", "backup", "old.php", "~/backup/old.php"],
    ["/old.php", "", "old.php", "~/old.php"],
    ["old/", "htdocs/old", "index.php", "~/htdocs/old/index.php"],
    ["~/", "", "index.php", "~/index.php"],
    ["config.php", "htdocs", "config.php", "config.php"],
  ])("copies to the path %s", async (typed, to, name, shown) => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/copy"]: { body: { skipped: 0 } },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await userEvent.click(
      await screen.findByRole("button", {
        name: "More actions for index.php",
      }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Copy…" }));
    const field = screen.getByRole("textbox", { name: "Copy to" });
    await userEvent.clear(field);
    await userEvent.type(field, typed + "{Enter}");
    expect(await screen.findByText(`Copied as ${shown}.`)).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/copy"))?.body).toEqual({
      paths: ["htdocs/index.php"],
      to,
      name,
      parents: true,
    });
  });

  it("copies a selection into a folder without asking for names", async () => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/copy"]: { body: { skipped: 0 } },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await userEvent.click(
      await screen.findByRole("checkbox", { name: "Select index.php" }),
    );
    await userEvent.click(
      screen.getByRole("checkbox", { name: "Select site.zip" }),
    );
    await userEvent.click(screen.getByRole("button", { name: "Copy" }));
    const form = within(screen.getByRole("dialog", { name: "Copy 2 entries" }));
    expect(form.queryByRole("textbox", { name: "Copy to" })).toBeNull();
    const into = form.getByRole("textbox", { name: "Into the folder" });
    await userEvent.clear(into);
    await userEvent.type(into, "backup{Enter}");
    expect(await screen.findByText("Copied to backup.")).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/copy"))?.body).toEqual({
      paths: ["htdocs/index.php", "htdocs/site.zip"],
      to: "backup",
    });
  });

  it("spells out the mode", () => {
    expect(symbolicMode("0644")).toBe("rw-r--r--");
    expect(symbolicMode("0750")).toBe("rwxr-x---");
  });

  it("creates a folder after checking the name", async () => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/mkdir"]: { body: {} },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await screen.findByRole("table");

    await userEvent.click(screen.getByRole("button", { name: "New" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Folder" }));
    const dialog = within(screen.getByRole("dialog", { name: "New folder" }));
    expect(dialog.getByText(/missing folders are created/)).toBeInTheDocument();
    await userEvent.type(dialog.getByLabelText("Name"), "a/../b");
    await userEvent.click(dialog.getByRole("button", { name: "Create" }));
    expect(
      dialog.getByText("Leave out empty parts, “.” and “..”."),
    ).toBeInTheDocument();
    expect(calls.some((c) => c.path.endsWith("/mkdir"))).toBe(false);

    await userEvent.clear(dialog.getByLabelText("Name"));
    await userEvent.type(dialog.getByLabelText("Name"), "uploads");
    await userEvent.click(dialog.getByRole("button", { name: "Create" }));
    expect(
      await screen.findByText("Folder uploads created."),
    ).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/mkdir"))?.body).toEqual({
      path: "htdocs/uploads",
      parents: true,
    });
  });

  it("creates a file with its missing folders", async () => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/touch"]: { body: {} },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await screen.findByRole("table");

    await userEvent.click(screen.getByRole("button", { name: "New" }));
    await userEvent.click(screen.getByRole("menuitem", { name: "File" }));
    const dialog = within(screen.getByRole("dialog", { name: "New file" }));
    await userEvent.type(dialog.getByLabelText("Name"), "~/config/form.php");
    await userEvent.click(dialog.getByRole("button", { name: "Create" }));
    expect(
      await screen.findByText("File ~/config/form.php created."),
    ).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/touch"))?.body).toEqual({
      path: "config/form.php",
      parents: true,
    });
  });

  it("scans a selection for viruses while the scan is on", async () => {
    const scan = (engine: string) => ({
      body: {
        engine,
        schedule: "weekly",
        nextScheduled: "",
        runs: [],
        findings: [],
      },
    });
    let calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["GET /api/v1/sites/blog/malware-scan"]: scan("off"),
    });
    const { unmount } = render(
      <FileManager site={site} path="htdocs" onPath={() => undefined} />,
    );
    await screen.findByRole("table");
    await userEvent.click(screen.getByLabelText("Select index.php"));
    expect(
      within(screen.getByRole("region", { name: "Selection" })).queryByRole(
        "button",
        { name: "Scan for viruses" },
      ),
    ).toBeNull();
    unmount();

    calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["GET /api/v1/sites/blog/malware-scan"]: scan("on"),
      ["POST /api/v1/sites/blog/malware-scans"]: (body) =>
        (body as { paths: string[] }).paths.length === 1
          ? {
              status: 409,
              body: {
                error: {
                  code: "scan_running",
                  message: "a scan of this site is queued or running",
                },
              },
            }
          : { status: 202, body: { id: 4, state: "queued", source: "panel" } },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await screen.findByRole("table");

    await userEvent.click(screen.getByLabelText("Select index.php"));
    await userEvent.click(
      await within(
        screen.getByRole("region", { name: "Selection" }),
      ).findByRole("button", { name: "Scan for viruses" }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /waiting or running/,
    );

    await userEvent.click(screen.getByLabelText("Select wp-content"));
    await userEvent.click(
      within(screen.getByRole("region", { name: "Selection" })).getByRole(
        "button",
        { name: "Scan for viruses" },
      ),
    );
    expect(
      await screen.findByText("Virus scan of 2 items started."),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Virus scan" })).toHaveAttribute(
      "href",
      "#/sites/blog/malware",
    );
    expect(calls.filter((c) => c.method === "POST").map((c) => c.body)).toEqual(
      [
        { paths: ["htdocs/index.php"] },
        { paths: ["htdocs/index.php", "htdocs/wp-content"] },
      ],
    );
    expect(screen.queryByRole("region", { name: "Selection" })).toBeNull();
  });

  it("acts on a selection: ZIP link, mode and delete", async () => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/chmod"]: { body: {} },
      ["POST " + api + "/delete"]: { body: {} },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await screen.findByRole("table");

    await userEvent.click(screen.getByLabelText("Select index.php"));
    await userEvent.click(screen.getByLabelText("Select wp-content"));
    const bar = within(screen.getByRole("region", { name: "Selection" }));
    expect(bar.getByText("2 selected")).toBeInTheDocument();
    expect(bar.getByRole("link", { name: "Download as ZIP" })).toHaveAttribute(
      "href",
      api + "/zip?path=htdocs%2Findex.php&path=htdocs%2Fwp-content",
    );

    await userEvent.click(bar.getByRole("button", { name: "Change mode" }));
    let dialog = within(screen.getByRole("dialog"));
    await userEvent.clear(dialog.getByLabelText("Mode"));
    await userEvent.type(dialog.getByLabelText("Mode"), "4755");
    await userEvent.click(dialog.getByRole("button", { name: "Change mode" }));
    expect(
      dialog.getByText("setuid, setgid and the sticky bit cannot be set here."),
    ).toBeInTheDocument();
    await userEvent.clear(dialog.getByLabelText("Mode"));
    await userEvent.type(dialog.getByLabelText("Mode"), "640");
    await userEvent.click(dialog.getByRole("button", { name: "Change mode" }));
    expect(await screen.findByText("Mode set to 640.")).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/chmod"))?.body).toEqual({
      paths: ["htdocs/index.php", "htdocs/wp-content"],
      mode: "0640",
    });

    // The selection is cleared after an action; pick again to delete, with
    // the box in the table head.
    const head = screen.getAllByRole("columnheader")[0]!;
    await userEvent.click(
      within(head).getByRole("checkbox", { name: "Select all" }),
    );
    await userEvent.click(
      within(screen.getByRole("region", { name: "Selection" })).getByRole(
        "button",
        { name: "Delete" },
      ),
    );
    dialog = within(
      screen.getByRole("alertdialog", { name: "Delete these 4 entries?" }),
    );
    expect(dialog.getByText(/There is no recycle bin/)).toBeInTheDocument();
    await userEvent.click(
      dialog.getByRole("button", { name: "Delete 4 entries" }),
    );
    expect(await screen.findByText("4 entries deleted.")).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/delete"))?.body).toEqual({
      paths: [
        "htdocs/index.php",
        "htdocs/wp-content",
        "htdocs/current",
        "htdocs/site.zip",
      ],
    });
  });

  it("uploads a file in chunks", async () => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/upload-start"]: {
        body: { id: "00000000000000ab", received: 0, done: false },
      },
      ["PUT " +
      api +
      "/upload?path=htdocs%2Fnew.txt&id=00000000000000ab&offset=0&size=5"]: {
        body: { id: "00000000000000ab", received: 5, done: true },
      },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await screen.findByRole("table");

    await userEvent.upload(
      screen.getByLabelText("Files to upload"),
      new File(["hello"], "new.txt", { type: "text/plain" }),
    );
    expect(await screen.findByText("new.txt uploaded.")).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/upload-start"))?.body).toEqual({
      path: "htdocs/new.txt",
      size: 5,
      overwrite: false,
      parents: false,
    });
  });

  it("extracts a ZIP and reports what was kept", async () => {
    const calls = mockFetch({
      [list("htdocs")]: listing("htdocs"),
      ["POST " + api + "/extract"]: {
        body: {
          done: true,
          result: { files: 3, dirs: 1, kept: 1, skipped: 1 },
        },
      },
    });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);
    await userEvent.click(
      await screen.findByRole("button", { name: "More actions for site.zip" }),
    );
    await userEvent.click(screen.getByRole("menuitem", { name: "Extract…" }));
    const dialog = within(
      screen.getByRole("dialog", { name: "Extract site.zip" }),
    );
    await userEvent.click(dialog.getByRole("button", { name: "Extract" }));
    expect(
      await screen.findByText(
        "3 files extracted into htdocs, 1 existing file kept, 1 symlink or special entry skipped.",
      ),
    ).toBeInTheDocument();
    expect(calls.find((c) => c.path.endsWith("/extract"))?.body).toEqual({
      path: "htdocs/site.zip",
      to: "htdocs",
      overwrite: false,
    });
  });

  it("speaks German with sizes in German numbers", async () => {
    setLanguage("de");
    mockFetch({ [list("htdocs")]: listing("htdocs", { unnamed: 2 }) });
    render(<FileManager site={site} path="htdocs" onPath={() => undefined} />);

    const table = await screen.findByRole("table", {
      name: "Dateien in: htdocs",
    });
    expect(within(table).getByText("2,0 KiB")).toBeInTheDocument();
    expect(
      within(table).getByRole("columnheader", { name: /Rechte/ }),
    ).toBeInTheDocument();
    expect(
      screen.getByText(/2 Einträge haben Namen, die kein gültiges UTF-8 sind/),
    ).toBeInTheDocument();
    await userEvent.click(
      within(table).getByRole("button", {
        name: "Weitere Aktionen für site.zip",
      }),
    );
    expect(
      screen.getByRole("menuitem", { name: "Entpacken…" }),
    ).toBeInTheDocument();
    expect(nameProblem("a/b")).toBe("Der Name darf kein „/“ enthalten.");
  });
});

describe("files helpers", () => {
  it("cleans paths like the helper", () => {
    expect(cleanPath(" /htdocs/a/ ")).toBe("htdocs/a");
    expect(cleanPath("")).toBe("");
    expect(newPath("htdocs", "config/form.php")).toBe("htdocs/config/form.php");
    expect(newPath("htdocs", "~/config/form.php")).toBe("config/form.php");
    expect(newPath("htdocs", "/config/form.php")).toBe("config/form.php");
    expect(newPath("", "form.php")).toBe("form.php");
    expect(newPath("htdocs", "~/")).toBeNull();
    expect(newPath("htdocs", "a/../../x")).toBeNull();
    for (const bad of ["a//b", "../x", "a/./b", "a/.."])
      expect(cleanPath(bad)).toBeNull();
  });

  it("checks names and modes", () => {
    expect(nameProblem("ok.txt")).toBe("");
    expect(nameProblem(" x")).not.toBe("");
    expect(nameProblem("..")).not.toBe("");
    expect(nameProblem("x".repeat(256))).not.toBe("");
    expect(modeProblem("755")).toBe("");
    expect(newPathProblem("config/form.php")).toBe("");
    for (const bad of [
      "",
      "~/",
      "/",
      "a//b",
      "a/",
      "../x",
      "a/./b",
      " a/b",
      "a/ b/c",
      "a/" + "x".repeat(256),
    ])
      expect(newPathProblem(bad)).not.toBe("");
    expect(modeProblem("0644")).toBe("");
    expect(modeProblem("1777")).not.toBe("");
    expect(modeProblem("89")).not.toBe("");
  });

  it("formats sizes and ZIP addresses", () => {
    expect(formatSize(512)).toBe("512 B");
    expect(formatSize(1536)).toBe("1.5 KiB");
    expect(formatSize(300 * 1024 * 1024)).toBe("300 MiB");
    expect(zipUrl("blog", ["a b", "c"])).toBe(
      "/api/v1/sites/blog/files/zip?path=a+b&path=c",
    );
  });
});
