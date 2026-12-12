package js

import (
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
