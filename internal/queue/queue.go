// Package queue runs jobs. The store decides what may run next; this package runs it.
package queue

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/piwi3910/video-framework/internal/domain"
	"github.com/piwi3910/video-framework/internal/store"
)

// Permanent marks an error that trying again can't fix.
type Permanent struct{ Err error }

func (p Permanent) Error() string { return p.Err.Error() }
func (p Permanent) Unwrap() error { return p.Err }

// Down marks an error that comes from the machine and not from the job: the job runs elsewhere.
type Down struct{ Err error }

func (d Down) Error() string { return d.Err.Error() }
func (d Down) Unwrap() error { return d.Err }

// Run is one attempt at a job.
type Run struct {
	Job      domain.Job
	Progress func(fraction float64, externalID string)
}

// Result is a job's output plus the changes to save with it, in the same transaction.
type Result struct {
	Output  any
	Apply   func(*store.T) error
	Discard func() // cleans up when the result isn't saved, for example because the job was cancelled at the last moment
}

type Handler func(context.Context, Run) (Result, error)

type Queue struct {
	S        *store.Store
	Handlers map[string]Handler
	OnFailed func(*store.T, domain.Job) error // no attempts left, or cancelled

	mu      sync.Mutex
	running map[string]context.CancelCauseFunc
	wake    chan struct{}
	wg      sync.WaitGroup
}

var errCancelled = errors.New("cancelled")

func New(s *store.Store) *Queue {
	return &Queue{S: s, Handlers: map[string]Handler{}, running: map[string]context.CancelCauseFunc{}, wake: make(chan struct{}, 1)}
}

func (q *Queue) Wake() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Start runs until ctx ends, then waits for the running jobs to stop. Interrupted jobs start again next time.
func (q *Queue) Start(ctx context.Context) error {
	if err := q.S.Do(ctx, (*store.T).Requeue); err != nil {
		return fmt.Errorf("requeue interrupted jobs: %w", err)
	}
	tick := time.NewTicker(time.Second) // picks up jobs whose start time has come
	defer tick.Stop()
	for {
		for ctx.Err() == nil {
			var j *domain.Job
			if err := q.S.Do(ctx, func(t *store.T) (err error) { j, err = t.Claim(); return }); err != nil {
				if ctx.Err() == nil {
					slog.Error("claim job", "err", err)
				}
				break
			}
			if j == nil {
				break
			}
			jctx, cancel := context.WithCancelCause(ctx)
			q.mu.Lock()
			q.running[j.ID] = cancel
			q.mu.Unlock()
			q.wg.Go(func() { q.run(jctx, cancel, *j) })
		}
		select {
		case <-ctx.Done():
			q.wg.Wait()
			return nil
		case <-q.wake:
		case <-tick.C:
		}
	}
}

func (q *Queue) run(ctx context.Context, cancel context.CancelCauseFunc, j domain.Job) {
	defer q.Wake()
	defer func() {
		q.mu.Lock()
		delete(q.running, j.ID)
		q.mu.Unlock()
		cancel(nil)
	}()
	// Results are saved even while the server shuts down.
	save := context.WithoutCancel(ctx)
	res, err := q.call(ctx, j)
	if ctx.Err() != nil && err != nil {
		return // cancelled (already saved) or shutting down (requeued at the next start)
	}
	if err == nil {
		saved := false
		err = q.S.Do(save, func(t *store.T) error {
			if ok, err := t.Owns(j.ID, j.Attempts); err != nil || !ok {
				return err
			}
			saved = true
			if res.Apply != nil {
				if err := res.Apply(t); err != nil {
					return err
				}
			}
			return t.Succeed(j.ID, res.Output)
		})
		if (err != nil || !saved) && res.Discard != nil {
			res.Discard()
		}
	}
	if err == nil {
		return
	}
	slog.Warn("job failed", "job", j.ID, "type", j.Type, "attempt", j.Attempts, "err", err)
	var perm Permanent
	var bad domain.BadInput
	permanent := errors.As(err, &perm) || errors.As(err, &bad)
	if e := q.S.Do(save, func(t *store.T) error {
		if ok, err := t.Owns(j.ID, j.Attempts); err != nil || !ok {
			return err
		}
		var down Down
		if errors.As(err, &down) && j.PoolID != nil {
			return t.PoolDown(j, err.Error())
		}
		last, e := t.Fail(j.ID, err.Error(), permanent)
		if e != nil || !last || q.OnFailed == nil {
			return e
		}
		return q.OnFailed(t, j)
	}); e != nil {
		slog.Error("save job failure", "job", j.ID, "err", e)
	}
}

func (q *Queue) call(ctx context.Context, j domain.Job) (res Result, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = Permanent{fmt.Errorf("internal error: %v", p)}
		}
	}()
	h, ok := q.Handlers[j.Type]
	if !ok {
		return res, Permanent{fmt.Errorf("unknown job type %q", j.Type)}
	}
	return h(ctx, Run{Job: j, Progress: func(f float64, ext string) {
		if err := q.S.Do(ctx, func(t *store.T) error { return t.Progress(j.ID, f, ext) }); err != nil && ctx.Err() == nil && !errors.Is(err, domain.ErrNotFound) {
			slog.Warn("save progress", "job", j.ID, "err", err)
		}
	}})
}

// Cancel saves the cancellation, then stops the job if it is running.
func (q *Queue) Cancel(ctx context.Context, id string) (j domain.Job, err error) {
	err = q.S.Do(ctx, func(t *store.T) error {
		if j, err = t.CancelJob(id); err != nil {
			return err
		}
		if q.OnFailed != nil {
			return q.OnFailed(t, j)
		}
		return nil
	})
	if err != nil {
		return
	}
	q.mu.Lock()
	if c := q.running[id]; c != nil {
		c(errCancelled)
	}
	q.mu.Unlock()
	q.Wake()
	return
}

// Cancelled tells an adapter that the user stopped the job, as opposed to the server shutting down.
func Cancelled(ctx context.Context) bool { return errors.Is(context.Cause(ctx), errCancelled) }
