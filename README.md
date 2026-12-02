# IoT Telemetry & Live Monitoring

End-to-end IoT telemetry platform: a multi-device **sensor simulator** publishes over MQTT, a **Go backend** validates, stores (TimescaleDB) and streams the data, and a **React dashboard** shows every device live on a map with a 1-hour temperature drill-down.

```
┌─────────────┐  MQTT (QoS 1)   ┌────────┐   subscribe    ┌──────────────────────────────┐   SQL    ┌─────────────┐
│  simulator  │ ──────────────► │ broker │ ─────────────► │ backend (Go)                 │ ───────► │ TimescaleDB │
│ 5 goroutines│ <prefix>/devices│ (EMQX/ │ <prefix>/      │ validate → SSE hub (instant) │  batch   │ hypertable  │
│ 1 conn each │ /<id>/telemetry │ local) │ devices/+/tele │          → batch writer      │  insert  └─────────────┘
└─────────────┘                 └────────┘                └──────────────┬───────────────┘
                                                                         │ REST + SSE
                                                           ┌─────────────▼───────────────┐
                                                           │ nginx → React (Leaflet map, │
                                                           │ live bubbles, 1h chart)     │
                                                           └─────────────────────────────┘
```

## How to run

### Prerequisites
- **Docker** with **Docker Compose v2** (`docker compose version` should work). Nothing else is needed: Go, Node and the database all run in containers.
- Free host ports: **3000** (dashboard), **8080** (backend API), **5433** (database). These can be changed in `.env`.

### Step 1: clone
```bash
git clone https://github.com/MOHITU778/iot-assessment.git
cd iot-assessment
```

### Step 2: start everything

**Option A: public MQTT broker (default, broker.emqx.io)**
```bash
docker compose up --build -d
```

**Option B: local MQTT broker (use this if your network blocks MQTT ports, e.g. office/corporate Wi-Fi)**
```bash
MQTT_BROKER_URL=tcp://mosquitto:1883 docker compose --profile local-broker up --build -d
# or simply:
make up-local
```

The first build takes about 1–3 minutes. A `.env` file is **optional**: every setting has a working default. To customise, run `cp .env.example .env` and edit it.

### Step 3: open the dashboard
**http://localhost:3000**

- Five sensors appear on the map within about 5 seconds. Each bubble shows live temperature and humidity.
- **Click a sensor** to open its live 1-hour temperature chart. Press Esc or ✕ to close it.
- The header shows active devices, end-to-end latency and the connection status (**Live**).

### Step 4: check it's healthy
```bash
docker compose ps                              # all services "Up", backend/db/frontend "(healthy)"
curl localhost:8080/readyz                     # {"database":"ok","mqtt":"connected",...,"status":"ok"}
curl localhost:8080/api/devices                # device list
curl "localhost:8080/api/devices/sensor-001/telemetry?window=1h"   # last hour of data
curl -N localhost:8080/api/stream              # live event stream (Ctrl-C to stop)
```

### Stop / reset
```bash
docker compose --profile local-broker down      # stop (data is kept)
docker compose --profile local-broker down -v   # stop and delete stored telemetry
```

### Troubleshooting
| Symptom | Cause / fix |
|---|---|
| Map loads but no sensors; `readyz` shows `"mqtt":"disconnected"`; simulator logs `broker unreachable` | Your network blocks outbound MQTT (1883/8883/8083/8000). Use **Option B** (local broker). |
| `port is already allocated` | Change `FRONTEND_HOST_PORT`, `BACKEND_HOST_PORT`, `DB_HOST_PORT` or `MOSQUITTO_HOST_PORT` in `.env`. |
| Want to see logs | `docker compose logs -f backend simulator` |
| Run the tests | `make test` (needs Go 1.24+ and Node 20 locally) |

Other entry points:

| Command | What it runs |
|---|---|
| `docker compose up --build simulator` | Part 1 only (simulator → broker) |
| `docker compose up --build db backend frontend` | Part 2 only |
| `make test` | Go unit tests (race detector) + frontend tests |
| `docker compose down -v` | Stop and delete the database volume |

## Repository layout

```
simulator/            Part 1 – Go device simulator
  internal/sim/         config, climate model (OU process + diurnal cycle), device runtime
backend/              Part 2 – Go service
  cmd/server/           wiring, graceful shutdown, `healthcheck` subcommand
  internal/telemetry/   payload schema + validation, topic parsing
  internal/ingest/      MQTT subscriber (reconnect/resubscribe) + batch DB writer
  internal/stream/      SSE fan-out hub with latest-state snapshot
  internal/store/       pgx pool, embedded idempotent migrations, queries
  internal/api/         REST + SSE handlers, middleware
frontend/             Part 2 – React + Vite + TypeScript, served by nginx
  src/hooks/            useTelemetryStream (SSE), useDeviceHistory (REST backfill + live merge)
  src/components/       DeviceMap, DeviceMarker, DeviceDrawer, TemperatureChart, StatusBar
  src/lib/series.ts     pure merge/trim/gap functions (unit tested)
docker-compose.yml    db, backend, frontend, simulator (+ optional mosquitto profile)
```

