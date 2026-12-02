-- Idempotent schema. Runs on every start under an advisory lock.

-- TimescaleDB is used when available (the compose stack ships it); the schema
-- and queries also work on plain PostgreSQL, just without chunking/retention.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'timescaledb') THEN
        CREATE EXTENSION IF NOT EXISTS timescaledb;
    END IF;
END $$;

-- One row per device: the latest known state. Serves GET /api/devices without
-- scanning the telemetry table.
CREATE TABLE IF NOT EXISTS devices (
    device_id          TEXT PRIMARY KEY,
    latitude           DOUBLE PRECISION NOT NULL,
    longitude          DOUBLE PRECISION NOT NULL,
    last_temperature_c DOUBLE PRECISION NOT NULL,
    last_humidity_pct  DOUBLE PRECISION NOT NULL,
    first_seen         TIMESTAMPTZ NOT NULL,
    last_seen          TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS telemetry (
    time          TIMESTAMPTZ      NOT NULL,  -- device timestamp
    device_id     TEXT             NOT NULL,
    temperature_c DOUBLE PRECISION NOT NULL,
    humidity_pct  DOUBLE PRECISION NOT NULL,
    latitude      DOUBLE PRECISION NOT NULL,
    longitude     DOUBLE PRECISION NOT NULL,
    received_at   TIMESTAMPTZ      NOT NULL DEFAULT now()
);

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'timescaledb') THEN
        -- 1-day chunks: a rolling 1-hour query touches at most two chunks.
        PERFORM create_hypertable('telemetry', by_range('time', INTERVAL '1 day'),
                                  if_not_exists => TRUE, create_default_indexes => FALSE);
        PERFORM add_retention_policy('telemetry', INTERVAL '30 days', if_not_exists => TRUE);
    END IF;
END $$;

-- Serves "WHERE device_id = $1 AND time >= now() - 1h ORDER BY time" as a single
-- index range scan, and its uniqueness makes QoS-1 redeliveries idempotent
-- (INSERT ... ON CONFLICT DO NOTHING). On a hypertable a unique index must
-- include the partitioning column, which this one does.
CREATE UNIQUE INDEX IF NOT EXISTS telemetry_device_time_uidx
    ON telemetry (device_id, time DESC);
