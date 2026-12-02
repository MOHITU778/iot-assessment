// Command simulator runs up to five virtual environmental sensors concurrently.
package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/iot-assessment/simulator/internal/sim"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level()}))
	cfg, err := sim.LoadConfig()
	if err != nil {
		log.Error("invalid configuration", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	log.Info("starting simulator", "devices", cfg.DeviceCount, "interval", cfg.Interval.String(),
		"broker", cfg.BrokerURL, "prefix", cfg.TopicPrefix)

	var wg sync.WaitGroup
	for i := 1; i <= cfg.DeviceCount; i++ {
		d := sim.NewDevice(cfg, i, log)
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.Run(ctx, cfg.Interval)
		}()
	}
	<-ctx.Done()
	log.Info("shutting down; disconnecting devices")
	wg.Wait() // each device disconnects cleanly from the broker
	log.Info("simulator stopped")
}

func level() slog.Level {
	var l slog.Level
	if err := l.UnmarshalText([]byte(os.Getenv("LOG_LEVEL"))); err != nil {
		return slog.LevelInfo
	}
	return l
}
