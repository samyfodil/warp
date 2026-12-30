package runtime

import (
	"fmt"
	"io"
	"sort"
	"syscall"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/model"
)

// Signals are docs/56 §7.73, Modules/signalmodule.c over a runtime's own signal state: the host's
// signals belong to the embedding process, so a program's signals come from raise_signal, alarm and
// setitimer, pthread_kill, os.kill of its own pid, and Runtime.Signal (which the CLI calls for the
// signals it receives). A tripped signal marks the GIL's drop flag and preempts native code, so the
// next safe point (a back edge, a call, a yield exit) runs its handler in the main thread, as
// CPython runs handlers between bytecodes; a wait wakes, runs it and resumes (PEP 475). SIG_DFL
// applies the default action: most signals end the run as the process would end (no finally, no
// atexit: SignalExit), a few are ignored.

// SignalExit is how a run ends when a signal's default action terminates it.
type SignalExit struct{ Signal int }

func (e *SignalExit) Error() string { return fmt.Sprintf("py: terminated by signal %d", e.Signal) }

type sigTimer struct {
	stop     chan struct{}
	deadline time.Time     // ITIMER_REAL
	cpuAt    time.Duration // ITIMER_VIRTUAL and ITIMER_PROF: the CPU time it fires at
	interval time.Duration
}

type sigState struct {
	handlers [65]Value // Int(0) SIG_DFL, Int(1) SIG_IGN, or a callable
	blocked  uint64    // pthread_sigmask's mask, bit sig-1
	wakeup   int       // set_wakeup_fd's descriptor, -1 for none
	timers   [3]*sigTimer
	sigint   [65]bool // siginterrupt's flags
	// A trip writes the signal's number to the wakeup descriptor (trip_signal) from whatever goroutine
	// trips it: with the host's send where wakeSend (a socket on Windows), else to what the
	// descriptor is now (wakeW, nil once it is closed); wakeWarn reports a full buffer too, and
	// wakeFails hold the failures until the main thread reports them. sigMu guards them.
	wakeSend  bool
	wakeWarn  bool
	wakeNet   hostos.Net
	wakeW     io.Writer
	wakeFails []wakeFail
}

// wakeFail is a trip's failed write to the wakeup descriptor; send where it was a socket's send.
type wakeFail struct {
	err  error
	send bool
}

// platformSigNums are each platform's signal numbers: glibc's on Linux, macOS's, the CRT's on
// Windows.
var platformSigNums = map[string]map[string]int{
	"linux": {"SIGHUP": 1, "SIGINT": 2, "SIGQUIT": 3, "SIGILL": 4, "SIGTRAP": 5, "SIGABRT": 6, "SIGIOT": 6,
		"SIGBUS": 7, "SIGFPE": 8, "SIGKILL": 9, "SIGUSR1": 10, "SIGSEGV": 11, "SIGUSR2": 12, "SIGPIPE": 13, "SIGALRM": 14,
		"SIGTERM": 15, "SIGSTKFLT": 16, "SIGCHLD": 17, "SIGCLD": 17, "SIGCONT": 18, "SIGSTOP": 19, "SIGTSTP": 20,
		"SIGTTIN": 21, "SIGTTOU": 22, "SIGURG": 23, "SIGXCPU": 24, "SIGXFSZ": 25, "SIGVTALRM": 26, "SIGPROF": 27,
		"SIGWINCH": 28, "SIGIO": 29, "SIGPOLL": 29, "SIGPWR": 30, "SIGSYS": 31, "SIGRTMIN": 34, "SIGRTMAX": 64},
	"darwin": {"SIGHUP": 1, "SIGINT": 2, "SIGQUIT": 3, "SIGILL": 4, "SIGTRAP": 5, "SIGABRT": 6, "SIGIOT": 6,
		"SIGEMT": 7, "SIGFPE": 8, "SIGKILL": 9, "SIGBUS": 10, "SIGSEGV": 11, "SIGSYS": 12, "SIGPIPE": 13, "SIGALRM": 14,
		"SIGTERM": 15, "SIGURG": 16, "SIGSTOP": 17, "SIGTSTP": 18, "SIGCONT": 19, "SIGCHLD": 20, "SIGTTIN": 21,
		"SIGTTOU": 22, "SIGIO": 23, "SIGXCPU": 24, "SIGXFSZ": 25, "SIGVTALRM": 26, "SIGPROF": 27, "SIGWINCH": 28,
		"SIGINFO": 29, "SIGUSR1": 30, "SIGUSR2": 31},
	"windows": {"SIGINT": 2, "SIGILL": 4, "SIGFPE": 8, "SIGSEGV": 11, "SIGTERM": 15, "SIGBREAK": 21, "SIGABRT": 22},
}

// sigNums are the platform's signal numbers by name.
func (r *Runtime) sigNums() map[string]int { return platformSigNums[r.platform()] }

func (r *Runtime) sigNum(name string) int { return r.sigNums()[name] }

// nsig is NSIG: one past the largest signal number.
func (r *Runtime) nsig() int {
	switch r.platform() {
	case "darwin":
		return 32
	case "windows":
		return 23
	}
	return 65
}

