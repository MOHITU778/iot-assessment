import { useMemo } from "react";
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import { CHART_GAP_MS, HISTORY_WINDOW_MS } from "../lib/config";
import { withGaps } from "../lib/series";
import type { Point } from "../types";

const timeFmt = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const fullFmt = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit" });

interface Props {
  points: Point[];
  now: number;
}

/**
 * Fixed [now − 1h, now] time axis so the chart visibly slides, and so a device
 * with only a few minutes of data isn't stretched across the full width.
 * Animations are off: with a new point every 5 s, tweening just looks like jitter.
 */
export function TemperatureChart({ points, now }: Props) {
  const data = useMemo(() => withGaps(points, CHART_GAP_MS), [points]);
  const domain = useMemo(() => [now - HISTORY_WINDOW_MS, now] as [number, number], [now]);
  const ticks = useMemo(() => {
    const step = 10 * 60 * 1000;
    const first = Math.ceil(domain[0] / step) * step;
    return Array.from({ length: 6 }, (_, i) => first + i * step).filter((t) => t <= domain[1]);
  }, [domain]);

  return (
    <ResponsiveContainer width="100%" height={260}>
      <LineChart data={data} margin={{ top: 8, right: 16, bottom: 0, left: -8 }}>
        <CartesianGrid strokeDasharray="3 3" stroke="var(--grid)" />
        <XAxis
          dataKey="t"
          type="number"
          scale="time"
          domain={domain}
          ticks={ticks}
          allowDataOverflow
          tickFormatter={(t: number) => timeFmt.format(t)}
          stroke="var(--muted)"
          fontSize={12}
        />
        <YAxis
          dataKey="temperatureC"
          domain={[(min: number) => Math.floor(min - 0.5), (max: number) => Math.ceil(max + 0.5)]}
          allowDecimals={false}
          unit="°"
          stroke="var(--muted)"
          fontSize={12}
          width={48}
        />
        <Tooltip
          labelFormatter={(t: number) => fullFmt.format(t)}
          formatter={(v: number) => [`${v.toFixed(2)} °C`, "Temperature"]}
          contentStyle={{ background: "var(--panel)", border: "1px solid var(--border)", borderRadius: 8 }}
        />
        <Line
          type="monotone"
          dataKey="temperatureC"
          stroke="var(--accent)"
          strokeWidth={2}
          dot={false}
          connectNulls={false}
          isAnimationActive={false}
        />
      </LineChart>
    </ResponsiveContainer>
  );
}
