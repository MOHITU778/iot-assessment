import type { Reading } from "../types";

/**
 * Tiny pub/sub for raw stream events. The store keeps only the *latest*
 * reading per device (what the map needs); components that need every
 * reading — the history chart — subscribe here instead, so the global store
 * doesn't grow per-device histories nobody is looking at.
 */
export type BusEvent = { type: "reading"; reading: Reading } | { type: "reconnected" };
type Listener = (e: BusEvent) => void;

const listeners = new Set<Listener>();

export const telemetryBus = {
  emit(e: BusEvent) {
    listeners.forEach((l) => l(e));
  },
  subscribe(l: Listener): () => void {
    listeners.add(l);
    return () => listeners.delete(l);
  },
};
