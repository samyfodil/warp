package js

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
)

// spin tiers a counting loop up first (2000 bounded calls), then runs it forever, so on a native
// Runtime the endless part is machine code whose loop never reaches a dispatch safe point.
const spin = `function f(n){ var s=0; for(var i=0;i<n||n<0;i=i+1){ s=s+i; } return s; }
var F = f; for(var k=0;k<2000;k=k+1) F(100);
`

func limitRuntimes(t *testing.T, opts ...Option) map[string]*Runtime {
	t.Helper()
	out := map[string]*Runtime{}
	for name, extra := range map[string][]Option{"bytecode": {WithInterpreterOnly()}, "native": nil} {
		r, err := New(append(append([]Option{}, opts...), extra...)...)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(r.Close)
		out[name] = r
	}
	return out
}

// within fails the test if run takes longer than d: a limit that does not fire would otherwise hang
// the suite until its own timeout.
func within(t *testing.T, d time.Duration, run func() error) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- run() }()
	select {
	case err := <-done:
		return err
	case <-time.After(d):
		t.Fatalf("did not stop within %v", d)
		return nil
	}
}

func TestTimeoutStopsLoops(t *testing.T) {
	for name, r := range limitRuntimes(t, WithTimeout(200*time.Millisecond)) {
		t0 := time.Now()
		err := within(t, 10*time.Second, func() error { _, err := r.RunString(spin + `f(-1)`); return err })
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: err = %v, want ErrTimeout", name, err)
		}
		if el := time.Since(t0); el > 2*time.Second {
			t.Errorf("%s: stopped after %v", name, el)
		}
		// The Runtime is usable afterwards, and the expired request does not leak into the next call.
		v, err := r.RunString(`f(10) + 1`)
		if err != nil || v.tInt(t) != 46 {
			t.Fatalf("%s: after the timeout: %v, %v", name, v, err)
		}
	}
}

func TestTimeoutIsNotCatchable(t *testing.T) {
	for name, r := range limitRuntimes(t, WithTimeout(200*time.Millisecond)) {
		err := within(t, 10*time.Second, func() error {
			_, err := r.RunString(spin + `var caught = 0; for(;;){ try { f(-1) } catch (e) { caught++ } finally { caught++ } }`)
			return err
		})
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: err = %v, want ErrTimeout", name, err)
		}
	}
}

func TestInterruptFromAnotherGoroutine(t *testing.T) {
	for name, r := range limitRuntimes(t) {
		timer := time.AfterFunc(150*time.Millisecond, r.Interrupt)
		err := within(t, 10*time.Second, func() error { _, err := r.RunString(spin + `f(-1)`); return err })
		timer.Stop()
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("%s: err = %v, want ErrInterrupted", name, err)
		}
		if v, err := r.RunString(`f(3)`); err != nil || v.tInt(t) != 3 {
			t.Fatalf("%s: after the interrupt: %v, %v", name, v, err)
		}
	}
}

func TestRunContextCancelAndDeadline(t *testing.T) {
	for name, r := range limitRuntimes(t) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(150*time.Millisecond, cancel)
		err := within(t, 10*time.Second, func() error { _, err := r.RunScriptContext(ctx, "c.js", spin+`f(-1)`); return err })
		if !errors.Is(err, ErrInterrupted) || !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: cancel: err = %v", name, err)
		}
		ctx, cancel = context.WithTimeout(context.Background(), 150*time.Millisecond)
		err = within(t, 10*time.Second, func() error { _, err := r.RunScriptContext(ctx, "d.js", `f(-1)`); return err })
		cancel()
		if !errors.Is(err, ErrTimeout) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: deadline: err = %v", name, err)
		}
	}
}

