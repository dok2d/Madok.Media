// Package jobs is a small in-process queue for admin maintenance work: scans,
// metadata refreshes (whole library or one directory), BPM analysis, artist
// images. Jobs run strictly one at a time (the scanner cannot overlap anyway),
// so the admin can enqueue work for several directories without waiting for
// the previous one to finish. State is in-memory: jobs are operational, not
// durable — a restart clears the queue.
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

type Kind string

const (
	KindScan         Kind = "scan"
	KindRefreshMeta  Kind = "refresh_meta"
	KindBPM          Kind = "bpm"
	KindEssentia     Kind = "essentia" // Essentia audio descriptors (danceability/key/loudness)
	KindML           Kind = "ml"       // ML embeddings + auto-tags (MusiCNN, external analyzer)
	KindArtistImages Kind = "artist_images"
	KindCleanup      Kind = "cleanup"
	KindEnrich       Kind = "enrich"        // external metadata recognition (MusicBrainz/TMDB)
	KindDedupe       Kind = "dedupe"        // hide byte-identical duplicate files
	KindSeriesCovers Kind = "series_covers" // fetch series/season posters (TVMaze)
)

type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusDone      Status = "done"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

type Job struct {
	ID         string    `json:"id"`
	Kind       Kind      `json:"kind"`
	Path       string    `json:"path,omitempty"`  // empty = whole library
	Kinds      []string  `json:"kinds,omitempty"` // scan roots subset (audio/video)
	Status     Status    `json:"status"`
	Error      string    `json:"error,omitempty"`
	Note       string    `json:"note,omitempty"` // runner-provided result summary
	EnqueuedAt time.Time `json:"enqueued_at"`
	StartedAt  time.Time `json:"started_at,omitempty"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
}

// Runner executes one job kind; it must honor ctx cancellation.
type Runner func(ctx context.Context, j *Job) error

const historyCap = 30

type Queue struct {
	log     *slog.Logger
	runners map[Kind]Runner

	mu            sync.Mutex
	seq           int
	pending       []*Job
	running       *Job
	cancelRunning context.CancelFunc
	history       []*Job // finished, newest first
	wake          chan struct{}
}

func NewQueue(log *slog.Logger) *Queue {
	return &Queue{
		log:     log,
		runners: map[Kind]Runner{},
		wake:    make(chan struct{}, 1),
	}
}

// Register may be called after Start (wiring happens in stages) — the worker
// reads the map concurrently, so it is mutex-guarded.
func (q *Queue) Register(kind Kind, r Runner) {
	q.mu.Lock()
	q.runners[kind] = r
	q.mu.Unlock()
}

func (q *Queue) runner(kind Kind) (Runner, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	r, ok := q.runners[kind]
	return r, ok
}

// Enqueue adds a job unless an identical one (kind+path) is already waiting or
// running — double-clicking a button must not double the work.
func (q *Queue) Enqueue(kind Kind, path string, kinds []string) (*Job, error) {
	if _, ok := q.runner(kind); !ok {
		return nil, fmt.Errorf("unknown job kind %q", kind)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	// Identity includes the kinds filter: «scan audio» and «scan video» with an
	// empty path are different jobs, not a double click.
	same := func(j *Job) bool {
		return j.Kind == kind && j.Path == path && strings.Join(j.Kinds, ",") == strings.Join(kinds, ",")
	}
	if q.running != nil && same(q.running) {
		return q.running, nil
	}
	for _, j := range q.pending {
		if same(j) {
			return j, nil
		}
	}
	q.seq++
	j := &Job{
		ID:         fmt.Sprintf("j%d", q.seq),
		Kind:       kind,
		Path:       path,
		Kinds:      kinds,
		Status:     StatusQueued,
		EnqueuedAt: time.Now(),
	}
	q.pending = append(q.pending, j)
	select {
	case q.wake <- struct{}{}:
	default:
	}
	return j, nil
}

// Cancel removes a queued job or interrupts the running one.
func (q *Queue) Cancel(id string) bool {
	q.mu.Lock()
	if q.running != nil && q.running.ID == id {
		cancel := q.cancelRunning
		q.mu.Unlock()
		if cancel != nil {
			cancel()
		}
		return true
	}
	for i, j := range q.pending {
		if j.ID == id {
			q.pending = append(q.pending[:i], q.pending[i+1:]...)
			j.Status = StatusCancelled
			j.FinishedAt = time.Now()
			q.pushHistoryLocked(j)
			q.mu.Unlock()
			return true
		}
	}
	q.mu.Unlock()
	return false
}

type Snapshot struct {
	Running *Job   `json:"running"`
	Pending []*Job `json:"pending"`
	History []*Job `json:"history"`
}

func (q *Queue) Snapshot() Snapshot {
	q.mu.Lock()
	defer q.mu.Unlock()
	// Copies, not pointers: the HTTP handler JSON-encodes the snapshot without
	// the lock while run() mutates Status/StartedAt of the job it just popped.
	s := Snapshot{Pending: make([]*Job, len(q.pending)), History: make([]*Job, len(q.history))}
	for i, j := range q.pending {
		c := *j
		s.Pending[i] = &c
	}
	for i, j := range q.history {
		c := *j
		s.History[i] = &c
	}
	if q.running != nil {
		r := *q.running
		s.Running = &r
	}
	return s
}

func (q *Queue) pushHistoryLocked(j *Job) {
	q.history = append([]*Job{j}, q.history...)
	if len(q.history) > historyCap {
		q.history = q.history[:historyCap]
	}
}

// Start launches the single worker goroutine.
func (q *Queue) Start(ctx context.Context) {
	go q.loop(ctx)
}

func (q *Queue) loop(ctx context.Context) {
	for {
		j := q.pop()
		if j == nil {
			select {
			case <-ctx.Done():
				return
			case <-q.wake:
				continue
			}
		}
		q.run(ctx, j)
	}
}

func (q *Queue) pop() *Job {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.pending) == 0 {
		return nil
	}
	j := q.pending[0]
	q.pending = q.pending[1:]
	return j
}

func (q *Queue) run(ctx context.Context, j *Job) {
	runner, _ := q.runner(j.Kind)
	jctx, cancel := context.WithCancel(ctx)
	defer cancel()

	q.mu.Lock()
	j.Status = StatusRunning
	j.StartedAt = time.Now()
	q.running = j
	q.cancelRunning = cancel
	q.mu.Unlock()

	err := q.runWithBusyRetry(jctx, runner, j)

	q.mu.Lock()
	j.FinishedAt = time.Now()
	switch {
	case jctx.Err() != nil:
		j.Status = StatusCancelled
	case err != nil:
		j.Status = StatusFailed
		j.Error = err.Error()
	default:
		j.Status = StatusDone
	}
	q.running = nil
	q.cancelRunning = nil
	q.pushHistoryLocked(j)
	q.mu.Unlock()
	q.log.Info("job finished", "id", j.ID, "kind", j.Kind, "path", j.Path,
		"status", j.Status, "error", j.Error)
}

// runWithBusyRetry retries for a while when the scanner is busy with a scan
// started outside the queue (direct start button / API) instead of failing the
// queued job immediately.
func (q *Queue) runWithBusyRetry(ctx context.Context, runner Runner, j *Job) error {
	deadline := time.Now().Add(10 * time.Minute)
	for {
		err := runner(ctx, j)
		if err == nil || !strings.Contains(err.Error(), "already in progress") || time.Now().After(deadline) {
			return err
		}
		q.log.Info("job waiting for a busy scanner", "id", j.ID, "kind", j.Kind)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}
