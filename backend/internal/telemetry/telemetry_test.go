package telemetry

import (
	"errors"
	"strings"
	"testing"
	"time"
)

var now = time.Date(2026, 12, 1, 9, 15, 30, 0, time.UTC)

func TestParseValid(t *testing.T) {
	p := `{"device_id":"sensor-001","timestamp":"2026-12-01T09:15:00.123456789Z","temperature_c":24.6,
	       "humidity_pct":58.2,"location":{"latitude":12.9716,"longitude":77.5946},"firmware":"1.2.3"}`
	r, err := Parse([]byte(p), now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if r.DeviceID != "sensor-001" || r.TemperatureC != 24.6 || r.HumidityPct != 58.2 {
		t.Fatalf("unexpected reading: %+v", r)
	}
	if r.Timestamp.Nanosecond() != 123456000 {
		t.Fatalf("timestamp not truncated to microseconds: %v", r.Timestamp)
	}
}

func TestParseZeroValuesAreValid(t *testing.T) {
	p := `{"device_id":"s1","timestamp":"2026-12-01T09:15:00Z","temperature_c":0,"humidity_pct":0,
	       "location":{"latitude":0,"longitude":0}}`
	if _, err := Parse([]byte(p), now); err != nil {
		t.Fatalf("zero values must be accepted: %v", err)
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]struct{ payload, want string }{
		"missing temp":   {`{"device_id":"s1","timestamp":"2026-12-01T09:15:00Z","humidity_pct":5,"location":{"latitude":1,"longitude":1}}`, "temperature_c missing"},
		"bad id":         {`{"device_id":"../etc","timestamp":"2026-12-01T09:15:00Z","temperature_c":1,"humidity_pct":5,"location":{"latitude":1,"longitude":1}}`, "device_id"},
		"humidity range": {`{"device_id":"s1","timestamp":"2026-12-01T09:15:00Z","temperature_c":1,"humidity_pct":101,"location":{"latitude":1,"longitude":1}}`, "humidity_pct"},
		"future ts":      {`{"device_id":"s1","timestamp":"2026-12-01T10:15:00Z","temperature_c":1,"humidity_pct":5,"location":{"latitude":1,"longitude":1}}`, "future"},
		"bad ts":         {`{"device_id":"s1","timestamp":"yesterday","temperature_c":1,"humidity_pct":5,"location":{"latitude":1,"longitude":1}}`, "RFC3339"},
		"no location":    {`{"device_id":"s1","timestamp":"2026-12-01T09:15:00Z","temperature_c":1,"humidity_pct":5}`, "location"},
		"bad lat":        {`{"device_id":"s1","timestamp":"2026-12-01T09:15:00Z","temperature_c":1,"humidity_pct":5,"location":{"latitude":91,"longitude":1}}`, "latitude"},
		"not json":       {`hello`, "decode"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(tc.payload), now)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestParseTooLarge(t *testing.T) {
	_, err := Parse(make([]byte, MaxPayloadBytes+1), now)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
}

func TestDeviceIDFromTopic(t *testing.T) {
	prefix := "iot-assessment/abc"
	if id, ok := DeviceIDFromTopic(prefix, "iot-assessment/abc/devices/sensor-001/telemetry"); !ok || id != "sensor-001" {
		t.Fatalf("got %q %v", id, ok)
	}
	for _, topic := range []string{
		"iot-assessment/other/devices/sensor-001/telemetry",
		"iot-assessment/abc/devices/sensor-001/status",
		"iot-assessment/abc/devices/a/b/telemetry",
	} {
		if _, ok := DeviceIDFromTopic(prefix, topic); ok {
			t.Fatalf("topic %q should not match", topic)
		}
	}
	if got := TopicFilter(prefix + "/"); got != "iot-assessment/abc/devices/+/telemetry" {
		t.Fatalf("filter %q", got)
	}
}
