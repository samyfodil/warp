package eventloop

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostmod"
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"

	"go.uber.org/goleak"
)

func TestRun(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	var calledAt;
	setTimeout(function() {
		calledAt = now();
	}, 1000);
	`

	loop := newLoop(t)
	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}
	startTime := clockNow()
	loop.Run(func(vm *js.Runtime) {
		if err = vm.Set("now", now(vm)); err != nil {
			return
		}
		_, err = vm.RunScript("main.js", prg)
	})
	if err != nil {
		t.Fatal(err)
	}
	var calledAt time.Time
	loop.Run(func(vm *js.Runtime) {
		calledAt, err = exportTime(vm, "calledAt")
	})
	if err != nil {
		t.Fatal(err)
	}
	if calledAt.IsZero() {
		t.Fatal("Not called")
	}
	if dur := calledAt.Sub(startTime); dur < time.Second-loopClockGrain {
		t.Fatal(dur)
	}
}

func TestStart(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	var calledAt;
	setTimeout(function() {
		calledAt = now();
	}, 1000);
	`

	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}

	loop := newLoop(t)
	startTime := clockNow()
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}

	loop.RunOnLoop(func(vm *js.Runtime) {
		if err := vm.Set("now", now(vm)); err != nil {
			t.Error(err)
			return
		}
		if _, err := vm.RunScript("main.js", prg); err != nil {
			t.Error(err)
		}
	})

	time.Sleep(2 * time.Second)
	if remainingJobs := loop.Stop(); remainingJobs != 0 {
		t.Fatal(remainingJobs)
	}

	var calledAt time.Time
	loop.Run(func(vm *js.Runtime) {
		calledAt, err = exportTime(vm, "calledAt")
	})
	if err != nil {
		t.Fatal(err)
	}
	if calledAt.IsZero() {
		t.Fatal("Not called")
	}
	if dur := calledAt.Sub(startTime); dur < time.Second-loopClockGrain {
		t.Fatal(dur)
	}
}

func TestStartInForeground(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	var calledAt;
	setTimeout(function() {
		calledAt = now();
	}, 1000);
	`

	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}

	loop := newLoop(t)
	startTime := clockNow()
	go func() {
		if err := loop.StartInForeground(); err != nil {
			t.Error(err)
		}
	}()

	loop.RunOnLoop(func(vm *js.Runtime) {
		if err := vm.Set("now", now(vm)); err != nil {
			t.Error(err)
			return
		}
		if _, err := vm.RunScript("main.js", prg); err != nil {
			t.Error(err)
		}
	})

	time.Sleep(2 * time.Second)
	if remainingJobs := loop.Stop(); remainingJobs != 0 {
		t.Fatal(remainingJobs)
	}

	var calledAt time.Time
	loop.Run(func(vm *js.Runtime) {
		calledAt, err = exportTime(vm, "calledAt")
	})
	if err != nil {
		t.Fatal(err)
	}
	if calledAt.IsZero() {
		t.Fatal("Not called")
	}
	if dur := calledAt.Sub(startTime); dur < time.Second-loopClockGrain {
		t.Fatal(dur)
	}
}

func TestInterval(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	var count = 0;
	var t = setInterval(function(times) {
		console.log("tick");
		if (++count > times) {
			clearInterval(t);
		}
	}, 1000, 2);
	console.log("Started");
	`

	loop := newLoop(t)
	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}

	loop.Run(func(vm *js.Runtime) {
		_, err = vm.RunScript("main.js", prg)
	})
	if err != nil {
		t.Fatal(err)
	}

	var count int64
	loop.Run(func(vm *js.Runtime) {
		count, err = integerOf(vm, "count")
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatal(count)
	}
}