// validSignal is a signal number the platform has: Linux reserves 32 and 33 for its threads
// library.
func (r *Runtime) validSignal(s int) bool {
	switch r.platform() {
	case "linux":
		return s >= 1 && s < 65 && s != 32 && s != 33
	case "windows":
		for _, n := range r.sigNums() {
			if n == s {
				return true
			}
		}
		return false
	}
	return s >= 1 && s < r.nsig()
}

// sigDefaultIgnored are the signals whose default action is to do nothing; the stop signals are
// here too, as a runtime cannot stop. Every other default action ends the run.
func (r *Runtime) sigDefaultIgnored(s int) bool {
	for _, n := range []string{"SIGCHLD", "SIGCONT", "SIGURG", "SIGWINCH", "SIGSTOP", "SIGTSTP", "SIGTTIN", "SIGTTOU", "SIGINFO"} {
		if v, ok := r.sigNums()[n]; ok && v == s {
			return true
		}
	}
	return false
}

// glibcSigNames is strsignal's text on Linux.
var glibcSigNames = map[int]string{1: "Hangup", 2: "Interrupt", 3: "Quit", 4: "Illegal instruction", 5: "Trace/breakpoint trap",
	6: "Aborted", 7: "Bus error", 8: "Floating point exception", 9: "Killed", 10: "User defined signal 1",
	11: "Segmentation fault", 12: "User defined signal 2", 13: "Broken pipe", 14: "Alarm clock", 15: "Terminated",
	16: "Stack fault", 17: "Child exited", 18: "Continued", 19: "Stopped (signal)", 20: "Stopped", 21: "Stopped (tty input)",
	22: "Stopped (tty output)", 23: "Urgent I/O condition", 24: "CPU time limit exceeded", 25: "File size limit exceeded",
	26: "Virtual timer expired", 27: "Profiling timer expired", 28: "Window changed", 29: "I/O possible", 30: "Power failure",
	31: "Bad system call"}

func (r *Runtime) sigs() *sigState {
	if r.sig == nil {
		st := &sigState{wakeup: -1}
		for i := range st.handlers {
			st.handlers[i] = Int(0)
		}
		// CPython's start-up: SIGINT raises KeyboardInterrupt, SIGPIPE and SIGXFSZ are ignored.
		st.handlers[r.sigNum("SIGINT")] = Value{Kind: model.KBuiltin, Payload: uint64(defaultIntHandler)}
		if p := r.sigNum("SIGPIPE"); p != 0 {
			st.handlers[p] = Int(1)
		}
		if x := r.sigNum("SIGXFSZ"); x != 0 {
			st.handlers[x] = Int(1)
		}
		r.sigMu.Lock()
		r.sig = st
		r.sigMu.Unlock()
		r.sigFatalUpdate()
	}
	return r.sig
}

// sigFatalUpdate recomputes sigFatal and sigCaught after a handler or the mask changed.
func (r *Runtime) sigFatalUpdate() {
	r.sigMu.Lock()
	blocked := r.sig.blocked
	r.sigMu.Unlock()
	var fatal, caught uint64
	for s := 1; s < 65; s++ {
		bit := uint64(1) << uint(s-1)
		switch h := r.sig.handlers[s]; {
		case h == Int(0):
			if r.validSignal(s) && !r.sigDefaultIgnored(s) && blocked&bit == 0 {
				fatal |= bit
			}
		case h != Int(1):
			caught |= bit
		}
	}
	r.sigFatal.Store(fatal)
	r.sigCaught.Store(caught)
}

// SignalFatal reports, from any goroutine, whether signal sig's arrival ends the process at once:
// its handler is SIG_DFL, its default action terminates and it is not blocked. The embedder then
// applies that action itself, as the system would even while the program is in a system call;
// Signal delivers every other signal.
func (r *Runtime) SignalFatal(sig int) bool {
	return sig > 0 && sig < 65 && r.sigFatal.Load()&(1<<uint(sig-1)) != 0
}

// Signal delivers signal sig to the program from any goroutine: its handler runs in the main thread
// at the next safe point (Python's signals, not the embedder's Interrupt, which stops the run).
func (r *Runtime) Signal(sig int) {
	if sig <= 0 || sig >= 65 {
		return
	}
	bit := uint64(1) << uint(sig-1)
	r.sigPending.Or(bit)
	r.sigMu.Lock()
	if r.sigArrive != nil {
		close(r.sigArrive)
		r.sigArrive = nil
	}
	if r.sig != nil && r.sig.blocked&bit == 0 {
		r.sigWakeWrite(sig)
	}
	r.sigMu.Unlock()
	if r.sigHook != nil {
		r.sigHook("signal")
	}
	r.sigAttention()
}

// sigWakeWrite writes signal sig's number to the wakeup descriptor where its handler is the program's,
// as trip_signal does when the system delivers it; a failure, or a full buffer where the program
// asked to hear of one, waits for the main thread to report it. sigMu is held.
func (r *Runtime) sigWakeWrite(sig int) {
	st := r.sig
	if st == nil || st.wakeup == -1 || r.sigCaught.Load()&(1<<uint(sig-1)) == 0 {
		return
	}
	b := []byte{byte(sig)}
	var err error
	switch {
	case st.wakeSend:
		_, err = st.wakeNet.Sendto(st.wakeup, b, 0, nil)
	case st.wakeW == nil:
		err = syscall.EBADF
	default:
		_, err = st.wakeW.Write(b)
	}
	if err != nil && (st.wakeWarn || !hostos.WouldBlock(err)) {
		st.wakeFails = append(st.wakeFails, wakeFail{err, st.wakeSend})
	}
}

