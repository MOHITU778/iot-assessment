package sim

import (
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

func TestClimateIsSmoothAndBounded(t *testing.T) {
	c := NewClimate(20, 78, rand.New(rand.NewPCG(1, 2)))
	start := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	prevT, prevH := c.Sample(start)
	for i := 1; i < 24*720; i++ { // 24h of 5-second samples
		temp, hum := c.Sample(start.Add(time.Duration(i) * 5 * time.Second))
		if d := math.Abs(temp - prevT); d > 1.0 {
			t.Fatalf("temperature jumped %.2f°C in 5s at step %d", d, i)
		}
		if d := math.Abs(hum - prevH); d > 4.0 {
			t.Fatalf("humidity jumped %.2f%% in 5s at step %d", d, i)
		}
		if hum < 5 || hum > 100 || temp < -10 || temp > 55 {
			t.Fatalf("implausible reading temp=%.2f hum=%.2f", temp, hum)
		}
		prevT, prevH = temp, hum
	}
}

func TestSeededDevicesAreDeterministicAndInsideBBox(t *testing.T) {
	cfg := Config{
		BrokerURL: "tcp://127.0.0.1:1", TopicPrefix: "p", DeviceIDPrefix: "sensor-", Seed: 42,
		BBox: BBox{MinLat: 18, MaxLat: 26, MinLon: 74, MaxLon: 83},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a, b := NewDevice(cfg, 1, log), NewDevice(cfg, 1, log)
	if a.Location != b.Location {
		t.Fatalf("seeded locations differ: %v vs %v", a.Location, b.Location)
	}
	if a.ID != "sensor-001" || a.topic != "p/devices/sensor-001/telemetry" {
		t.Fatalf("unexpected id/topic %s %s", a.ID, a.topic)
	}
	for i := 1; i <= MaxDevices; i++ {
		l := NewDevice(cfg, i, log).Location
		if l.Latitude < 18 || l.Latitude > 26 || l.Longitude < 74 || l.Longitude > 83 {
			t.Fatalf("device %d outside bbox: %v", i, l)
		}
	}
}