func TestImmediate(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	let log = [];
	function cb(arg) {
		log.push(arg);
	}
	var i;
	var t = setImmediate(function() {
		cb("tick");
		setImmediate(cb, "tick 2");
		i = setImmediate(cb, "should not run")
	});
	setImmediate(function() {
		clearImmediate(i);
	});
	cb("Started");
	`

	loop := newLoop(t)
	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}
	loop.Run(func(vm *js.Runtime) {
		_, err = vm.RunScript("main.js", prg)
	})
	if err != nil {
		t.Fatal(err)
	}

	loop.Run(func(vm *js.Runtime) {
		_, err = vm.RunString(`
		if (log.length != 3) {
			throw new Error("Invalid log length: " + log);
		}
		if (log[0] !== "Started" || log[1] !== "tick" || log[2] !== "tick 2") {
			throw new Error("Invalid log: " + log);
		}
		`)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The native immediates run in one check phase, in one callback scope, before the JS immediates: one
// that throws is uncaught in the scope and the next still runs, as RunAndClearNativeImmediates
// drains them.
func TestNativeImmediateAfterAnUncaughtOne(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	var err error
	loop.Run(func(vm *js.Runtime) {
		var natives, process, first, second js.Value
		if natives, err = vm.RunString(`
		var log = [];
		setImmediate(() => log.push("js immediate"));
		globalThis.natives = {
			process: { _fatalException(e) { log.push("uncaught " + e.message); return true; }, emit() {} },
			first() { log.push("first"); throw new Error("boom"); },
			second() { log.push("second"); },
		};
		`); err != nil {
			return
		}
		if process, err = natives.Get("process"); err != nil {
			return
		}
		if first, err = natives.Get("first"); err != nil {
			return
		}
		if second, err = natives.Get("second"); err != nil {
			return
		}
		if err = loop.AttachProcess(process); err != nil {
			return
		}
		if err = loop.SetUnrefImmediate(first); err != nil {
			return
		}
		err = loop.SetUnrefImmediate(second)
	})
	if err != nil {
		t.Fatal(err)
	}
	var got string
	loop.Run(func(vm *js.Runtime) {
		var v js.Value
		v, err = vm.RunString(`log.join()`)
		got = v.String()
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := "first,uncaught boom,second,js immediate"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestRunNoSchedule(t *testing.T) {
	loop := newLoop(t)
	fired := false
	loop.Run(func(vm *js.Runtime) { // should not hang
		fired = true
		// do not schedule anything
	})

	if !fired {
		t.Fatal("Not fired")
	}
}

// TestRunWithConsole: a loop without node prints the console as d8 does, log bare, error to stderr
// with its method named; with the console off the calls print nothing.
func TestRunWithConsole(t *testing.T) {
	const SCRIPT = `
	console.log("Started", 1, Symbol("s"));
	console.info("info");
	console.error("err");
	console.assert(true, "hidden");
	console.assert(false, "shown");
	console.time("not printed");
	`
	for _, on := range []bool{true, false} {
		var out, errOut strings.Builder
		loop := newLoop(t, EnableConsole(on), WithStdout(&out), WithStderr(&errOut))
		prg, err := compile(SCRIPT)
		if err != nil {
			t.Fatal(err)
		}
		loop.Run(func(vm *js.Runtime) {
			_, err = vm.RunScript("main.js", prg)
		})
		if err != nil {
			t.Fatal("console call errored:", err)
		}
		wantOut, wantErr := "Started 1 s\nconsole.info: info\nconsole.assert: shown\n", "console.error: err\n"
		if !on {
			wantOut, wantErr = "", ""
		}
		if out.String() != wantOut || errOut.String() != wantErr {
			t.Errorf("console %v: stdout %q stderr %q, want %q %q", on, out.String(), errOut.String(), wantOut, wantErr)
		}
	}
}

func TestClearIntervalRace(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	console.log("calling setInterval");
	var t = setInterval(function() {
		console.log("tick");
	}, 500);
	console.log("calling sleep");
	sleep(2000);
	console.log("calling clearInterval");
	clearInterval(t);
	`

	loop := newLoop(t)
	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}
	// Should not hang
	loop.Run(func(vm *js.Runtime) {
		err = vm.Set("sleep", func(c js.FunctionCall) (js.Value, error) {
			ms, err := c.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			<-time.After(time.Duration(ms) * time.Millisecond)
			return js.Value{}, nil
		})
		if err != nil {
			return
		}
		_, err = vm.RunScript("main.js", prg)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestNativeTimeout(t *testing.T) {
	t.Parallel()
	fired := false
	loop := newLoop(t)
	loop.SetTimeout(func(*js.Runtime) {
		fired = true
	}, 1*time.Second)
	loop.Run(func(*js.Runtime) {
		// do not schedule anything
	})
	if !fired {
		t.Fatal("Not fired")
	}
}

func TestNativeClearTimeout(t *testing.T) {
	t.Parallel()
	fired := false
	loop := newLoop(t)
	timer := loop.SetTimeout(func(*js.Runtime) {
		fired = true
	}, 2*time.Second)
	loop.SetTimeout(func(*js.Runtime) {
		loop.ClearTimeout(timer)
	}, 1*time.Second)
	loop.Run(func(*js.Runtime) {
		// do not schedule anything
	})
	if fired {
		t.Fatal("Cancelled timer fired!")
	}
}

func TestNativeInterval(t *testing.T) {
	t.Parallel()
	count := 0
	loop := newLoop(t)
	var i *Interval
	i = loop.SetInterval(func(*js.Runtime) {
		t.Log("tick")
		count++
		if count > 2 {
			loop.ClearInterval(i)
		}
	}, 1*time.Second)
	loop.Run(func(*js.Runtime) {
		// do not schedule anything
	})
	if count != 3 {
		t.Fatal("Expected interval to fire 3 times, got", count)
	}
}

func TestNativeClearInterval(t *testing.T) {
	t.Parallel()
	count := 0
	loop := newLoop(t)
	loop.Run(func(*js.Runtime) {
		i := loop.SetInterval(func(*js.Runtime) {
			t.Log("tick")
			count++
		}, 500*time.Millisecond)
		<-time.After(2 * time.Second)
		loop.ClearInterval(i)
	})
	if count != 0 {
		t.Fatal("Expected interval to fire 0 times, got", count)
	}
}

func TestSetAndClearOnStoppedLoop(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	timeout := loop.SetTimeout(func(runtime *js.Runtime) {
		t.Error("must not run")
	}, 1*time.Millisecond)
	loop.ClearTimeout(timeout)
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	loop.Terminate()
}

func TestSetTimeoutConcurrent(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	ch := make(chan struct{}, 1)
	loop.SetTimeout(func(*js.Runtime) {
		ch <- struct{}{}
	}, 100*time.Millisecond)
	<-ch
	loop.Stop()
}

func TestClearTimeoutConcurrent(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	timer := loop.SetTimeout(func(*js.Runtime) {
	}, 100*time.Millisecond)
	loop.ClearTimeout(timer)
	loop.Stop()
	if c := loop.refs(); c != 0 {
		t.Fatalf("refs: %d", c)
	}
}

func TestClearIntervalConcurrent(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	ch := make(chan struct{}, 1)
	i := loop.SetInterval(func(*js.Runtime) {
		ch <- struct{}{}
	}, 500*time.Millisecond)

	<-ch
	loop.ClearInterval(i)
	loop.Stop()
	if c := loop.refs(); c != 0 {
		t.Fatalf("refs: %d", c)
	}
}

func TestRunOnStoppedLoop(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	var failed, quit int32
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for atomic.LoadInt32(&failed) == 0 && atomic.LoadInt32(&quit) == 0 {
			if err := loop.Start(); err != nil {
				t.Error(err)
				return
			}
			time.Sleep(10 * time.Millisecond)
			loop.Stop()
		}
	}()
	go func() {
		defer wg.Done()
		for atomic.LoadInt32(&failed) == 0 && atomic.LoadInt32(&quit) == 0 {
			loop.RunOnLoop(func(*js.Runtime) {
				if !loop.running && atomic.CompareAndSwapInt32(&failed, 0, 1) {
					close(done)
				}
			})
			time.Sleep(10 * time.Millisecond)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	atomic.StoreInt32(&quit, 1)
	wg.Wait()
	loop.Stop()
	if atomic.LoadInt32(&failed) != 0 {
		t.Fatal("running job on stopped loop")
	}
}

func TestPromise(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	let result;
	const p = new Promise((resolve, reject) => {
		setTimeout(() => {resolve("passed")}, 500);
	});
	p.then(value => {
		result = value;
	});
	`

	loop := newLoop(t)
	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}
	loop.Run(func(vm *js.Runtime) {
		_, err = vm.RunScript("main.js", prg)
	})
	if err != nil {
		t.Fatal(err)
	}
	loop.Run(func(vm *js.Runtime) {
		var result, want js.Value
		if result, err = vm.Get("result"); err != nil {
			return
		}
		if want, err = vm.ToValue("passed"); err != nil {
			return
		}
		if !result.SameAs(want) {
			err = fmt.Errorf("unexpected result: %v", result)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestPromiseNative(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	let result;
	p.then(value => {
		result = value;
		done();
	});
	`

	loop := newLoop(t)
	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan error)
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	defer loop.Stop()

	loop.RunOnLoop(func(vm *js.Runtime) {
		err := vm.Set("done", func(js.FunctionCall) (js.Value, error) {
			ch <- nil
			return js.Value{}, nil
		})
		if err != nil {
			ch <- err
			return
		}
		p, resolve, _, err := vm.NewPromise()
		if err != nil {
			ch <- err
			return
		}
		if err = vm.Set("p", p); err != nil {
			ch <- err
			return
		}
		if _, err = vm.RunScript("main.js", prg); err != nil {
			ch <- err
			return
		}
		go func() {
			time.Sleep(500 * time.Millisecond)
			loop.RunOnLoop(func(*js.Runtime) {
				if err := resolve("passed"); err != nil {
					ch <- err
				}
			})
		}()
	})
	err = <-ch
	if err != nil {
		t.Fatal(err)
	}
	loop.RunOnLoop(func(vm *js.Runtime) {
		result, err := vm.Get("result")
		if err != nil {
			ch <- err
			return
		}
		want, err := vm.ToValue("passed")
		if err != nil {
			ch <- err
			return
		}
		if !result.SameAs(want) {
			ch <- fmt.Errorf("unexpected result: %v", result)
		} else {
			ch <- nil
		}
	})
	err = <-ch
	if err != nil {
		t.Fatal(err)
	}
}

func TestEventLoop_StopNoWait(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	var ran int32
	loop.Run(func(runtime *js.Runtime) {
		loop.SetTimeout(func(*js.Runtime) {
			atomic.StoreInt32(&ran, 1)
		}, 5*time.Second)

		loop.SetTimeout(func(*js.Runtime) {
			loop.StopNoWait()
		}, 500*time.Millisecond)
	})

	if atomic.LoadInt32(&ran) != 0 {
		t.Fatal("ran != 0")
	}
}

func TestEventLoop_ClearRunningTimeout(t *testing.T) {
	t.Parallel()
	const SCRIPT = `
	var called = 0;
	let aTimer;
	function a() {
		if (++called > 5) {
			return;
		}
		if (aTimer) {
			clearTimeout(aTimer);
		}
		console.log("ok");
		aTimer = setTimeout(a, 500);
	}
	a();`

	prg, err := compile(SCRIPT)
	if err != nil {
		t.Fatal(err)
	}

	loop := newLoop(t)

	loop.Run(func(vm *js.Runtime) {
		_, err = vm.RunScript("main.js", prg)
	})

	if err != nil {
		t.Fatal(err)
	}

	var called int64
	loop.Run(func(vm *js.Runtime) {
		called, err = integerOf(vm, "called")
	})
	if err != nil {
		t.Fatal(err)
	}
	if called != 6 {
		t.Fatal(called)
	}
}

func TestEventLoop_Terminate(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent())

	loop := newLoop(t)
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	interval := loop.SetInterval(func(vm *js.Runtime) {}, 10*time.Millisecond)
	time.Sleep(500 * time.Millisecond)
	loop.ClearInterval(interval)
	loop.Terminate()

	if loop.SetTimeout(func(*js.Runtime) {}, time.Millisecond) != nil {
		t.Fatal("was able to SetTimeout()")
	}
	if loop.SetInterval(func(*js.Runtime) {}, time.Millisecond) != nil {
		t.Fatal("was able to SetInterval()")
	}
	if loop.RunOnLoop(func(*js.Runtime) {}) {
		t.Fatal("was able to RunOnLoop()")
	}

	ch := make(chan struct{})
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	if !loop.RunOnLoop(func(runtime *js.Runtime) {
		close(ch)
	}) {
		t.Fatal("RunOnLoop() has failed after restart")
	}
	<-ch
	loop.Terminate()
}

// The thread pool's idle workers outlive the loop, as libuv's threads do.
var ignoreWorkers = goleak.IgnoreAnyFunction("github.com/samyfodil/warp/nodejs/eventloop.(*workPool).run")

// RunAsync's work runs off the loop, its done runs on it, and a pending request keeps Run from
// returning, as a pending timer does.
func TestRunAsync(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent(), ignoreWorkers)
	loop := newLoop(t, EnableConsole(false))
	var order []string
	var workGoroutineRan, doneOnLoop atomic.Bool
	loop.Run(func(vm *js.Runtime) {
		if Get(vm) != loop {
			t.Error("Get(vm) is not the loop")
		}
		release := make(chan struct{})
		loop.RunAsync(func() {
			<-release // blocks until the loop has moved on: work is not on the loop's goroutine
			workGoroutineRan.Store(true)
		}, func(r *js.Runtime) {
			doneOnLoop.Store(r == vm)
			order = append(order, "done")
		})
		order = append(order, "sync")
		close(release)
	})
	if !workGoroutineRan.Load() || !doneOnLoop.Load() {
		t.Fatalf("work ran: %v, done on the loop: %v", workGoroutineRan.Load(), doneOnLoop.Load())
	}
	if fmt.Sprint(order) != "[sync done]" {
		t.Fatalf("order %v", order)
	}
}

