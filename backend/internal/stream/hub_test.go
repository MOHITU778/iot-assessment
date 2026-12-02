package stream

import (
	"sync"
	"testing"
	"time"

	"github.com/iot-assessment/backend/internal/telemetry"
)

func reading(id string, ts time.Time, temp float64) telemetry.Reading {
	return telemetry.Reading{DeviceID: id, Timestamp: ts, TemperatureC: temp}
}

func TestPublishDelivers(t *testing.T) {
	h := NewHub(4)
	s := h.Subscribe()
	defer s.Close()
	h.Publish(reading("a", time.Now(), 1))
	select {
	case msg := <-s.C:
		if len(msg) == 0 {
			t.Fatal("empty message")
		}
	case <-time.After(time.Second):
		t.Fatal("no message delivered")
	}
}

func TestSlowSubscriberEvicted(t *testing.T) {
	h := NewHub(2)
	slow := h.Subscribe()
	fast := h.Subscribe()
	defer fast.Close()
	for i := range 5 {
		h.Publish(reading("a", time.Now().Add(time.Duration(i)), float64(i)))
		<-fast.C // fast consumer keeps up; slow never reads
	}
	n := 0
	for range slow.C { // must terminate: channel closed on eviction
		n++
	}
	if n != 2 {
		t.Fatalf("slow subscriber should receive its buffered 2 messages, got %d", n)
	}
	if h.SubscriberCount() != 1 {
		t.Fatalf("expected 1 remaining subscriber, got %d", h.SubscriberCount())
	}
	slow.Close() // idempotent after eviction
}

func TestSnapshotKeepsNewest(t *testing.T) {
	h := NewHub(1)
	t0 := time.Now()
	h.Publish(reading("a", t0.Add(time.Second), 2))
	h.Publish(reading("a", t0, 1)) // late, out-of-order redelivery
	snap := h.Snapshot()
	if len(snap) != 1 || snap[0].TemperatureC != 2 {
		t.Fatalf("snapshot should keep newest reading, got %+v", snap)
	}
}

func TestCloseEndsSubscriptionsConcurrently(t *testing.T) {
	h := NewHub(1)
	var wg sync.WaitGroup
	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := h.Subscribe()
			for range s.C {
			}
		}()
	}
	go func() {
		for i := 0; i < 100; i++ {
			h.Publish(reading("a", time.Now(), 1))
		}
	}()
	time.Sleep(10 * time.Millisecond)
	h.Close()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("subscribers did not terminate after Close")
	}
	if s := h.Subscribe(); s != nil {
		if _, ok := <-s.C; ok {
			t.Fatal("subscribe after close should yield closed channel")
		}
	}
}
