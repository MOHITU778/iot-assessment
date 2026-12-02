import { useEffect } from "react";
import { fetchDevices } from "../api";
import { telemetryBus } from "../lib/telemetryBus";
import { useTelemetryStore } from "../store";
import type { Reading } from "../types";

/**
 * Owns the single SSE connection for the app.
 *
 * EventSource retries on its own after network errors, but gives up for good
 * (readyState CLOSED) if the server answers with an HTTP error — e.g. a 502
 * from nginx while the backend restarts. We handle that case with our own
 * capped exponential backoff.
 */
export function useTelemetryStream() {
  useEffect(() => {
    const { applyReading, applyDevices, setConnection } = useTelemetryStore.getState();
    let es: EventSource | null = null;
    let retryTimer: number | undefined;
    let attempt = 0;
    let disposed = false;
    let everOpened = false;

    const loadDevices = () =>
      fetchDevices()
        .then(applyDevices)
        .catch((err) => console.warn("device list fetch failed", err));

    const connect = () => {
      es = new EventSource("/api/stream");

      es.onopen = () => {
        attempt = 0;
        setConnection("open");
        if (everOpened) {
          // We may have missed readings while disconnected: let charts backfill.
          telemetryBus.emit({ type: "reconnected" });
        }
        everOpened = true;
        void loadDevices();
      };

      // Latest reading per device; may overlap with live events (store dedupes).
      es.addEventListener("snapshot", (e) => {
        const readings = JSON.parse((e as MessageEvent).data) as Reading[];
        readings.forEach((r) => applyReading(r, false));
      });

      es.addEventListener("telemetry", (e) => {
        const r = JSON.parse((e as MessageEvent).data) as Reading;
        applyReading(r, true);
        telemetryBus.emit({ type: "reading", reading: r });
      });

      es.onerror = () => {
        if (disposed) return;
        setConnection("reconnecting");
        if (es?.readyState === EventSource.CLOSED) {
          es.close();
          const delay = Math.min(30_000, 1_000 * 2 ** attempt++);
          retryTimer = window.setTimeout(connect, delay);
        }
      };
    };

    connect();
    return () => {
      disposed = true;
      window.clearTimeout(retryTimer);
      es?.close();
    };
  }, []);
}