// sigWakeFailed reports whether trips' failed writes wait to be reported.
func (r *Runtime) sigWakeFailed() bool {
	r.sigMu.Lock()
	defer r.sigMu.Unlock()
	return r.sig != nil && len(r.sig.wakeFails) > 0
}

// sigWakeReport reports the trips' failed writes, as the pending calls report_wakeup_write_error
// and report_wakeup_send_error do: through sys.unraisablehook, the exception in hand kept.
func (r *Runtime) sigWakeReport() {
	r.sigMu.Lock()
	fails := r.sig.wakeFails
	r.sig.wakeFails = nil
	r.sigMu.Unlock()
	for _, f := range fails {
		if f.send {
			code, _ := hostos.WinError(f.err)
			r.unraisableMsg(None, r.winErr(code), "Exception ignored when trying to send to the signal wakeup fd")
			continue
		}
		r.unraisableMsg(None, r.osErr(f.err), "Exception ignored when trying to write to the signal wakeup fd")
	}
}

// sigWakeFollow points the trips' write at what descriptor n is now, where n is the wakeup
// descriptor: CPython writes to the number, whatever it names at the time.
func (r *Runtime) sigWakeFollow(n int) {
	st := r.sig
	if st == nil || st.wakeup != n || st.wakeSend {
		return
	}
	var w io.Writer
	if d, ok := r.fds[n]; ok {
		w = r.fdWriter(d)
	}
	r.sigMu.Lock()
	st.wakeW = w
	r.sigMu.Unlock()
}

// sigArrival is closed when the next signal becomes pending, blocked or not: what sigwait and pause
// wait on, since a blocked signal wakes no handler. Taken before the pending signals are read, it
// misses none.
func (r *Runtime) sigArrival() <-chan struct{} {
	r.sigMu.Lock()
	defer r.sigMu.Unlock()
	if r.sigArrive == nil {
		r.sigArrive = make(chan struct{})
	}
	return r.sigArrive
}

// interruptMain trips signal sig as PyErr_SetInterruptEx does, without a system signal: the mask
// does not hold it, sigpending and sigwait do not see it, and a blocked call is not interrupted.
func (r *Runtime) interruptMain(sig int) {
	r.sigMu.Lock()
	r.sigWakeWrite(sig)
	r.sigMu.Unlock()
	r.sigInterrupt.Or(1 << uint(sig-1))
	r.sigTripped.Store(true)
	r.setDrop(true)
	r.m.PreemptRunner()
}

// sigAttention makes the next safe point look at the pending signals that are not blocked.
func (r *Runtime) sigAttention() {
	r.sigMu.Lock()
	blocked := uint64(0)
	if r.sig != nil {
		blocked = r.sig.blocked
	}
	r.sigMu.Unlock()
	if r.sigPending.Load()&^blocked == 0 {
		return
	}
	r.sigTripped.Store(true)
	r.setDrop(true)
	r.m.PreemptRunner()
	select {
	case r.sigWake <- struct{}{}:
	default:
	}
}

// sigDispatch runs the handlers of the pending, unblocked signals, in the main thread, in signal
// order (PyErr_CheckSignals).
func (r *Runtime) sigDispatch() error {
	if !r.sigTripped.Load() || r.cur.ident != 1 {
		return nil
	}
	r.sigTripped.Store(false)
	st := r.sigs()
	for s := 1; s < 65; s++ {
		bit := uint64(1) << uint(s-1)
		r.sigMu.Lock()
		blocked := st.blocked | r.sigAwaited
		r.sigMu.Unlock()
		posted := r.sigPending.Load()&bit != 0 && blocked&bit == 0
		if !posted && r.sigInterrupt.Load()&bit == 0 {
			continue
		}
		r.sigInterrupt.And(^bit)
		if posted {
			r.sigPending.And(^bit)
		}
		h := st.handlers[s]
		switch {
		case h == Int(1):
		case h == Int(0):
			if !r.sigDefaultIgnored(s) {
				return &SignalExit{s}
			}
		default:
			r.hold(h)
			frame := None
			if len(r.frames) > 0 {
				f, err := r.liveFrame(len(r.frames) - 1)
				if err != nil {
					return err
				}
				frame = f
			}
			r.hold(frame)
			// A failed wakeup write is reported at the call's safe point, before the handler runs, as
			// CPython's pending call runs at the handler's first instruction.
			if r.sigWakeFailed() {
				r.sigTripped.Store(true)
				r.setDrop(true)
			}
			r.sigRan++
			if _, err := r.call(h, []Value{Int(int64(s)), frame}); err != nil {
				// The rest wait for the next safe point, as in CPython. The handler's own safe points
				// may have withdrawn the drop request the next one needs; a false stored here would
				// also overwrite a signal posted meanwhile.
				if r.sigPending.Load()&^blocked != 0 || r.sigInterrupt.Load() != 0 || r.sigWakeFailed() {
					r.sigTripped.Store(true)
					r.setDrop(true)
				}
				return err
			}
		}
	}
	if r.sigWakeFailed() {
		r.sigWakeReport()
	}
	return nil
}

