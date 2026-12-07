// SPDX-License-Identifier: AGPL-3.0-or-later

import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { Leftovers, leftoversChanged, noConfigPollMs, suggest, WPConfigForm } from "./ImportFinish";
import type { Leftover } from "./cloudpanel";
import { setLanguage } from "./i18n";
import { mockFetch } from "./test-utils";

const base = "/api/v1/migrations/cloudpanel/sites/blog/leftovers";
const all: Leftover[] = [
  { path: ".hostashi/import/wp-config-20261122T175800Z.php", kind: "wpconfig", bytes: 3412, files: 1, modified: "2026-11-22T17:58:00Z" },
  { path: "cloudpanel-import", kind: "import", bytes: 2048, files: 4, modified: "2026-11-22T16:52:00Z" },
  { path: "cloudpanel-import-db", kind: "dumps", bytes: 61_000_000, files: 1, modified: "2026-11-22T16:40:03Z" },
  { path: "htdocs-before-import-20261122-165530", kind: "webroot", bytes: 61_440, files: 3, modified: "2026-11-22T16:55:30Z" },
];

describe("Leftovers", () => {
  it("removes the chosen leftovers after the site's name is typed", async () => {
    let left = all;
    const calls = mockFetch({
      ["GET " + base]: () => ({ body: { leftovers: left } }),
      ["POST " + base + "/remove"]: (body) => {
        const paths = (body as { paths: string[] }).paths;
        left = left.filter((l) => !paths.includes(l.path));
        return { body: { removed: paths } };
      },
    });
    const user = userEvent.setup();
    render(<Leftovers site="blog" />);

    // Imported files not made the web root yet are offered, not chosen.
    expect(await screen.findByRole("checkbox", { name: "cloudpanel-import" })).not.toBeChecked();
    expect(screen.getByRole("checkbox", { name: "cloudpanel-import-db" })).toBeChecked();

    await user.click(screen.getByRole("checkbox", { name: /^htdocs-before-import/ }));
    await user.click(screen.getByRole("button", { name: /^Remove chosen leftovers/ }));
    const go = screen.getByRole("button", { name: "Delete 2 entries" });
    expect(go).toBeDisabled();
    expect(screen.getByText("blog", { selector: "code" })).toHaveClass("ui-confirm-phrase");

    await user.type(screen.getByRole("textbox", { name: /to confirm/ }), "blog");
    await user.click(go);

    expect(await screen.findByText("2 leftovers removed.")).toBeInTheDocument();
    const sent = calls.find((c) => c.method === "POST")?.body as { paths: string[]; confirm: string };
    expect(sent.confirm).toBe("blog");
    expect(sent.paths.sort()).toEqual([".hostashi/import/wp-config-20261122T175800Z.php", "cloudpanel-import-db"]);
    expect(screen.queryByRole("checkbox", { name: "cloudpanel-import-db" })).toBeNull();
    expect(screen.getByRole("checkbox", { name: /^htdocs-before-import/ })).toBeInTheDocument();
  });

  it("lists again after a step of the import and before the removal, keeping choices", async () => {
    const [wpconfig, , dumps, webroot] = all as [Leftover, Leftover, Leftover, Leftover];
    let left = [dumps];
    mockFetch({ ["GET " + base]: () => ({ body: { leftovers: left } }) });
    const user = userEvent.setup();
    render(<Leftovers site="blog" />);

    await user.click(await screen.findByRole("checkbox", { name: "cloudpanel-import-db" }));
    expect(screen.getByRole("checkbox", { name: "cloudpanel-import-db" })).not.toBeChecked();

    // Activating the files keeps the old web root; another site's step is not ours.
    left = [dumps, webroot];
    act(() => leftoversChanged("shop"));
    act(() => leftoversChanged("blog"));
    expect(await screen.findByRole("checkbox", { name: /^htdocs-before-import/ })).toBeChecked();
    expect(screen.getByRole("checkbox", { name: "cloudpanel-import-db" })).not.toBeChecked();

    // wp-config.php was written elsewhere: the removal shows it first.
    left = [wpconfig, dumps, webroot];
    await user.click(screen.getByRole("button", { name: /^Remove chosen leftovers/ }));
    expect(await screen.findByRole("checkbox", { name: wpconfig.path })).toBeChecked();
    expect(screen.getByRole("button", { name: "Delete 2 entries" })).toBeDisabled();
  });

  it("says when nothing is left, in German too", async () => {
    mockFetch({ ["GET " + base]: { body: { leftovers: [] } } });
    await setLanguage("de");
    try {
      render(<Leftovers site="blog" />);
      expect(await screen.findByText("Der Import hat im Home dieser Site nichts zurückgelassen.")).toBeInTheDocument();
    } finally {
      await setLanguage("en");
    }
  });
});

describe("suggest", () => {
  const dbs = [
    { name: "blog_wp", site: "blog", server: "localhost", users: ["blog_wp"], createdAt: "" },
    { name: "blog_shop", site: "blog", server: "localhost", users: ["blog_shop", "blog_ro"], createdAt: "" },
  ];
  it("takes the import's mapping, then the same name, then the first database", () => {
    expect(suggest("old_shop", [{ from: "old_shop", to: "blog_shop" }], dbs)).toEqual({ database: "blog_shop", user: "blog_shop" });
    expect(suggest("blog_shop", [], dbs)).toEqual({ database: "blog_shop", user: "blog_shop" });
    expect(suggest("gone", [{ from: "gone", to: "deleted_db" }], dbs)).toEqual({ database: "blog_wp", user: "blog_wp" });
    expect(suggest("x", [], [])).toEqual({ database: "", user: "" });
  });
});

