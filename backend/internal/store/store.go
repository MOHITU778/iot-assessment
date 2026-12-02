// Package store persists telemetry in PostgreSQL/TimescaleDB.
package store

import (
	"context"
	"embed"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/iot-assessment/backend/internal/telemetry"
)

//go:embed migrations/*.sql
var migrations embed.FS

// migrationLockID is an arbitrary constant for pg_advisory_lock so that several
// backend replicas starting at once don't race on DDL.
const migrationLockID = 727_001

type Store struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

type Device struct {
	DeviceID     string    `json:"device_id"`
	Latitude     float64   `json:"latitude"`
	Longitude    float64   `json:"longitude"`
	TemperatureC float64   `json:"temperature_c"`
	HumidityPct  float64   `json:"humidity_pct"`
	FirstSeen    time.Time `json:"first_seen"`
	LastSeen     time.Time `json:"last_seen"`
}

type Point struct {
	Time         time.Time `json:"t"`
	TemperatureC float64   `json:"temperature_c"`
	HumidityPct  float64   `json:"humidity_pct"`
}

// New connects to the database, retrying until ctx expires. Compose orders
// startup with a healthcheck, but the DB can still restart underneath us.
func New(ctx context.Context, dsn string, log *slog.Logger) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.MaxConns = 10
	cfg.HealthCheckPeriod = 15 * time.Second
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	backoff := 500 * time.Millisecond
	for {
		pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = pool.Ping(pingCtx)
		cancel()
		if err == nil {
			return &Store{pool: pool, log: log}, nil
		}
		log.Warn("database not ready, retrying", "err", err, "in", backoff.String())
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, fmt.Errorf("connect database: %w", err)
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, 5*time.Second)
	}
}

func (s *Store) Close() { s.pool.Close() }

func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Migrate applies the embedded SQL files in lexical order.
func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID); err != nil {
		return fmt.Errorf("acquire migration lock: %w", err)
	}
	defer conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockID) //nolint:errcheck

	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for _, e := range entries {
		sql, err := migrations.ReadFile("migrations/" + e.Name())
		if err != nil {
			return err
		}
		// Multi-statement scripts need the simple query protocol.
		if _, err := conn.Conn().PgConn().Exec(ctx, string(sql)).ReadAll(); err != nil {
			return fmt.Errorf("migration %s: %w", e.Name(), err)
		}
		s.log.Info("migration applied", "file", e.Name())
	}
	return nil
}

const insertTelemetry = `
INSERT INTO telemetry (time, device_id, temperature_c, humidity_pct, latitude, longitude, received_at)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (device_id, time) DO NOTHING`

// The WHERE clause keeps an out-of-order (late redelivered) reading from
// overwriting a newer "latest state".
const upsertDevice = `
INSERT INTO devices (device_id, latitude, longitude, last_temperature_c, last_humidity_pct, first_seen, last_seen)
VALUES ($1, $2, $3, $4, $5, $6, $6)
ON CONFLICT (device_id) DO UPDATE SET
    latitude = EXCLUDED.latitude,
    longitude = EXCLUDED.longitude,
    last_temperature_c = EXCLUDED.last_temperature_c,
    last_humidity_pct = EXCLUDED.last_humidity_pct,
    first_seen = LEAST(devices.first_seen, EXCLUDED.first_seen),
    last_seen = EXCLUDED.last_seen
WHERE devices.last_seen < EXCLUDED.last_seen`

// InsertBatch writes readings and refreshes per-device state in one transaction
// and one network round trip.
func (s *Store) InsertBatch(ctx context.Context, readings []telemetry.Reading) error {
	if len(readings) == 0 {
		return nil
	}
	latest := make(map[string]telemetry.Reading, 8)
	b := &pgx.Batch{}
	for _, r := range readings {
		b.Queue(insertTelemetry, r.Timestamp, r.DeviceID, r.TemperatureC, r.HumidityPct,
			r.Location.Latitude, r.Location.Longitude, r.ReceivedAt)
		if cur, ok := latest[r.DeviceID]; !ok || r.Timestamp.After(cur.Timestamp) {
			latest[r.DeviceID] = r
		}
	}
	for _, r := range latest {
		b.Queue(upsertDevice, r.DeviceID, r.Location.Latitude, r.Location.Longitude,
			r.TemperatureC, r.HumidityPct, r.Timestamp)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		return tx.SendBatch(ctx, b).Close()
	})
}

func (s *Store) ListDevices(ctx context.Context) ([]Device, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT device_id, latitude, longitude, last_temperature_c, last_humidity_pct, first_seen, last_seen
		FROM devices ORDER BY device_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Device, error) {
		var d Device
		err := row.Scan(&d.DeviceID, &d.Latitude, &d.Longitude, &d.TemperatureC, &d.HumidityPct, &d.FirstSeen, &d.LastSeen)
		return d, err
	})
}

// MaxHistoryPoints caps a response even if a misbehaving device floods data.
const MaxHistoryPoints = 20_000

// History returns a device's readings with time >= since, oldest first.
func (s *Store) History(ctx context.Context, deviceID string, since time.Time) ([]Point, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT time, temperature_c, humidity_pct
		FROM telemetry
		WHERE device_id = $1 AND time >= $2
		ORDER BY time ASC
		LIMIT $3`, deviceID, since, MaxHistoryPoints)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Point, error) {
		var p Point
		err := row.Scan(&p.Time, &p.TemperatureC, &p.HumidityPct)
		return p, err
	})
}

// DeviceExists distinguishes "unknown device" (404) from "no recent data" (empty list).
func (s *Store) DeviceExists(ctx context.Context, deviceID string) (bool, error) {
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM devices WHERE device_id = $1)`, deviceID).Scan(&exists)
	return exists, err
}