// sigArg is a signal number argument in range (1..NSIG-1).
func (r *Runtime) sigArg(v Value) (int, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.intOf(iv)
	if !n.IsInt64() || n.Int64() < 1 || n.Int64() >= int64(r.nsig()) {
		return 0, raise("ValueError", "signal number out of range")
	}
	return int(n.Int64()), nil
}

func (r *Runtime) sigMainOnly(what string) error {
	if r.cur.ident != 1 {
		return raise("ValueError", "%s only works in main thread of the main interpreter", what)
	}
	return nil
}

// sigSet is a set of signal numbers, as a Python set of Signals (signal.py turns the ints into the
// enum).
func (r *Runtime) sigSet(mask uint64) (Value, error) {
	s, err := r.newSet()
	if err != nil {
		return Value{}, err
	}
	r.hold(s)
	for i := 1; i < 65; i++ {
		if mask&(1<<uint(i-1)) != 0 {
			if _, err := r.call(r.mustAttr(s, "add"), []Value{Int(int64(i))}); err != nil {
				return Value{}, err
			}
		}
	}
	return s, nil
}

// sigMask is a mask argument: an iterable of signal numbers.
func (r *Runtime) sigMask(v Value) (uint64, error) {
	items, err := r.items(v)
	if err != nil {
		return 0, err
	}
	var m uint64
	for _, it := range items {
		iv, err := r.toIndex(it)
		if err != nil {
			return 0, err
		}
		n := r.intOf(iv)
		if !n.IsInt64() || n.Int64() < 1 || n.Int64() >= 65 {
			return 0, raise("ValueError", "signal number %s out of range [1; %d]", n, 64)
		}
		m |= 1 << uint(n.Int64()-1)
	}
	return m, nil
}

// sigWait waits until a signal in mask is pending, takes it, and returns its number (0 on timeout,
// with a timeout given).
func (r *Runtime) sigWait(mask uint64, timeout time.Duration, timed bool) (int, error) {
	deadline := time.Time{}
	if timed {
		deadline = time.Now().Add(timeout)
	}
	// The signals waited for are the wait's, blocked or not: no handler runs for them meanwhile.
	if r.cur.ident == 1 {
		outer := r.sigAwaited
		r.sigAwaited |= mask
		defer func() {
			r.sigAwaited = outer
			r.sigAttention()
		}()
	}
	for {
		arrived := r.sigArrival()
		if p := r.sigPending.Load() & mask; p != 0 {
			for s := 1; s < 65; s++ {
				if bit := uint64(1) << uint(s-1); p&bit != 0 {
					r.sigPending.And(^bit)
					return s, nil
				}
			}
		}
		if timed && !time.Now().Before(deadline) {
			return 0, nil
		}
		if _, err := r.block(arrived, deadline); err != nil {
			return 0, err
		}
		if err := r.sigDispatch(); err != nil {
			return 0, err
		}
	}
}

// Timers: setitimer's three kinds, each firing its signal at its deadline (wall clock for
// ITIMER_REAL, process CPU time for ITIMER_VIRTUAL and ITIMER_PROF) and then every interval.
var itimerSignals = [3]string{"SIGALRM", "SIGVTALRM", "SIGPROF"}

// timerCPU is the CPU clock of an ITIMER_VIRTUAL (user time) or ITIMER_PROF timer; zero where the
// host has no clocks, which then never fire.
func (r *Runtime) timerCPU(which int) time.Duration {
	d, _ := r.processCPUTime(which == 1)
	return d
}

// sigTimerRemaining is getitimer's value and interval of timer which, zero when it is not set. A
// deadline that has passed fires first, as the kernel's timer fired at it, however late the
// goroutine that waits for it runs.
func (r *Runtime) sigTimerRemaining(which int) (time.Duration, time.Duration) {
	st := r.sigs()
	r.fireDue(st)
	r.sigMu.Lock()
	defer r.sigMu.Unlock()
	t := st.timers[which]
	if t == nil {
		return 0, 0
	}
	var left time.Duration
	if which == 0 {
		left = time.Until(t.deadline)
	} else {
		left = t.cpuAt - r.timerCPU(which)
	}
	return max(left, time.Microsecond), t.interval
}

func (r *Runtime) sigSetTimer(which int, value, interval time.Duration) {
	st := r.sigs()
	r.fireDue(st)
	t := &sigTimer{stop: make(chan struct{}), interval: interval}
	if which == 0 {
		t.deadline = time.Now().Add(value)
	} else {
		t.cpuAt = r.timerCPU(which) + value
	}
	r.sigMu.Lock()
	if old := st.timers[which]; old != nil {
		close(old.stop)
		st.timers[which] = nil
	}
	if value > 0 {
		st.timers[which] = t
	}
	r.sigMu.Unlock()
	if value <= 0 {
		return
	}
	go func() {
		for {
			r.sigMu.Lock()
			var wait time.Duration
			if which == 0 {
				wait = time.Until(t.deadline)
			} else {
				// CPU time advances no faster than wall time: poll at the remaining CPU time.
				wait = max(t.cpuAt-r.timerCPU(which), time.Millisecond)
			}
			r.sigMu.Unlock()
			select {
			case <-t.stop:
				return
			case <-time.After(max(wait, 0)):
			}
			if r.fireTimer(st, which, t) {
				return
			}
		}
	}()
}

