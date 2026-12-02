/** Rolling window shown in the drill-down chart. */
export const HISTORY_WINDOW_MS = 60 * 60 * 1000;

/** Expected publish interval of devices. */
export const PUBLISH_INTERVAL_MS = 5_000;

/** A device with no reading for this long is shown as stale (3 missed samples). */
export const STALE_AFTER_MS = 3 * PUBLISH_INTERVAL_MS;

/** Gaps longer than this break the chart line instead of interpolating across an outage. */
export const CHART_GAP_MS = 3 * PUBLISH_INTERVAL_MS;
