package sim

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const MaxDevices = 5

type BBox struct{ MinLat, MaxLat, MinLon, MaxLon float64 }

type Config struct {
	BrokerURL      string
	TopicPrefix    string
	Username       string
	Password       string
	QoS            byte
	DeviceCount    int
	DeviceIDPrefix string
	Interval       time.Duration
	BBox           BBox
	// Seed makes locations and weather reproducible when non-zero.
	Seed uint64
}

func LoadConfig() (Config, error) {
	var errs []error
	c := Config{
		BrokerURL:      env("MQTT_BROKER_URL", "tcp://broker.emqx.io:1883"),
		TopicPrefix:    strings.TrimSuffix(env("MQTT_TOPIC_PREFIX", ""), "/"),
		Username:       os.Getenv("MQTT_USERNAME"),
		Password:       os.Getenv("MQTT_PASSWORD"),
		DeviceIDPrefix: env("DEVICE_ID_PREFIX", "sensor-"),
	}
	c.DeviceCount = int(num(&errs, "DEVICE_COUNT", 5))
	c.QoS = byte(num(&errs, "MQTT_QOS", 1))
	c.Seed = uint64(num(&errs, "SIM_SEED", 0))
	// Default box: central India, chosen to lie entirely on land (a raw
	// country bounding box would drop sensors into the Arabian Sea).
	c.BBox = BBox{
		MinLat: num(&errs, "BBOX_MIN_LAT", 18.0),
		MaxLat: num(&errs, "BBOX_MAX_LAT", 26.0),
		MinLon: num(&errs, "BBOX_MIN_LON", 74.0),
		MaxLon: num(&errs, "BBOX_MAX_LON", 83.0),
	}
	interval, err := time.ParseDuration(env("PUBLISH_INTERVAL", "5s"))
	if err != nil {
		errs = append(errs, fmt.Errorf("PUBLISH_INTERVAL: %w", err))
	}
	c.Interval = interval

	if c.TopicPrefix == "" || strings.ContainsAny(c.TopicPrefix, "+#") {
		errs = append(errs, errors.New("MQTT_TOPIC_PREFIX is required and must not contain wildcards"))
	}
	if c.DeviceCount < 1 || c.DeviceCount > MaxDevices {
		errs = append(errs, fmt.Errorf("DEVICE_COUNT must be between 1 and %d, got %d", MaxDevices, c.DeviceCount))
	}
	if c.QoS > 2 {
		errs = append(errs, fmt.Errorf("MQTT_QOS must be 0, 1 or 2"))
	}
	if c.Interval < time.Second {
		errs = append(errs, fmt.Errorf("PUBLISH_INTERVAL must be >= 1s, got %s", c.Interval))
	}
	b := c.BBox
	if b.MinLat >= b.MaxLat || b.MinLon >= b.MaxLon ||
		b.MinLat < -90 || b.MaxLat > 90 || b.MinLon < -180 || b.MaxLon > 180 {
		errs = append(errs, fmt.Errorf("invalid bounding box %+v (need min < max, lat in [-90,90], lon in [-180,180])", b))
	}
	return c, errors.Join(errs...)
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func num(errs *[]error, key string, def float64) float64 {
	v := env(key, "")
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", key, err))
		return def
	}
	return f
}
