package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
)

var errBoom = errors.New("boom")

// bookkeeping is what the calls under way keep on the running thread.
func bookkeeping(r *Runtime) string {
	t := r.cur
	return fmt.Sprintf("frames %d sp %d chunks %d args %d kwn %d cells %d cdepth %d tracing %d imports %d genLive %d parked %d jumps %d hostDepth %d found %d zeroFloor %d pend %d flying %d",
		len(r.frames), r.m.ReadUint64(mem.HdrStackSP), len(t.chunks), len(t.args), len(t.kwn), len(r.cells), t.cDepth, t.tracing,
		len(t.imports), len(r.genLive), len(t.parked), len(r.jumpHS), t.hostDepth, len(t.found), r.zeroFloor, len(r.pend), len(r.flying))
}

const hostPanicSrc = `
import sys, gc
# Only counts free: an object a dead frame still counts stays alive.
gc.disable()
dead = []
kept = []
class Box:
    def __init__(self, n): self.n = n
    def __del__(self): dead.append(self.n)
shared = Box("shared")

def freed(*names):
    Box("tick")
    for n in names:
        assert n in dead, "%r is still counted: %r" % (n, dead)

def deep(n):
    a = shared
    b = [shared, shared]
    c = Box(n)
    if n == 0:
        boom()
    try:
        deep(n - 1)
    finally:
        pass

def use_deep(): deep(150)
def after_deep():
    freed(0, 75, 150)
    def depth(n): return 0 if n == 0 else 1 + depth(n - 1)
    assert depth(900) == 900
    def where(): return sys._getframe(1).f_code.co_name
    assert where() == "after_deep", where()

def gen():
    a = shared
    b = Box("gen")
    yield 1
    boom()
def use_gen():
    it = gen()
    next(it)
    kept[:] = [it]
    next(it)
def after_gen():
    freed("gen")
    assert next(kept[0], "done") == "done"
    assert kept[0].gi_frame is None and not kept[0].gi_running

def inner():
    a = shared
    b = Box("inner")
    yield 1
    boom()
def level(name, sub):
    b = Box(name)
    yield from sub
def use_chain():
    it = level("outer", level("mid", level("low", inner())))
    next(it)
    kept[:] = [it]
    next(it)
def after_chain():
    freed("inner", "low", "mid", "outer")
    assert next(kept[0], "done") == "done"

async def coro():
    a = shared
    b = Box("coro")
    boom()
def use_coro():
    kept[:] = [coro()]
    kept[0].send(None)
def after_coro():
    freed("coro")
    try:
        kept[0].send(None)
    except RuntimeError as e:
        assert "cannot reuse" in str(e), e
    else:
        assert False, "the coroutine runs again"

async def agen():
    a = shared
    b = Box("agen")
    yield 1
    boom()
def use_agen():
    ag = agen()
    kept[:] = [ag]
    try:
        ag.__anext__().send(None)
    except StopIteration:
        pass
    ag.__anext__().send(None)
def after_agen():
    freed("agen")
    assert not kept[0].ag_running
    try:
        kept[0].__anext__().send(None)
    except StopAsyncIteration:
        pass
    else:
        assert False, "the async generator runs again"

# Steps machine code resumes: a for loop's, a builtin's through the Go entry, and a chain of both.
def counting(n, fail):
    b = Box("counting")
    for i in range(n):
        yield i
    fail()
def relay(g):
    b = Box("relay")
    for x in g:
        yield x
def failing():
    b = Box("failing")
    boom()
def over(*gens):
    for g in gens:
        assert not g.gi_running and g.gi_frame is None, g
        assert next(g, "done") == "done", g

def use_forgen():
    kept[:] = [counting(300, boom)]
    for x in kept[0]:
        pass
def after_forgen():
    over(kept[0])
    freed("counting")

def use_forcall():
    kept[:] = [counting(300, failing)]
    for x in kept[0]:
        pass
def after_forcall():
    over(kept[0])
    freed("counting", "failing")

def use_relayed():
    a = counting(300, boom)
    b = relay(a)
    c = relay(b)
    kept[:] = [a, b, c]
    for x in c:
        pass
def after_relayed():
    over(*kept)
    freed("counting", "relay")

def use_nexts():
    kept[:] = [counting(300, boom)]
    for i in range(301):
        next(kept[0])
def after_nexts():
    over(kept[0])
    freed("counting")

def use_class():
    class C:
        a = shared
        b = Box("class")
        deep(3)
def after_class(): freed("class")

def use_exec():
    exec("a = shared\nb = [shared] * 3\nc = Box('exec')\ndeep(3)", {"deep": deep, "shared": shared, "Box": Box}, {})
def after_exec(): freed("exec")

def use_sort():
    kept[:] = [[3, 1, 2]]
    kept[0].sort(key=lambda x: boom())
def after_sort(): assert sorted(kept[0]) == [1, 2, 3], kept[0]

# No Python frame is left: only the Go function's own call is.
use_direct = boom
def after_direct(): pass
import functools
use_builtin = functools.partial(sorted, [3, 1, 2], key=boom)
def after_builtin(): pass
def use_kw(): sorted([3, 1, 2], key=boom)
def after_kw(): pass

class Key:
    def __hash__(self): return 1
    def __eq__(self, other): boom()
def use_dict():
    d = {Key(): 1}
    d[Key()]
def after_dict(): pass

# split recurses into the groups under CPython's C recursion guard.
def leaf(e): boom() if isinstance(e, ValueError) else False
def use_split():
    ExceptionGroup("g", [ExceptionGroup("h", [ValueError(1)])]).split(leaf)
def after_split(): pass

def use_lazy():
    a = Box("lazy")
    try:
        1 / 0
    except ZeroDivisionError as e:
        kept[:] = [e]
        boom()
def after_lazy():
    f = kept[0].__traceback__.tb_frame
    assert f.f_code.co_name == "use_lazy" and f.f_locals["a"].n == "lazy"
    del f
    kept[:] = []

def use_frame():
    a = Box("frame")
    kept[:] = [sys._getframe()]
    boom()
def after_frame():
    assert kept[0].f_locals["a"].n == "frame"
    kept[0].clear()
    freed("frame")

class Bomb:
    def __del__(self): boom()
# The finalizer of the first to die runs while the others wait their turn.
def dies():
    a = Bomb()
    b = Box("waited")
    c = Box("waited too")
def use_del():
    dies()
    y = Box("y")
def after_del():
    x = Box("after bomb")
    del x
    freed("after bomb", "waited", "waited too")

def jumped():
    x = 1
def use_jump():
    armed[:] = [1]
    sys.settrace(jumper)
    jumped()
def jumper(frame, event, arg):
    if event == "line" and frame.f_code.co_name == "jumped" and armed:
        del armed[:]
        frame.f_lineno = frame.f_lineno
        boom()
    return jumper
def after_jump(): sys.settrace(None)

armed = []
events = []
def tracer(frame, event, arg):
    events.append(frame.f_code.co_name)
    if armed and frame.f_code.co_name == "traced":
        del armed[:]
        boom()
def traced(): pass
# The exception unwinds use_raise, the callee's locals still held for its traceback, and the
# profile function's return event panics.
def raiser():
    a = Box("raised")
    1 / 0
def raising(frame, event, arg):
    if event == "return" and frame.f_code.co_name == "use_raise" and armed:
        del armed[:]
        boom()
def use_raise():
    armed[:] = [1]
    sys.setprofile(raising)
    def call():
        def use_raise(): raiser()
        use_raise()
    call()
def after_raise():
    sys.setprofile(None)
    freed("raised")

def use_trace():
    armed[:] = [1]
    sys.settrace(tracer)
    traced()
def after_trace():
    del events[:]
    traced()
    sys.settrace(None)
    assert "traced" in events, events

def check(name, use, after):
    before, refs = state(), sys.getrefcount(shared)
    for i in range(3):
        del dead[:]
        assert guard(use), name + ": no panic"
        after()
    kept[:] = []
    now = state()
    assert now == before, "%s: %s -> %s" % (name, before, now)
    assert sys.getrefcount(shared) == refs, "%s: shared %d -> %d" % (name, refs, sys.getrefcount(shared))
    gc.collect()
`

