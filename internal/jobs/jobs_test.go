package jobs

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestEnqueueDedupeAndOrder(t *testing.T) {
	q := NewQueue(slog.Default())
	q.Register(KindScan, func(ctx context.Context, j *Job) error { return nil })

	a, _ := q.Enqueue(KindScan, "/a", nil)
	b, _ := q.Enqueue(KindScan, "/a", nil) // duplicate → same job
	c, _ := q.Enqueue(KindScan, "/b", nil)
	if a.ID != b.ID {
		t.Errorf("duplicate enqueue produced a new job: %s vs %s", a.ID, b.ID)
	}
	if c.ID == a.ID {
		t.Errorf("different path must be a different job")
	}
	snap := q.Snapshot()
	if len(snap.Pending) != 2 {
		t.Fatalf("pending = %d, want 2", len(snap.Pending))
	}
	if snap.Pending[0].ID != a.ID || snap.Pending[1].ID != c.ID {
		t.Errorf("queue order broken: %+v", snap.Pending)
	}
}

func TestCancelQueuedAndRunning(t *testing.T) {
	q := NewQueue(slog.Default())
	started := make(chan struct{})
	var finished atomic.Bool
	q.Register(KindScan, func(ctx context.Context, j *Job) error {
		close(started)
		<-ctx.Done() // runs until cancelled
		finished.Store(true)
		return ctx.Err()
	})
	q.Register(KindBPM, func(ctx context.Context, j *Job) error { return nil })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	q.Start(ctx)

	run, _ := q.Enqueue(KindScan, "/x", nil)
	queued, _ := q.Enqueue(KindBPM, "", nil)
	<-started

	// Cancel the queued job: it must move to history as cancelled, untouched.
	if !q.Cancel(queued.ID) {
		t.Fatalf("cancel queued failed")
	}
	// Cancel the running job: its context must fire.
	if !q.Cancel(run.ID) {
		t.Fatalf("cancel running failed")
	}
	deadline := time.After(2 * time.Second)
	for {
		snap := q.Snapshot()
		if snap.Running == nil && len(snap.History) == 2 {
			for _, h := range snap.History {
				if h.Status != StatusCancelled {
					t.Errorf("job %s status = %s, want cancelled", h.ID, h.Status)
				}
			}
			if !finished.Load() {
				t.Errorf("running job's runner did not observe cancellation")
			}
			return
		}
		select {
		case <-deadline:
			t.Fatalf("jobs did not settle: %+v", snap)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestUnknownKind(t *testing.T) {
	q := NewQueue(slog.Default())
	if _, err := q.Enqueue(Kind("nope"), "", nil); err == nil {
		t.Fatal("expected error for unregistered kind")
	}
}
