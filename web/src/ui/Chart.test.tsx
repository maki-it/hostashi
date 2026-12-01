// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { LineChart, peakAt, snap, summary, type Series } from "./Chart";

const one = (values: (number | null)[]): Series[] => [{ label: "Out", values }];

describe("snap", () => {
  it("moves to a spike next to the pointer", () => {
    const s = one([0, 0, 0, 16, 0, 0, 0]);
    expect(snap(s, 2, 1, 16)).toBe(3);
    expect(snap(s, 4, 1, 16)).toBe(3);
  });

  it("stays when the spike is outside the radius", () => {
    expect(snap(one([0, 0, 0, 0, 0, 16]), 1, 2, 16)).toBe(1);
  });

  it("stays on a smooth line where nothing stands out", () => {
    expect(snap(one([50, 51, 52, 53, 54]), 2, 2, 100)).toBe(2);
  });

  it("takes the closer of two equal spikes", () => {
    expect(snap(one([9, 0, 0, 0, 9, 0]), 3, 3, 9)).toBe(4);
  });

  it("looks at every series and skips gaps", () => {
    const s: Series[] = [
      { label: "In", values: [0, null, 0, 0] },
      { label: "Out", values: [0, null, 0, 8] },
    ];
    expect(snap(s, 1, 2, 8)).toBe(3);
    expect(snap(s, 0, 0, 8)).toBe(0);
  });

  it("stays put without a radius and reaches back from the last point", () => {
    expect(snap(one([0, 16]), 0, 0, 16)).toBe(0);
    expect(snap(one([16, 0]), 1, 5, 16)).toBe(0);
  });
});

describe("peakAt", () => {
  it("takes the peak, the value without one and null in a gap", () => {
    const s: Series = { label: "x", values: [1, 2, null, 4], peaks: [5, null, 9, 3] };
    expect([0, 1, 2, 3].map((i) => peakAt(s, i))).toEqual([5, 2, null, 4]);
  });
});

describe("summary", () => {
  it("averages the values and finds the highest peak", () => {
    expect(summary({ label: "x", values: [1, null, 3, 2], peaks: [1, null, 40, 2] })).toEqual({ avg: 2, peak: 40, index: 2 });
  });

  it("uses the values without peaks", () => {
    expect(summary({ label: "x", values: [0, 7, 7] })).toEqual({ avg: 14 / 3, peak: 7, index: 1 });
  });

  it("is null without any value", () => {
    expect(summary({ label: "x", values: [null, null] })).toBeNull();
    expect(summary({ label: "x", values: [] })).toBeNull();
    expect(summary({ label: "x", values: [0, 0], peaks: [0, 0] })).toBeNull();
  });
});

describe("snap with peaks", () => {
  it("snaps to a peak hidden in an average", () => {
    const s: Series[] = [{ label: "Out", values: [1, 1, 1, 1], peaks: [1, 1, 30, 1] }];
    expect(snap(s, 1, 1, 30)).toBe(2);
  });
});

describe("LineChart", () => {
  const times = ["2026-12-01T18:00:00Z", "2026-12-01T18:05:00Z", "2026-12-01T18:10:00Z"];

  it("names average and peak per series and both in the tooltip", async () => {
    render(
      <LineChart
        title="Traffic"
        times={times}
        format={(v) => `${v} B/s`}
        series={[
          { label: "In", values: [1, 2, 3] },
          { label: "Out", values: [0, 3, 0], peaks: [0, 16, 0] },
        ]}
      />,
    );
    expect(screen.getByText(/^Ø 2 B\/s · peak 3 B\/s \(/)).toBeInTheDocument();
    expect(screen.getByText(/^Ø 1 B\/s · peak 16 B\/s \(/)).toBeInTheDocument();
    const table = screen.getByRole("table");
    expect(within(table).getByText("Ø 3 B/s · peak 16 B/s")).toBeInTheDocument();
    expect(within(table).getAllByText("0 B/s")).toHaveLength(2);
  });

  it("draws a band only for a series with peaks", () => {
    const { container } = render(
      <LineChart
        title="Traffic"
        times={times}
        format={(v) => `${v}`}
        series={[
          { label: "In", values: [1, 2, 3] },
          { label: "Out", values: [0, 3, 0], peaks: [0, 16, 0] },
        ]}
      />,
    );
    expect(container.querySelectorAll(".ui-chart-band")).toHaveLength(1);
    // The axis reaches the highest peak, not only the highest average.
    expect(container.querySelector(".ui-chart-axis span")).toHaveTextContent("16");
  });

  it("shows no numbers for a series without values", () => {
    render(<LineChart title="CPU" times={times} format={(v) => `${v} %`} max={100} series={[{ label: "CPU", values: [null, null, null] }]} />);
    expect(screen.queryByText(/Ø/)).not.toBeInTheDocument();
  });
});
