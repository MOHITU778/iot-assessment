import type { Tooltip as LeafletTooltip } from "leaflet";
import { memo, useEffect, useMemo, useRef } from "react";
import { CircleMarker, Tooltip } from "react-leaflet";

interface Props {
  id: string;
  lat: number;
  lon: number;
  temperatureC: number;
  humidityPct: number;
  stale: boolean;
  selected: boolean;
  onSelect: (id: string) => void;
}

/**
 * Flicker-free marker:
 *  - CircleMarker is an SVG path; react-leaflet applies prop changes via
 *    setStyle/setLatLng on the *existing* layer, never remove + re-add.
 *    (A <Marker> with a changing divIcon would replace its DOM node each time.)
 *  - The bubble is a permanent Tooltip whose children are portalled into the
 *    existing tooltip node, so only the text nodes change on each update.
 *  - memo() + primitive props: a reading for sensor-002 doesn't re-render sensor-001.
 */
export const DeviceMarker = memo(function DeviceMarker(p: Props) {
  const tooltipRef = useRef<LeafletTooltip>(null);
  const center = useMemo<[number, number]>(() => [p.lat, p.lon], [p.lat, p.lon]);
  const pathOptions = useMemo(
    () => ({
      color: p.selected ? "#1d4ed8" : "#ffffff",
      weight: p.selected ? 3 : 2,
      fillColor: p.stale ? "#9ca3af" : temperatureColor(p.temperatureC),
      fillOpacity: 0.95,
    }),
    [p.selected, p.stale, p.temperatureC],
  );
  const { onSelect, id } = p;
  const handlers = useMemo(() => ({ click: () => onSelect(id) }), [onSelect, id]);

  // Leaflet positions a tooltip from its size when opened; re-centre it when
  // the text (and therefore width) changes. update() only moves the node.
  useEffect(() => {
    tooltipRef.current?.update();
  }, [p.temperatureC, p.humidityPct, p.stale]);

  return (
    <CircleMarker center={center} radius={9} pathOptions={pathOptions} eventHandlers={handlers} bubblingMouseEvents={false}>
      <Tooltip ref={tooltipRef} permanent direction="top" offset={[0, -10]} className="bubble-tooltip" interactive={false}>
        <div className={`bubble${p.stale ? " bubble--stale" : ""}${p.selected ? " bubble--selected" : ""}`} aria-label={`${p.id} readings`}>
          <span className="bubble__id">{p.id}</span>
          <span className="bubble__values">
            <span>🌡 {p.temperatureC.toFixed(1)}°C</span>
            <span>💧 {p.humidityPct.toFixed(1)}%</span>
          </span>
        </div>
      </Tooltip>
    </CircleMarker>
  );
});

/** Cold → hot colour ramp for the marker fill. */
function temperatureColor(t: number): string {
  if (t < 15) return "#3b82f6";
  if (t < 22) return "#10b981";
  if (t < 28) return "#f59e0b";
  if (t < 34) return "#f97316";
  return "#ef4444";
}
