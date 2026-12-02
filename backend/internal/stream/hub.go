// Package stream fans live telemetry out to Server-Sent Events subscribers.
package stream

import (
	"encoding/json"
	"sync"

	"github.com/iot-assessment/backend/internal/telemetry"
)

// Hub broadcasts each reading to every subscriber and remembers the latest
// reading per device so new subscribers can start from a snapshot.
type Hub struct {
	mu      sync.Mutex
	subs    map[*Subscription]struct{}
	latest  map[string]telemetry.Reading
	bufSize int
	closed  bool
}

type Subscription struct {
	C    <-chan []byte // pre-encoded JSON readings; closed when evicted or hub closes
	ch   chan []byte
	hub  *Hub
	once sync.Once
}

func NewHub(bufSize int) *Hub {
	return &Hub{
		subs:    make(map[*Subscription]struct{}),
		latest:  make(map[string]telemetry.Reading),
		bufSize: bufSize,
	}
}

// Subscribe registers a new listener. The returned subscription's channel is
// already closed if the hub is shutting down.
func (h *Hub) Subscribe() *Subscription {
	ch := make(chan []byte, h.bufSize)
	s := &Subscription{C: ch, ch: ch, hub: h}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		s.closeLocked()
		return s
	}
	h.subs[s] = struct{}{}
	return s
}

// Close unregisters the subscription. Safe to call multiple times.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.closeLocked()
}

func (s *Subscription) closeLocked() {
	s.once.Do(func() {
		delete(s.hub.subs, s)
		close(s.ch)
	})
}

// Publish encodes r once and delivers it to every subscriber without blocking.
// A subscriber whose buffer is full is evicted rather than allowed to stall
// ingestion; its browser EventSource reconnects and resyncs from a snapshot.
func (h *Hub) Publish(r telemetry.Reading) {
	msg, err := json.Marshal(r)
	if err != nil {
		return // unreachable for this struct; never block ingestion on it
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	if cur, ok := h.latest[r.DeviceID]; !ok || r.Timestamp.After(cur.Timestamp) {
		h.latest[r.DeviceID] = r
	}
	for s := range h.subs {
		select {
		case s.ch <- msg:
		default:
			s.closeLocked()
		}
	}
}

// Seed preloads the latest-state cache (e.g. from the database at startup).
func (h *Hub) Seed(readings []telemetry.Reading) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, r := range readings {
		if cur, ok := h.latest[r.DeviceID]; !ok || r.Timestamp.After(cur.Timestamp) {
			h.latest[r.DeviceID] = r
		}
	}
}

// Snapshot returns the latest reading of every known device.
func (h *Hub) Snapshot() []telemetry.Reading {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]telemetry.Reading, 0, len(h.latest))
	for _, r := range h.latest {
		out = append(out, r)
	}
	return out
}

func (h *Hub) SubscriberCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Close ends every subscription so long-lived SSE handlers return, which lets
// http.Server.Shutdown complete instead of waiting for its timeout.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		s.closeLocked()
	}
}
