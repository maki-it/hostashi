// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Site } from "./sites";
import { mockFetch } from "./test-utils";
import { WordPressCronCard } from "./WordPressCron";

const site = { name: "blog", disabled: false } as Site;
const path = "/api/v1/sites/blog/wordpress/cron";

describe("WordPressCronCard", () => {
  it("turns the cron job off and waits for the state", async () => {
    const calls = mockFetch({ ["PUT " + path]: { status: 202, body: { kind: "cron-off", state: "running" } } });
    const reload = vi.fn(async () => {});
    const user = userEvent.setup();
    const { rerender } = render(<WordPressCronCard site={site} cron={{ enabled: true, jobId: 7 }} reload={reload} />);

    expect(screen.getByText("Cron job")).toBeInTheDocument();
    const sw = screen.getByRole("switch", { name: "Run them from a cron job instead of WP-Cron" });
    expect(sw).toBeChecked();
    await user.click(sw);

    expect(calls).toContainEqual({ method: "PUT", path, body: { enabled: false } });
    expect(await screen.findByText("Being changed …")).toBeInTheDocument();
    expect(sw).not.toBeChecked();
    expect(sw).toBeDisabled();

    rerender(<WordPressCronCard site={site} cron={{ enabled: false }} reload={reload} />);
    expect(await screen.findByText("WP-Cron")).toBeInTheDocument();
    expect(screen.getByRole("switch")).toBeEnabled();
  });

  it("names a paused job and a busy site", async () => {
    mockFetch({ ["PUT " + path]: { status: 409, body: { error: { code: "wordpress_busy", message: "busy" } } } });
    const user = userEvent.setup();
    render(<WordPressCronCard site={site} cron={{ enabled: true, jobId: 7, paused: true }} reload={async () => {}} />);

    expect(screen.getByText("Cron job paused")).toBeInTheDocument();
    expect(screen.getByText(/do not run until you resume it/)).toBeInTheDocument();
    await user.click(screen.getByRole("switch"));
    expect(await screen.findByText(/Another WordPress run of this site is going on/)).toBeInTheDocument();
    expect(screen.getByRole("switch")).toBeChecked();
  });
});