// RunContext from a host function bounds the calls it makes alone: its stop ends there and the
// script around it runs on, while a stop of the run around it (its bound, Interrupt) goes through.
func TestRunContextNested(t *testing.T) {
	for name, r := range limitRuntimes(t) {
		bounded, err := r.NewFunction("bounded", func(c FunctionCall) (Value, error) {
			ms, err := c.Argument(0).ToNumber()
			if err != nil {
				return Value{}, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(ms)*time.Millisecond)
			defer cancel()
			var res Value
			err = r.RunContext(ctx, func() error {
				var err error
				res, err = r.Call(c.Argument(1), Value{})
				return err
			})
			if errors.Is(err, context.DeadlineExceeded) {
				return r.ToValue("timeout")
			}
			return res, err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set("bounded", bounded); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RunString(spin); err != nil {
			t.Fatal(err)
		}
		run := func(ctx context.Context, src string) (Value, error) {
			var v Value
			err := within(t, 10*time.Second, func() error {
				var err error
				v, err = r.RunScriptContext(ctx, "n.js", src)
				return err
			})
			return v, err
		}
		for _, c := range []struct{ src, want string }{
			{`bounded(50, () => f(-1)) + ':' + f(3)`, "timeout:3"},
			{`bounded(10000, () => bounded(50, () => f(-1)) + ':' + f(3)) + ':' + f(4)`, "timeout:3:6"},
		} {
			v, err := run(context.Background(), c.src)
			if err != nil || v.String() != c.want {
				t.Fatalf("%s: %s: %v, %v; want %s", name, c.src, v, err, c.want)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		_, err = run(ctx, `bounded(10000, () => f(-1))`)
		cancel()
		if !errors.Is(err, ErrTimeout) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: outer deadline: err = %v", name, err)
		}
		ctx, cancel = context.WithCancel(context.Background())
		time.AfterFunc(100*time.Millisecond, cancel)
		_, err = run(ctx, `bounded(10000, () => f(-1))`)
		if !errors.Is(err, ErrInterrupted) || !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: outer cancel: err = %v", name, err)
		}
		time.AfterFunc(100*time.Millisecond, r.Interrupt)
		_, err = run(context.Background(), `bounded(10000, () => f(-1))`)
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("%s: Interrupt: err = %v", name, err)
		}
		if v, err := r.RunString(`f(3)`); err != nil || v.tInt(t) != 3 {
			t.Fatalf("%s: after: %v, %v", name, v, err)
		}
	}
}

// A promise reaction drained after the script returns runs under the same bound.
func TestTimeoutCoversPromiseJobs(t *testing.T) {
	for name, r := range limitRuntimes(t, WithTimeout(200*time.Millisecond)) {
		err := within(t, 10*time.Second, func() error {
			_, err := r.RunString(spin + `Promise.resolve().then(() => f(-1)); 1`)
			return err
		})
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: err = %v, want ErrTimeout", name, err)
		}
	}
}

// RunJobs and Await drain the queue as outermost calls: a reaction they run is bounded by WithTimeout,
// by RunContext's context and by Await's deadline, which bounds a posted function's call into JS too.
func TestRunJobsAndAwaitAreBounded(t *testing.T) {
	// The setup's warm-up runs unbounded: on a loaded machine the interpreter alone can take longer
	// than the bound under test.
	queue := func(r *Runtime, bound time.Duration) {
		t.Helper()
		r.SetTimeout(0)
		defer r.SetTimeout(bound)
		if _, err := r.RunString(spin + `Promise.resolve().then(() => f(-1)); 1`); err != nil {
			t.Fatal(err)
		}
	}
	for name, r := range limitRuntimes(t, WithManualJobs(), WithTimeout(200*time.Millisecond)) {
		queue(r, 200*time.Millisecond)
		if err := within(t, 10*time.Second, r.RunJobs); !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: RunJobs: err = %v, want ErrTimeout", name, err)
		}
		if v, err := r.RunString(`1 + 1`); err != nil || v.tInt(t) != 2 {
			t.Fatalf("%s: after the timeout: %v, %v", name, v, err)
		}
	}
	for name, r := range limitRuntimes(t, WithManualJobs()) {
		queue(r, 0)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		err := within(t, 10*time.Second, func() error { return r.RunContext(ctx, r.RunJobs) })
		cancel()
		if !errors.Is(err, ErrTimeout) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: RunContext deadline: err = %v", name, err)
		}
		queue(r, 0)
		ctx, cancel = context.WithCancel(context.Background())
		time.AfterFunc(200*time.Millisecond, cancel)
		err = within(t, 10*time.Second, func() error { return r.RunContext(ctx, r.RunJobs) })
		if !errors.Is(err, ErrInterrupted) || !errors.Is(err, context.Canceled) {
			t.Fatalf("%s: RunContext cancel: err = %v", name, err)
		}
		queue(r, 0)
		pending, err := r.RunString(`new Promise(() => {})`)
		if err != nil {
			t.Fatal(err)
		}
		awaitPending := func() error {
			_, err := r.Await(pending, time.Now().Add(200*time.Millisecond))
			return err
		}
		if err := within(t, 10*time.Second, awaitPending); !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: Await: err = %v, want ErrTimeout", name, err)
		}
		fn, err := r.RunString(`(function () { return f(-1); })`)
		if err != nil {
			t.Fatal(err)
		}
		var callErr error
		r.Post(func() { _, callErr = r.Call(fn, Value{}) })
		if err := within(t, 10*time.Second, awaitPending); !errors.Is(callErr, ErrTimeout) || !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: a posted call under Await: call err = %v, Await err = %v", name, callErr, err)
		}
	}
}

