// Package sim emulates environmental sensors publishing telemetry over MQTT.
package sim

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log/slog"
	mrand "math/rand/v2"
	"net/url"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type Location struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type Payload struct {
	DeviceID     string   `json:"device_id"`
	Timestamp    string   `json:"timestamp"`
	TemperatureC float64  `json:"temperature_c"`
	HumidityPct  float64  `json:"humidity_pct"`
	Location     Location `json:"location"`
}

// Device is one virtual sensor. Each owns its own MQTT connection (and client
// ID), so devices connect, fail and reconnect independently — like real ones.
type Device struct {
	ID       string
	Location Location
	topic    string
	qos      byte
	climate  *Climate
	rng      *mrand.Rand
	client   mqtt.Client
	log      *slog.Logger
	offline  bool // only touched by the Run goroutine
}

func NewDevice(cfg Config, index int, log *slog.Logger) *Device {
	id := fmt.Sprintf("%s%03d", cfg.DeviceIDPrefix, index)
	rng := newRNG(cfg.Seed, id)
	loc := Location{
		Latitude:  round6(cfg.BBox.MinLat + rng.Float64()*(cfg.BBox.MaxLat-cfg.BBox.MinLat)),
		Longitude: round6(cfg.BBox.MinLon + rng.Float64()*(cfg.BBox.MaxLon-cfg.BBox.MinLon)),
	}
	d := &Device{
		ID:       id,
		Location: loc,
		topic:    fmt.Sprintf("%s/devices/%s/telemetry", cfg.TopicPrefix, id),
		qos:      cfg.QoS,
		climate:  NewClimate(loc.Latitude, loc.Longitude, rng),
		rng:      rng,
		log:      log.With("device_id", id),
	}

	opts := mqtt.NewClientOptions().
		AddBroker(cfg.BrokerURL).
		SetClientID(fmt.Sprintf("iot-sim-%s-%s", id, randomHex(4))).
		SetUsername(cfg.Username).
		SetPassword(cfg.Password).
		SetCleanSession(true).
		SetKeepAlive(30 * time.Second).
		SetConnectTimeout(10 * time.Second).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(2 * time.Second).
		SetMaxReconnectInterval(30 * time.Second).
		SetOnConnectHandler(func(mqtt.Client) { d.log.Info("mqtt connected") }).
		SetConnectionLostHandler(func(_ mqtt.Client, err error) { d.log.Warn("mqtt connection lost", "err", err) })
	if u, err := url.Parse(cfg.BrokerURL); err == nil {
		switch u.Scheme {
		case "ssl", "tls", "mqtts", "wss":
			opts.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()})
		}
	}
	d.client = mqtt.NewClient(opts)
	return d
}

// Run connects and publishes every interval until ctx is cancelled.
func (d *Device) Run(ctx context.Context, interval time.Duration) {
	d.client.Connect() // non-blocking with ConnectRetry; publishes queue until connected
	defer d.client.Disconnect(500)
	d.log.Info("device started", "lat", d.Location.Latitude, "lon", d.Location.Longitude, "topic", d.topic)

	// Random phase offset so N devices don't publish in lock-step bursts.
	select {
	case <-ctx.Done():
		return
	case <-time.After(time.Duration(d.rng.Int64N(int64(interval)))):
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		d.publish(ctx, time.Now())
		select {
		case <-ctx.Done():
			d.log.Info("device stopped")
			return
		case <-ticker.C:
		}
	}
}

func (d *Device) publish(ctx context.Context, now time.Time) {
	temp, hum := d.climate.Sample(now)
	body, err := json.Marshal(Payload{
		DeviceID:     d.ID,
		Timestamp:    now.UTC().Format("2006-01-02T15:04:05.000Z07:00"),
		TemperatureC: temp,
		HumidityPct:  hum,
		Location:     d.Location,
	})
	if err != nil {
		d.log.Error("marshal payload", "err", err)
		return
	}
	// While the broker is unreachable paho would queue QoS>0 messages in memory
	// without bound and replay a burst of stale readings on reconnect. A sensor
	// sample is only useful live, so skip it and log once per outage instead.
	if !d.client.IsConnectionOpen() {
		if !d.offline {
			d.offline = true
			d.log.Warn("broker unreachable; skipping samples until reconnected")
		}
		return
	}
	if d.offline {
		d.offline = false
		d.log.Info("broker reachable again; publishing resumed")
	}
	token := d.client.Publish(d.topic, d.qos, false, body)
	// Wait for the ack asynchronously so a slow broker can't delay the next tick.
	go func() {
		select {
		case <-token.Done():
			if err := token.Error(); err != nil {
				d.log.Warn("publish failed", "err", err)
				return
			}
			d.log.Debug("published", "temperature_c", temp, "humidity_pct", hum)
		case <-ctx.Done():
		case <-time.After(30 * time.Second):
			d.log.Warn("publish not acknowledged within 30s")
		}
	}()
}

// newRNG returns a per-device generator. With a seed, the same device ID always
// gets the same location and weather sequence (useful for demos and tests).
func newRNG(seed uint64, id string) *mrand.Rand {
	if seed == 0 {
		var b [16]byte
		_, _ = rand.Read(b[:])
		return mrand.New(mrand.NewPCG(binary.LittleEndian.Uint64(b[:8]), binary.LittleEndian.Uint64(b[8:])))
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	return mrand.New(mrand.NewPCG(seed, h.Sum64()))
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func round6(v float64) float64 { return float64(int64(v*1e6+0.5)) / 1e6 }