// An async host call keeps the loop alive, and its completion from another goroutine wakes the loop,
// which settles it in the poll phase.
func TestAsyncHostCall(t *testing.T) {
	const iface = "acme:later/later@1.0.0"
	reg := hostmod.New()
	if err := reg.DefineSource("later.wit", "package acme:later@1.0.0;\ninterface later {\n  twice: async func(v: u32) -> u32;\n}"); err != nil {
		t.Fatal(err)
	}
	if err := reg.ImplementAsync(iface, "twice", func(_ context.Context, args []hostmod.Value, done func([]hostmod.Value, error)) {
		v := args[0].(uint32)
		time.AfterFunc(100*time.Millisecond, func() { done([]hostmod.Value{2 * v}, nil) })
	}); err != nil {
		t.Fatal(err)
	}
	loop := newLoop(t, EnableConsole(false), WithEngineOptions(js.WithHostModules(reg)))
	ran := make(chan error, 1)
	go func() {
		ran <- loop.Run(func(vm *js.Runtime) {
			ex, err := vm.HostModuleExports(iface)
			if err == nil {
				err = vm.Set("twice", ex["twice"])
			}
			if err == nil {
				_, err = vm.RunString(`twice(21).then((v) => { globalThis.got = v; })`)
			}
			if err != nil {
				t.Error(err)
			}
		})
	}()
	select {
	case err := <-ran:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the loop did not wake for the completion")
	}
	got, err := loop.vm.Get("got")
	if err != nil || got.String() != "42" {
		t.Fatalf("got %v, %v: the loop ended before the call settled", got, err)
	}
}