var hostPanicCases = []string{"deep", "gen", "chain", "coro", "agen", "class", "exec", "sort", "direct", "builtin", "kw", "dict", "split", "lazy", "frame", "del", "raise", "jump", "trace", "forgen", "forcall", "relayed", "nexts"}

func hostPanicRT(t *testing.T, opts Options) *Runtime {
	art, err := compiler.CompileWith("", "<hostpanic>", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	opts.Out, opts.Err, opts.Host, opts.MaxStack = &out, &out, hostos.Real(), 32<<10
	var r *Runtime
	// A module whose init recovers a panic out of Python, and one whose init panics.
	opts.Modules = map[string]func(Value) error{
		"recovering": func(Value) error {
			defer func() {
				if p := recover(); p != nil && p != errBoom {
					panic(p)
				}
			}()
			r.Reentered()
			_, err := r.Eval("<init>", "deep(20)")
			return err
		},
		"panicking": func(Value) error { panic(errBoom) },
	}
	r, err = New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StartEmbedded(); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	def := func(name string, fn HostFunc) {
		f, err := r.NewHostFunc(name, None, fn)
		if err == nil {
			err = r.SetAttr(main, name, f)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	def("boom", func([]Value, []string, []Value) (Value, error) { panic(errBoom) })
	// guard calls its argument and reports whether a panic came out, which it recovers.
	def("guard", func(args []Value, _ []string, _ []Value) (res Value, err error) {
		defer func() {
			if p := recover(); p != nil {
				if p != errBoom {
					panic(p)
				}
				res, err = Bool(true), nil
			}
		}()
		// As the facade does before it enters Python.
		r.Reentered()
		if _, err := r.Call(args[0], nil, nil, nil); err != nil {
			return Value{}, err
		}
		return Bool(false), nil
	})
	def("state", func([]Value, []string, []Value) (Value, error) { return r.NewStr(bookkeeping(r)) })
	// staged recovers the panic of a Go function it calls directly, as the facade calls a RawFunc:
	// the call's arguments are staged, and no Python runs.
	def("staged", func([]Value, []string, []Value) (res Value, err error) {
		defer func() {
			if p := recover(); p != errBoom {
				panic(p)
			}
			res = None
		}()
		if _, err := r.EnterHostCall(); err != nil {
			return Value{}, err
		}
		r.CallStage(3)[0] = None
		panic(errBoom)
	})
	// signalled calls a Go function directly while a signal is due, whose handler runs before the
	// call, and recovers the handler's panic.
	def("signalled", func([]Value, []string, []Value) (res Value, err error) {
		r.Signal(2)
		r.setDrop(true)
		defer r.setDrop(false)
		defer func() {
			if p := recover(); p != nil {
				if p != errBoom {
					panic(p)
				}
				res = Bool(true)
			}
		}()
		m, err := r.EnterHostCall()
		if err != nil {
			return Value{}, err
		}
		r.EndHostCall(m)
		return Bool(false), nil
	})
	if err := r.Exec("defs.py", hostPanicSrc); err != nil {
		t.Fatal(err)
	}
	r.Leave(0)
	return r
}

// facade runs f as a call of the embedding's does, recovering errBoom out of it as an embedder may.
func facade(t *testing.T, r *Runtime, f func() error) (panicked bool) {
	t.Helper()
	mark, err := r.Enter(Goroutine())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if p := recover(); p != nil {
			if p != errBoom {
				panic(p)
			}
			panicked = true
		}
	}()
	defer r.Leave(mark)
	if err := f(); err != nil {
		var pe *PyError
		if errors.As(err, &pe) {
			msg, _ := r.Repr(pe.Exc)
			t.Error(msg, pe.Msg, pe.TB)
		} else {
			t.Error(err)
		}
	}
	return false
}

func hostPanicModes(t *testing.T, run func(t *testing.T, r *Runtime)) {
	for _, mode := range []struct {
		name string
		opts Options
	}{{"bytecode", Options{NoNative: true}}, {"native", Options{}}, {"eager", Options{NativeEager: true}}} {
		for _, accel := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/accel=%v", mode.name, accel), func(t *testing.T) {
				opts := mode.opts
				opts.NoAccelerators = !accel
				run(t, hostPanicRT(t, opts))
			})
		}
	}
}

