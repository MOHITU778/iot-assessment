package ingest

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/iot-assessment/backend/internal/telemetry"
)

// BatchInserter is the persistence dependency of Writer (satisfied by *store.Store).
type BatchInserter interface {
	InsertBatch(ctx context.Context, readings []telemetry.Reading) error
}

// Writer decouples the MQTT callback from the database: the callback only does
// a non-blocking channel send, and a single goroutine batches inserts. A slow
// or unavailable database therefore never stalls the MQTT client (which would
// eventually trip keepalives and disconnect us).
type Writer struct {
	store      BatchInserter
	in         chan telemetry.Reading
	batchSize  int
	flushEvery time.Duration
	log        *slog.Logger
	dropped    atomic.Uint64
}

func NewWriter(store BatchInserter, bufferSize, batchSize int, flushEvery time.Duration, log *slog.Logger) *Writer {
	return &Writer{
		store:      store,
		in:         make(chan telemetry.Reading, bufferSize),
		batchSize:  batchSize,
		flushEvery: flushEvery,
		log:        log,
	}
}

// Enqueue never blocks. It returns false (and counts a drop) when the buffer is
// full — load shedding is preferable to back-pressuring the broker connection.
func (w *Writer) Enqueue(r telemetry.Reading) bool {
	select {
	case w.in <- r:
		return true
	default:
		w.dropped.Add(1)
		return false
	}
}

func (w *Writer) Dropped() uint64 { return w.dropped.Load() }

// Run batches readings until ctx is cancelled, then drains what is already
// buffered and performs a final flush with its own deadline.
func (w *Writer) Run(ctx context.Context) {
	ticker := time.NewTicker(w.flushEvery)
	defer ticker.Stop()
	batch := make([]telemetry.Reading, 0, w.batchSize)

	flush := func(ctx context.Context) {
		if len(batch) == 0 {
			return
		}
		w.flushWithRetry(ctx, batch)
		batch = batch[:0]
	}

	for {
		select {
		case r := <-w.in:
			batch = append(batch, r)
			if len(batch) >= w.batchSize {
				flush(ctx)
			}
		case <-ticker.C:
			flush(ctx)
		case <-ctx.Done():
			// Producers are stopped before ctx is cancelled, so this drain is finite.
			for drained := false; !drained; {
				select {
				case r := <-w.in:
					batch = append(batch, r)
					if len(batch) >= w.batchSize {
						w.finalFlush(batch)
						batch = batch[:0]
					}
				default:
					drained = true
				}
			}
			w.finalFlush(batch)
			return
		}
	}
}

func (w *Writer) finalFlush(batch []telemetry.Reading) {
	if len(batch) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.store.InsertBatch(ctx, batch); err != nil {
		w.log.Error("final flush failed; readings lost", "count", len(batch), "err", err)
		return
	}
	w.log.Info("final flush complete", "count", len(batch))
}

// flushWithRetry retries transient DB failures with exponential backoff. After
// maxAttempts the batch is dropped so one bad outage can't grow memory forever;
// meanwhile Enqueue sheds new load once the channel buffer is full.
func (w *Writer) flushWithRetry(ctx context.Context, batch []telemetry.Reading) {
	const maxAttempts = 5
	backoff := 250 * time.Millisecond
	for attempt := 1; ; attempt++ {
		opCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := w.store.InsertBatch(opCtx, batch)
		cancel()
		if err == nil {
			w.log.Debug("batch persisted", "count", len(batch))
			return
		}
		if attempt == maxAttempts || ctx.Err() != nil {
			if ctx.Err() != nil {
				// Shutting down: try once more outside the cancelled context.
				w.finalFlush(batch)
				return
			}
			w.log.Error("dropping batch after retries", "count", len(batch), "err", err)
			return
		}
		w.log.Warn("batch insert failed, retrying", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		backoff *= 2
	}
}
