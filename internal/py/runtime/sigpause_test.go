package runtime

import (
	goruntime "runtime"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// signalRun runs src and returns its output, failing if it is still running after 20s. hook, when
// given, is the runtime's sigHook; done is closed when the program has ended.
func signalRun(t *testing.T, src string, hook func(r *Runtime, at string, done <-chan struct{})) string {
	t.Helper()
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	r, err := New(art, Options{Host: hostos.Real(), Out: &out})
	if err != nil {
		t.Fatal(err)
	}
	if goruntime.GOOS == "windows" || r.sigNum("SIGUSR1") == 0 {
		t.Skipf("%s has no signal.pause", r.platform())
	}
	done := make(chan struct{})
	if hook != nil {
		r.sigHook = func(at string) { hook(r, at, done) }
	}
	var runErr error
	go func() {
		runErr = r.Run()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		r.Interrupt()
		<-done
		t.Fatalf("still running after 20s; output so far:\n%s", out.String())
	}
	if runErr != nil {
		t.Fatal(runErr)
	}
	return out.String()
}

// awaitWait returns once the program waits with the GIL released, or has ended.
func awaitWait(r *Runtime, done <-chan struct{}) {
	for {
		r.gil.mu.Lock()
		held := r.gil.held
		r.gil.mu.Unlock()
		if !held {
			return
		}
		select {
		case <-done:
			return
		case <-time.After(time.Millisecond):
		}
	}
}

// TestPauseSignalMidDelivery pauses while a Signal has posted its signal and woken the arrival
// waiters but not yet asked for its handler: pause must still return once the handler has run.
func TestPauseSignalMidDelivery(t *testing.T) {
	mid, sent := make(chan struct{}), make(chan struct{})
	out := signalRun(t, `import signal
got = []
signal.signal(signal.SIGUSR1, lambda s, f: got.append(s))
signal.pause()
print(len(got))
`, func(r *Runtime, at string, done <-chan struct{}) {
		switch at {
		case "pause":
			go func() {
				r.Signal(r.sigNum("SIGUSR1"))
				close(sent)
			}()
			<-mid
		case "signal":
			close(mid)
			awaitWait(r, done)
		}
	})
	<-sent
	if out != "1\n" {
		t.Fatalf("output %q", out)
	}
}

// TestPauseIgnoredSignal sends pause signals that are ignored, by SIG_IGN and by default, one before
// it waits and two while it does, then one with a handler: only that one ends it.
func TestPauseIgnoredSignal(t *testing.T) {
	sent := make(chan struct{})
	out := signalRun(t, `import signal
got = []
signal.signal(signal.SIGALRM, lambda s, f: got.append("alarm"))
signal.signal(signal.SIGUSR1, signal.SIG_IGN)
signal.pause()
print(got)
`, func(r *Runtime, at string, done <-chan struct{}) {
		if at != "pause" {
			return
		}
		r.Signal(r.sigNum("SIGUSR1"))
		go func() {
			defer close(sent)
			for _, name := range []string{"SIGUSR1", "SIGWINCH", "SIGALRM"} {
				awaitWait(r, done)
				r.Signal(r.sigNum(name))
				select {
				case <-done:
				case <-time.After(100 * time.Millisecond):
				}
			}
		}()
	})
	<-sent
	if out != "['alarm']\n" {
		t.Fatalf("output %q", out)
	}
}

// TestSignalWakesMainAmongWaitingThreads: a signal ends the main thread's wait at once though other
// threads wait too.
func TestSignalWakesMainAmongWaitingThreads(t *testing.T) {
	out := signalRun(t, `import signal, threading, time
class Alarm(Exception): pass
def alarm(s, f):
    raise Alarm
signal.signal(signal.SIGALRM, alarm)
ev = threading.Event()
threads = [threading.Thread(target=ev.wait) for _ in range(8)]
for t in threads:
    t.start()
for i in range(5):
    try:
        signal.setitimer(signal.ITIMER_REAL, 0.05)
        time.sleep(60)
    except Alarm:
        print(i)
ev.set()
for t in threads:
    t.join()
`, nil)
	if out != "0\n1\n2\n3\n4\n" {
		t.Fatalf("output %q", out)
	}
}

// TestSigwaitUnblocked: sigwait takes a signal it waits for though the program does not block it,
// and its handler does not run.
func TestSigwaitUnblocked(t *testing.T) {
	out := signalRun(t, `import signal
got = []
signal.signal(signal.SIGALRM, lambda s, f: got.append(s))
for i in range(5):
    signal.setitimer(signal.ITIMER_REAL, 0.05)
    print(int(signal.sigwait([signal.SIGALRM])), got)
`, nil)
	if out != "14 []\n14 []\n14 []\n14 []\n14 []\n" {
		t.Fatalf("output %q", out)
	}
}
