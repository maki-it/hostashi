// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { HostashiUsage } from "./HostashiUsage";
import type { SelfPart } from "./services";
import { mockFetch } from "./test-utils";

const part = (p: Partial<SelfPart> & Pick<SelfPart, "part">): SelfPart => ({ cpu: 0, cpuMax: 0, mem: 0, memMax: 0, units: 1, ...p });

const point = (at: string, jobs: number) => ({
  at,
  parts: [
    part({ part: "panel", cpu: 4, cpuMax: 6, mem: 60 << 20, memMax: 64 << 20 }),
    part({ part: "agent", cpu: 2, cpuMax: 2, mem: 30 << 20, memMax: 30 << 20 }),
    part({ part: "jobs", cpu: jobs, cpuMax: jobs, mem: 10 << 20, memMax: 10 << 20, units: jobs > 0 ? 2 : 0 }),
  ],
});

describe("HostashiUsage", () => {
  it("lists the parts now with a total and draws the range", async () => {
    mockFetch({
      "GET /api/v1/dashboard/hostashi?range=1h": {
        body: { range: "1h", step: 15, cpus: 4, points: [point("2026-12-10T10:00:00Z", 0), point("2026-12-10T10:00:15Z", 94)] },
      },
    });
    render(<HostashiUsage />);

    const card = await screen.findByRole("region", { name: "Hostashi's own use, last hour" });
    expect(within(card).getByText(/whole server \(4 cores\)/)).toBeInTheDocument();
    const table = within(card).getByRole("table", { name: "Hostashi's processes now" });
    const rows = within(table).getAllByRole("row");
    // Header, panel, agent, jobs, total; no database tool while it does not run.
    expect(rows).toHaveLength(5);
    expect(rows[1]).toHaveTextContent("Panel (web and API)1.0 % (0.04 cores)60 MiB");
    expect(rows[3]).toHaveTextContent("Background jobs (2 running)");
    expect(rows[3]).toHaveTextContent("(0.94 cores)");
    // 100 % of one core on a server of four is 25 %.
    expect(rows[4]).toHaveTextContent("Total25 % (1.0 core)100 MiB");
    expect(within(card).queryByText(/Adminer/)).not.toBeInTheDocument();
  });

  it("switches the range and says when there is nothing yet", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/dashboard/hostashi?range=1h": { body: { range: "1h", step: 15, cpus: 1, points: [] } },
      "GET /api/v1/dashboard/hostashi?range=30d": { body: { range: "30d", step: 3600, cpus: 1, points: [point("2026-12-01T00:00:00Z", 0)] } },
    });
    render(<HostashiUsage />);

    expect(await screen.findByText(/The first values come within a minute/)).toBeInTheDocument();
    expect(screen.getByText(/whole server \(1 core\)/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "30d" }));
    expect(await screen.findByRole("region", { name: "Hostashi's own use, last 30 days" })).toBeInTheDocument();
    expect(screen.getByText("Background jobs (0 running)")).toBeInTheDocument();
  });

  it("shows an error from the panel", async () => {
    mockFetch({ "GET /api/v1/dashboard/hostashi?range=1h": { status: 403, body: { error: "forbidden", message: "admins only" } } });
    render(<HostashiUsage />);

    expect(await screen.findByRole("alert")).toBeInTheDocument();
  });
});
