// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { applyLabel, BulkPanel, selectColumn, SelectionBar, Table, useSelection } from ".";
import type { BulkItem } from "../bulk";

type Row = { name: string };

function List({ rows, shown }: { rows: Row[]; shown: Row[] }) {
  const sel = useSelection(rows.map((r) => r.name));
  const col = selectColumn(sel, shown, (r) => r.name, { all: "Select all sites", one: (r) => "Select " + r.name });
  return (
    <>
      <SelectionBar label="Selected sites" count={sel.picked.length} onClear={sel.clear}>
        <span>{sel.picked.join(",")}</span>
      </SelectionBar>
      <Table label="Sites" columns={[col, { key: "name", header: "Name", cell: (r: Row) => r.name }]} rows={shown} rowKey={(r) => r.name} />
    </>
  );
}

describe("selection", () => {
  const rows = [{ name: "alpha" }, { name: "beta" }, { name: "gamma" }];

  it("selects only the rows shown with the header box", async () => {
    render(<List rows={rows} shown={rows.slice(0, 2)} />);
    expect(screen.queryByRole("region", { name: "Selected sites" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("checkbox", { name: "Select all sites" }));
    const bar = screen.getByRole("region", { name: "Selected sites" });
    expect(bar).toHaveTextContent("2 selected");
    expect(bar).toHaveTextContent("alpha,beta");
    await userEvent.click(screen.getByRole("checkbox", { name: "Select all sites" }));
    expect(screen.queryByRole("region", { name: "Selected sites" })).not.toBeInTheDocument();
  });

  it("shows a half state and clears", async () => {
    render(<List rows={rows} shown={rows} />);
    await userEvent.click(screen.getByRole("checkbox", { name: "Select beta" }));
    expect(screen.getByRole("checkbox", { name: "Select all sites" })).toHaveProperty("indeterminate", true);
    await userEvent.click(screen.getByRole("button", { name: "Clear selection" }));
    expect(screen.getByRole("checkbox", { name: "Select beta" })).not.toBeChecked();
  });

  it("drops rows that are gone", async () => {
    const { rerender } = render(<List rows={rows} shown={rows} />);
    await userEvent.click(screen.getByRole("checkbox", { name: "Select all sites" }));
    rerender(<List rows={rows.slice(1)} shown={rows.slice(1)} />);
    expect(screen.getByRole("region", { name: "Selected sites" })).toHaveTextContent("beta,gamma");
  });

  it("names how many rows an action fits", () => {
    expect(applyLabel("Purge page cache", 3, 5)).toBe("Purge page cache (3/5)");
    expect(applyLabel("Purge page cache", 5, 5)).toBe("Purge page cache");
  });
});

const items: BulkItem<string>[] = [
  { key: "a", label: "alpha", row: "a" },
  { key: "b", label: "beta", row: "b" },
  { key: "c", label: "gamma", row: "c", skip: "page cache is off" },
];

describe("BulkPanel", () => {
  it("runs at once without a confirmation and reports each item", async () => {
    const run = vi.fn(async (r: string) => {
      if (r === "b") throw new Error("boom");
    });
    const onClose = vi.fn();
    const onFinished = vi.fn();
    render(<BulkPanel title="Purge page cache" items={items} run={run} errorText={(e) => (e as Error).message} onClose={onClose} onFinished={onFinished} auditLink />);
    const panel = screen.getByRole("region", { name: "Purge page cache" });
    expect(await within(panel).findByText("1 done, 1 skipped, 1 failed, 0 not started")).toBeInTheDocument();
    expect(run).toHaveBeenCalledTimes(2);
    expect(onFinished).toHaveBeenCalledOnce();
    expect(within(panel).getByText("boom")).toBeInTheDocument();
    expect(within(panel).getByText("page cache is off")).toBeInTheDocument();
    expect(within(panel).getByRole("link", { name: "Show in audit log" }).getAttribute("href")).toMatch(/^#\/audit\?bulk=[A-Za-z0-9_-]{22}$/);

    // Trying again runs only the failed item.
    run.mockImplementation(async () => undefined);
    await userEvent.click(within(panel).getByRole("button", { name: "Try again for 1 failed" }));
    expect(await within(panel).findByText("1 done, 0 skipped, 0 failed, 0 not started")).toBeInTheDocument();
    expect(run).toHaveBeenLastCalledWith("b");
    await userEvent.click(within(panel).getByRole("button", { name: "Close" }));
    expect(onClose).toHaveBeenCalledWith([]);
  });

  it("waits for the typed confirmation, with the words highlighted", async () => {
    const run = vi.fn(async () => undefined);
    const onClose = vi.fn();
    render(<BulkPanel title="Delete databases" items={items.slice(0, 2)} run={run} errorText={() => "?"} confirm="2 databases" confirmButton="Delete 2 databases" onClose={onClose} />);
    expect(screen.getByText("2 databases", { selector: "code.ui-confirm-phrase" })).toBeInTheDocument();
    expect(screen.getByText("alpha")).toBeInTheDocument();
    const go = screen.getByRole("button", { name: "Delete 2 databases" });
    expect(go).toBeDisabled();
    await userEvent.type(screen.getByRole("textbox"), "2 database");
    expect(go).toBeDisabled();
    expect(run).not.toHaveBeenCalled();
    await userEvent.type(screen.getByRole("textbox"), "s");
    await userEvent.click(go);
    expect(await screen.findByText("2 done, 0 skipped, 0 failed, 0 not started")).toBeInTheDocument();
    expect(run).toHaveBeenCalledTimes(2);
  });

  it("cancels without running", async () => {
    const run = vi.fn(async () => undefined);
    const onClose = vi.fn();
    render(<BulkPanel title="Delete databases" items={items} run={run} errorText={() => "?"} confirm="3 databases" onClose={onClose} />);
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onClose).toHaveBeenCalledWith([]);
    expect(run).not.toHaveBeenCalled();
  });
});