// Under RunContext, Await stops waiting for a promise that never settles once the context is done.
func TestAwaitEndsWithTheContext(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	pending, err := r.RunString(`new Promise(() => {})`)
	if err != nil {
		t.Fatal(err)
	}
	await := func(ctx context.Context) error {
		return within(t, 10*time.Second, func() error {
			return r.RunContext(ctx, func() error { _, err := r.Await(pending, time.Time{}); return err })
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	if err := await(ctx); !errors.Is(err, ErrInterrupted) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: err = %v", err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if err := await(ctx); !errors.Is(err, ErrTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline: err = %v", err)
	}
}

// A limit that fires while another one ends the call must not outlive the call. At a RunContext
// deadline the VM's deadline timer and the context's hook both fire; whichever comes second, its
// interrupt request has to land before the call clears the interrupt word, not on the next call. The
// delays widen that window from microseconds to 50 ms.
func TestNoLimitOutlivesItsCall(t *testing.T) {
	for _, slow := range []struct {
		name string
		set  func(time.Duration)
	}{
		{"deadline timer", func(d time.Duration) { jsruntime.ZZDeadlineFireDelay = d }},
		{"context hook", func(d time.Duration) { zzCtxHookDelay = d }},
	} {
		slow.set(50 * time.Millisecond)
		for name, r := range limitRuntimes(t) {
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			err := within(t, 10*time.Second, func() error { _, err := r.RunScriptContext(ctx, "s.js", spin+`f(-1)`); return err })
			cancel()
			if !errors.Is(err, ErrTimeout) {
				t.Fatalf("%s, slow %s: err = %v, want ErrTimeout", name, slow.name, err)
			}
			time.Sleep(100 * time.Millisecond)                  // past the slowed request, had the call not waited for it
			if _, err := r.RunString(`f(100000)`); err != nil { // a loop: it polls the interrupt word
				t.Fatalf("%s, slow %s: the next call: %v", name, slow.name, err)
			}
		}
		slow.set(0)
	}
}

// Recursion with no loop has no back edge to poll: the function-entry poll bounds it.
func TestTimeoutStopsLooplessRecursion(t *testing.T) {
	for name, r := range limitRuntimes(t, WithTimeout(200*time.Millisecond)) {
		err := within(t, 10*time.Second, func() error {
			_, err := r.RunString(`function g(n){ if (n <= 0) return 1; return g(n-1) + g(n-1); }
var k = 0; while (k < 2000) { g(3); k = k + 1; }
g(60)`)
			return err
		})
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: err = %v, want ErrTimeout", name, err)
		}
	}
}

// A stop of the world that starts while a loopless recursion runs waits for the recursion to give Go
// the goroutine, and the deadline's timer with it: the function-entry poll gives it when Go asks.
// Without, the whole process hangs, within's own timer included.
func TestTimeoutStopsLooplessRecursionUnderStop(t *testing.T) {
	for name, r := range limitRuntimes(t, WithTimeout(500*time.Millisecond)) {
		started := make(chan struct{})
		if err := r.Set("started", func() { close(started) }); err != nil {
			t.Fatal(err)
		}
		go func() {
			<-started
			time.Sleep(20 * time.Millisecond)
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms) // stops the world inside g(60)
		}()
		err := within(t, 10*time.Second, func() error {
			_, err := r.RunString(`function g(n){ if (n <= 0) return 1; return g(n-1) + g(n-1); }
var k = 0; while (k < 2000) { g(3); k = k + 1; }
started(); g(60)`)
			return err
		})
		if !errors.Is(err, ErrTimeout) {
			t.Fatalf("%s: err = %v, want ErrTimeout", name, err)
		}
	}
}
