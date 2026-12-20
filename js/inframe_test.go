package js

import (
	"errors"
	"strings"
	"testing"
)

// A host frame shows in a trace above the JS frames that were running when InFrame began and below
// the JS frames entered inside it; a CallSite answers its name and script.
//
// Ablate: leave out the pending host call's segment from PushHostFrame's level (the host function's
// frame goes under its caller).
func TestInFrame(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`
		function inner() { return new Error("x").stack; }
		function sites() {
			const prev = Error.prepareStackTrace;
			Error.prepareStackTrace = (e, s) => s.map(c => c.getFunctionName() + "@" + c.getFileName() + ":" + c.getLineNumber()).join(" ");
			try { return new Error("y").stack; } finally { Error.prepareStackTrace = prev; }
		}`); err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	call := func(name string) string {
		fn, err := g.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		v, err := fn.Call(Value{})
		if err != nil {
			t.Fatal(err)
		}
		return v.String()
	}

	outer, middle := r.FrameSite("outer", "node:internal/x", 0, 0), r.FrameSite("middle", "node:internal/y", 0, 0)
	var alone Value
	if err := r.InFrame(outer, Value{}, func() error {
		e, err := r.NewError("Error", "go")
		alone = e
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if s, err := alone.Get("stack"); err != nil || s.String() != "Error: go\n    at outer (node:internal/x)" {
		t.Errorf("stack of an error made in a host frame = %q, %v", s.String(), err)
	}

	var stack, sites string
	if err := r.InFrame(outer, Value{}, func() error {
		return r.InFrame(middle, Value{}, func() error {
			stack, sites = call("inner"), call("sites")
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(stack, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[1], "    at inner (") ||
		lines[2] != "    at middle (node:internal/y)" || lines[3] != "    at outer (node:internal/x)" {
		t.Errorf("stack =\n%s", stack)
	}
	if want := " middle@node:internal/y:null outer@node:internal/x:null"; !strings.HasSuffix(sites, want) {
		t.Errorf("call sites = %q, want suffix %q", sites, want)
	}

	if s := call("inner"); strings.Contains(s, "outer") || strings.Contains(s, "middle") {
		t.Errorf("host frames outlived InFrame:\n%s", s)
	}

	// A host function JS calls: its frame sits above its JS caller also when nothing in it calls
	// into JS before the trace is taken.
	host, err := r.NewFunction("host", func(FunctionCall) (Value, error) {
		var e Value
		err := r.InFrame(outer, Value{}, func() (err error) {
			e, err = r.NewError("Error", "go")
			return err
		})
		return e, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("host", host); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`function caller() { return host().stack; } caller()`)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(v.String(), "\n"); len(lines) < 3 || lines[1] != "    at outer (node:internal/x)" || !strings.HasPrefix(lines[2], "    at caller (") {
		t.Errorf("stack of an error made in a host function's frame =\n%s", v.String())
	}
}

// A host frame at a positioned site shows that position and, for a receiver that is not top-level,
// the receiver's type, as V8 shows a method call's frame; RunCallbacksAt moves it to the site for each
// call's count of arguments.
func TestInFrameSite(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`
		class Emitter {}
		var em = new Emitter();
		var q = [];
		var seen = [];
		var where = () => new Error().stack.split('\n').filter((l) => l.includes('node:')).map((l) => l.trim()).join(' | ');
		function cb() { seen.push(arguments.length + ' ' + where()); }`); err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string) Value {
		v, err := g.Get(name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	emit := r.FrameSite("emit", "node:events", 507, 28)
	var stack string
	if err := r.InFrame(emit, get("em"), func() error {
		v, err := get("where").Call(Value{})
		stack = v.String()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if want := "at Emitter.emit (node:events:507:28)"; stack != want {
		t.Errorf("emit frame = %q, want %q", stack, want)
	}
	final := r.MethodFrameSite("final", "_final", "node:internal/streams/transform", 128, 10)
	for _, c := range []struct {
		this Value
		want string
	}{
		{get("em"), "at Emitter.final [as _final] (node:internal/streams/transform:128:10)"},
		{Value{}, "at final (node:internal/streams/transform:128:10)"},
	} {
		if err := r.InFrame(final, c.this, func() error {
			v, err := get("where").Call(Value{})
			stack = v.String()
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if stack != c.want {
			t.Errorf("method frame = %q, want %q", stack, c.want)
		}
	}

	q, cb := get("q"), get("cb")
	one, err := r.ToValue("a")
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]Value{nil, {one}, {one, one, one}} {
		if err := r.QueueCallback(q, cb, args...); err != nil {
			t.Fatal(err)
		}
	}
	proc, err := r.NewObject()
	if err != nil {
		t.Fatal(err)
	}
	ticks := []FrameSite{
		r.FrameSite("processTicksAndRejections", "node:internal/process/task_queues", 85, 11),
		r.FrameSite("processTicksAndRejections", "node:internal/process/task_queues", 89, 21),
		r.FrameSite("processTicksAndRejections", "node:internal/process/task_queues", 93, 22),
	}
	if err := r.InFrame(ticks[0], proc, func() error { return r.RunCallbacksAt(q, ticks) }); err != nil {
		t.Fatal(err)
	}
	seen, err := get("seen").Get("join")
	if err != nil {
		t.Fatal(err)
	}
	sep, err := r.ToValue("\n")
	if err != nil {
		t.Fatal(err)
	}
	got, err := seen.Call(get("seen"), sep)
	if err != nil {
		t.Fatal(err)
	}
	want := "0 at Object.processTicksAndRejections (node:internal/process/task_queues:85:11)\n" +
		"1 at Object.processTicksAndRejections (node:internal/process/task_queues:89:21)\n" +
		"3 at Object.processTicksAndRejections (node:internal/process/task_queues:93:22)"
	if got.String() != want {
		t.Errorf("callbacks saw\n%s\nwant\n%s", got.String(), want)
	}
}

// A host frame at a construct site shows as V8's construct frame ("new name"), its CallSite's
// isConstructor true, at whichever of its function's sites it moved to, and under the frames of the
// functions it calls. A class whose constructor is compiled as InternalScript leaves no frame of its
// own under the host's.
func TestInFrameConstruct(t *testing.T) {
	r := newRT(t)
	p, err := Compile(InternalScript, "(init) => class Event { constructor(...a) { return Reflect.apply(init, this, a); } }")
	if err != nil {
		t.Fatal(err)
	}
	factory, err := r.RunProgram(p)
	if err != nil {
		t.Fatal(err)
	}
	newSite := r.ConstructFrameSite("Event", "node:internal/event_target", 116, 13)
	newLater := r.ConstructFrameSite("Event", "node:internal/event_target", 123, 22)
	helper := r.FrameSite("validate", "node:internal/validators", 9, 5)
	var stacks []string
	init, err := r.NewFunction("Event", func(c FunctionCall) (Value, error) {
		where, err := r.Get("where")
		if err != nil {
			return Value{}, err
		}
		trace := func() error {
			v, err := where.Call(Value{})
			stacks = append(stacks, v.String())
			return err
		}
		return Value{}, r.InFrame(newSite, c.This, func() error {
			if err := trace(); err != nil {
				return err
			}
			r.MoveFrame(newLater)
			if err := trace(); err != nil {
				return err
			}
			return r.InFrame(helper, Value{}, trace)
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	class, err := factory.Call(Value{}, init)
	if err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Set("Event", class); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`
		var where = () => {
			Error.prepareStackTrace = (e, cs) => cs;
			const cs = new Error().stack;
			delete Error.prepareStackTrace;
			const out = [];
			for (const c of cs.slice(1)) {
				if (c.getFunctionName() === 'make') break;
				out.push(c.isConstructor() + ' ' + c);
			}
			return out.join(' | ') + ' | ' + (cs.find((c) => c.getFunctionName() === 'make') ? 'make' : 'no make');
		};
		function make() { return new Event(); }
		make();`); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"true new Event (node:internal/event_target:116:13) | make",
		"true new Event (node:internal/event_target:123:22) | make",
		"false validate (node:internal/validators:9:5) | true new Event (node:internal/event_target:123:22) | make",
	}
	if len(stacks) != len(want) {
		t.Fatalf("stacks = %q", stacks)
	}
	for i := range want {
		if stacks[i] != want[i] {
			t.Errorf("stack %d = %q, want %q", i, stacks[i], want[i])
		}
	}
}

// InFrameOf's frame is its callee's: a method call of it is named by the key the receiver's chain
// holds the callee under, as V8 names a JS function's frame, and Error.captureStackTrace(o, callee)
// leaves out the frames from it up.
//
// Ablate: emit host frames with no function object (vm.hostFrames' emit in errorstack.go): the
// "[as read]" and the arrow's ".native" go, and captureStackTrace keeps the host frame.
func TestInFrameOf(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`
		var where = (fn) => {
			const top = new Error().stack.split('\n')[2].trim();
			const o = {};
			Error.captureStackTrace(o, fn);
			return top + ' ; ' + o.stack.split('\n')[1].trim().split(' (')[0];
		};
		function realpathSync() {}`); err != nil {
		t.Fatal(err)
	}
	where, err := r.Get("where")
	if err != nil {
		t.Fatal(err)
	}
	host := func(name string, site FrameSite) Value {
		var self Value
		f, err := r.NewFunction(name, func(c FunctionCall) (Value, error) {
			var s Value
			err := r.InFrameOf(site, c.This, self, func() (err error) {
				s, err = where.Call(Value{}, self)
				return err
			})
			return s, err
		})
		if err != nil {
			t.Fatal(err)
		}
		self = f.Keep()
		return self
	}
	if err := r.Set("hostNamed", host("readFileSync", r.FrameSite("readFileSync", "node:fs", 2, 3))); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("hostArrow", host("", r.FrameSite("", "node:fs", 4, 5))); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`
		var fs = { readFileSync: hostNamed };
		var other = { read: hostNamed };
		realpathSync.native = hostArrow;
		function viaFs() { return fs.readFileSync(); }
		function viaOther() { return other.read(); }
		function viaCall() { return hostNamed.call({}); }
		function viaNative() { return realpathSync.native(); }
		function viaArrowCall() { return realpathSync.native.call({}); }
		[viaFs(), viaOther(), viaCall(), viaNative(), viaArrowCall()].join('\n')`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"at Object.readFileSync (node:fs:2:3) ; at viaFs",
		"at Object.readFileSync [as read] (node:fs:2:3) ; at viaOther",
		"at Object.readFileSync (node:fs:2:3) ; at viaCall",
		"at realpathSync.native (node:fs:4:5) ; at viaNative",
		"at Object.<anonymous> (node:fs:4:5) ; at viaArrowCall",
	}
	if got := strings.Split(v.String(), "\n"); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("frames =\n%s\nwant\n%s", v.String(), strings.Join(want, "\n"))
	}
}

// A builtin a host function calls shows under the host frames its callbacks push and over its
// caller's, as V8 shows `new Promise` between an executor's frame and the frame of the function that
// made the promise: in a trace taken in Go, and in one taken in JS the builtin entered.
//
// Ablate: show a builtin run whole, ahead of the host frames (showActs(-1) at the top and at a root).
func TestInFrameBuiltin(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`
		var out;
		function inner() { out = new Error("js").stack; }
		function viaGo() { direct(); return out; }
		function viaJS() { entering(); return out; }`); err != nil {
		t.Fatal(err)
	}
	promise, err := r.Get("Promise")
	if err != nil {
		t.Fatal(err)
	}
	inner, err := r.Get("inner")
	if err != nil {
		t.Fatal(err)
	}
	arr, err := r.RunString(`[1]`)
	if err != nil {
		t.Fatal(err)
	}
	mapFn, err := arr.Get("map")
	if err != nil {
		t.Fatal(err)
	}
	fnSite, execSite := r.FrameSite("fn", "node:internal/util", 442, 12), r.FrameSite("", "node:internal/util", 456, 21)
	promisified := func(name string, body func() error) {
		executor, err := r.NewFunction("", func(FunctionCall) (Value, error) {
			return Value{}, r.InFrame(execSite, Value{}, body)
		})
		if err != nil {
			t.Fatal(err)
		}
		f, err := r.NewFunction(name, func(FunctionCall) (Value, error) {
			return Value{}, r.InFrame(fnSite, Value{}, func() error {
				_, err := r.New(promise, executor)
				return err
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	promisified("direct", func() error {
		e, err := r.NewError("Error", "go")
		if err != nil {
			return err
		}
		s, err := e.Get("stack")
		if err != nil {
			return err
		}
		return r.Set("out", s)
	})
	promisified("entering", func() error {
		_, err := mapFn.Call(arr, inner)
		return err
	})
	tail := "    at node:internal/util:456:21\n    at new Promise (<anonymous>)\n    at fn (node:internal/util:442:12)"
	v, err := r.RunString(`viaGo()`)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(v.String(), "\n")
	if len(lines) < 5 || strings.Join(lines[1:4], "\n") != tail || !strings.HasPrefix(lines[4], "    at viaGo (") {
		t.Errorf("stack taken in Go =\n%s", v.String())
	}
	if v, err = r.RunString(`viaJS()`); err != nil {
		t.Fatal(err)
	}
	lines = strings.Split(v.String(), "\n")
	if len(lines) < 7 || !strings.HasPrefix(lines[1], "    at inner (") || lines[2] != "    at Array.map (<anonymous>)" ||
		strings.Join(lines[3:6], "\n") != tail || !strings.HasPrefix(lines[6], "    at viaJS (") {
		t.Errorf("stack taken in JS a builtin entered =\n%s", v.String())
	}
}

// ForOfAt moves the host frame to the loop's positions: the iterable's [Symbol.iterator] runs at the
// iterator's site, each next at the step's, and return, when the body throws, at the close's.
func TestForOfAt(t *testing.T) {
	r := newRT(t)
	v, err := r.RunString(`
		var seen = [];
		var where = () => new Error().stack.split('\n').filter((l) => l.includes('node:')).map((l) => l.trim()).join(' | ');
		({
			[Symbol.iterator]() {
				seen.push('iterator ' + where());
				let i = 0;
				return {
					next: () => { seen.push('next ' + where()); return { done: i > 1, value: i++ }; },
					return: () => { seen.push('return ' + where()); return {}; },
				};
			},
		})`)
	if err != nil {
		t.Fatal(err)
	}
	site := func(col int) FrameSite { return r.FrameSite("loop", "node:x", 7, col) }
	at := ForOfSites{Iterator: site(30), Next: site(20), Close: site(3)}
	body := site(9)
	var items []string
	err = r.InFrame(at.Iterator, Value{}, func() error {
		return r.ForOfAt(v, at, func(item Value) error {
			items = append(items, item.String())
			r.MoveFrame(body)
			if len(items) == 2 {
				return r.ThrowTypeError("stop")
			}
			return nil
		})
	})
	if err == nil || !strings.Contains(err.Error(), "stop") {
		t.Fatalf("ForOfAt = %v, want the body's error", err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	seen, err := g.Get("seen")
	if err != nil {
		t.Fatal(err)
	}
	all, err := r.Iterate(seen)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range all {
		got = append(got, s.String())
	}
	want := []string{"iterator at loop (node:x:7:30)", "next at loop (node:x:7:20)", "next at loop (node:x:7:20)",
		"return at loop (node:x:7:3)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || strings.Join(items, ",") != "0,1" {
		t.Errorf("ForOfAt saw\n%s\nitems %v, want\n%s", strings.Join(got, "\n"), items, strings.Join(want, "\n"))
	}
}

// ForOfNamed names the value that is not iterable as V8 names it at its call site, and iterates one that
// is as ForOf does.
func TestForOfNamed(t *testing.T) {
	r := newRT(t)
	for _, src := range []string{`({})`, `undefined`, `null`, `({ [Symbol.iterator]: 1 })`, `5`} {
		v, err := r.RunString(src)
		if err != nil {
			t.Fatal(err)
		}
		err = r.ForOfNamed(v, "o.b", func(Value) error { return nil })
		if err == nil || !strings.Contains(err.Error(), "TypeError: o.b is not iterable") {
			t.Errorf("ForOfNamed(%s) = %v, want o.b is not iterable", src, err)
		}
	}
	v, err := r.RunString(`new Set([1, 2])`)
	if err != nil {
		t.Fatal(err)
	}
	var items []string
	if err := r.ForOfNamed(v, "s", func(item Value) error {
		items = append(items, item.String())
		return nil
	}); err != nil || strings.Join(items, ",") != "1,2" {
		t.Errorf("ForOfNamed(set) = %v, %v, want 1,2", items, err)
	}
}

// A host async function parked at an await (AsyncFrame) shows in an async trace as V8 shows an async
// function of the host's JS: an error whose stack is captured in a job on the way to it (node's
// handleErrorFromBinding) shows "at async Object.stat" and then its JS awaiter, and a trace taken
// in the host function's own reaction goes on from its promise.
//
// Ablate: drop asyncStep's ReactBoundOne case (the async frame and its awaiter go).
func TestAsyncFrame(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`
		function handleErrorFromBinding(e) { Error.captureStackTrace(e, handleErrorFromBinding); return Promise.reject(e); }
		var out = [];
		async function user() { try { await stat(); } catch (e) { out.push(e.stack); } }`); err != nil {
		t.Fatal(err)
	}
	g, err := r.GlobalObject()
	if err != nil {
		t.Fatal(err)
	}
	handle, err := g.Get("handleErrorFromBinding")
	if err != nil {
		t.Fatal(err)
	}
	recv, err := r.NewObject()
	if err != nil {
		t.Fatal(err)
	}
	await, resumed := r.FrameSite("stat", "node:fs", 30, 18), r.FrameSite("stat", "node:fs", 31, 3)
	var binding Value
	var resumedStack string
	stat, err := r.NewFunction("stat", func(FunctionCall) (Value, error) {
		p, err := r.NewPendingPromise()
		if err != nil {
			return Value{}, err
		}
		if binding, err = r.NewPendingPromise(); err != nil {
			return Value{}, err
		}
		derived, err := r.PromiseThen(binding, Value{}, handle)
		if err != nil {
			return Value{}, err
		}
		st, err := r.NewObject()
		if err != nil {
			return Value{}, err
		}
		if err := r.AsyncFrame(st, await, recv, p); err != nil {
			return Value{}, err
		}
		onErr, err := r.NewFunction("", func(c FunctionCall) (Value, error) {
			err := r.InFrame(resumed, recv, func() error {
				e, err := r.NewError("Error", "resumed")
				if err != nil {
					return err
				}
				s, err := e.Get("stack")
				resumedStack = s.String()
				return err
			})
			if err != nil {
				return Value{}, err
			}
			return Value{}, r.RejectPromise(p, c.Argument(1))
		})
		if err != nil {
			return Value{}, err
		}
		return p, r.React(derived, Value{}, onErr, st)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("stat", stat); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunString(`user()`); err != nil {
		t.Fatal(err)
	}
	e, err := r.NewError("Error", "ENOENT")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RejectPromise(binding, e); err != nil {
		t.Fatal(err)
	}
	if err := r.PerformMicrotaskCheckpoint(); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`out.join("|")`)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(v.String(), "\n")
	if len(lines) != 3 || lines[1] != "    at async Object.stat (node:fs:30:18)" || !strings.HasPrefix(lines[2], "    at async user (") {
		t.Errorf("stack recaptured on the way to a host async function =\n%s", v.String())
	}
	lines = strings.Split(resumedStack, "\n")
	if len(lines) != 3 || lines[1] != "    at Object.stat (node:fs:31:3)" || !strings.HasPrefix(lines[2], "    at async user (") {
		t.Errorf("stack in a host async function's reaction =\n%s", resumedStack)
	}
}

// A frame at a CalleeFrameSite is named as V8 names a JS function's frame, by the function itself:
// its "name" once a script defined one (node's timerified functions), with "[as key]" for a method
// call through another key, and "new name" at a construct site.
//
// Ablate: drop the hostCallee case of frameFunctionName (stackname.go).
func TestCalleeFrameSite(t *testing.T) {
	r := newRT(t)
	if _, err := r.RunString(`var where = () => new Error().stack.split('\n')[2].trim();`); err != nil {
		t.Fatal(err)
	}
	where, err := r.Get("where")
	if err != nil {
		t.Fatal(err)
	}
	call, ctor := r.CalleeFrameSite("node:internal/perf/timerify", 76, 7, false), r.CalleeFrameSite("node:internal/perf/timerify", 75, 7, true)
	mk := func(name string) Value {
		var self Value
		f, err := r.NewConstructor(name, func(c FunctionCall) (Value, error) {
			site := call
			if !c.NewTarget.IsUndefined() {
				site = ctor
			}
			var s Value
			err := r.InFrameOf(site, c.This, self, func() (err error) {
				s, err = where.Call(Value{})
				return err
			})
			if !c.NewTarget.IsUndefined() {
				o, err2 := r.NewObject()
				if err2 != nil {
					return Value{}, err2
				}
				return o, errors.Join(err, o.Set("s", s))
			}
			return s, err
		})
		if err != nil {
			t.Fatal(err)
		}
		self = f.Keep()
		return self
	}
	if err := r.Set("timerified", mk("timerified")); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("plain", mk("plain")); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`
		Object.defineProperty(timerified, 'name', { value: 'timerified boom', configurable: false });
		const o = { m: timerified, plain };
		[timerified(), o.m(), new timerified().s, plain(), o.plain()].join('\n')`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"at timerified boom (node:internal/perf/timerify:76:7)",
		"at timerified boom [as m] (node:internal/perf/timerify:76:7)",
		"at new timerified boom (node:internal/perf/timerify:75:7)",
		"at plain (node:internal/perf/timerify:76:7)",
		"at Object.plain (node:internal/perf/timerify:76:7)",
	}
	if got := v.String(); got != strings.Join(want, "\n") {
		t.Errorf("frames =\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
}

// A throw that leaves a host function is placed at its frame's site when the host gives the source
// of the site's script (WithScriptSource), as V8 places a throw in the innermost frame with a
// script: a library written in Go reports its own line, as node's "node:fs:2" does. A throw JS made
// under the host frame keeps its own place, and without the script's source a throw keeps the place
// of the JS that called the host.
//
// Ablate: leave noteHostThrow out of InFrameOf.
func TestHostThrowSite(t *testing.T) {
	const lib = "function openSync(path) {\n  return binding.open(path);\n}\n"
	source := func(script string) (string, bool) { return lib, script == "node:fs" }
	const main = "function cb() {\n  throw new Error('cb');\n}\nopenSync(globalThis.inner);\n"
	for _, c := range []struct {
		name   string
		opts   []Option
		inner  bool // the host calls cb, whose throw goes through it
		script string
		line   int
		text   string
		start  int
	}{
		{name: "host", opts: []Option{WithScriptSource(source)}, script: "node:fs", line: 2, text: "  return binding.open(path);", start: 17},
		{name: "no source", script: "main.js", line: 4, text: "openSync(globalThis.inner);"},
		{name: "js", opts: []Option{WithScriptSource(source)}, inner: true, script: "main.js", line: 2, text: "  throw new Error('cb');", start: 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRT(t, c.opts...)
			site := r.FrameSite("openSync", "node:fs", 2, 18)
			var self Value
			f, err := r.NewFunction("openSync", func(fc FunctionCall) (Value, error) {
				return Value{}, r.InFrameOf(site, fc.This, self, func() error {
					if c.inner {
						cb, err := r.Get("cb")
						if err != nil {
							return err
						}
						_, err = cb.Call(Value{})
						return err
					}
					return r.ThrowTypeError("open failed")
				})
			})
			if err != nil {
				t.Fatal(err)
			}
			self = f.Keep()
			if err := r.Set("openSync", self); err != nil {
				t.Fatal(err)
			}
			if err := r.Set("inner", r.Bool(c.inner)); err != nil {
				t.Fatal(err)
			}
			_, err = r.RunScript("main.js", main)
			var ex *Exception
			if !errors.As(err, &ex) {
				t.Fatalf("run: %v", err)
			}
			s, ok := r.ThrowSite(ex.Value())
			if !ok || s.Script != c.script || s.Line != c.line || s.Text != c.text || c.start != 0 && s.Start != c.start {
				t.Errorf("site %+v (%v), want %s:%d %q at %d", s, ok, c.script, c.line, c.text, c.start)
			}
		})
	}
}
