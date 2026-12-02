import { describe, expect, it } from "vitest";
import { mergeSeries, trimSeries, withGaps } from "./series";

const p = (t: number, temperatureC = t) => ({ t, temperatureC });

describe("mergeSeries", () => {
  it("dedupes, sorts and windows", () => {
    const merged = mergeSeries([p(10), p(30), p(1)], [p(20), p(30, 99)], 40, 35);
    expect(merged).toEqual([p(10), p(20), p(30, 99)]);
  });
});

describe("trimSeries", () => {
  it("returns the same array when nothing expires", () => {
    const pts = [p(10), p(20)];
    expect(trimSeries(pts, 20, 100)).toBe(pts);
  });
  it("drops expired points", () => {
    expect(trimSeries([p(1), p(2), p(50)], 60, 20)).toEqual([p(50)]);
  });
});

describe("withGaps", () => {
  it("inserts a null break across long gaps only", () => {
    const out = withGaps([p(0), p(5), p(100)], 15);
    expect(out.map((x) => x.temperatureC)).toEqual([0, 5, null, 100]);
  });
});