describe("WPConfigForm", () => {
  const wp = "/api/v1/sites/blog/wordpress";
  const dbs = {
    databases: [
      { name: "blog_wp", site: "blog", server: "localhost", users: ["blog_wp"], createdAt: "2026-11-22T16:00:00Z" },
      { name: "shop_main", site: "shop", server: "localhost", users: ["shop_app"], createdAt: "2026-11-22T16:00:00Z" },
    ],
  };
  const imports = { imports: [{ id: "a1", site: "blog", databases: [{ from: "oldblog_wp", to: "blog_wp" }] }] };

  it("writes the mapped database and shows where the old file went", async () => {
    const changed: string[] = [];
    const on = (e: Event) => changed.push((e as CustomEvent<string>).detail);
    window.addEventListener("hostashi:leftovers-changed", on);
    let state = "succeeded";
    const calls = mockFetch({
      ["GET " + wp]: () => ({ body: { state, installed: true, empty: false, config: true, database: "oldblog_wp", dbUser: "oldblog_wp", dbHost: "127.0.0.1" } }),
      "GET /api/v1/databases": { body: dbs },
      "GET /api/v1/migrations/cloudpanel/imports?site=blog": { body: imports },
      ["POST " + wp + "/database"]: () => {
        state = "succeeded";
        return { status: 202, body: { state: "running", database: "blog_wp", user: "blog_wp", host: "localhost", backup: ".hostashi/import/wp-config-20261203T121500Z.php" } };
      },
    });
    const user = userEvent.setup();
    render(<WPConfigForm site="blog" />);

    expect(await screen.findByText("127.0.0.1")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Database here" })).toHaveValue("blog_wp");
    expect(screen.getByRole("combobox", { name: "Database user" })).toHaveValue("blog_wp");
    expect(screen.queryByRole("option", { name: "shop_main" })).toBeNull();

    await user.click(screen.getByRole("button", { name: "Write to wp-config.php" }));
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ database: "blog_wp", user: "blog_wp" });
    expect(await screen.findByText("wp-config.php now uses blog_wp as blog_wp on localhost.", {}, { timeout: 4000 })).toBeInTheDocument();
    expect(screen.getByText(".hostashi/import/wp-config-20261203T121500Z.php")).toBeInTheDocument();
    // The kept copy is a leftover now. The event comes from an effect that
    // runs after the notice is on screen, so wait for it.
    await waitFor(() => expect(changed).toEqual(["blog"]));
    window.removeEventListener("hostashi:leftovers-changed", on);
  });

  it("says when the site has no wp-config.php", async () => {
    mockFetch({
      ["GET " + wp]: { body: { state: "none", installed: false, empty: true, config: false } },
      "GET /api/v1/databases": { body: dbs },
      "GET /api/v1/migrations/cloudpanel/imports?site=blog": { body: imports },
    });
    render(<WPConfigForm site="blog" />);
    expect(await screen.findByText(/^No wp-config.php in htdocs\./)).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("finds wp-config.php once the imported files are the web root", async () => {
    let config = false;
    const body = () => ({
      body: config
        ? { state: "none", installed: true, empty: false, config: true, database: "oldblog_wp", dbUser: "oldblog_wp", dbHost: "127.0.0.1" }
        : { state: "none", installed: false, empty: true, config: false },
    });
    mockFetch({
      ["GET " + wp]: body,
      "GET /api/v1/databases": { body: dbs },
      "GET /api/v1/migrations/cloudpanel/imports?site=blog": { body: imports },
    });
    const listen = vi.spyOn(window, "addEventListener");
    render(<WPConfigForm site="blog" />);
    expect(await screen.findByText(/^No wp-config.php in htdocs\./)).toBeInTheDocument();
    // The form listens from an effect that runs after the notice is on
    // screen; an event sent before that is lost.
    await waitFor(() => expect(listen).toHaveBeenCalledWith("hostashi:leftovers-changed", expect.any(Function)));
    listen.mockRestore();
    config = true;
    // Another site's swap is not this form's business.
    act(() => leftoversChanged("shop"));
    expect(screen.getByText(/^No wp-config.php in htdocs\./)).toBeInTheDocument();
    act(() => leftoversChanged("blog"));
    expect(await screen.findByRole("button", { name: "Write to wp-config.php" })).toBeInTheDocument();
    expect(screen.getByText("127.0.0.1")).toBeInTheDocument();
  });

  it("looks for wp-config.php again now and then", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    let config = false;
    mockFetch({
      ["GET " + wp]: () => ({
        body: config ? { state: "none", installed: true, empty: false, config: true, database: "blog_wp" } : { state: "none", installed: false, empty: true, config: false },
      }),
      "GET /api/v1/databases": { body: dbs },
      "GET /api/v1/migrations/cloudpanel/imports?site=blog": { body: imports },
    });
    render(<WPConfigForm site="blog" />);
    expect(await screen.findByText(/^No wp-config.php in htdocs\./)).toBeInTheDocument();
    config = true;
    await act(async () => {
      await vi.advanceTimersByTimeAsync(noConfigPollMs);
    });
    expect(await screen.findByRole("button", { name: "Write to wp-config.php" })).toBeInTheDocument();
    vi.useRealTimers();
  });
});