// fireDue fires every timer whose deadline has passed.
func (r *Runtime) fireDue(st *sigState) {
	for which := range st.timers {
		r.sigMu.Lock()
		t := st.timers[which]
		r.sigMu.Unlock()
		if t != nil {
			r.fireTimer(st, which, t)
		}
	}
}

// fireTimer raises timer which's signal once if its deadline has passed, and sets its next one past
// now, as an expiry forwards the kernel's timer over its overruns; a timer with no interval is done.
// It reports whether t is no longer which's timer.
func (r *Runtime) fireTimer(st *sigState, which int, t *sigTimer) bool {
	r.sigMu.Lock()
	if st.timers[which] != t {
		r.sigMu.Unlock()
		return true
	}
	if which == 0 && time.Now().Before(t.deadline) || which != 0 && r.timerCPU(which) < t.cpuAt {
		r.sigMu.Unlock()
		return false
	}
	done := t.interval <= 0
	switch {
	case done:
		st.timers[which] = nil
	case which == 0:
		now := time.Now()
		for !t.deadline.After(now) {
			t.deadline = t.deadline.Add(t.interval)
		}
	default:
		now := r.timerCPU(which)
		for t.cpuAt <= now {
			t.cpuAt += t.interval
		}
	}
	r.sigMu.Unlock()
	r.Signal(r.sigNum(itimerSignals[which]))
	return done
}

func seconds(d time.Duration) Value { return Float(d.Seconds()) }

