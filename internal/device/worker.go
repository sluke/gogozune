package device

import (
	"context"
	"sync"
	"time"
)

type workState int

const (
	itemQueued workState = iota
	itemRunning
	itemCancelled
)

type workItem struct {
	op      string
	timeout time.Duration
	fn      func() (any, error)
	done    chan workResult
	started chan struct{}
	state   workState
}

type workResult struct {
	val any
	err error
}

// Worker runs device calls strictly one at a time on a dedicated goroutine,
// separating queue-wait timeout/cancellation from execution timeout. Because
// libmtp calls cannot be interrupted safely, only a timeout of an actually
// executing call transitions the worker permanently to the stuck state.
type Worker struct {
	mu      sync.Mutex
	stuck   bool
	closed  bool
	queue   []*workItem
	wake    chan struct{}
	stopped chan struct{}
}

// NewWorker starts a serial device worker goroutine.
func NewWorker() *Worker {
	w := &Worker{
		wake:    make(chan struct{}, 1),
		stopped: make(chan struct{}),
	}
	go w.loop()
	return w
}

// IsStuck reports whether the worker has tripped its timeout circuit breaker.
func (w *Worker) IsStuck() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stuck
}

// Run schedules fn serially on the worker goroutine with the given timeout.
// Waiting in the queue beyond timeout returns KindQueueTimeout without tripping
// the stuck circuit breaker. Once fn begins executing, exceeding timeout trips
// the circuit breaker permanently and returns KindNotResponding.
func (w *Worker) Run(op string, timeout time.Duration, fn func() (any, error)) (any, error) {
	return w.RunContext(context.Background(), op, timeout, fn)
}

// RunContext is like Run, but also cancels queued work when ctx is done before
// execution begins. Once execution starts, libmtp cannot be interrupted mid-call.
func (w *Worker) RunContext(ctx context.Context, op string, timeout time.Duration, fn func() (any, error)) (any, error) {
	item := &workItem{
		op:      op,
		timeout: timeout,
		fn:      fn,
		done:    make(chan workResult, 1),
		started: make(chan struct{}),
		state:   itemQueued,
	}

	w.mu.Lock()
	if w.stuck {
		w.mu.Unlock()
		return nil, NewError(KindNotResponding, op, "worker stuck")
	}
	if w.closed {
		w.mu.Unlock()
		return nil, NewError(KindNoDevice, op, "worker closed")
	}
	w.queue = append(w.queue, item)
	w.mu.Unlock()

	select {
	case w.wake <- struct{}{}:
	default:
	}

	queueTimer := time.NewTimer(timeout)
	defer queueTimer.Stop()

	// Phase 1: wait for the worker to start executing this item.
	select {
	case <-item.started:
		// Execution has begun; switch to the execution timer below.
	case res := <-item.done:
		return res.val, res.err
	case <-ctx.Done():
		if w.cancelQueued(item) {
			return nil, NewError(KindQueueTimeout, op, ctx.Err().Error())
		}
		// Already started executing; fall through to execution wait.
	case <-queueTimer.C:
		if w.cancelQueued(item) {
			return nil, NewError(KindQueueTimeout, op, "timed out waiting in queue")
		}
		// Already started executing; fall through to execution wait.
	}

	// Phase 2: execution is active; only an execution timeout trips stuck.
	execTimer := time.NewTimer(timeout)
	defer execTimer.Stop()

	select {
	case res := <-item.done:
		return res.val, res.err
	case <-execTimer.C:
		w.tripStuck(item.op)
		return nil, NewError(KindNotResponding, op, "timed out")
	}
}

func (w *Worker) cancelQueued(target *workItem) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if target.state != itemQueued {
		return false
	}
	target.state = itemCancelled
	for i, it := range w.queue {
		if it == target {
			w.queue = append(w.queue[:i], w.queue[i+1:]...)
			break
		}
	}
	return true
}

// Close shuts down the worker cleanly if it is not stuck.
func (w *Worker) Close() {
	w.mu.Lock()
	if w.closed || w.stuck {
		w.mu.Unlock()
		return
	}
	w.closed = true
	remaining := w.queue
	w.queue = nil
	for _, it := range remaining {
		it.state = itemCancelled
	}
	w.mu.Unlock()

	for _, it := range remaining {
		it.done <- workResult{err: NewError(KindNoDevice, it.op, "worker closed")}
	}
	select {
	case w.wake <- struct{}{}:
	default:
	}
	<-w.stopped
}

func (w *Worker) loop() {
	defer close(w.stopped)
	for {
		w.mu.Lock()
		if w.stuck {
			w.mu.Unlock()
			return
		}
		if len(w.queue) == 0 {
			if w.closed {
				w.mu.Unlock()
				return
			}
			w.mu.Unlock()
			<-w.wake
			continue
		}
		item := w.queue[0]
		w.queue = w.queue[1:]
		if item.state != itemQueued {
			w.mu.Unlock()
			continue
		}
		item.state = itemRunning
		close(item.started)
		w.mu.Unlock()

		val, err := item.fn()
		select {
		case item.done <- workResult{val: val, err: err}:
		default:
		}
	}
}

func (w *Worker) tripStuck(op string) {
	w.mu.Lock()
	already := w.stuck
	w.stuck = true
	waiting := w.queue
	w.queue = nil
	for _, it := range waiting {
		it.state = itemCancelled
	}
	w.mu.Unlock()

	if already {
		return
	}
	err := NewError(KindNotResponding, op, "queued behind timed-out call")
	for _, it := range waiting {
		select {
		case it.done <- workResult{err: err}:
		default:
		}
	}
}