## Design decisions

### Real-time transport: Server-Sent Events
Data only flows server → browser, so WebSockets' bidirectionality buys nothing. SSE is plain HTTP: it passes through nginx with `proxy_buffering off`, multiplexes over HTTP/2, needs no client library, and `EventSource` reconnects on its own. The backend:
- **subscribes before taking the snapshot**, so nothing published in between is lost. The client discards anything not newer than what it already holds.
- sends a `snapshot` event (latest reading per device) on connect, so a fresh or reconnected tab is correct immediately.
- sends a `: ping` heartbeat every 15 s to keep idle proxies from closing the stream and to detect dead clients.
- **evicts slow clients** instead of blocking: each subscriber has a bounded buffer, and if it fills, that client is closed. Its browser reconnects and resyncs from the snapshot. One stalled tab can never delay ingestion.
- clears the server `WriteTimeout` for this request only, via `http.ResponseController`. The middleware implements `Unwrap()` so this and `Flush()` still reach the real writer.

### Latency path
`MQTT callback → validate → hub.Publish → SSE flush` happens before any database work. Persistence runs asynchronously through a buffered channel and a batch writer (flushes every 500 ms or 200 rows). Measured: ~1 ms broker → backend, and **~10–15 ms simulator publish → browser** on a local broker. The dashboard header shows this as a moving average.

