package device

import (
	"errors"
	"sync"
	"testing"
	"time"
)

func TestWorkerRunsSerially(t *testing.T) {
	w := NewWorker()
	defer w.Close()

	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	for i := 1; i <= 3; i++ {
		n := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.Run("op", time.Second, func() (any, error) {
				mu.Lock()
				order = append(order, n)
				mu.Unlock()
				return n, nil
			})
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(order) != 3 {
		t.Fatalf("expected 3 runs, got %v", order)
	}
}

func TestWorkerTimeoutTripsStuck(t *testing.T) {
	w := NewWorker()
	release := make(chan struct{})
	defer close(release)

	queuedErr := make(chan error, 1)
	go func() {
		_, err := w.Run("hang", 40*time.Millisecond, func() (any, error) {
			<-release
			return nil, nil
		})
		if !errors.Is(err, ErrNotResponding) {
			t.Errorf("expected ErrNotResponding from hung call, got %v", err)
		}
	}()

	time.Sleep(10 * time.Millisecond)
	go func() {
		_, err := w.Run("queued", time.Second, func() (any, error) {
			return "never", nil
		})
		queuedErr <- err
	}()

	if err := <-queuedErr; !errors.Is(err, ErrNotResponding) {
		t.Fatalf("expected queued call to fail with ErrNotResponding, got %v", err)
	}
	if !w.IsStuck() {
		t.Fatalf("expected worker to be stuck")
	}

	_, err := w.Run("after", time.Second, func() (any, error) { return nil, nil })
	if !IsStuck(err) {
		t.Fatalf("expected subsequent call to fail stuck, got %v", err)
	}
}

func TestErrorClassification(t *testing.T) {
	e := NewError(KindLibMTP, "open", "could not claim interface: device busy")
	if e.Kind != KindUSBClaimed {
		t.Errorf("kind = %v, want KindUSBClaimed", e.Kind)
	}
	e2 := NewError(KindLibMTP, "auth", "MTPZ handshake failed")
	if !IsAuthError(e2) {
		t.Errorf("expected IsAuthError true for %+v", e2)
	}
}

// D2: Waiting in queue past a short timeout must not trip the circuit breaker;
// only an actually executing call that times out should mark the worker stuck.
func TestRegressionD2_QueueTimeoutDoesNotTripStuck(t *testing.T) {
	w := NewWorker()
	defer w.Close()

	started := make(chan struct{})
	release := make(chan struct{})
	firstDone := make(chan error, 1)

	go func() {
		_, err := w.Run("slow", time.Second, func() (any, error) {
			close(started)
			<-release
			return "ok", nil
		})
		firstDone <- err
	}()

	<-started

	shortDone := make(chan error, 1)
	shortStarted := false
	go func() {
		_, err := w.Run("short", 15*time.Millisecond, func() (any, error) {
			shortStarted = true
			return "never", nil
		})
		shortDone <- err
	}()

	err := <-shortDone
	if err == nil {
		t.Fatalf("expected short queued task to time out before starting")
	}
	if errors.Is(err, ErrNotResponding) {
		t.Fatalf("queue wait timeout must not report ErrNotResponding, got %v", err)
	}
	if w.IsStuck() {
		t.Fatalf("queue wait timeout must not permanently stick the worker")
	}

	close(release)
	if firstErr := <-firstDone; firstErr != nil {
		t.Fatalf("expected first task to finish cleanly, got %v", firstErr)
	}
	if shortStarted {
		t.Fatalf("cancelled queued task must never execute")
	}
	val, err := w.Run("after", time.Second, func() (any, error) {
		return "still-alive", nil
	})
	if err != nil || val != "still-alive" {
		t.Fatalf("expected worker to remain usable, val=%v err=%v", val, err)
	}
}
