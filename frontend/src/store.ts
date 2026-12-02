import { create } from "zustand";
import type { ConnectionState, DeviceDTO, DeviceState, Reading } from "./types";

interface TelemetryState {
  devices: Record<string, DeviceState>;
  selectedId: string | null;
  connection: ConnectionState;
  /** Exponential moving average of simulator-publish → browser-receive latency. */
  latencyMs: number | null;
  applyReading: (r: Reading, measureLatency: boolean) => void;
  applyDevices: (list: DeviceDTO[]) => void;
  select: (id: string | null) => void;
  setConnection: (c: ConnectionState) => void;
}

export const useTelemetryStore = create<TelemetryState>()((set) => ({
  devices: {},
  selectedId: null,
  connection: "connecting",
  latencyMs: null,

  applyReading: (r, measureLatency) =>
    set((s) => {
      const ts = Date.parse(r.timestamp);
      const prev = s.devices[r.device_id];
      let latencyMs = s.latencyMs;
      if (measureLatency) {
        const sample = Date.now() - ts;
        latencyMs = latencyMs === null ? sample : latencyMs * 0.8 + sample * 0.2;
      }
      // Ignore stale/duplicate readings (QoS-1 redelivery, snapshot overlap).
      // Returning the same `devices` object means no map marker re-renders.
      if (prev && prev.ts >= ts) return { latencyMs };
      return {
        latencyMs,
        devices: {
          ...s.devices,
          [r.device_id]: {
            id: r.device_id,
            lat: r.location.latitude,
            lon: r.location.longitude,
            temperatureC: r.temperature_c,
            humidityPct: r.humidity_pct,
            ts,
          },
        },
      };
    }),

  applyDevices: (list) =>
    set((s) => {
      const devices = { ...s.devices };
      for (const d of list) {
        const ts = Date.parse(d.last_seen);
        if (devices[d.device_id] && devices[d.device_id].ts >= ts) continue;
        devices[d.device_id] = {
          id: d.device_id,
          lat: d.latitude,
          lon: d.longitude,
          temperatureC: d.temperature_c,
          humidityPct: d.humidity_pct,
          ts,
        };
      }
      return { devices };
    }),

  select: (selectedId) => set({ selectedId }),
  setConnection: (connection) => set({ connection }),
}));