### Go concurrency & resilience
- **Simulator:** one goroutine and **one MQTT connection per device**, so devices fail and reconnect independently, like real hardware. Start times are randomly offset so 5 devices don't publish in bursts. While disconnected, samples are skipped, not queued, because paho would otherwise buffer QoS-1 messages without limit and replay a stale burst.
- **Backend MQTT:** auto-reconnect with capped backoff. It **resubscribes in `OnConnect`** (required with clean sessions) and retries the subscribe until it succeeds. An explicit `Disconnect()` would permanently disable paho's auto-reconnect, which the AI-generated first draft got wrong. Client IDs carry a random suffix, so two instances on a shared public broker can't keep knocking each other off.
- **Never block the MQTT router goroutine:** `Writer.Enqueue` is a non-blocking send that sheds load (and counts drops) when full. A slow database therefore can't stall the client into keepalive timeouts.
- **Graceful shutdown order:** stop MQTT (no new input) → `hub.Close()` (SSE handlers return, so `Shutdown` doesn't hang on long-lived connections) → `http.Server.Shutdown` → writer drains the channel and does a final flush on its own deadline → close the DB pool.
- **Startup:** retries the DB with backoff. The TimescaleDB image passes `pg_isready` during its init-time server and then restarts, so `depends_on: service_healthy` alone isn't enough. Migrations are embedded, idempotent, and guarded by `pg_advisory_lock`.

### Database
TimescaleDB hypertable `telemetry(time, device_id, temperature_c, humidity_pct, latitude, longitude, received_at)` with 1-day chunks and 30-day retention.

- **One index, two jobs:** `UNIQUE (device_id, time DESC)`
  - serves the 1-hour query as an index range scan with chunk exclusion and no sort (`Index Scan Backward …` in `EXPLAIN`);
  - makes QoS-1 redeliveries idempotent via `ON CONFLICT DO NOTHING`.
- A small `devices` table holds latest state for `GET /api/devices`. Its upsert has `WHERE devices.last_seen < EXCLUDED.last_seen`, so a late, out-of-order message can't overwrite newer state.
- Readings and device upserts for one batch go in one transaction and one round trip (`pgx.Batch`).
- Falls back to plain PostgreSQL if the Timescale extension isn't available.

### Validation (shared public broker = untrusted input)
- Pointer fields distinguish *missing* from *zero*: 0 °C is valid, an absent field is not.
- Ranges: −60…70 °C, 0…100 %, valid lat/lon.
- RFC 3339 timestamp, at most 2 min in the future and 7 days in the past.
- `device_id` must match `^[A-Za-z0-9_-]{1,64}$` and **must equal the device id in the topic**, so a device can't publish as another one.
- 4 KB payload limit. Extra fields are allowed ("at minimum" schema).
- Timestamps are truncated to microseconds, so the value pushed live is byte-identical to the one Postgres returns later.

### React & map
- **No marker flicker:** devices are `CircleMarker`s (SVG paths updated via `setStyle`). A `<Marker>` with a changing `divIcon` would replace its DOM node on every update. The bubble is a permanent Leaflet `Tooltip` whose React children are portalled in, so only text nodes change. A headless-browser check confirms the bubble DOM nodes stay the same across updates.
- `tooltip.update()` runs when values change, because Leaflet positions tooltips from their width only when opened. Bubbles use tabular numbers so width barely changes anyway.
- **State:** a zustand store keeps only the *latest* reading per device and ignores readings that aren't newer. Markers are `memo`'d with primitive props, so an update for one device doesn't re-render the others.
  - Full per-reading history is not stored globally. The chart subscribes to a small event bus only while its drawer is open.
- **Chart:**
  - REST backfill plus live points. It subscribes before fetching and buffers live points that arrive mid-request, which closes the gap between "in DB" and "pushed live" caused by the async writer.
  - Merges are sorted and de-duplicated by timestamp.
  - The window slides every 10 s even with no new data.
  - Gaps longer than 3 intervals break the line instead of drawing a false straight segment.
  - Re-fetches after an SSE reconnect.
  - Animations are off.
  - Recharts is lazy-loaded since it's only needed after a click.
- Devices silent for more than 15 s (3 missed samples) turn grey ("stale"). The map fits all devices **once**, then never moves the user's viewport again.
- `EventSource` gives up permanently on an HTTP error (e.g. a 502 while the backend restarts), so the hook reconnects with its own capped exponential backoff in that case.

### Simulator data model
Temperature = site baseline (latitude-dependent) + diurnal sine on **local solar time** (from longitude, peak around 15:00) + an Ornstein–Uhlenbeck process (mean-reverting noise with a ~10 min correlation time). Relative humidity is anti-correlated with the temperature anomaly plus its own OU noise, clamped to 5–100 %. A unit test checks that successive 5 s samples never jump more than 1 °C or 4 %. Locations are uniform within a configurable bounding box. The default box (lat 18–26, lon 74–83, central India) is entirely on land, since a raw India bounding box would put sensors in the sea. `SIM_SEED` makes locations and weather reproducible.

## API

| Method & path | Description |
|---|---|
| `GET /api/devices` | All known devices with location, latest values, `first_seen`, `last_seen` |
| `GET /api/devices/{id}/telemetry?window=1h` | Readings in the rolling window (default `1h`, max `24h`), oldest first. `404` for unknown device, `400` for bad id/window |
| `GET /api/stream` | SSE: `snapshot` event (array of latest readings), then `telemetry` events (one reading each) |
| `GET /healthz` | Liveness |
| `GET /readyz` | Readiness: `503` if the DB is down; reports `mqtt` and `sse_subscribers`, and returns `"status":"degraded"` (still `200`) when only MQTT is down, because the history API still works and a broker outage shouldn't take the whole stack down |

Telemetry payload (published to `<MQTT_TOPIC_PREFIX>/devices/<device_id>/telemetry`):

```json
{ "device_id": "sensor-001", "timestamp": "2026-12-01T09:15:00.000Z",
  "temperature_c": 24.6, "humidity_pct": 58.2,
  "location": { "latitude": 12.9716, "longitude": 77.5946 } }
```

## Configuration

See [`.env.example`](.env.example) for every variable with comments. The main ones:

| Variable | Default | Used by |
|---|---|---|
| `MQTT_BROKER_URL` | `tcp://broker.emqx.io:1883` (`ssl://…:8883` for TLS) | both |
| `MQTT_TOPIC_PREFIX` | `iot-assessment/db0e9aae-…` | both |
| `MQTT_QOS` | `1` | both |
| `DEVICE_COUNT` | `5` (1–5 enforced) | simulator |
| `PUBLISH_INTERVAL` | `5s` | simulator |
| `BBOX_MIN_LAT/MAX_LAT/MIN_LON/MAX_LON` | `18 / 26 / 74 / 83` | simulator |
| `SIM_SEED` | `0` (random) | simulator |
| `INGEST_BATCH_SIZE`, `INGEST_FLUSH_INTERVAL` | `200`, `500ms` | backend |
| `FRONTEND_HOST_PORT`, `BACKEND_HOST_PORT`, `DB_HOST_PORT`, `MOSQUITTO_HOST_PORT` | `3000`, `8080`, `5433`, `1884` | compose |

## Demo checklist

- **Live latency:** shown in the header (publish → browser). Raw stream: `curl -N localhost:3000/api/stream`.
- **Broker resilience:** `docker compose --profile local-broker stop mosquitto`.
  - `/readyz` changes to `degraded`, the UI badge shows *Reconnecting…* as bubbles go grey, and the simulator logs one warning per device.
  - After `start mosquitto`, the backend reconnects and resubscribes on its own.
- **Graceful shutdown:** `docker compose stop backend` logs `shutdown signal received` → `shutdown complete`, with buffered readings flushed.
- **Validation:** publish a bad payload (e.g. `docker compose exec mosquitto mosquitto_pub -t '<prefix>/devices/x/telemetry' -m '{}'`) and read the `rejected telemetry` log line, which lists every problem.
- **Index usage:**
  ```bash
  docker compose exec db psql -U iot -d iot -c "SET enable_seqscan=off; EXPLAIN SELECT * FROM telemetry WHERE device_id='sensor-001' AND time >= now()-interval '1 hour' ORDER BY time"
  ```
  With little data, Postgres correctly prefers a seq scan unless it's disabled.

## Scaling notes (not needed at 5 devices, but the design allows it)
- Multiple backend replicas: use an MQTT shared subscription (`$share/backend/<prefix>/devices/+/telemetry`) so each message is ingested once, and fan out SSE across replicas via Postgres `LISTEN/NOTIFY` or Redis pub/sub.
- Longer chart windows: downsample server-side with `time_bucket()` or a continuous aggregate instead of shipping raw points.