// Terminate waits for a request in flight and drops its done; the loop still restarts.
func TestRunAsyncTerminate(t *testing.T) {
	defer goleak.VerifyNone(t, goleak.IgnoreCurrent(), ignoreWorkers)
	loop := newLoop(t, EnableConsole(false))
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	var doneRan atomic.Bool
	loop.RunOnLoop(func(*js.Runtime) {
		loop.RunAsync(func() {
			close(started)
			<-release
		}, func(*js.Runtime) { doneRan.Store(true) })
	})
	<-started
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(release)
	}()
	loop.Terminate()
	if doneRan.Load() {
		t.Fatal("done ran after Terminate")
	}
	ran := make(chan struct{})
	loop.Run(func(vm *js.Runtime) {
		loop.RunAsync(func() {}, func(*js.Runtime) { close(ran) })
	})
	<-ran
}

// A loop that is running refuses a second Start or Run with ErrAlreadyStarted.
func TestStartTwice(t *testing.T) {
	t.Parallel()
	loop := newLoop(t)
	if err := loop.Start(); err != nil {
		t.Fatal(err)
	}
	defer loop.Stop()
	if err := loop.Start(); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("second Start: %v", err)
	}
	if err := loop.Run(func(*js.Runtime) {}); !errors.Is(err, ErrAlreadyStarted) {
		t.Fatalf("Run on a running loop: %v", err)
	}
}

