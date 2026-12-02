// Package config loads backend settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
)

type MQTT struct {
	BrokerURL      string
	TopicPrefix    string
	ClientIDPrefix string
	Username       string
	Password       string
	QoS            byte
}

type Config struct {
	HTTPAddr      string
	DatabaseURL   string
	LogLevel      slog.Level
	MQTT          MQTT
	BatchSize     int
	FlushInterval time.Duration
	IngestBuffer  int
	SSEClientBuf  int
}

func Load() (Config, error) {
	var errs []error
	c := Config{
		HTTPAddr:    env("HTTP_ADDR", ":8080"),
		DatabaseURL: env("DATABASE_URL", "postgres://iot:iot@localhost:5432/iot?sslmode=disable"),
		MQTT: MQTT{
			BrokerURL:      env("MQTT_BROKER_URL", "tcp://broker.emqx.io:1883"),
			TopicPrefix:    strings.TrimSuffix(env("MQTT_TOPIC_PREFIX", ""), "/"),
			ClientIDPrefix: env("MQTT_CLIENT_ID_PREFIX", "iot-backend"),
			Username:       os.Getenv("MQTT_USERNAME"),
			Password:       os.Getenv("MQTT_PASSWORD"),
		},
	}
	if c.MQTT.TopicPrefix == "" {
		errs = append(errs, errors.New("MQTT_TOPIC_PREFIX is required (public brokers are shared; use a unique namespace)"))
	}
	if strings.ContainsAny(c.MQTT.TopicPrefix, "+#") {
		errs = append(errs, errors.New("MQTT_TOPIC_PREFIX must not contain MQTT wildcards"))
	}
	qos := envInt("MQTT_QOS", 1, &errs)
	if qos < 0 || qos > 2 {
		errs = append(errs, fmt.Errorf("MQTT_QOS must be 0, 1 or 2, got %d", qos))
	}
	c.MQTT.QoS = byte(qos)
	c.BatchSize = envInt("INGEST_BATCH_SIZE", 200, &errs)
	c.IngestBuffer = envInt("INGEST_BUFFER", 4096, &errs)
	c.SSEClientBuf = envInt("SSE_CLIENT_BUFFER", 64, &errs)
	c.FlushInterval = envDuration("INGEST_FLUSH_INTERVAL", 500*time.Millisecond, &errs)
	if err := c.LogLevel.UnmarshalText([]byte(env("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL: %w", err))
	}
	if c.BatchSize < 1 || c.IngestBuffer < 1 || c.SSEClientBuf < 1 {
		errs = append(errs, errors.New("INGEST_BATCH_SIZE, INGEST_BUFFER and SSE_CLIENT_BUFFER must be positive"))
	}
	return c, errors.Join(errs...)
}

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func envInt(key string, def int, errs *[]error) int {
	v := env(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", key, err))
		return def
	}
	return n
}

func envDuration(key string, def time.Duration, errs *[]error) time.Duration {
	v := env(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s: invalid positive duration %q", key, v))
		return def
	}
	return d
}