func (r *Runtime) itimerError() error {
	exc, err := r.call(r.hostClasses["_signal.ItimerError"], []Value{Int(22), r.mustStr("Invalid argument")})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

func (r *Runtime) siginfo(sig int) (Value, error) {
	cls, err := r.structSeqType("signal", "struct_siginfo", []string{"si_signo", "si_code", "si_errno", "si_pid", "si_uid", "si_status", "si_band"})
	if err != nil {
		return Value{}, err
	}
	pid, uid := r.hostOS().Proc.Getpid(), r.hostOS().Proc.Getuid()
	return r.newStructSeq(cls, []Value{Int(int64(sig)), Int(0), Int(0), Int(int64(pid)), Int(int64(uid)), Int(0),
		Int(int64(pid) | int64(uid)<<32)})
}

var defaultIntHandler int

func lazyInit86() {
	defaultIntHandler = modFn("_signal", "default_int_handler", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("KeyboardInterrupt", "")
	})
	modFn("_signal", "signal", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("signal", args, 2, 2); err != nil {
			return Value{}, err
		}
		if err := r.sigMainOnly("signal"); err != nil {
			return Value{}, err
		}
		s, err := r.sigArg(args[0])
		if err != nil {
			return Value{}, err
		}
		h := args[1]
		isDflIgn := func(v Value) bool {
			u := r.unwrap(v)
			return isIntLike(u) && (r.intOf(u).Int64() == 0 || r.intOf(u).Int64() == 1)
		}
		if !isDflIgn(h) && !r.isCallable(h) {
			return Value{}, raise("TypeError", "signal handler must be signal.SIG_IGN, signal.SIG_DFL, or a callable object")
		}
		if s == r.sigNum("SIGKILL") || s == r.sigNum("SIGSTOP") || !r.validSignal(s) {
			return Value{}, r.osErr(syscall.EINVAL)
		}
		if isDflIgn(h) {
			h = Int(r.intOf(r.unwrap(h)).Int64())
		}
		st := r.sigs()
		old := st.handlers[s]
		r.hold(old)
		r.recount(old, h)
		st.handlers[s] = h
		r.sigFatalUpdate()
		return old, nil
	})
	modFn("_signal", "getsignal", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getsignal", args, 1, 1); err != nil {
			return Value{}, err
		}
		s, err := r.sigArg(args[0])
		if err != nil {
			return Value{}, err
		}
		return r.sigs().handlers[s], nil
	})
	modFn("_signal", "raise_signal", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("raise_signal", args, 1, 1); err != nil {
			return Value{}, err
		}
		iv, err := r.toIndex(args[0])
		if err != nil {
			return Value{}, err
		}
		n := r.intOf(iv)
		if !n.IsInt64() || n.Int64() < 0 || n.Int64() >= 65 || n.Int64() != 0 && !r.validSignal(int(n.Int64())) {
			return Value{}, r.osErr(syscall.EINVAL)
		}
		if n.Int64() == 0 {
			return None, nil
		}
		r.sigs()
		r.Signal(int(n.Int64()))
		return None, r.sigDispatch()
	})
	modFn("_signal", "strsignal", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("strsignal", args, 1, 1); err != nil {
			return Value{}, err
		}
		s, err := r.sigArg(args[0])
		if err != nil {
			return Value{}, err
		}
		if name, ok := glibcSigNames[s]; ok && r.platform() == "linux" {
			return r.newStr(name)
		}
		if r.platform() == "linux" && s >= 34 {
			return r.newStr(fmt.Sprintf("Real-time signal %d", s-34))
		}
		if r.platform() != "linux" {
			for name, n := range r.sigNums() {
				if n == s {
					return r.newStr(name[3:])
				}
			}
		}
		return None, nil
	})
	modFn("_signal", "valid_signals", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("valid_signals", args, 0, 0); err != nil {
			return Value{}, err
		}
		var m uint64
		for s := 1; s < 65; s++ {
			if r.validSignal(s) {
				m |= 1 << uint(s-1)
			}
		}
		return r.sigSet(m)
	})
	wakeupID := modFn("_signal", "set_wakeup_fd", func(r *Runtime, args []Value) (Value, error) {
		return r.setWakeupFD(args, nil, nil)
	})
	builtins[wakeupID].kw = func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		return r.setWakeupFD(args, kwn, kwv)
	}
	for _, name := range []string{"siginterrupt", "alarm", "setitimer", "getitimer", "pause", "pthread_sigmask", "sigpending",
		"sigwait", "sigwaitinfo", "sigtimedwait", "pthread_kill"} {
		onlyOn("_signal", name, "linux", "darwin")
	}
	onlyOn("_signal", "pidfd_send_signal", "linux")
	{
		modFn("_signal", "siginterrupt", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("siginterrupt", args, 2, 2); err != nil {
				return Value{}, err
			}
			s, err := r.sigArg(args[0])
			if err != nil {
				return Value{}, err
			}
			flag, err := r.truth(args[1])
			if err != nil {
				return Value{}, err
			}
			if !r.validSignal(s) {
				return Value{}, r.osErr(syscall.EINVAL)
			}
			r.sigs().sigint[s] = flag
			return None, nil
		})
		modFn("_signal", "alarm", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("alarm", args, 1, 1); err != nil {
				return Value{}, err
			}
			iv, err := r.toIndex(args[0])
			if err != nil {
				return Value{}, err
			}
			left, _ := r.sigTimerRemaining(0)
			r.sigSetTimer(0, time.Duration(r.intOf(iv).Int64())*time.Second, 0)
			secs := int64(left / time.Second)
			if left%time.Second >= time.Second/2 || secs == 0 && left > 0 {
				secs++
			}
			return Int(secs), nil
		})
		itimerWhich := func(r *Runtime, v Value) (int, error) {
			iv, err := r.toIndex(v)
			if err != nil {
				return 0, err
			}
			w := r.intOf(iv).Int64()
			if w < 0 || w > 2 {
				return 0, r.itimerError()
			}
			return int(w), nil
		}
		modFn("_signal", "setitimer", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("setitimer", args, 2, 3); err != nil {
				return Value{}, err
			}
			which, err := itimerWhich(r, args[0])
			if err != nil {
				return Value{}, err
			}
			val, err := r.floatArg(args[1])
			if err != nil {
				return Value{}, err
			}
			interval := 0.0
			if len(args) == 3 {
				if interval, err = r.floatArg(args[2]); err != nil {
					return Value{}, err
				}
			}
			if val < 0 || interval < 0 {
				return Value{}, r.itimerError()
			}
			left, ival := r.sigTimerRemaining(which)
			r.sigSetTimer(which, time.Duration(val*float64(time.Second)), time.Duration(interval*float64(time.Second)))
			return r.newTuple([]Value{seconds(left), seconds(ival)})
		})
		modFn("_signal", "getitimer", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("getitimer", args, 1, 1); err != nil {
				return Value{}, err
			}
			which, err := itimerWhich(r, args[0])
			if err != nil {
				return Value{}, err
			}
			left, ival := r.sigTimerRemaining(which)
			return r.newTuple([]Value{seconds(left), seconds(ival)})
		})
		modFn("_signal", "pause", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("pause", args, 0, 0); err != nil {
				return Value{}, err
			}
			st := r.sigs()
			if r.sigHook != nil {
				r.sigHook("pause")
			}
			// Until a signal with a handler arrives, as pause(2), ignored ones ending no wait: one
			// posted and not yet handled, or one whose handler has run since, maybe in the wait itself.
			for ran := r.sigRan; ; {
				// Taken before the pending signals are read, so it misses none.
				arrived := r.sigArrival()
				if r.sigRan != ran || r.sigPending.Load()&r.sigCaught.Load()&^st.blocked != 0 {
					// Signal may not have asked for the dispatch yet.
					r.sigTripped.Store(true)
					return None, r.sigDispatch()
				}
				if _, err := r.block(arrived, time.Time{}); err != nil {
					return Value{}, err
				}
			}
		})
		modFn("_signal", "pthread_sigmask", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("pthread_sigmask", args, 2, 2); err != nil {
				return Value{}, err
			}
			how, err := r.toIndex(args[0])
			if err != nil {
				return Value{}, err
			}
			m, err := r.sigMask(args[1])
			if err != nil {
				return Value{}, err
			}
			st := r.sigs()
			r.sigMu.Lock()
			old := st.blocked
			switch r.intOf(how).Int64() {
			case 0:
				st.blocked |= m
			case 1:
				st.blocked &^= m
			case 2:
				st.blocked = m
			default:
				r.sigMu.Unlock()
				return Value{}, r.osErr(syscall.EINVAL)
			}
			// SIGKILL and SIGSTOP cannot be blocked.
			st.blocked &^= 1<<uint(r.sigNum("SIGKILL")-1) | 1<<uint(r.sigNum("SIGSTOP")-1)
			for s := 1; s < 65; s++ {
				if bit := uint64(1) << uint(s-1); old&^st.blocked&r.sigPending.Load()&bit != 0 {
					r.sigWakeWrite(s)
				}
			}
			r.sigMu.Unlock()
			r.sigFatalUpdate()
			r.sigAttention()
			if err := r.sigDispatch(); err != nil {
				return Value{}, err
			}
			return r.sigSet(old)
		})
		modFn("_signal", "sigpending", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("sigpending", args, 0, 0); err != nil {
				return Value{}, err
			}
			r.sigMu.Lock()
			blocked := r.sigs().blocked
			r.sigMu.Unlock()
			return r.sigSet(r.sigPending.Load() & blocked)
		})
		modFn("_signal", "sigwait", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("sigwait", args, 1, 1); err != nil {
				return Value{}, err
			}
			m, err := r.sigMask(args[0])
			if err != nil {
				return Value{}, err
			}
			s, err := r.sigWait(m, 0, false)
			return Int(int64(s)), err
		})
		modFn("_signal", "sigwaitinfo", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("sigwaitinfo", args, 1, 1); err != nil {
				return Value{}, err
			}
			m, err := r.sigMask(args[0])
			if err != nil {
				return Value{}, err
			}
			s, err := r.sigWait(m, 0, false)
			if err != nil {
				return Value{}, err
			}
			return r.siginfo(s)
		})
		modFn("_signal", "sigtimedwait", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("sigtimedwait", args, 2, 2); err != nil {
				return Value{}, err
			}
			m, err := r.sigMask(args[0])
			if err != nil {
				return Value{}, err
			}
			secs, err := r.floatArg(args[1])
			if err != nil {
				return Value{}, err
			}
			if secs < 0 {
				return Value{}, raise("ValueError", "timeout must be non-negative")
			}
			s, err := r.sigWait(m, time.Duration(secs*float64(time.Second)), true)
			if err != nil || s == 0 {
				return None, err
			}
			return r.siginfo(s)
		})
		modFn("_signal", "pthread_kill", func(r *Runtime, args []Value) (Value, error) {
			if err := arity("pthread_kill", args, 2, 2); err != nil {
				return Value{}, err
			}
			id, err := r.ulongMaskArg(args[0], "pthread_kill", 1)
			if err != nil {
				return Value{}, err
			}
			s, err := r.clinicInt(args[1])
			if err != nil {
				return Value{}, err
			}
			if _, ok := r.threads[int64(id)]; !ok {
				return Value{}, r.osErr(syscall.ESRCH)
			}
			if s == 0 {
				return None, nil
			}
			if !r.validSignal(s) {
				return Value{}, r.osErr(syscall.EINVAL)
			}
			r.sigs()
			r.Signal(s)
			return None, r.sigDispatch()
		})
		{
			modFn("_signal", "pidfd_send_signal", func(r *Runtime, args []Value) (Value, error) {
				if err := arity("pidfd_send_signal", args, 2, 4); err != nil {
					return Value{}, err
				}
				// warp makes no process file descriptors (os.pidfd_open), so none is one.
				return Value{}, r.osErr(syscall.EBADF)
			})
		}
	}
	spec("_signal").consts = func(r *Runtime) ([]moduleConst, error) {
		bases, err := r.newTuple([]Value{typeValue(typeIDs["OSError"])})
		if err != nil {
			return nil, err
		}
		ie, err := r.goClassBases("signal", "itimer_error", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(ie)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(ie)
		r.hostClasses["_signal.ItimerError"] = ie
		consts := []moduleConst{{"SIG_DFL", Int(0)}, {"SIG_IGN", Int(1)}, {"NSIG", Int(int64(r.nsig()))}}
		names := make([]string, 0, len(r.sigNums()))
		for n := range r.sigNums() {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			consts = append(consts, moduleConst{n, Int(int64(r.sigNum(n)))})
		}
		if r.platform() == "windows" {
			return append(consts, moduleConst{"CTRL_C_EVENT", Int(0)}, moduleConst{"CTRL_BREAK_EVENT", Int(1)}), nil
		}
		st, err := r.structSeqType("signal", "struct_siginfo", []string{"si_signo", "si_code", "si_errno", "si_pid", "si_uid", "si_status", "si_band"})
		if err != nil {
			return nil, err
		}
		return append(consts, moduleConst{"ITIMER_REAL", Int(0)}, moduleConst{"ITIMER_VIRTUAL", Int(1)}, moduleConst{"ITIMER_PROF", Int(2)},
			moduleConst{"SIG_BLOCK", Int(0)}, moduleConst{"SIG_UNBLOCK", Int(1)}, moduleConst{"SIG_SETMASK", Int(2)},
			moduleConst{"ItimerError", ie}, moduleConst{"struct_siginfo", st}), nil
	}
	// os.kill: the program's own pid is an emulated signal; any other process is the host's to
	// signal, when the host lets it (hostos.Killer).
	modFn("posix", "kill", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("kill", args, 2, 2); err != nil {
			return Value{}, err
		}
		pid, err := r.parseInt(args[0])
		if err != nil {
			return Value{}, err
		}
		s, err := r.clinicSsize(args[1])
		if err != nil {
			return Value{}, err
		}
		if pid == r.hostOS().Proc.Getpid() {
			if s < 0 || s >= 65 || s != 0 && !r.validSignal(s) {
				return Value{}, r.osErr(syscall.EINVAL)
			}
			if s == 0 {
				return None, nil
			}
			// The handler runs before the next instruction, as CPython's eval breaker runs it right
			// after the call returns.
			r.sigs()
			r.Signal(s)
			return None, r.sigDispatch()
		}
		k, ok := r.hostOS().Proc.(hostos.Killer)
		if !ok {
			return Value{}, r.osErr(syscall.EPERM)
		}
		if err := k.Kill(int(pid), s); err != nil {
			return Value{}, r.osErr(err)
		}
		return None, nil
	})
	// os.abort: SIGABRT's default action at once, whatever its handler, as abort(3) restores the
	// default when a handler returns; no finally, no atexit.
	modFn("posix", "abort", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("abort", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Value{}, &SignalExit{int(syscall.SIGABRT)}
	})
}

