// Package api exposes the REST endpoints and the SSE live stream.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/iot-assessment/backend/internal/store"
	"github.com/iot-assessment/backend/internal/stream"
	"github.com/iot-assessment/backend/internal/telemetry"
)

// Store is the subset of persistence the API needs (eases testing).
type Store interface {
	Ping(ctx context.Context) error
	ListDevices(ctx context.Context) ([]store.Device, error)
	History(ctx context.Context, deviceID string, since time.Time) ([]store.Point, error)
	DeviceExists(ctx context.Context, deviceID string) (bool, error)
}

type API struct {
	store         Store
	hub           *stream.Hub
	mqttConnected func() bool
	log           *slog.Logger
	heartbeat     time.Duration
}

func New(st Store, hub *stream.Hub, mqttConnected func() bool, log *slog.Logger) *API {
	return &API{store: st, hub: hub, mqttConnected: mqttConnected, log: log, heartbeat: 15 * time.Second}
}

const (
	defaultWindow = time.Hour
	maxWindow     = 24 * time.Hour
)

func (a *API) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /readyz", a.readyz)
	mux.HandleFunc("GET /api/devices", a.listDevices)
	mux.HandleFunc("GET /api/devices/{id}/telemetry", a.deviceTelemetry)
	mux.HandleFunc("GET /api/stream", a.stream)
	return a.recoverer(a.logRequests(mux))
}

// healthz is liveness: the process is up and serving HTTP.
func (a *API) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// readyz gates on the database only. The API can serve history while the
// public broker is unreachable, so MQTT state is reported, not enforced —
// otherwise a broker outage would cascade into the whole stack being "unhealthy".
func (a *API) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	dbErr := a.store.Ping(ctx)
	mqttOK := a.mqttConnected()
	body := map[string]any{
		"database":        errString(dbErr, "ok"),
		"mqtt":            map[bool]string{true: "connected", false: "disconnected"}[mqttOK],
		"sse_subscribers": a.hub.SubscriberCount(),
	}
	status := http.StatusOK
	switch {
	case dbErr != nil:
		status, body["status"] = http.StatusServiceUnavailable, "unavailable"
	case !mqttOK:
		body["status"] = "degraded"
	default:
		body["status"] = "ok"
	}
	writeJSON(w, status, body)
}

func (a *API) listDevices(w http.ResponseWriter, r *http.Request) {
	devices, err := a.store.ListDevices(r.Context())
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, devices)
}

type historyResponse struct {
	DeviceID string        `json:"device_id"`
	Window   string        `json:"window"`
	From     time.Time     `json:"from"`
	To       time.Time     `json:"to"`
	Points   []store.Point `json:"points"`
}

// deviceTelemetry serves GET /api/devices/{id}/telemetry?window=1h (default 1h, max 24h).
func (a *API) deviceTelemetry(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !telemetry.ValidDeviceID(id) {
		writeError(w, http.StatusBadRequest, "invalid device id")
		return
	}
	window := defaultWindow
	if v := r.URL.Query().Get("window"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 || d > maxWindow {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("window must be a duration in (0, %s], e.g. 1h or 30m", maxWindow))
			return
		}
		window = d
	}
	exists, err := a.store.DeviceExists(r.Context(), id)
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if !exists {
		writeError(w, http.StatusNotFound, "unknown device")
		return
	}
	now := time.Now().UTC()
	points, err := a.store.History(r.Context(), id, now.Add(-window))
	if err != nil {
		a.serverError(w, r, err)
		return
	}
	if points == nil {
		points = []store.Point{} // encode as [] not null
	}
	writeJSON(w, http.StatusOK, historyResponse{DeviceID: id, Window: window.String(), From: now.Add(-window), To: now, Points: points})
}

// stream is the Server-Sent Events endpoint. SSE was chosen over WebSockets
// because traffic is strictly server→browser: it is plain HTTP (proxies,
// gzip-exempt, HTTP/2 multiplexing), and EventSource reconnects automatically.
func (a *API) stream(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	// The server's WriteTimeout protects normal endpoints; it would kill this
	// long-lived response, so clear the deadline for this request only.
	if err := rc.SetWriteDeadline(time.Time{}); err != nil {
		a.serverError(w, r, fmt.Errorf("sse unsupported: %w", err))
		return
	}

	// Subscribe *before* taking the snapshot so nothing published in between
	// is lost. The client discards anything not newer than what it holds.
	sub := a.hub.Subscribe()
	defer sub.Close()

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no") // tell nginx not to buffer this response

	snapshot, _ := json.Marshal(a.hub.Snapshot())
	if _, err := fmt.Fprintf(w, "retry: 3000\n\nevent: snapshot\ndata: %s\n\n", snapshot); err != nil {
		return
	}
	if err := rc.Flush(); err != nil {
		return
	}

	heartbeat := time.NewTicker(a.heartbeat)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg, ok := <-sub.C:
			if !ok {
				return // evicted as too slow, or server shutting down
			}
			if _, err := fmt.Fprintf(w, "event: telemetry\ndata: %s\n\n", msg); err != nil {
				return
			}
		case <-heartbeat.C:
			// Comment line: keeps idle proxies/load balancers from closing the
			// connection and lets us detect dead clients via write errors.
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		if err := rc.Flush(); err != nil {
			return
		}
	}
}

func (a *API) serverError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return // client went away
	}
	a.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func errString(err error, ok string) string {
	if err != nil {
		return err.Error()
	}
	return ok
}
