import { useEffect, useState } from "react";
import { fetchHistory } from "../api";
import { HISTORY_WINDOW_MS } from "../lib/config";
import { mergeSeries, trimSeries } from "../lib/series";
import { telemetryBus } from "../lib/telemetryBus";
import type { Point } from "../types";

interface HistoryState {
  points: Point[];
  loading: boolean;
  error: string | null;
}

/**
 * Rolling 1-hour temperature series for one device: REST backfill + live SSE.
 *
 * Ordering matters: we subscribe to the live bus *before* issuing the fetch
 * and buffer what arrives meanwhile. Otherwise a reading published during the
 * request (and not yet flushed to the DB by the batch writer) would be in
 * neither source and leave a hole in the chart.
 */
export function useDeviceHistory(deviceId: string): HistoryState {
  const [state, setState] = useState<HistoryState>({ points: [], loading: true, error: null });

  useEffect(() => {
    let loaded = false;
    let pending: Point[] = [];
    let controller: AbortController | null = null;
    setState({ points: [], loading: true, error: null });

    const load = async () => {
      controller?.abort();
      const ctrl = (controller = new AbortController());
      try {
        const history = await fetchHistory(deviceId, "1h", ctrl.signal);
        if (ctrl.signal.aborted) return;
        const buffered = pending;
        pending = [];
        loaded = true;
        setState((s) => ({
          points: mergeSeries(mergeSeries(s.points, history, Date.now(), HISTORY_WINDOW_MS), buffered, Date.now(), HISTORY_WINDOW_MS),
          loading: false,
          error: null,
        }));
      } catch (err) {
        if (ctrl.signal.aborted) return;
        loaded = true; // still show live points even if backfill failed
        setState((s) => ({ ...s, loading: false, error: (err as Error).message }));
      }
    };

    const unsubscribe = telemetryBus.subscribe((e) => {
      if (e.type === "reconnected") {
        void load(); // backfill whatever we missed while offline
        return;
      }
      if (e.reading.device_id !== deviceId) return;
      const p: Point = { t: Date.parse(e.reading.timestamp), temperatureC: e.reading.temperature_c };
      if (!loaded) {
        pending.push(p);
        return;
      }
      setState((s) => ({ ...s, points: mergeSeries(s.points, [p], Date.now(), HISTORY_WINDOW_MS) }));
    });

    void load();

    // Slide the window even when no new data arrives (e.g. device offline).
    const trimTimer = window.setInterval(() => {
      setState((s) => {
        const points = trimSeries(s.points, Date.now(), HISTORY_WINDOW_MS);
        return points === s.points ? s : { ...s, points };
      });
    }, 10_000);

    return () => {
      unsubscribe();
      controller?.abort();
      window.clearInterval(trimTimer);
    };
  }, [deviceId]);

  return state;
}
