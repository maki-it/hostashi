// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { SiteDiskWarningsCard } from "./DiskWarnings";
import { percentProblem } from "./diskWarnings";
import { defaultDiskWarnings, diskTone } from "./OverviewSites";
import { mockFetch } from "./test-utils";

const defaults = { enabled: true, warning: 80, critical: 95, mail: 90 };

describe("percentProblem", () => {
  it("wants whole numbers from 1 to 100, warning at or below critical", () => {
    expect(percentProblem({ warning: "80", critical: "95", mail: "90" })).toBe("");
    expect(percentProblem({ warning: "95", critical: "95", mail: "100" })).toBe("");
    expect(percentProblem({ warning: "0", critical: "95", mail: "90" })).toBe("range");
    expect(percentProblem({ warning: "80", critical: "101", mail: "90" })).toBe("range");
    expect(percentProblem({ warning: "8.5", critical: "95", mail: "90" })).toBe("range");
    expect(percentProblem({ warning: "80", critical: "95", mail: "" })).toBe("range");
    expect(percentProblem({ warning: "96", critical: "95", mail: "90" })).toBe("order");
  });
});

describe("diskTone", () => {
  it("follows the site disk warnings", () => {
    expect(diskTone(null)).toBeNull();
    expect(diskTone(79, defaultDiskWarnings)).toBeNull();
    expect(diskTone(80, defaultDiskWarnings)).toBe("warn");
    expect(diskTone(95, defaultDiskWarnings)).toBe("err");
    expect(diskTone(60, { enabled: true, warning: 50, critical: 60 })).toBe("err");
    expect(diskTone(120, { enabled: false, warning: 80, critical: 95 })).toBeNull();
  });
});

describe("SiteDiskWarningsCard", () => {
  it("saves other thresholds", async () => {
    const calls = mockFetch({
      "GET /api/v1/settings/site-disk-warnings": { body: { ...defaults, defaults } },
      "PUT /api/v1/settings/site-disk-warnings": { body: { enabled: true, warning: 85, critical: 98, mail: 95, defaults } },
    });
    render(<SiteDiskWarningsCard />);

    const card = await screen.findByRole("region", { name: "Site disk warnings" });
    const save = await within(card).findByRole("button", { name: "Save" });
    expect(save).toBeDisabled();
    expect(within(card).getByRole("button", { name: "Reset to defaults" })).toBeDisabled();

    const user = userEvent.setup();
    const warning = within(card).getByLabelText("Warning from (%)");
    await user.clear(warning);
    await user.type(warning, "99");
    expect(within(card).getByText("The warning must not be above the critical level.")).toBeInTheDocument();
    expect(save).toBeDisabled();

    await user.clear(warning);
    await user.type(warning, "85");
    const critical = within(card).getByLabelText("Critical from (%)");
    await user.clear(critical);
    await user.type(critical, "98");
    const mail = within(card).getByLabelText("Email from (%)");
    await user.clear(mail);
    await user.type(mail, "95");
    await user.click(save);

    expect(await within(card).findByText("Saved. Warning from 85 %, critical from 98 %, email from 95 %.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ enabled: true, warning: 85, critical: 98, mail: 95 });
    expect(within(card).getByRole("button", { name: "Reset to defaults" })).toBeEnabled();
  });

  it("turns the warnings off and keeps the numbers", async () => {
    const calls = mockFetch({
      "GET /api/v1/settings/site-disk-warnings": { body: { ...defaults, defaults } },
      "PUT /api/v1/settings/site-disk-warnings": { body: { ...defaults, enabled: false, defaults } },
    });
    render(<SiteDiskWarningsCard />);

    const card = await screen.findByRole("region", { name: "Site disk warnings" });
    const user = userEvent.setup();
    await user.click(await within(card).findByRole("checkbox", { name: "Warn when a site fills its limits" }));
    expect(within(card).getByText(/no site shows a disk or database warning/)).toBeInTheDocument();
    expect(within(card).getByLabelText("Warning from (%)")).toBeDisabled();

    await user.click(within(card).getByRole("button", { name: "Save" }));
    expect(await within(card).findByText("Saved. Site disk warnings are off.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ enabled: false, warning: 80, critical: 95, mail: 90 });
    expect(card).toHaveTextContent("Off");
  });
});
