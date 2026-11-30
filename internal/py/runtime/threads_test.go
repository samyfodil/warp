package runtime

import (
	"bytes"
	"errors"
	goruntime "runtime"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// runThreaded runs src on its own goroutine and returns its output, failing if it takes longer
// than limit (then interrupting it so the test can end).
func runThreaded(t *testing.T, src string, opts Options, limit time.Duration) (string, error, *Runtime) {
	t.Helper()
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts.Out = &out
	r, err := New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Run() }()
	select {
	case err := <-done:
		return out.String(), err, r
	case <-time.After(limit):
		r.Interrupt()
		<-done
		t.Fatalf("still running after %v; output so far:\n%s", limit, out.String())
	}
	return "", nil, nil
}

// TestThreadSwitchesOutLoop has a thread spin forever: the main thread, waiting for the GIL after a
// sleep, must still run, which only a switch at the loop's back edge allows. The spinning daemon
// thread then ends with the run.
func TestThreadSwitchesOutLoop(t *testing.T) {
	before := goruntime.NumGoroutine()
	out, err, _ := runThreaded(t, `import threading, time
def spin(n):
    i = 0
    while i < n:
        i += 1
    return i
spin(3)
out = [0]
def worker():
    out[0] = spin(4611686018427387903)
threading.Thread(target=worker, daemon=True).start()
time.sleep(0.02)
print("main ran", out[0])
`, Options{Host: hostos.Real()}, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if out != "main ran 0\n" {
		t.Fatalf("output %q", out)
	}
	waitGoroutines(t, before)
}

// TestInterruptEndsThreads interrupts a program whose main thread joins a thread blocked forever:
// Run returns, and no thread's goroutine outlives it.
func TestInterruptEndsThreads(t *testing.T) {
	before := goruntime.NumGoroutine()
	art, err := compiler.Compile(`import threading
ev = threading.Event()
t = threading.Thread(target=ev.wait)
t.start()
t.join()
`, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- r.Run() }()
	time.Sleep(50 * time.Millisecond)
	r.Interrupt()
	select {
	case err := <-done:
		if !errors.Is(err, ErrInterrupted) {
			t.Fatalf("Run = %v, want ErrInterrupted", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the interrupt did not end the run")
	}
	waitGoroutines(t, before)
}

func waitGoroutines(t *testing.T, want int) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); goruntime.NumGoroutine() > want; {
		if time.Now().After(end) {
			t.Fatalf("%d goroutines left, want %d", goruntime.NumGoroutine(), want)
		}
		time.Sleep(time.Millisecond)
	}
}

// TestCollectsWhileAThreadLoops has a thread spin while the main thread makes some 200 MB of cyclic
// garbage, which no count frees, in a 16 MB arena: whenever the main thread runs, the spinning one is parked where it gave up the
// runtime, at its loop's back edge or at a call, and the main thread must still collect under it.
func TestCollectsWhileAThreadLoops(t *testing.T) {
	for _, step := range []string{"i += 1", "i = inc(i)"} {
		out, err, r := runThreaded(t, `import threading, time
def inc(i):
    return i + 1
def spin(n):
    i = 0
    while i < n:
        `+step+`
    return i
spin(3)
threading.Thread(target=spin, args=(4611686018427387903,), daemon=True).start()
time.sleep(0.02)
def churn(n):
    t = 0
    for i in range(n):
        l = [i] * 64
        l.append(l)
        t += len(l) - 1
    return t
print(churn(200000))
`, Options{MemCap: 16 << 20, Host: hostos.Real()}, 60*time.Second)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if out != "12800000\n" {
			t.Fatalf("%s: output %q", step, out)
		}
		if r.Stats.Collections == 0 {
			t.Fatalf("%s: collections %+v", step, r.Stats)
		}
	}
}

// TestThreadSwitchesOutCalls has a thread recurse with no loop: the main thread, waiting for the GIL
// after a sleep, takes it at a call.
func TestThreadSwitchesOutCalls(t *testing.T) {
	out, err, _ := runThreaded(t, `import threading, time
def burn(n):
    if n == 0:
        return 1
    return burn(n - 1) + burn(n - 1)
burn(2)
threading.Thread(target=burn, args=(60,), daemon=True).start()
time.sleep(0.02)
print("main")
`, Options{Host: hostos.Real()}, 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if out != "main\n" {
		t.Fatalf("output %q", out)
	}
}