// setWakeupFD is signal.set_wakeup_fd(fd, *, warn_on_full_buffer=True) (signal_set_wakeup_fd): on
// Windows a socket, which a trip sends to, or a descriptor; elsewhere a descriptor in non-blocking
// mode.
func (r *Runtime) setWakeupFD(args []Value, kwn []string, kwv []Value) (Value, error) {
	switch n := len(args); {
	case n+len(kwn) > 2:
		kw := ""
		if n == 0 {
			kw = "keyword "
		}
		return Value{}, raise("TypeError", "set_wakeup_fd() takes at most 2 %sarguments (%d given)", kw, n+len(kwn))
	case n > 1:
		return Value{}, raise("TypeError", "set_wakeup_fd() takes at most 1 positional argument (%d given)", n)
	case n < 1:
		return Value{}, raise("TypeError", "set_wakeup_fd() takes exactly 1 positional argument (%d given)", n)
	}
	windows := r.platform() == "windows"
	fd := 0
	if !windows {
		if err := r.parseArg(args[0], "i", &fd); err != nil {
			return Value{}, err
		}
	}
	warn := true
	for i, k := range kwn {
		if k != "warn_on_full_buffer" {
			return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for set_wakeup_fd()", k)
		}
		t, err := r.truth(kwv[i])
		if err != nil {
			return Value{}, err
		}
		warn = t
	}
	sock := false
	if windows {
		iv, err := r.toIndex(args[0])
		if err != nil {
			return Value{}, err
		}
		n := r.intOf(iv)
		if !n.IsInt64() {
			return Value{}, raise("OverflowError", "int too big to convert")
		}
		sockfd := n.Int64()
		if err := r.sigMainOnly("set_wakeup_fd"); err != nil {
			return Value{}, err
		}
		if sockfd != -1 {
			if _, err := r.importModule("_socket"); err != nil {
				return Value{}, err
			}
			net, err := r.netHost()
			if err != nil {
				return Value{}, err
			}
			const solSocket, soError = 0xffff, 0x1007
			if _, err := net.Getsockopt(int(sockfd), solSocket, soError, 4); err != nil {
				if code := winCode(err); code != wsaENotSock {
					return Value{}, r.winErr(code)
				}
				if int64(int32(sockfd)) != sockfd {
					return Value{}, raise("ValueError", "invalid fd")
				}
				if _, ok := r.fdTable()[int(sockfd)]; !ok {
					return Value{}, r.winErr(winErrInvalidHandle)
				}
			} else {
				sock = true
			}
		}
		fd = int(int32(sockfd))
	} else {
		if err := r.sigMainOnly("set_wakeup_fd"); err != nil {
			return Value{}, err
		}
		if fd != -1 {
			d, ok := r.fdTable()[fd]
			if !ok {
				return Value{}, r.osErr(syscall.EBADF)
			}
			if d.blocking() {
				return Value{}, raise("ValueError", "the fd %d must be in non-blocking mode", fd)
			}
		}
	}
	st := r.sigs()
	var net hostos.Net
	if sock {
		net, _ = r.netHost()
	}
	r.sigMu.Lock()
	old := st.wakeup
	st.wakeup, st.wakeWarn, st.wakeSend, st.wakeNet, st.wakeW = fd, warn, sock, net, nil
	r.sigMu.Unlock()
	r.sigWakeFollow(fd)
	return Int(int64(old)), nil
}

func init() { lazyInits = append(lazyInits, lazyInit86) }
