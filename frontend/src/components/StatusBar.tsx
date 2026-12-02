import { useNow } from "../hooks/useNow";
import { STALE_AFTER_MS } from "../lib/config";
import { useTelemetryStore } from "../store";

const labels = { connecting: "Connecting…", open: "Live", reconnecting: "Reconnecting…" } as const;

export function StatusBar() {
  const connection = useTelemetryStore((s) => s.connection);
  const latencyMs = useTelemetryStore((s) => s.latencyMs);
  const now = useNow(2_000);
  const counts = useTelemetryStore((s) => {
    const all = Object.values(s.devices);
    return `${all.filter((d) => now - d.ts <= STALE_AFTER_MS).length}/${all.length}`;
  });

  return (
    <header className="statusbar">
      <h1>IoT Telemetry Monitor</h1>
      <div className="statusbar__items">
        <span title="Devices reporting within the last 15 s / all known devices">Active devices: {counts}</span>
        <span title="Simulator publish → browser receipt (moving average)">
          E2E latency: {latencyMs === null ? "—" : `${Math.round(latencyMs)} ms`}
        </span>
        <span className={`pill pill--${connection}`}>
          <span className="dot" /> {labels[connection]}
        </span>
      </div>
    </header>
  );
}
