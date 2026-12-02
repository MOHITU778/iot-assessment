// Package ingest receives telemetry from MQTT and hands it to persistence.
package ingest

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"log/slog"
	"net/url"
	"sync/atomic"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"github.com/iot-assessment/backend/internal/config"
)

// MessageHandler must return quickly; it runs on the MQTT client's router goroutine.
type MessageHandler func(topic string, payload []byte)

type Subscriber struct {
	client    mqtt.Client
	filter    string
	qos       byte
	log       *slog.Logger
	connected atomic.Bool
}

// NewSubscriber builds an auto-reconnecting client that (re)subscribes to
// filter every time a connection is established.
func NewSubscriber(cfg config.MQTT, filter string, handle MessageHandler, log *slog.Logger) *Subscriber {
	s := &Subscriber{filter: filter, qos: cfg.QoS, log: log}

	opts := mqtt.NewClientOptions().
		AddBroker(cfg.BrokerURL).
		// Client IDs must be unique per broker: a fixed ID would make two
		// backend instances (or a restart racing the old session) kick each
		// other off in a reconnect loop on a shared public broker.
		SetClientID(cfg.ClientIDPrefix + "-" + randomSuffix()).
		SetUsername(cfg.Username).
		SetPassword(cfg.Password).
		SetCleanSession(true).
		SetKeepAlive(30 * time.Second).
		SetPingTimeout(10 * time.Second).
		SetConnectTimeout(10 * time.Second).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(2 * time.Second).
		SetMaxReconnectInterval(30 * time.Second).
		SetOrderMatters(true)

	if u, err := url.Parse(cfg.BrokerURL); err == nil {
		switch u.Scheme {
		case "ssl", "tls", "mqtts", "wss":
			opts.SetTLSConfig(&tls.Config{MinVersion: tls.VersionTLS12, ServerName: u.Hostname()})
		}
	}

	opts.SetOnConnectHandler(func(c mqtt.Client) {
		s.connected.Store(true)
		log.Info("mqtt connected", "broker", cfg.BrokerURL)
		// With a clean session the broker forgets subscriptions on disconnect,
		// so we must resubscribe on every (re)connect. Done in a goroutine:
		// blocking on a token inside this callback can deadlock the client.
		go func() {
			// Retry until it succeeds: being "connected" but unsubscribed is a
			// silent failure. (Calling Disconnect here instead would be wrong:
			// in paho an explicit Disconnect also disables auto-reconnect.)
			for backoff := time.Second; c.IsConnectionOpen(); backoff = min(backoff*2, 30*time.Second) {
				t := c.Subscribe(filter, cfg.QoS, func(_ mqtt.Client, m mqtt.Message) { handle(m.Topic(), m.Payload()) })
				if t.WaitTimeout(10*time.Second) && t.Error() == nil {
					log.Info("mqtt subscribed", "filter", filter, "qos", cfg.QoS)
					return
				}
				log.Error("mqtt subscribe failed, retrying", "filter", filter, "err", t.Error(), "in", backoff.String())
				time.Sleep(backoff)
			}
		}()
	})
	opts.SetConnectionLostHandler(func(_ mqtt.Client, err error) {
		s.connected.Store(false)
		log.Warn("mqtt connection lost; auto-reconnecting", "err", err)
	})
	opts.SetReconnectingHandler(func(_ mqtt.Client, _ *mqtt.ClientOptions) {
		log.Info("mqtt reconnecting")
	})

	s.client = mqtt.NewClient(opts)
	return s
}

// Start begins connecting in the background. With ConnectRetry enabled the
// token only completes once connected, so we don't wait on it: the HTTP API
// (history, health) should come up even while the broker is unreachable.
func (s *Subscriber) Start() {
	s.client.Connect()
}

func (s *Subscriber) Connected() bool { return s.connected.Load() && s.client.IsConnectionOpen() }

// Stop unsubscribes and disconnects, waiting briefly for in-flight work.
func (s *Subscriber) Stop() {
	if s.client.IsConnectionOpen() {
		s.client.Unsubscribe(s.filter).WaitTimeout(2 * time.Second)
	}
	s.client.Disconnect(500)
	s.connected.Store(false)
}

func randomSuffix() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
