package ingest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/iot-assessment/backend/internal/telemetry"
)

type fakeStore struct {
	mu       sync.Mutex
	rows     int
	batches  int
	failures int // fail this many calls before succeeding
}

func (f *fakeStore) InsertBatch(_ context.Context, rs []telemetry.Reading) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failures > 0 {
		f.failures--
		return errors.New("db down")
	}
	f.rows += len(rs)
	f.batches++
	return nil
}

func (f *fakeStore) count() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rows, f.batches
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestWriterBatchesAndFlushesOnShutdown(t *testing.T) {
	fs := &fakeStore{}
	w := NewWriter(fs, 100, 10, time.Hour, quiet) // ticker never fires in test
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.Run(ctx); close(done) }()

	for range 25 {
		w.Enqueue(telemetry.Reading{DeviceID: "a"})
	}
	cancel()
	<-done
	if rows, _ := fs.count(); rows != 25 {
		t.Fatalf("expected all 25 readings persisted on shutdown, got %d", rows)
	}
}

func TestWriterRetriesTransientFailure(t *testing.T) {
	fs := &fakeStore{failures: 2}
	w := NewWriter(fs, 10, 1, time.Hour, quiet)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.Run(ctx)
	w.Enqueue(telemetry.Reading{DeviceID: "a"})
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if rows, _ := fs.count(); rows == 1 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("reading not persisted after transient failures")
}

func TestEnqueueNeverBlocks(t *testing.T) {
	w := NewWriter(&fakeStore{}, 1, 1, time.Hour, quiet) // Run not started
	if !w.Enqueue(telemetry.Reading{}) {
		t.Fatal("first enqueue should succeed")
	}
	if w.Enqueue(telemetry.Reading{}) {
		t.Fatal("second enqueue should be shed")
	}
	if w.Dropped() != 1 {
		t.Fatalf("dropped = %d", w.Dropped())
	}
}