// A Go function that recovers a panic out of the Python it called returns to a thread with nothing
// of the unwound calls left on it.
func TestHostRecoversPanic(t *testing.T) {
	hostPanicModes(t, func(t *testing.T, r *Runtime) {
		for _, c := range hostPanicCases {
			src := fmt.Sprintf("check(%q, use_%s, after_%s)", c, c, c)
			if facade(t, r, func() error { return r.Exec(c, src) }) {
				t.Fatalf("%s: the panic left Exec", c)
			}
			checkCounts(t, r, c)
			if t.Failed() {
				t.Fatalf("case %s failed", c)
			}
		}
		// One frame that goes on calling and recovering, hot enough to run as machine code.
		facade(t, r, func() error {
			if err := r.Exec("loop.py", `
def where(): return sys._getframe(1).f_code.co_name
def loop():
    for i in range(100):
        before = state()
        assert guard(use_gen), "no panic"
        assert state() == before, "%s -> %s" % (before, state())
        assert where() == "loop", where()
`); err != nil {
				return err
			}
			loop, err := r.Eval("loop.py", "loop")
			if err != nil {
				return err
			}
			_, err = r.Call(loop, nil, nil, nil)
			return err
		})
		checkCounts(t, r, "loop")
	})
}

// A panic that leaves the facade call, recovered by the embedder, leaves the thread idle.
func TestPanicLeavesFacadeCall(t *testing.T) {
	hostPanicModes(t, func(t *testing.T, r *Runtime) {
		exec := func(src string) func() error { return func() error { return r.Exec("p.py", src) } }
		var idle string
		facade(t, r, func() error { idle = bookkeeping(r); return nil })
		for _, c := range hostPanicCases {
			facade(t, r, exec("refs = sys.getrefcount(shared)"))
			for range 3 {
				facade(t, r, exec("del dead[:]"))
				if !facade(t, r, exec("use_"+c+"()")) {
					t.Fatalf("%s: no panic", c)
				}
				facade(t, r, func() error {
					if got := bookkeeping(r); got != idle {
						t.Errorf("%s: %s -> %s", c, idle, got)
					}
					return nil
				})
				facade(t, r, exec("after_"+c+"()"))
			}
			checkCounts(t, r, c)
			facade(t, r, exec("kept[:] = []\nassert sys.getrefcount(shared) == refs, (refs, sys.getrefcount(shared))\ngc.collect()"))
			if t.Failed() {
				t.Fatalf("case %s failed", c)
			}
		}
		// The Go function called from Go, with no Python around it.
		boom, err := r.getAttr(r.mustMain(t), "boom")
		if err != nil {
			t.Fatal(err)
		}
		if !facade(t, r, func() error { _, err := r.Call(boom, nil, nil, nil); return err }) {
			t.Fatal("boom: no panic")
		}
		facade(t, r, func() error {
			if got := bookkeeping(r); got != idle {
				t.Errorf("boom: %s -> %s", idle, got)
			}
			return nil
		})
		// guard called from Go: no instruction's end follows the recovery.
		var guard, use Value
		for name, v := range map[string]*Value{"guard": &guard, "use_raise": &use} {
			if *v, err = r.getAttr(r.mustMain(t), name); err != nil {
				t.Fatal(err)
			}
		}
		facade(t, r, func() error {
			if _, err := r.Call(guard, []Value{use}, nil, nil); err != nil {
				return err
			}
			if got := bookkeeping(r); got != idle {
				t.Errorf("guard from Go: %s -> %s", idle, got)
			}
			return r.Exec("p.py", "sys.setprofile(None)")
		})
		checkCounts(t, r, "guard from Go")
	})
}

