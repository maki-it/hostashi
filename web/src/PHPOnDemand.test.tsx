// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { PHPOnDemandCard } from "./PHPOnDemand";
import { mockFetch } from "./test-utils";

describe("PHPOnDemandCard", () => {
  it("switches PHP on demand on and off", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/settings/php-on-demand": { body: { onDemand: false } },
      "PUT /api/v1/settings/php-on-demand": (b) => ({ body: b }),
    });
    render(<PHPOnDemandCard />);
    const sw = await screen.findByRole("switch", { name: /Start the PHP of every site on its first request/ });
    expect(sw).not.toBeChecked();
    await user.click(sw);
    expect(await screen.findByText("PHP now starts on demand, except on sites set to keep running.")).toBeInTheDocument();
    expect(sw).toBeChecked();
    expect(calls.at(-1)).toEqual({ method: "PUT", path: "/api/v1/settings/php-on-demand", body: { onDemand: true } });
    await user.click(sw);
    expect(await screen.findByText("PHP now keeps running, except on sites set to start on demand.")).toBeInTheDocument();
    expect(sw).not.toBeChecked();
  });

  it("explains a failed switch and keeps the old state", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/settings/php-on-demand": { body: { onDemand: false } },
      "PUT /api/v1/settings/php-on-demand": { status: 502, body: { error: { code: "unavailable", message: "agent unavailable" } } },
    });
    render(<PHPOnDemandCard />);
    const sw = await screen.findByRole("switch");
    await user.click(sw);
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(sw).not.toBeChecked();
  });
});