// compile stands in for goja.Compile: warp compiles a script when it runs it (and caches the
// compiled unit by source), so the "program" is the source itself.
func compile(src string) (string, error) { return src, nil }

// now stands in for goja's reflection of time.Now: it returns clockNow in microseconds, which
// exportTime (standing in for ExportTo) turns back into a time.Time.
func now(vm *js.Runtime) js.Func {
	return func(js.FunctionCall) (js.Value, error) { return vm.ToValue(clockNow().UnixMicro()) }
}

// clockNow reads the clock the loop times its timers by, as libuv reads uv_hrtime: Go's own clocks
// move in steps of up to 15.6ms on Windows, which can make a timer look a step early.
func clockNow() time.Time { return time.UnixMicro(hostos.Monotonic() / 1e3) }

func integerOf(vm *js.Runtime, name string) (int64, error) {
	v, err := vm.Get(name)
	if err != nil {
		return 0, err
	}
	return v.ToInteger()
}

func exportTime(vm *js.Runtime, name string) (time.Time, error) {
	v, err := vm.Get(name)
	if err != nil || !v.IsNumber() {
		return time.Time{}, err
	}
	n, err := v.ToInteger()
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMicro(n), nil
}

func newLoop(t *testing.T, opts ...Option) *EventLoop {
	t.Helper()
	loop, err := NewEventLoop(append([]Option{WithEngineOptions(js.WithHost(hostos.Real()))}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	if err := DefineGlobals(loop.vm, "setTimeout", "clearTimeout", "setInterval", "clearInterval", "setImmediate",
		"clearImmediate", "queueMicrotask"); err != nil {
		t.Fatal(err)
	}
	return loop
}

// loopClockGrain is the loop clock's resolution. Node's timers count from the loop's cached time in
// whole milliseconds (uv_now), so a timer can fire up to a millisecond short of its delay measured
// on the wall clock from the setTimeout call.
const loopClockGrain = time.Millisecond

// A timer due in 1ms waits at most 1ms and never a negative time, which poll takes as forever:
// the busy goroutines get the test's goroutine preempted at arbitrary points of pollTimeout.
func TestPollTimeoutNotPastTheExpiry(t *testing.T) {
	vm, err := js.New()
	if err != nil {
		t.Fatal(err)
	}
	defer vm.Close()
	loop := &EventLoop{base: nodehost.Hrtime(), canRun: 1, vm: vm}
	loop.timer.refed = true
	stop := make(chan struct{})
	defer close(stop)
	for range runtime.GOMAXPROCS(0) {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
			}
		}()
	}
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); {
		loop.updateTime()
		loop.scheduleTimer(1)
		if d, block := loop.pollTimeout(); block && (d <= 0 || d > time.Millisecond) {
			t.Fatalf("a timer due in 1ms waits %v", d)
		}
	}
}
