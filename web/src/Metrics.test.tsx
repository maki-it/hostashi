// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { setLanguage } from "./i18n";
import { MetricsCard } from "./Metrics";
import { metricsUrl } from "./metrics";
import { mockFetch } from "./test-utils";

describe("metricsUrl", () => {
  it("adds /metrics to the panel's origin", () => {
    expect(metricsUrl("https://panel.example.com")).toBe("https://panel.example.com/metrics");
    expect(metricsUrl("https://panel.example.com:8443/")).toBe("https://panel.example.com:8443/metrics");
  });
});

describe("MetricsCard", () => {
  it("switches the endpoint on and shows where to scrape", async () => {
    const calls = mockFetch({
      "GET /api/v1/settings/metrics": { body: { enabled: false } },
      "PUT /api/v1/settings/metrics": { body: { enabled: true } },
    });
    render(<MetricsCard origin="https://panel.example.com" />);

    const card = await screen.findByRole("region", { name: "Metrics" });
    const sw = await within(card).findByRole("switch", { name: "Serve /metrics" });
    expect(sw).not.toBeChecked();
    expect(card).toHaveTextContent("Off");
    expect(within(card).queryByText("https://panel.example.com/metrics")).toBeNull();
    expect(within(card).getByRole("link", { name: "documentation" })).toHaveAttribute("href", "https://hostashi.com/docs/Metrics/");

    await userEvent.setup().click(sw);
    expect(await within(card).findByText("Metrics are on.")).toBeInTheDocument();
    expect(within(card).getByRole("switch", { name: "Serve /metrics" })).toBeChecked();
    expect(within(card).getByText("https://panel.example.com/metrics")).toBeInTheDocument();
    expect(card).toHaveTextContent("metrics:read");
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ enabled: true });
  });

  it("switches it off again", async () => {
    mockFetch({
      "GET /api/v1/settings/metrics": { body: { enabled: true } },
      "PUT /api/v1/settings/metrics": { body: { enabled: false } },
    });
    render(<MetricsCard origin="https://panel.example.com" />);
    const sw = await screen.findByRole("switch", { name: "Serve /metrics" });
    expect(sw).toBeChecked();
    await userEvent.setup().click(sw);
    expect(await screen.findByText("Metrics are off. /metrics answers 404.")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Serve /metrics" })).not.toBeChecked();
  });

  it("shows a failed change and keeps the old state", async () => {
    mockFetch({
      "GET /api/v1/settings/metrics": { body: { enabled: false } },
      "PUT /api/v1/settings/metrics": { status: 403, body: { error: { code: "forbidden", message: "your role does not allow this" } } },
    });
    render(<MetricsCard origin="https://panel.example.com" />);
    await userEvent.setup().click(await screen.findByRole("switch", { name: "Serve /metrics" }));
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    expect(screen.getByRole("switch", { name: "Serve /metrics" })).not.toBeChecked();
  });

  it("speaks German", async () => {
    setLanguage("de");
    mockFetch({ "GET /api/v1/settings/metrics": { body: { enabled: true } } });
    render(<MetricsCard origin="https://panel.example.com" />);
    expect(await screen.findByRole("switch", { name: "/metrics bereitstellen" })).toBeChecked();
    expect(screen.getByRole("region", { name: "Metriken" })).toHaveTextContent("Kontoseite");
  });
});