// checkCounts fails t unless every counted object's count is its references.
func checkCounts(t *testing.T, r *Runtime, what string) {
	t.Helper()
	facade(t, r, func() error {
		if bad := r.rcOracle(); len(bad) > 0 {
			t.Errorf("%s: %d counts disagree:\n%s", what, len(bad), strings.Join(bad[:min(len(bad), 8)], "\n"))
		}
		return nil
	})
}

func (r *Runtime) mustMain(t *testing.T) Value {
	m, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// A Go function that recovers the panic of a direct call that entered no Python, or none but what
// came before the call, gets the thread back.
func TestDirectCallPanicRecovered(t *testing.T) {
	hostPanicModes(t, func(t *testing.T, r *Runtime) {
		var idle string
		facade(t, r, func() error { idle = bookkeeping(r); return nil })
		facade(t, r, func() error {
			staged, err := r.getAttr(r.mustMain(t), "staged")
			if err != nil {
				return err
			}
			// As the facade's direct call, around which nothing truncates the argument stack.
			m, err := r.EnterHostCall()
			if err != nil {
				return err
			}
			fn := r.hostFn(unsafe.Pointer(unsafe.SliceData(r.m.Bytes())), staged)
			if _, err := fn(nil, nil, nil); err != nil {
				return err
			}
			r.EndHostCall(m)
			return nil
		})
		// The staged argument is let go of as the facade call ends.
		facade(t, r, func() error {
			if got := bookkeeping(r); got != idle {
				t.Errorf("staged: %s -> %s", idle, got)
			}
			return r.Exec("s.py", `
import signal
signal.signal(signal.SIGINT, lambda *a: deep(20))
def caller():
    before = state()
    assert signalled(), "no panic"
    assert state() == before, "%s -> %s" % (before, state())
    return sys._getframe().f_code.co_name
assert caller() == "caller"
`)
		})
		checkCounts(t, r, "direct")
	})
}

// An embedding module's init is the embedding's Go code, as a host function's body is.
func TestModuleInitPanic(t *testing.T) {
	hostPanicModes(t, func(t *testing.T, r *Runtime) {
		facade(t, r, func() error {
			return r.Exec("m.py", `
before = state()
import recovering
assert state() == before, "init that recovers: %s -> %s" % (before, state())
`)
		})
		// With another thread running, an import holds its module's lock.
		facade(t, r, func() error {
			return r.Exec("t.py", `
import threading
done = threading.Event()
t = threading.Thread(target=done.wait)
t.start()
before = state()
assert guard(lambda: __import__("panicking"))
assert state() == before, "init that panics: %s -> %s" % (before, state())
assert guard(lambda: __import__("panicking")) is False
done.set()
t.join()
`)
		})
	})
}

// Threads switch inside Go functions' calls, some recovering a panic: each thread's calls are its own.
func TestHostPanicThreads(t *testing.T) {
	hostPanicModes(t, func(t *testing.T, r *Runtime) {
		facade(t, r, func() error {
			return r.Exec("t.py", `
import threading, time
errors = []
def slow():
    x = Box("slow")
    time.sleep(0.0005)
    assert x.n == "slow"
def work():
    try:
        for i in range(30):
            before = state()
            assert guard(slow) is False
            assert guard(lambda: deep(10)) is True
            assert guard(slow) is False
            now = state()
            assert now == before, "%s -> %s" % (before, now)
    except BaseException as e:
        errors.append(e)
ts = [threading.Thread(target=work) for _ in range(3)]
for t in ts:
    t.start()
work()
for t in ts:
    t.join()
assert not errors, errors
`)
		})
	})
}
