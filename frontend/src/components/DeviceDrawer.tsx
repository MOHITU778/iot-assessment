import { lazy, Suspense, useEffect, useMemo } from "react";
import { useDeviceHistory } from "../hooks/useDeviceHistory";
import { useNow } from "../hooks/useNow";
import { STALE_AFTER_MS } from "../lib/config";
import { useTelemetryStore } from "../store";

// Recharts is ~150 kB gzipped and only needed after a click: load it on demand
// so the map (the first thing users see) renders sooner.
const TemperatureChart = lazy(() => import("./TemperatureChart").then((m) => ({ default: m.TemperatureChart })));

export function DeviceDrawer() {
  const selectedId = useTelemetryStore((s) => s.selectedId);
  const select = useTelemetryStore((s) => s.select);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && select(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [select]);

  return (
    <aside className={`drawer${selectedId ? " drawer--open" : ""}`} aria-hidden={!selectedId}>
      {/* key: remount per device so history state never leaks between devices */}
      {selectedId && <DrawerContent key={selectedId} deviceId={selectedId} onClose={() => select(null)} />}
    </aside>
  );
}

function DrawerContent({ deviceId, onClose }: { deviceId: string; onClose: () => void }) {
  const device = useTelemetryStore((s) => s.devices[deviceId]);
  const { points, loading, error } = useDeviceHistory(deviceId);
  const now = useNow(1_000);

  const stats = useMemo(() => {
    if (points.length === 0) return null;
    let min = Infinity, max = -Infinity, sum = 0;
    for (const p of points) {
      min = Math.min(min, p.temperatureC);
      max = Math.max(max, p.temperatureC);
      sum += p.temperatureC;
    }
    return { min, max, avg: sum / points.length };
  }, [points]);

  if (!device) return null;
  const ageS = Math.max(0, Math.round((now - device.ts) / 1000));
  const stale = now - device.ts > STALE_AFTER_MS;

  return (
    <div className="drawer__inner">
      <header className="drawer__header">
        <div>
          <h2>{device.id}</h2>
          <p className="muted">
            {device.lat.toFixed(4)}, {device.lon.toFixed(4)}
          </p>
        </div>
        <button className="icon-btn" onClick={onClose} aria-label="Close panel">
          ✕
        </button>
      </header>

      <section className="readings">
        <div className="reading">
          <span className="reading__label">Temperature</span>
          <span className="reading__value">{device.temperatureC.toFixed(2)} °C</span>
        </div>
        <div className="reading">
          <span className="reading__label">Humidity</span>
          <span className="reading__value">{device.humidityPct.toFixed(2)} %</span>
        </div>
        <div className="reading">
          <span className="reading__label">Last update</span>
          <span className={`reading__value${stale ? " warn" : ""}`}>{ageS}s ago</span>
        </div>
      </section>

      <section>
        <h3>Temperature — last hour</h3>
        {error && <p className="error">History unavailable: {error}. Showing live data only.</p>}
        {loading && points.length === 0 ? (
          <div className="chart-placeholder">Loading history…</div>
        ) : points.length === 0 ? (
          <div className="chart-placeholder">No readings in the last hour.</div>
        ) : (
          <Suspense fallback={<div className="chart-placeholder">Loading chart…</div>}>
            <TemperatureChart points={points} now={now} />
          </Suspense>
        )}
        {stats && (
          <p className="muted stats">
            {points.length} samples · min {stats.min.toFixed(1)}° · avg {stats.avg.toFixed(1)}° · max {stats.max.toFixed(1)}°
          </p>
        )}
      </section>
    </div>
  );
}
