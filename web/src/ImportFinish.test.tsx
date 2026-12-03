// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { Leftovers, suggest, WPConfigForm } from "./ImportFinish";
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
});
