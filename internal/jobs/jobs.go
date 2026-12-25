// Package jobs runs long work outside the request that asks for it. The earlier tool started a
// console under the request's context and the console died half a second after the page got its
// answer; here a job has a context of its own that only Cancel or Shutdown ends.
package jobs

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Manager starts, tracks and stops jobs.
type Manager struct {
	store  *store.Store
	events *events.Broker
	log    *slog.Logger
	base   context.Context
	stop   context.CancelFunc
	wg     sync.WaitGroup
	mu     sync.Mutex
	cancel map[int64]context.CancelCauseFunc
	// closed is set by Shutdown under mu: a Start after it is refused, and one before it has
	// counted itself in wg, so that Shutdown waits for it.
	closed bool
}

// Idle makes a manager on a server that is not the one that does the jobs: those that run are of
// another, and are left as they are.
func Idle(s *store.Store, ev *events.Broker, log *slog.Logger) *Manager {
	return manager(context.Background(), s, ev, log)
}

func manager(ctx context.Context, s *store.Store, ev *events.Broker, log *slog.Logger) *Manager {
	// What the context knows goes with every job (see store.Leading), and its end does not: Shutdown
	// ends them.
	base, stop := context.WithCancel(context.WithoutCancel(ctx))
	return &Manager{store: s, events: ev, log: log, base: base, stop: stop, cancel: map[int64]context.CancelCauseFunc{}}
}

// New makes a manager. Jobs that were running when the server last stopped are marked
// interrupted here: nothing works on them any more.
func New(ctx context.Context, s *store.Store, ev *events.Broker, log *slog.Logger) (*Manager, error) {
	err := s.Write(ctx, func(tx *sql.Tx) error {
		n, err := s.InterruptJobs(ctx, tx)
		if n > 0 {
			log.Info("jobs that were running when the server stopped are marked interrupted", "count", n)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return manager(ctx, s, ev, log), nil
}

// after is the context for what is written about a job after its own may have ended.
func (m *Manager) after() context.Context { return context.WithoutCancel(m.base) }

// Job is a running job, for its work to report progress.
type Job struct {
	ID int64
	m  *Manager
	mu sync.Mutex
	// last is when progress was last published; a job with a thousand items does not send a
	// thousand events a second to every page.
	last time.Time
}

// Spec is what to start.
type Spec struct {
	Kind   string
	UserID *int64
	Actor  string
	Total  int64
	Params any
	// With is written together with the job, in one change: when it fails there is no job.
	With func(tx *sql.Tx, id int64) error
}

// ErrCanceled is the cause of the context of a job someone stopped. A job whose context ended
// without it was stopped with the server.
var ErrCanceled = errors.New("the job was canceled")

// ErrStopping is for a job asked for while the server is shutting down.
var ErrStopping = errors.New("the server is shutting down")

// Start records a job and runs fn for it in the background. fn's error, or a panic in it, ends
// the job as failed; a cancel ends it as canceled.
func (m *Manager) Start(ctx context.Context, spec Spec, fn func(ctx context.Context, j *Job) (summary any, err error)) (int64, error) {
	// Counted in before anything is written, under the lock Shutdown takes: a job is either
	// refused or waited for, never started after Shutdown returned.
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return 0, ErrStopping
	}
	m.wg.Add(1)
	m.mu.Unlock()
	running := false
	defer func() {
		// Not started (the job could not be written): no goroutine will count it out.
		if !running {
			m.wg.Done()
		}
	}()
	var id int64
	err := m.store.Write(ctx, func(tx *sql.Tx) (err error) {
		id, err = m.store.CreateJob(ctx, tx, spec.Kind, spec.UserID, spec.Actor, spec.Total, spec.Params)
		if err == nil && spec.With != nil {
			err = spec.With(tx, id)
		}
		return err
	})
	if err != nil {
		return 0, err
	}
	jctx, cancel := context.WithCancelCause(m.base)
	m.mu.Lock()
	m.cancel[id] = cancel
	m.mu.Unlock()
	j := &Job{ID: id, m: m}
	// The goroutine counts the job out of wg.
	running = true
	go func() {
		defer m.wg.Done()
		defer cancel(nil)
		defer func() {
			m.mu.Lock()
			delete(m.cancel, id)
			m.mu.Unlock()
		}()
		m.update(func(tx *sql.Tx) error { return m.store.StartJob(jctx, tx, id) })
		summary, err := run(jctx, j, fn)
		state := "done"
		switch {
		case errors.Is(context.Cause(jctx), ErrCanceled):
			state = "canceled"
		case jctx.Err() != nil:
			// Nobody stopped it: the server did, on its way down.
			state = "interrupted"
		case err != nil:
			state = "failed"
			m.log.Warn("job failed", "job", id, "kind", spec.Kind, "error", err)
			why := map[string]string{"error": err.Error()}
			// With a word for programs where there is one: a page says it in its own language.
			if c := (interface{ ErrorClass() string })(nil); errors.As(err, &c) {
				why["error_class"] = c.ErrorClass()
			}
			summary = why
		}
		// The end is written with a context of its own: the job's own may be canceled.
		m.settle(func(tx *sql.Tx) error { return m.store.FinishJob(m.after(), tx, id, state, summary) })
		m.publish(id)
	}()
	m.publish(id)
	return id, nil
}

// run calls fn and turns a panic into an error, so that one bad device cannot end the server.
func run(ctx context.Context, j *Job, fn func(ctx context.Context, j *Job) (any, error)) (summary any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = errors.New("the job stopped on an internal fault")
			j.m.log.Error("job panicked", "job", j.ID, "panic", r)
		}
	}()
	return fn(ctx, j)
}

