import type { DeviceDTO, HistoryResponse, Point } from "./types";

async function getJSON<T>(url: string, signal?: AbortSignal): Promise<T> {
  const res = await fetch(url, { signal, headers: { Accept: "application/json" } });
  if (!res.ok) {
    const body = await res.json().catch(() => ({}));
    throw new Error(body.error ?? `${res.status} ${res.statusText}`);
  }
  return res.json() as Promise<T>;
}

export const fetchDevices = (signal?: AbortSignal) => getJSON<DeviceDTO[]>("/api/devices", signal);

export async function fetchHistory(deviceId: string, window: string, signal?: AbortSignal): Promise<Point[]> {
  const res = await getJSON<HistoryResponse>(
    `/api/devices/${encodeURIComponent(deviceId)}/telemetry?window=${encodeURIComponent(window)}`,
    signal,
  );
  return res.points.map((p) => ({ t: Date.parse(p.t), temperatureC: p.temperature_c }));
}
