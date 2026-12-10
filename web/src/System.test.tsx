// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { System } from "./System";
import { hostnameError, panelVersion, pinsDate, releaseUrl, uptime, versionLabel, waitForPanel, type SystemInfo } from "./system";
import { mockFetch } from "./test-utils";

const info: SystemInfo = {
  hostname: "web2",
  transientHostname: "web2",
  timezone: "UTC",
  time: "2026-11-22T12:00:00Z",
  uptimeSeconds: 3 * 86400 + 4 * 3600,
  ntpSynchronized: true,
  rebootRequired: true,
  rebootPackages: ["linux-image-6.12"],
  cloudInit: true,
};

const zones = { zones: ["Europe/Berlin", "UTC"] };

describe("panel version", () => {
  it("reads the version from the health answer, also when degraded", async () => {
    mockFetch({ "GET /api/v1/health": { body: { status: "ok", version: "0.4.0" } } });
    expect(await panelVersion()).toBe("0.4.0");
    mockFetch({ "GET /api/v1/health": { status: 503, body: { status: "degraded", version: "0.4.0" } } });
    expect(await panelVersion()).toBe("0.4.0");
  });

  it("gives up quietly", async () => {
    mockFetch({ "GET /api/v1/health": { body: { status: "ok" } } });
    expect(await panelVersion()).toBe("");
    mockFetch({ "GET /api/v1/health": { body: { version: 4 } } });
    expect(await panelVersion()).toBe("");
    mockFetch({});
    expect(await panelVersion()).toBe("");
  });

  it("labels releases with a v", () => {
    expect(versionLabel("0.4.0")).toBe("v0.4.0");
    expect(versionLabel("1.2.3-rc.1")).toBe("v1.2.3-rc.1");
    expect(versionLabel("dev")).toBe("dev");
    // A released version links to its notes, a dev build to all releases.
    const rel = "https://github.com/maki-it/hostashi/releases";
    expect(releaseUrl("0.7.0")).toBe(rel + "/tag/v0.7.0");
    expect(releaseUrl("1.2.3-rc.1")).toBe(rel + "/tag/v1.2.3-rc.1");
    expect(releaseUrl("0.7.1-dev+abc1234")).toBe(rel);
    expect(releaseUrl("dev")).toBe(rel);
  });
});

describe("system helpers", () => {
  it("checks hostnames like the server", () => {
    expect(hostnameError("web2")).toBe("");
    expect(hostnameError("web2.example.org")).toBe("");
    expect(hostnameError("")).not.toBe("");
    expect(hostnameError("Web2")).not.toBe("");
    expect(hostnameError("web2.")).not.toBe("");
    expect(hostnameError("web_2")).not.toBe("");
    expect(hostnameError("10.0.0.1")).not.toBe("");
    expect(hostnameError("a".repeat(65))).not.toBe("");
  });

  it("reads the date of the runtime pins", () => {
    expect(pinsDate("20261127050000")).toContain("2026");
    expect(pinsDate("2026-11-27")).toBe("");
  });

  it("formats the uptime", () => {
    expect(uptime(59)).toBe("0 min");
    expect(uptime(3 * 3600 + 120)).toBe("3 h 2 min");
    expect(uptime(2 * 86400 + 5 * 3600)).toBe("2 d 5 h");
  });

  it("waits for the panel to go down and come back", async () => {
    const answers = [true, true, false, false, true];
    const phases: string[] = [];
    const ok = await waitForPanel({
      sleep: () => Promise.resolve(),
      ping: () => Promise.resolve(answers.shift() ?? true),
      onPhase: (p) => phases.push(p),
    });
    expect(ok).toBe(true);
    expect(phases).toEqual(["going-down", "starting"]);
    expect(answers).toHaveLength(0);
  });

  it("gives up after the timeout", async () => {
    const ok = await waitForPanel({ interval: 1000, maxDown: 0, timeout: 5000, sleep: () => Promise.resolve(), ping: () => Promise.resolve(false) });
    expect(ok).toBe(false);
  });
});

