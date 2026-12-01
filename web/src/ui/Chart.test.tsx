// SPDX-License-Identifier: AGPL-3.0-or-later

import { render, screen, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { LineChart, peak, snap, type Series } from "./Chart";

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

describe("peak", () => {
  it("finds the highest point of all series", () => {
    expect(
      peak([
        { label: "In", values: [1, 7, null] },
        { label: "Out", values: [3, 2, 9] },
      ]),
    ).toEqual({ index: 2, series: 1, value: 9 });
  });

  it("is null when there is nothing above zero", () => {
    expect(peak(one([0, null, 0]))).toBeNull();
    expect(peak([])).toBeNull();
  });
});

describe("LineChart", () => {
  const times = ["2026-12-01T18:00:00Z", "2026-12-01T18:00:15Z", "2026-12-01T18:00:30Z"];

  it("names the highest point above the plot, with the series of two", () => {
    render(
      <LineChart
        title="Traffic"
        times={times}
        format={(v) => `${v} B/s`}
        series={[
          { label: "In", values: [1, 2, 1] },
          { label: "Out", values: [0, 16, 0] },
        ]}
      />,
    );
    const note = screen.getByText(/Peak 16 B\/s ·/);
    expect(within(note).getByRole("img", { name: "Out" })).toBeInTheDocument();
  });

  it("shows no peak for a flat zero line", () => {
    render(<LineChart title="CPU" times={times} format={(v) => `${v} %`} max={100} series={[{ label: "CPU", values: [0, 0, 0] }]} />);
    expect(screen.queryByText(/Peak/)).not.toBeInTheDocument();
  });
});
