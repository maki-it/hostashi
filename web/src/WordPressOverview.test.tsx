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
    {
      name: "hello",
      title: "Hello Dolly",
      status: "inactive",
      version: "1.7.2",
    },
    {
      name: "akismet",
      title: "Akismet Anti-spam",
      status: "active",
      version: "5.3",
      update: "5.4",
      autoUpdate: true,
    },
  ],
  themes: [
    {
      name: "twentytwentyfive",
      title: "Twenty Twenty-Five",
      status: "active",
      version: "1.2",
    },
  ],
};

describe("WordPressOverviewCard", () => {
  it("shows the version, the updates and the plugins with an update first", async () => {
    mockFetch({
      ["GET " + path]: {
        body: {
          overview,
          checked: "2026-11-29T08:00:00Z",
          updates: 2,
          stale: false,
          task: { kind: "inspect", state: "succeeded" },
        },
      },
    });
    render(<WordPressOverviewCard site="blog" />);

    expect(await screen.findByText("7.1.4")).toBeInTheDocument();
    expect(screen.getByText("Update to 7.1.5")).toBeInTheDocument();
    expect(screen.getByText(/2 updates waiting/)).toBeInTheDocument();
    const plugins = screen.getByRole("table", { name: "Plugins" });
    const rows = within(plugins).getAllByRole("row");
    expect(rows[1]).toHaveTextContent("Akismet Anti-spam");
    expect(rows[1]).toHaveTextContent("5.4");
    expect(within(rows[1]!).getByText("On")).toBeInTheDocument();
    expect(rows[2]).toHaveTextContent("Inactive");
    expect(within(screen.getByRole("table", { name: "Themes" })).getByText("Twenty Twenty-Five")).toBeInTheDocument();
  });

  it("reads again by itself when the overview is stale, and polls while it runs", async () => {
    let n = 0;
    const calls = mockFetch({
      ["GET " + path]: () =>
        n++ === 0
          ? { body: { updates: 0, stale: true, task: { state: "none" } } }
          : {
              body: {
                overview,
                checked: "2026-11-29T08:00:00Z",
                updates: 2,
                stale: false,
                task: { kind: "inspect", state: "succeeded" },
              },
            },
      ["POST " + path + "/refresh"]: {
        status: 202,
        body: { kind: "inspect", state: "running" },
      },
    });
    render(<WordPressOverviewCard site="blog" />);

    expect(await screen.findByText(/Reading WordPress/)).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")).toHaveLength(1);
    expect(await screen.findByText("7.1.4", {}, { timeout: 5000 })).toBeInTheDocument();
  });

  it("shows a failed read with its log, and a busy refusal on Check now", async () => {
    mockFetch({
      ["GET " + path]: {
        body: {
          updates: 0,
          stale: false,
          task: {
            kind: "inspect",
            state: "failed",
            error: "Error: Error establishing a database connection",
            log: "PHP Warning: x",
          },
        },
      },
      ["POST " + path + "/refresh"]: {
        status: 409,
        body: { error: { code: "wordpress_busy", message: "busy" } },
      },
    });
    const user = userEvent.setup();
    render(<WordPressOverviewCard site="blog" />);

    expect(await screen.findByText(/could not be read: Error: Error establishing/)).toBeInTheDocument();
    expect(screen.getByText("PHP Warning: x")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Check now" }));
    expect(await screen.findByText(/Another WordPress run/)).toBeInTheDocument();
  });

  it("updates one plugin or everything, and shows the result per item", async () => {
    const calls = mockFetch({
      ["GET " + path]: {
        body: {
          overview,
          checked: "2026-11-29T08:00:00Z",
          updates: 2,
          stale: false,
          task: { kind: "inspect", state: "succeeded" },
        },
      },
      ["POST /api/v1/sites/blog/wordpress/update"]: {
        status: 202,
        body: { kind: "update", state: "running" },
      },
      ["GET /api/v1/sites/blog/wordpress/dumps"]: { body: { dumps: [] } },
    });
    const user = userEvent.setup();
    render(<WordPressOverviewCard site="blog" />);

    await user.click(await screen.findByRole("checkbox", { name: "Select Akismet Anti-spam" }));
    await user.click(screen.getByRole("checkbox", { name: "Select Hello Dolly" }));
    const bar = screen.getByRole("region", { name: "Selected Plugins" });
    expect(bar).toHaveTextContent("2 selected");
    // Only akismet has an update.
    await user.click(within(bar).getByRole("button", { name: "Update 1" }));
    expect(await screen.findByText(/Writing a dump of the database/)).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")[0]?.body).toEqual({ plugins: ["akismet"] });
    expect(screen.getByRole("button", { name: "Update all 2" })).toBeDisabled();
    expect(screen.queryByRole("region", { name: "Selected Plugins" })).not.toBeInTheDocument();
  });

  it("sends core and all plugins for Update all", async () => {
    const calls = mockFetch({
      ["GET " + path]: {
        body: {
          overview,
          checked: "2026-11-29T08:00:00Z",
          updates: 2,
          stale: false,
          task: { kind: "inspect", state: "succeeded" },
        },
      },
      ["POST /api/v1/sites/blog/wordpress/update"]: {
        status: 202,
        body: { kind: "update", state: "running" },
      },
    });
    const user = userEvent.setup();
    render(<WordPressOverviewCard site="blog" />);

    await user.click(await screen.findByRole("button", { name: "Update all 2" }));
    expect(calls.filter((c) => c.method === "POST")[0]?.body).toEqual({
      core: true,
      plugins: ["all"],
    });
  });

  it("shows a finished update with a failed item", async () => {
    mockFetch({
      ["GET " + path]: {
        body: {
          overview,
          checked: "2026-11-29T08:00:00Z",
          updates: 1,
          stale: false,
          task: {
            kind: "update",
            state: "failed",
            error: "1 of 2 updates failed",
            update: {
              dump: "20261129T100000Z-before-update.sql",
              items: [
                {
                  kind: "core",
                  name: "wordpress",
                  oldVersion: "7.1.4",
                  newVersion: "7.1.5",
                },
                { kind: "plugin", name: "akismet", error: "Download failed" },
              ],
            },
          },
        },
      },
    });
    render(<WordPressOverviewCard site="blog" />);

    expect(await screen.findByText("1 of 2 updates failed.")).toBeInTheDocument();
    expect(screen.getByText("not updated: Download failed")).toBeInTheDocument();
    expect(screen.getByText("7.1.5")).toBeInTheDocument();
  });

  it("restores a dump only after the site's name was typed", async () => {
    const calls = mockFetch({
      ["GET " + path]: {
        body: {
          overview,
          checked: "2026-11-29T08:00:00Z",
          updates: 2,
          stale: false,
          task: { kind: "update", state: "succeeded" },
        },
      },
      ["GET /api/v1/sites/blog/wordpress/dumps"]: {
        body: {
          dumps: [
            {
              name: "20261129T100000Z-before-update.sql",
              time: "2026-11-29T10:00:00Z",
              size: 2048,
            },
          ],
        },
      },
      ["POST /api/v1/sites/blog/wordpress/dumps/20261129T100000Z-before-update.sql/restore"]: { status: 202, body: { kind: "restore", state: "running" } },
    });
    const user = userEvent.setup();
    render(<WordPressOverviewCard site="blog" />);

    const table = await screen.findByRole("table", { name: "Database dumps" });
    expect(within(table).getByText("2 KiB")).toBeInTheDocument();
    await user.click(within(table).getByRole("button", { name: "Restore" }));
    expect(screen.getByText("blog", { selector: "code" })).toHaveClass("ui-confirm-phrase");
    const submit = screen.getByRole("button", { name: "Restore database" });
    expect(submit).toBeDisabled();
    await user.type(screen.getByRole("textbox"), "blog");
    await user.click(submit);
    expect(await screen.findByText("Restoring the database …")).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")[0]?.body).toEqual({
      confirm: "blog",
    });
  });

  it("turns auto-updates on only for the selected rows that have them off", async () => {
    const calls = mockFetch({
      ["GET " + path]: {
        body: {
          overview,
          checked: "2026-11-29T08:00:00Z",
          updates: 2,
          stale: false,
          task: { kind: "inspect", state: "succeeded" },
        },
      },
      ["POST /api/v1/sites/blog/wordpress/auto-updates"]: {
        status: 202,
        body: { kind: "auto-updates", state: "running" },
      },
    });
    const user = userEvent.setup();
    render(<WordPressOverviewCard site="blog" />);

    await user.click(await screen.findByRole("checkbox", { name: "Select all Plugins" }));
    const bar = screen.getByRole("region", { name: "Selected Plugins" });
    await user.click(within(bar).getByRole("button", { name: "Turn auto-updates on" }));
    expect(await screen.findByText("Changing the auto-updates …")).toBeInTheDocument();
    expect(calls.filter((c) => c.method === "POST")[0]?.body).toEqual({
      plugins: ["hello"],
      enable: true,
    });
  });
});
