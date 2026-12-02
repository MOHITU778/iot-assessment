// Command server ingests MQTT telemetry, stores it, and serves the REST + SSE API.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/iot-assessment/backend/internal/api"
	"github.com/iot-assessment/backend/internal/config"
	"github.com/iot-assessment/backend/internal/ingest"
	"github.com/iot-assessment/backend/internal/store"
	"github.com/iot-assessment/backend/internal/stream"
	"github.com/iot-assessment/backend/internal/telemetry"
)

func main() {
	// "server healthcheck" lets the distroless image (no curl/wget) run a
	// Docker HEALTHCHECK using its own binary.
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	startCtx, cancelStart := context.WithTimeout(ctx, 60*time.Second)
	defer cancelStart()
	st, err := store.New(startCtx, cfg.DatabaseURL, log)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(startCtx); err != nil {
		return err
	}

	hub := stream.NewHub(cfg.SSEClientBuf)
	if devices, err := st.ListDevices(startCtx); err != nil {
		log.Warn("could not seed live cache", "err", err)
	} else {
		seed := make([]telemetry.Reading, 0, len(devices))
		for _, d := range devices {
			seed = append(seed, telemetry.Reading{
				DeviceID: d.DeviceID, Timestamp: d.LastSeen, TemperatureC: d.TemperatureC,
				HumidityPct: d.HumidityPct, Location: telemetry.Location{Latitude: d.Latitude, Longitude: d.Longitude},
				ReceivedAt: d.LastSeen,
			})
		}
		hub.Seed(seed)
	}

	writer := ingest.NewWriter(st, cfg.IngestBuffer, cfg.BatchSize, cfg.FlushInterval, log)
	writerCtx, stopWriter := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); writer.Run(writerCtx) }()

	prefix := cfg.MQTT.TopicPrefix
	handle := func(topic string, payload []byte) {
		now := time.Now()
		r, err := telemetry.Parse(payload, now)
		if err != nil {
			log.Warn("rejected telemetry", "topic", topic, "err", err)
			return
		}
		if topicID, ok := telemetry.DeviceIDFromTopic(prefix, topic); !ok || topicID != r.DeviceID {
			// A device may only publish under its own topic.
			log.Warn("rejected telemetry: topic/device_id mismatch", "topic", topic, "device_id", r.DeviceID)
			return
		}
		r.ReceivedAt = now.UTC()
		// Push to browsers first: live latency shouldn't include a DB round trip.
		// Persistence follows asynchronously via the batch writer.
		hub.Publish(r)
		if !writer.Enqueue(r) {
			log.Warn("ingest buffer full, reading not persisted", "device_id", r.DeviceID, "dropped_total", writer.Dropped())
		}
	}
	sub := ingest.NewSubscriber(cfg.MQTT, telemetry.TopicFilter(prefix), handle, log)
	sub.Start()

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api.New(st, hub, sub.Connected, log).Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second, // SSE clears this per request
		IdleTimeout:       120 * time.Second,
	}
	srvErr := make(chan error, 1)
	go func() {
		log.Info("http listening", "addr", cfg.HTTPAddr, "topic", telemetry.TopicFilter(prefix))
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			srvErr <- err
		}
		close(srvErr)
	}()

	select {
	case <-ctx.Done():
		log.Info("shutdown signal received")
	case err := <-srvErr:
		log.Error("http server failed", "err", err)
	}
	stop() // a second Ctrl-C now kills the process immediately

	// Shutdown order matters:
	//  1. stop MQTT so no new readings enter the pipeline;
	//  2. close the hub so SSE handlers return, then drain HTTP;
	//  3. stop the writer, which flushes everything already buffered;
	//  4. close the DB pool (deferred).
	sub.Stop()
	hub.Close()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Warn("http shutdown incomplete", "err", err)
	}
	stopWriter()
	wg.Wait()
	log.Info("shutdown complete")
	return nil
}

func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	client := http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/readyz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "not ready:", resp.Status)
		return 1
	}
	return 0
}
