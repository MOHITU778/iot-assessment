import { latLngBounds } from "leaflet";
import { useEffect, useRef } from "react";
import { MapContainer, TileLayer, useMap } from "react-leaflet";
import { useShallow } from "zustand/react/shallow";
import { STALE_AFTER_MS } from "../lib/config";
import { useNow } from "../hooks/useNow";
import { useTelemetryStore } from "../store";
import { DeviceMarker } from "./DeviceMarker";

export function DeviceMap() {
  const devices = useTelemetryStore(useShallow((s) => Object.values(s.devices)));
  const selectedId = useTelemetryStore((s) => s.selectedId);
  const select = useTelemetryStore((s) => s.select); // stable reference → memoised markers stay memoised
  const now = useNow(2_000);

  return (
    <MapContainer center={[22, 79]} zoom={5} className="map" preferCanvas={false} worldCopyJump>
      <TileLayer
        attribution='&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a> contributors'
        url="https://{s}.tile.openstreetmap.org/{z}/{x}/{y}.png"
      />
      <FitToDevicesOnce points={devices.map((d) => [d.lat, d.lon] as [number, number])} />
      {devices.map((d) => (
        <DeviceMarker
          key={d.id}
          id={d.id}
          lat={d.lat}
          lon={d.lon}
          temperatureC={d.temperatureC}
          humidityPct={d.humidityPct}
          stale={now - d.ts > STALE_AFTER_MS}
          selected={d.id === selectedId}
          onSelect={select}
        />
      ))}
    </MapContainer>
  );
}

/**
 * Frame the devices the first time they appear, then never again — re-fitting
 * on every update would yank the viewport away from wherever the user panned.
 */
function FitToDevicesOnce({ points }: { points: [number, number][] }) {
  const map = useMap();
  const done = useRef(false);
  useEffect(() => {
    if (done.current || points.length === 0) return;
    done.current = true;
    if (points.length === 1) map.setView(points[0], 8);
    else map.fitBounds(latLngBounds(points), { padding: [80, 80], maxZoom: 9 });
  }, [map, points]);
  return null;
}
