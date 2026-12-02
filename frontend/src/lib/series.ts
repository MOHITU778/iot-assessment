import type { Point } from "../types";

/**
 * Merge two point lists into one sorted, de-duplicated series restricted to
 * [now - windowMs, ∞). Handles three realities of the live feed:
 *  - live points that arrive while history is loading (overlap → dedupe by t),
 *  - QoS-1 redeliveries (same t twice),
 *  - out-of-order arrivals after a reconnect (sort).
 */
export function mergeSeries(a: Point[], b: Point[], now: number, windowMs: number): Point[] {
  const cutoff = now - windowMs;
  const byT = new Map<number, Point>();
  for (const p of a) if (p.t >= cutoff) byT.set(p.t, p);
  for (const p of b) if (p.t >= cutoff) byT.set(p.t, p);
  return [...byT.values()].sort((x, y) => x.t - y.t);
}

/** Drop points that slid out of the window. Returns the same array when nothing changed (avoids re-renders). */
export function trimSeries(points: Point[], now: number, windowMs: number): Point[] {
  const cutoff = now - windowMs;
  let i = 0;
  while (i < points.length && points[i].t < cutoff) i++;
  return i === 0 ? points : points.slice(i);
}

export type ChartPoint = { t: number; temperatureC: number | null };

/** Insert a null between points further apart than maxGapMs so the line breaks at outages. */
export function withGaps(points: Point[], maxGapMs: number): ChartPoint[] {
  const out: ChartPoint[] = [];
  for (let i = 0; i < points.length; i++) {
    if (i > 0 && points[i].t - points[i - 1].t > maxGapMs) {
      out.push({ t: points[i - 1].t + 1, temperatureC: null });
    }
    out.push(points[i]);
  }
  return out;
}
