// Package telemetry defines the wire format published by devices and the
// validation rules the backend applies before trusting a payload.
package telemetry

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Validation limits. Public brokers are shared, so anything on our topic is
// treated as untrusted input until it passes these checks.
const (
	MaxPayloadBytes = 4 << 10
	MinTemperatureC = -60.0
	MaxTemperatureC = 70.0
	// MaxFutureSkew tolerates small clock drift between device and backend.
	MaxFutureSkew = 2 * time.Minute
	// MaxAge rejects stale replays (e.g. a device flushing a week-old buffer).
	MaxAge = 7 * 24 * time.Hour
)

var deviceIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidDeviceID reports whether id is safe to use as a key, topic level and URL segment.
func ValidDeviceID(id string) bool { return deviceIDPattern.MatchString(id) }

type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Reading is a validated telemetry sample.
type Reading struct {
	DeviceID     string    `json:"device_id"`
	Timestamp    time.Time `json:"timestamp"`
	TemperatureC float64   `json:"temperature_c"`
	HumidityPct  float64   `json:"humidity_pct"`
	Location     Location  `json:"location"`
	// ReceivedAt is stamped by the backend on ingestion (not part of the device payload).
	ReceivedAt time.Time `json:"received_at"`
}

// rawReading uses pointers so a missing field can be told apart from a zero
// value: 0 °C and 0 % are legitimate readings, an absent field is not.
type rawReading struct {
	DeviceID     *string  `json:"device_id"`
	Timestamp    *string  `json:"timestamp"`
	TemperatureC *float64 `json:"temperature_c"`
	HumidityPct  *float64 `json:"humidity_pct"`
	Location     *struct {
		Latitude  *float64 `json:"latitude"`
		Longitude *float64 `json:"longitude"`
	} `json:"location"`
}

// ValidationError lists every problem found, so one log line explains a bad payload.
type ValidationError struct{ Problems []string }

func (e *ValidationError) Error() string {
	return "invalid telemetry: " + strings.Join(e.Problems, "; ")
}

var ErrTooLarge = errors.New("payload exceeds size limit")

// Parse decodes and validates a device payload. Unknown extra fields are
// allowed (the spec defines a minimum schema), missing or out-of-range ones are not.
func Parse(payload []byte, now time.Time) (Reading, error) {
	if len(payload) > MaxPayloadBytes {
		return Reading{}, ErrTooLarge
	}
	var raw rawReading
	if err := json.Unmarshal(payload, &raw); err != nil {
		return Reading{}, fmt.Errorf("decode telemetry: %w", err)
	}

	var problems []string
	add := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	var r Reading

	switch {
	case raw.DeviceID == nil:
		add("device_id missing")
	case !ValidDeviceID(*raw.DeviceID):
		add("device_id %q must match %s", *raw.DeviceID, deviceIDPattern)
	default:
		r.DeviceID = *raw.DeviceID
	}

	if raw.Timestamp == nil {
		add("timestamp missing")
	} else if ts, err := time.Parse(time.RFC3339Nano, *raw.Timestamp); err != nil {
		add("timestamp %q is not RFC3339", *raw.Timestamp)
	} else {
		// Postgres stores microseconds; truncating here keeps the value pushed
		// over SSE identical to the one later returned by the history API.
		ts = ts.UTC().Truncate(time.Microsecond)
		switch {
		case ts.After(now.Add(MaxFutureSkew)):
			add("timestamp %s is in the future", ts.Format(time.RFC3339))
		case ts.Before(now.Add(-MaxAge)):
			add("timestamp %s is older than %s", ts.Format(time.RFC3339), MaxAge)
		default:
			r.Timestamp = ts
		}
	}

	if raw.TemperatureC == nil {
		add("temperature_c missing")
	} else if v := *raw.TemperatureC; v < MinTemperatureC || v > MaxTemperatureC {
		add("temperature_c %.2f outside [%v, %v]", v, MinTemperatureC, MaxTemperatureC)
	} else {
		r.TemperatureC = v
	}

	if raw.HumidityPct == nil {
		add("humidity_pct missing")
	} else if v := *raw.HumidityPct; v < 0 || v > 100 {
		add("humidity_pct %.2f outside [0, 100]", v)
	} else {
		r.HumidityPct = v
	}

	switch {
	case raw.Location == nil || raw.Location.Latitude == nil || raw.Location.Longitude == nil:
		add("location.latitude and location.longitude required")
	case *raw.Location.Latitude < -90 || *raw.Location.Latitude > 90:
		add("latitude %.6f outside [-90, 90]", *raw.Location.Latitude)
	case *raw.Location.Longitude < -180 || *raw.Location.Longitude > 180:
		add("longitude %.6f outside [-180, 180]", *raw.Location.Longitude)
	default:
		r.Location = Location{Latitude: *raw.Location.Latitude, Longitude: *raw.Location.Longitude}
	}

	if len(problems) > 0 {
		return Reading{}, &ValidationError{Problems: problems}
	}
	return r, nil
}

// TopicFilter returns the wildcard subscription for all device telemetry under prefix.
func TopicFilter(prefix string) string {
	return strings.TrimSuffix(prefix, "/") + "/devices/+/telemetry"
}

// DeviceIDFromTopic extracts <id> from "<prefix>/devices/<id>/telemetry".
func DeviceIDFromTopic(prefix, topic string) (string, bool) {
	rest, ok := strings.CutPrefix(topic, strings.TrimSuffix(prefix, "/")+"/devices/")
	if !ok {
		return "", false
	}
	id, ok := strings.CutSuffix(rest, "/telemetry")
	if !ok || !ValidDeviceID(id) {
		return "", false
	}
	return id, true
}
