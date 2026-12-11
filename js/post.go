package js

import (
	"context"
	"errors"
	"time"
)

// Post queues fn to run on the Runtime's goroutine, during RunJobs or Await. It is safe to call from
// any goroutine, and is the way a host goroutine hands a result back (it typically resolves a promise
// from NewPromise). With nothing draining the queue, fn waits. WithPost hands fn to an event loop
// instead.
func (r *Runtime) Post(fn func()) {
	r.post(func() error { fn(); return nil })
}

// post is Post for fn whose error RunJobs or Await returns.
func (r *Runtime) post(fn func() error) {
	if r.postTo != nil {
		r.postTo(fn)
		return
	}
	r.postMu.Lock()
	r.posted = append(r.posted, fn)
	r.postMu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Runtime) runPosted() (bool, error) {
	r.postMu.Lock()
	q := r.posted
	r.posted = nil
	r.postMu.Unlock()
	for i, fn := range q {
		if err := fn(); err != nil {
			r.postMu.Lock()
			r.posted = append(q[i+1:], r.posted...)
			r.postMu.Unlock()
			return true, err
		}
	}
	return len(q) > 0, nil
}

// Await runs posted functions and promise jobs until the promise p settles or deadline passes. It
// returns p's value, an *Exception if p rejects, or an error matching ErrTimeout. The deadline bounds
// every call into JS made meanwhile as well as the wait, and under RunContext the context ends the
// wait too. A zero deadline waits without bound. Call it from the Runtime's goroutine, outside any
// host function.
func (r *Runtime) Await(p Value, deadline time.Time) (Value, error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	if r.depth > 0 {
		return Value{}, errors.New("js: Await inside a host function")
	}
	var done <-chan struct{}
	if r.ctx != nil {
		if d, ok := r.ctx.Deadline(); ok && (deadline.IsZero() || d.Before(deadline)) {
			deadline = d
		}
		done = r.ctx.Done()
	}
	if !deadline.IsZero() && (r.awaitDL.IsZero() || deadline.Before(r.awaitDL)) {
		saved := r.awaitDL // deferred only here: the defer in the loop below makes every defer here a real one
		r.awaitDL = deadline
		defer func() { r.awaitDL = saved }()
	}
	var timer *time.Timer
	for {
		if err := r.RunJobs(); err != nil {
			return Value{}, err
		}
		state, res, ok, err := r.PromiseState(p)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			return p, nil
		}
		switch state {
		case PromiseFulfilled:
			return res, nil
		case PromiseRejected:
			return Value{}, r.exception(res)
		}
		var expired <-chan time.Time
		if !deadline.IsZero() {
			d := time.Until(deadline)
			if d <= 0 {
				return Value{}, r.convertErr(r.limitErr(ErrTimeout))
			}
			if timer == nil {
				timer = time.NewTimer(d)
				defer timer.Stop()
			} else {
				timer.Reset(d)
			}
			expired = timer.C
		}
		select {
		case <-r.wake:
		case <-expired:
			return Value{}, r.convertErr(r.limitErr(ErrTimeout))
		case <-done:
			if errors.Is(r.ctx.Err(), context.DeadlineExceeded) {
				return Value{}, r.convertErr(r.limitErr(ErrTimeout))
			}
			return Value{}, r.convertErr(r.limitErr(ErrInterrupted))
		}
	}
}
