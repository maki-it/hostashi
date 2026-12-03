// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { neverBlockWidth } from "./fail2ban";
import { NeverBlockCard } from "./NeverBlock";
import { mockFetch } from "./test-utils";

const base = { maxEntries: 100, maxNote: 100, minBits4: 16, minBits6: 32 };

describe("neverBlockWidth", () => {
  it("reads the family and prefix length", () => {
    expect(neverBlockWidth("198.51.100.7")).toEqual({ family: "v4", bits: 32 });
    expect(neverBlockWidth(" 203.0.113.0/24 ")).toEqual({ family: "v4", bits: 24 });
    expect(neverBlockWidth("2001:db8::/48")).toEqual({ family: "v6", bits: 48 });
    expect(neverBlockWidth("2001:db8::1")).toEqual({ family: "v6", bits: 128 });
    expect(neverBlockWidth("office")).toBeNull();
    expect(neverBlockWidth("198.51.100.7/33")).toBeNull();
    expect(neverBlockWidth("")).toBeNull();
  });
});

describe("NeverBlockCard", () => {
  it("adds my address with a note and saves", async () => {
    const user = userEvent.setup();
    const onUnblocked = vi.fn();
    const calls = mockFetch({
      "GET /api/v1/firewall/never-block": { body: { ...base, entries: [], yourAddress: "198.51.100.7" } },
      "PUT /api/v1/firewall/never-block": (body) => ({
        body: { ...base, entries: (body as { entries: unknown[] }).entries, yourAddress: "198.51.100.7", unblocked: ["198.51.100.7"] },
      }),
    });
    render(<NeverBlockCard onUnblocked={onUnblocked} />);

    const save = await screen.findByRole("button", { name: "Save" });
    expect(save).toBeDisabled();
    expect(screen.getByText(/Only the server itself is never blocked/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Add my address 198.51.100.7" }));
    // Once on the list, the button goes away.
    expect(screen.queryByRole("button", { name: "Add my address 198.51.100.7" })).not.toBeInTheDocument();
    const row = screen.getByRole("listitem", { name: "Entry 1" });
    expect(within(row).getByLabelText("IP address or range")).toHaveValue("198.51.100.7");
    await user.type(within(row).getByLabelText("Note"), "Office");

    await user.click(save);
    expect(await screen.findByText("The list is saved and fail2ban uses it now.")).toBeInTheDocument();
    expect(screen.getByText("198.51.100.7 was blocked and is unblocked now.")).toBeInTheDocument();
    expect(calls.find((c) => c.method === "PUT")?.body).toEqual({ entries: [{ address: "198.51.100.7", note: "Office" }] });
    expect(onUnblocked).toHaveBeenCalledOnce();
    expect(save).toBeDisabled();
  });

  it("warns about wide ranges and shows what the server refuses", async () => {
    const user = userEvent.setup();
    mockFetch({
      "GET /api/v1/firewall/never-block": { body: { ...base, entries: [{ address: "203.0.113.0/24", note: "VPN" }] } },
      "PUT /api/v1/firewall/never-block": {
        status: 422,
        body: { error: { code: "never_block_rejected", message: "never-block entry rejected: 127.0.0.1 is loopback, which is never blocked anyway" } },
      },
    });
    render(<NeverBlockCard />);

    await user.click(await screen.findByRole("button", { name: "Add entry" }));
    const input = within(screen.getByRole("listitem", { name: "Entry 2" })).getByLabelText("IP address or range");

    await user.type(input, "10.0.0.0/8");
    expect(screen.getByText("This range is too wide. Use at least /16.")).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, "10.20.0.0/16");
    expect(screen.getByText(/A wide range: nobody in it is ever blocked/)).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, "office");
    expect(screen.getByText(/Enter an IPv4 or IPv6 address/)).toBeInTheDocument();

    await user.clear(input);
    await user.type(input, "127.0.0.1");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/The list was not saved: .*127\.0\.0\.1 is loopback/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Remove entry 2" }));
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
  });
});
