/** A telemetry reading as pushed over SSE (device payload + backend receive time). */
export interface Reading {
  device_id: string;
  timestamp: string; // RFC3339, device clock
  temperature_c: number;
  humidity_pct: number;
  location: { latitude: number; longitude: number };
  received_at: string; // RFC3339, backend clock
}

/** GET /api/devices row. */
export interface DeviceDTO {
  device_id: string;
  latitude: number;
  longitude: number;
  temperature_c: number;
  humidity_pct: number;
  first_seen: string;
  last_seen: string;
}

/** Normalised per-device state held in the store. */
export interface DeviceState {
  id: string;
  lat: number;
  lon: number;
  temperatureC: number;
  humidityPct: number;
  /** Device timestamp of the latest reading, epoch ms. */
  ts: number;
}

export interface Point {
  t: number; // epoch ms
  temperatureC: number;
}

export interface HistoryResponse {
  device_id: string;
  window: string;
  from: string;
  to: string;
  points: { t: string; temperature_c: number; humidity_pct: number }[];
}

export type ConnectionState = "connecting" | "open" | "reconnecting";