describe("System", () => {
  it("switches automatic updates", async () => {
    const updates = {
      installed: "0.12.0",
      available: "0.13.0",
      update: true,
      auto: false,
      listedAt: "2026-11-26T06:00:00Z",
      runtimes: "20261127050000",
      runtimesAuto: true,
    };
    const calls = mockFetch({
      "GET /api/v1/system": { body: { ...info, updates } },
      "GET /api/v1/system/timezones": { body: zones },
      "PUT /api/v1/system/auto-update": { body: { ...info, updates: { ...updates, auto: true } } },
    });
    render(<System />);

    const card = await screen.findByRole("region", { name: "Updates" });
    expect(card).toHaveTextContent("Update available");
    expect(within(card).getByRole("link", { name: "v0.13.0" })).toHaveAttribute("href", releaseUrl("0.13.0"));
    const sw = within(card).getByRole("switch", { name: "Automatic updates" });
    expect(sw).not.toBeChecked();
    expect(within(card).getByText("Node.js and Python patches").nextElementSibling).toHaveTextContent("Automatic");
    await userEvent.setup().click(sw);
    expect(await screen.findByText(/Automatic updates are on/)).toBeInTheDocument();
    expect(within(card).getByRole("switch", { name: "Automatic updates" })).toBeChecked();
    expect(calls.some((c) => c.method === "PUT" && c.path === "/api/v1/system/auto-update" && JSON.stringify(c.body) === '{"on":true}')).toBe(true);
  });

  it("shows the operating system, processors, memory and public addresses", async () => {
    const host = {
      os: "Debian GNU/Linux 13 (trixie)",
      kernel: "6.12.48+deb13-amd64",
      arch: "x86_64",
      cpus: 4,
      cpuModel: "AMD EPYC 9454P 48-Core Processor",
      memoryBytes: 8 * 1024 ** 3,
      ipv4: ["203.0.113.7"],
      ipv6: ["2001:db8::10", "2001:db8::11"],
      nat: false,
    };
    mockFetch({ "GET /api/v1/system": { body: { ...info, host } }, "GET /api/v1/system/timezones": { body: zones } });
    render(<System />);
    const card = await screen.findByRole("region", { name: "Server" });
    const fact = (label: string) => within(card).getByText(label).nextElementSibling;
    expect(fact("Operating system")).toHaveTextContent("Debian GNU/Linux 13 (trixie) Kernel 6.12.48+deb13-amd64 · x86_64");
    expect(fact("vCPUs / cores")).toHaveTextContent("4 AMD EPYC 9454P 48-Core Processor");
    expect(fact("Memory")).toHaveTextContent("8 GiB");
    expect(within(card).getByRole("button", { name: "Copy 203.0.113.7" })).toBeInTheDocument();
    expect(within(card).getByRole("button", { name: "Copy 2001:db8::11" })).toBeInTheDocument();
    expect(within(card).queryByText("Behind NAT")).toBeNull();
  });

  it("says when the server is behind NAT or has no address", async () => {
    const host = { os: "", kernel: "", arch: "", cpus: 0, memoryBytes: 0, ipv4: [], ipv6: [], nat: true };
    mockFetch({ "GET /api/v1/system": { body: { ...info, host } }, "GET /api/v1/system/timezones": { body: zones } });
    render(<System />);
    const card = await screen.findByRole("region", { name: "Server" });
    const fact = (label: string) => within(card).getByText(label).nextElementSibling;
    expect(fact("Operating system")).toHaveTextContent("Unknown");
    expect(fact("Public IPv4")).toHaveTextContent("Behind NAT");
    expect(fact("Public IPv6")).toHaveTextContent("None on the server");
  });

  it("has no updates card without the package", async () => {
    mockFetch({ "GET /api/v1/system": { body: info }, "GET /api/v1/system/timezones": { body: zones } });
    render(<System />);
    await screen.findByRole("region", { name: "Server" });
    expect(screen.queryByRole("region", { name: "Updates" })).toBeNull();
  });

  it("shows the server's settings and the pending reboot", async () => {
    mockFetch({ "GET /api/v1/system": { body: info }, "GET /api/v1/system/timezones": { body: zones } });
    render(<System />);

    const server = await screen.findByRole("region", { name: "Server" });
    expect(server).toHaveTextContent("web2");
    expect(server).toHaveTextContent("3 d 4 h");
    expect(server).toHaveTextContent("Reboot needed");
    expect(server).toHaveTextContent("linux-image-6.12");
    // The cloud-init note belongs to changing the hostname.
    expect(screen.queryByText(/cloud-init is installed/)).toBeNull();
    await userEvent.setup().click(within(server).getByRole("button", { name: "Change hostname" }));
    expect(screen.getByText(/cloud-init is installed/)).toBeInTheDocument();
  });

  it("holds the panel's certificate and real IP", async () => {
    mockFetch({
      "GET /api/v1/system": { body: info },
      "GET /api/v1/system/timezones": { body: zones },
      "GET /api/v1/panel/tls": {
        body: { enabled: true, domain: "panel.example.com", active: true, domains: ["panel.example.com"], notAfter: "2099-01-01T00:00:00Z", source: "letsencrypt", certSource: "letsencrypt" },
      },
      "GET /api/v1/panel/tls/certificate": {
        body: { certificate: { domains: ["panel.example.com"], issuer: "R11", notBefore: "2026-11-01T00:00:00Z", notAfter: "2099-01-01T00:00:00Z", fingerprint: "ab12cd", trusted: true } },
      },
      "GET /api/v1/settings/panel-real-ip": {
        body: { realIp: {}, headers: ["X-Forwarded-For"], cloudflare: [], cloudflareDate: "2026-11-22", maxRanges: 256 },
      },
      "GET /api/v1/dashboard/hostashi?range=1h": { body: { range: "1h", step: 15, cpus: 2, points: [] } },
    });
    render(<System query={new URLSearchParams({ tab: "panel" })} />);

    expect(await screen.findByRole("region", { name: "Panel certificate (panel.example.com)" })).toBeInTheDocument();
    expect(await screen.findByRole("region", { name: "Real IP of the panel" })).toBeInTheDocument();
    expect(await screen.findByRole("region", { name: "Hostashi's own use, last hour" })).toBeInTheDocument();
    expect(screen.getByRole("tab", { name: "Panel" })).toHaveAttribute("aria-selected", "true");
    // The server's own cards wait on their tab.
    expect(screen.queryByRole("region", { name: "Reboot" })).not.toBeInTheDocument();
  });

  it("keeps the tab in the address and falls back to the server tab", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/system": { body: info },
      "GET /api/v1/system/timezones": { body: zones },
    });
    const onQuery = vi.fn();
    const { rerender } = render(<System query={new URLSearchParams({ tab: "nonsense" })} onQuery={onQuery} />);

    expect(screen.getByRole("tab", { name: "Server" })).toHaveAttribute("aria-selected", "true");
    expect(await screen.findByRole("region", { name: "Reboot" })).toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Logs & virus scan" }));
    expect(onQuery).toHaveBeenLastCalledWith(new URLSearchParams({ tab: "logs" }));

    rerender(<System query={new URLSearchParams({ tab: "logs" })} onQuery={onQuery} />);
    expect(screen.queryByRole("region", { name: "Reboot" })).not.toBeInTheDocument();

    await user.click(screen.getByRole("tab", { name: "Server" }));
    expect(onQuery).toHaveBeenLastCalledWith(new URLSearchParams());
  });

  it("switches tabs without a router", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/system": { body: info },
      "GET /api/v1/system/timezones": { body: zones },
    });
    render(<System />);

    await screen.findByRole("region", { name: "Reboot" });
    await user.click(screen.getByRole("tab", { name: "Panel" }));
    expect(screen.getByRole("tab", { name: "Panel" })).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByRole("region", { name: "Reboot" })).not.toBeInTheDocument();
  });

  it("saves a valid hostname only", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/system": { body: info },
      "GET /api/v1/system/timezones": { body: zones },
      "PUT /api/v1/system/hostname": { body: { ...info, hostname: "web3", transientHostname: "web3" } },
    });
    render(<System />);

    await user.click(await screen.findByRole("button", { name: "Change hostname" }));
    const card = screen.getByRole("region", { name: "Hostname" });
    const input = within(card).getByLabelText("Hostname");
    const save = within(card).getByRole("button", { name: "Save hostname" });
    expect(save).toBeDisabled();

    await user.clear(input);
    await user.type(input, "Web3");
    expect(save).toBeDisabled();
    expect(card).toHaveTextContent("lowercase letters");

    await user.clear(input);
    await user.type(input, "web3");
    await user.click(save);

    expect(await screen.findByText("The hostname is now web3.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ hostname: "web3" });
    // The form closes after the save; the fact shows the new name.
    expect(screen.queryByRole("region", { name: "Hostname" })).toBeNull();
  });

  it("refuses an unknown time zone and saves a known one", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/system": { body: info },
      "GET /api/v1/system/timezones": { body: zones },
      "PUT /api/v1/system/timezone": { body: { ...info, timezone: "Europe/Berlin" } },
    });
    render(<System />);

    await user.click(await screen.findByRole("button", { name: "Change time zone" }));
    const card = screen.getByRole("region", { name: "Time zone" });
    const input = within(card).getByLabelText("Time zone");
    const save = within(card).getByRole("button", { name: "Save time zone" });

    await user.clear(input);
    await user.type(input, "Europe/Atlantis");
    expect(save).toBeDisabled();
    expect(card).toHaveTextContent("does not know this time zone");

    await user.clear(input);
    await user.type(input, "Europe/Berlin");
    expect(card).toHaveTextContent("would show");
    await user.click(save);

    expect(await screen.findByText("The time zone is now Europe/Berlin.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ zone: "Europe/Berlin" });
  });

  it("reboots only after the hostname is typed and waits for the panel", async () => {
    const user = userEvent.setup();
    const calls = mockFetch({
      "GET /api/v1/system": { body: info },
      "GET /api/v1/system/timezones": { body: zones },
      "POST /api/v1/system/reboot": { status: 202, body: { delaySeconds: 2 } },
    });
    let waited = false;
    render(
      <System
        wait={(o) => {
          waited = true;
          o.onPhase?.("starting");
          return Promise.resolve(true);
        }}
      />,
    );

    const card = await screen.findByRole("region", { name: "Reboot" });
    await user.click(within(card).getByRole("button", { name: /Reboot server/ }));
    const dialog = within(card).getByRole("alertdialog", { name: "Reboot web2?" });
    const go = within(dialog).getByRole("button", { name: "Reboot now" });
    expect(go).toBeDisabled();

    await user.type(within(dialog).getByLabelText("Type web2 to confirm"), "web3");
    expect(go).toBeDisabled();
    await user.clear(within(dialog).getByLabelText("Type web2 to confirm"));
    await user.type(within(dialog).getByLabelText("Type web2 to confirm"), "web2");
    await user.click(go);

    expect(await screen.findByText("The server is back.")).toBeInTheDocument();
    expect(waited).toBe(true);
    expect(calls.find((c) => c.method === "POST")?.body).toEqual({ confirm: "web2" });
  });
});
