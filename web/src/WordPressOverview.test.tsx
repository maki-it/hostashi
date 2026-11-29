// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { mockFetch } from "./test-utils";
import { WordPressOverviewCard } from "./WordPressOverview";

const path = "/api/v1/sites/blog/wordpress/overview";

const overview = {
  version: "7.1.4",
  coreUpdate: "7.1.5",
  plugins: [
    { name: "hello", title: "Hello Dolly", status: "inactive", version: "1.7.2" },
    { name: "akismet", title: "Akismet Anti-spam", status: "active", version: "5.3", update: "5.4", autoUpdate: true },
  ],
  themes: [{ name: "twentytwentyfive", title: "Twenty Twenty-Five", status: "active", version: "1.2" }],
};

describe("WordPressOverviewCard", () => {
  it("shows the version, the updates and the plugins with an update first", async () => {
    mockFetch({
      ["GET " + path]: { body: { overview, checked: "2026-11-29T08:00:00Z", updates: 2, stale: false, task: { kind: "inspect", state: "succeeded" } } },
    });
    render(<WordPressOverviewCard site="blog" />);

    expect(await screen.findByText("7.1.4")).toBeInTheDocument();
    expect(screen.getByText("Update to 7.1.5")).toBeInTheDocument();
    expect(screen.getByText(/2 updates waiting/)).toBeInTheDocument();
    const plugins = screen.getByRole("table", { name: "Plugins" });
    const rows = within(plugins).getAllByRole("row");
    expect(rows[1]).toHaveTextContent("Akismet Anti-spam");
    expect(rows[1]).toHaveTextContent("5.4");
    expect(rows[1]).toHaveTextContent("Auto-updates on");
    expect(rows[2]).toHaveTextContent("Inactive");
    expect(within(screen.getByRole("table", { name: "Themes" })).getByText("Twenty Twenty-Five")).toBeInTheDocument();
  });

  it("reads again by itself when the overview is stale, and polls while it runs", async () => {
    let n = 0;
    const calls = mockFetch({
      ["GET " + path]: () =>
        n++ === 0
          ? { body: { updates: 0, stale: true, task: { state: "none" } } }
          : { body: { overview, checked: "2026-11-29T08:00:00Z", updates: 2, stale: false, task: { kind: "inspect", state: "succeeded" } } },
      ["POST " + path + "/refresh"]: { status: 202, body: { kind: "inspect", state: "running" } },
    });
    render(<WordPressOverviewCard site="blog" />);

    expect(await screen.findByText(/Reading WordPress/)).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
    expect(await screen.findByText("7.1.4", {}, { timeout: 5000 })).toBeInTheDocument();
  });

  it("shows a failed read with its log, and a busy refusal on Check now", async () => {
    mockFetch({
      ["GET " + path]: { body: { updates: 0, stale: false, task: { kind: "inspect", state: "failed", error: "Error: Error establishing a database connection", log: "PHP Warning: x" } } },
      ["POST " + path + "/refresh"]: { status: 409, body: { error: { code: "wordpress_busy", message: "busy" } } },
    });
    const user = userEvent.setup();
    render(<WordPressOverviewCard site="blog" />);

    expect(await screen.findByText(/could not be read: Error: Error establishing/)).toBeInTheDocument();
    expect(screen.getByText("PHP Warning: x")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Check now" }));
    expect(await screen.findByText(/Another WordPress run/)).toBeInTheDocument();
  });
});