// update writes a change to the job and tells the pages.
func (m *Manager) update(fn func(tx *sql.Tx) error) {
	if err := m.store.Write(m.after(), fn); err != nil {
		m.log.Error("writing a job's state", "error", err)
	}
}

// settle is update for what has to be written: it tries again until it is, or the server stops
// (the next start marks the job interrupted). A job whose end met a full disk showed as running
// for good, and could not be canceled either.
func (m *Manager) settle(fn func(tx *sql.Tx) error) {
	for wait := time.Second; ; wait = min(2*wait, 30*time.Second) {
		err := m.store.Write(m.after(), fn)
		if err == nil {
			return
		}
		m.log.Error("writing a job's end", "error", err, "again_in", wait)
		select {
		case <-m.base.Done():
			return
		case <-time.After(wait):
		}
	}
}

// publish sends the job as it is now to the pages.
func (m *Manager) publish(id int64) {
	j, err := m.store.GetJob(m.after(), m.store.Read(), id)
	if err != nil {
		return
	}
	m.events.Publish(events.Event{Type: "job", ID: id, Job: j})
}

// Step counts one item done, failed or not.
func (j *Job) Step(failed bool) {
	j.m.update(func(tx *sql.Tx) error { return j.m.store.ProgressJob(j.m.after(), tx, j.ID, failed) })
	j.mu.Lock()
	due := time.Since(j.last) > 500*time.Millisecond
	if due {
		j.last = time.Now()
	}
	j.mu.Unlock()
	if due {
		j.m.publish(j.ID)
	}
}

// Cancel stops a running job. A job that is not running is ErrNotRunning.
func (m *Manager) Cancel(id int64) error {
	m.mu.Lock()
	cancel, ok := m.cancel[id]
	m.mu.Unlock()
	if !ok {
		return ErrNotRunning
	}
	cancel(ErrCanceled)
	return nil
}

// IsRunning tells whether a job is at work, which Cancel would stop.
func (m *Manager) IsRunning(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.cancel[id]
	return ok
}

// ErrNotRunning is for a cancel of a job that has ended or never was.
var ErrNotRunning = errors.New("the job is not running")

// Running counts the jobs at work.
func (m *Manager) Running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.cancel)
}

// Shutdown cancels every job and waits for them to end, or for ctx.
func (m *Manager) Shutdown(ctx context.Context) {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.stop()
	done := make(chan struct{})
	go func() { m.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-ctx.Done():
	}
}
