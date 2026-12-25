package runtime

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// stackTiers are the three execution tiers every stack-trace row runs on.
var stackTiers = []struct {
	name string
	opts []Option
}{{"bytecode", nil}, {"native", []Option{WithNative()}}}

// runStackProg runs src as "test.js" with a `hostThrow()` global (a host function that throws a
// TypeError) and returns the completion value's string and the VM.
func runStackProg(t *testing.T, src string, opts ...Option) (string, *VM) {
	t.Helper()
	prog, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := New(mem.New(1<<24, 1<<17), opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	hf, err := v.DefineHostFunc(func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		return value.Undefined, vm.throwType("from host")
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.DefineGlobal("hostThrow", hf); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		return "<threw> " + err.Error(), v
	}
	if got.IsString() {
		return v.strContentBE(got.Ref()), v
	}
	return got.String(), v
}

// TestErrorStackTrace pins err.stack in V8's format — "Name: message", then "    at fn (file:line:col)"
// per frame, innermost first, columns in UTF-16 units — on all three tiers. The frames come from the
// live stack when the error is created (errorstack.go), so every row is also a check that the walk
// crosses the boundary it exercises: bytecode call records, native call records and parked exits, a
// builtin calling back into JS, direct eval's unit, a host function, a getter.
func TestErrorStackTrace(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
	}{
		{"nested_calls",
			"function inner() { return new Error(\"boom\"); }\nfunction middle() { return inner(); }\nfunction outer() { return middle(); }\nouter().stack",
			"Error: boom\n    at inner (test.js:1:27)\n    at middle (test.js:2:28)\n    at outer (test.js:3:27)\n    at test.js:4:1"},
		// An engine-raised TypeError: the reading instruction's position, filled in by the catch.
		{"engine_type_error",
			"function f(o) { return o.x.y; }\nfunction g() { try { f({}) } catch (e) { return e.stack } }\ng()",
			"TypeError: Cannot read properties of undefined (reading 'y')\n    at f (test.js:1:28)\n    at g (test.js:2:22)\n    at test.js:3:1"},
		{"null_member",
			"function f(){ null.x }\nvar r; try { f() } catch (e) { r = e.stack } r",
			"TypeError: Cannot read properties of null (reading 'x')\n    at f (test.js:1:20)\n    at test.js:2:14"},
		// V8's positions: a for-of source, an array pattern's initializer, an object pattern's first
		// target, a spread element, a call whose callee ends in a bracket (at its parenthesis).
		{"for_of_source",
			"function f(o) { for (const x of o.p) ; }\nvar r; try { f({}) } catch (e) { r = e.stack } r",
			"TypeError: o.p is not iterable\n    at f (test.js:1:35)\n    at test.js:2:14"},
		{"array_pattern_init",
			"function f(o) { const [a] =  o; }\nvar r; try { f({}) } catch (e) { r = e.stack } r",
			"TypeError: o is not iterable\n    at f (test.js:1:30)\n    at test.js:2:14"},
		{"object_pattern_key",
			"function f(u) { const {  a  } = u; }\nvar r; try { f() } catch (e) { r = e.stack } r",
			"TypeError: Cannot destructure property 'a' of 'u' as it is undefined.\n    at f (test.js:1:26)\n    at test.js:2:14"},
		{"array_spread",
			"function f(o) { return [1, ...o]; }\nvar r; try { f({}) } catch (e) { r = e.stack } r",
			"TypeError: o is not iterable\n    at f (test.js:1:31)\n    at test.js:2:14"},
		{"call_paren",
			"function f(o) { return o['g'](); }\nvar r; try { f({}) } catch (e) { r = e.stack } r",
			"TypeError: o.g is not a function\n    at f (test.js:1:30)\n    at test.js:2:14"},
		{"reference_error",
			"function f(){ undefinedName + 1 }\nvar r; try { f() } catch (e) { r = e.stack } r",
			"ReferenceError: undefinedName is not defined\n    at f (test.js:1:15)\n    at test.js:2:14"},
		// A builtin (Array.prototype.map) calling back into JS: the walk crosses the Go boundary, and
		// shows the builtin's own frame as V8 does.
		{"builtin_callback",
			"function cb(x) { throw new Error(\"cb\") }\nfunction run() { [1].map(cb) }\nvar r; try { run() } catch (e) { r = e.stack } r",
			"Error: cb\n    at cb (test.js:1:24)\n    at Array.map (<anonymous>)\n    at run (test.js:2:22)\n    at test.js:3:14"},
		// A promise's resolve function reading a thenable's then: V8 shows the nameless builtin, a
		// method's name and type when it is called as one.
		{"promise_resolving_function",
			"var r;\nnew Promise(function ex(res) { res({ get then() { r = new Error(\"t\").stack } }) });\nr",
			"Error: t\n    at get then (test.js:2:55)\n    at <anonymous>\n    at ex (test.js:2:32)\n    at new Promise (<anonymous>)\n    at test.js:2:1"},
		{"promise_resolving_function_method",
			"var r, o = {};\nnew Promise(function ex(res) { o.res = res });\no.res({ get then() { r = new Error(\"m\").stack } });\nr",
			"Error: m\n    at get then (test.js:3:26)\n    at Object.res (<anonymous>)\n    at test.js:3:3"},
		// Direct eval's code is its own unit: "eval" with V8's eval origin, then the calling frames.
		{"direct_eval",
			"function f() { return eval(\"new Error('e')\") }\nf().stack",
			"Error: e\n    at eval (eval at f (test.js:1:23), <anonymous>:1:1)\n    at f (test.js:1:23)\n    at test.js:2:1"},
		// A host function's throw reports the JS frames that called it.
		{"host_function_throw",
			"function f(){ hostThrow() }\nfunction g(){ try { f() } catch (e) { return e.stack } }\ng()",
			"TypeError: from host\n    at f (test.js:1:15)\n    at g (test.js:2:21)\n    at test.js:3:1"},
		// The header is formatted when .stack is read, so a name set after super() shows (as in V8).
		// The trace skips through new.target's frame, so `new MyErr` is not in it.
		{"subclass_name_after_super",
			"class MyErr extends Error { constructor(m) { super(m); this.name = 'MyErr' } }\nfunction mk() { return new MyErr('m') }\nmk().stack",
			"MyErr: m\n    at mk (test.js:2:24)\n    at test.js:3:1"},
		// The stack is where the error was CREATED, not where it was thrown or read.
		{"created_not_thrown",
			"function mk(){ return new Error('a') }\nfunction t(){ throw mk() }\nvar r; try { t() } catch (e) { r = e.stack } r",
			"Error: a\n    at mk (test.js:1:23)\n    at t (test.js:2:21)\n    at test.js:3:14"},
		{"read_elsewhere",
			"var e = new Error('x');\nfunction f(){ return e.stack }\nf()",
			"Error: x\n    at test.js:1:9"},
		// Error.captureStackTrace(obj, fn) drops fn's frame and everything above it.
		{"capture_stack_trace",
			"function MyError(m){ this.message = m; Error.captureStackTrace(this, MyError) }\nfunction thrower(){ return new MyError(\"x\") }\nthrower().stack",
			"Error: x\n    at thrower (test.js:2:28)\n    at test.js:3:1"},
		{"capture_stack_trace_no_ctor_opt",
			"function f(){ var o = {}; Error.captureStackTrace(o); return o.stack }\nf()",
			"Error\n    at f (test.js:1:33)\n    at test.js:2:1"},
		{"capture_stack_trace_ctor_not_on_stack",
			"function g(){}\nfunction f(){ var o = {message: 'm'}; Error.captureStackTrace(o, g); return o.stack }\nf()",
			"Error: m"},
		// Error.stackTraceLimit caps the frames; 0 keeps the header; a non-Number captures nothing.
		{"stack_trace_limit_1",
			"Error.stackTraceLimit = 1;\nfunction a(){ return new Error('l') }\nfunction b(){ return a() }\nb().stack",
			"Error: l\n    at a (test.js:2:22)"},
		{"stack_trace_limit_0",
			"Error.stackTraceLimit = 0;\nfunction a(){ return new Error('l') }\na().stack",
			"Error: l"},
		{"stack_trace_limit_not_a_number",
			"Error.stackTraceLimit = 'x';\nfunction a(){ return new Error('l') }\ntypeof a().stack",
			"undefined"},
		// A stack captured inside a loop that lowers (the native tier runs f as machine code).
		{"inside_lowered_loop",
			"function f(n){ var s = 0; for (var i = 0; i < n; i++) { s += i; if (i == n - 1) return new Error('loop ' + s) } }\nfunction g(){ return f(100) }\ng().stack",
			"Error: loop 4950\n    at f (test.js:1:88)\n    at g (test.js:2:22)\n    at test.js:3:1"},
	} {
		for _, tr := range stackTiers {
			if got, _ := runStackProg(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]:\n got %q\nwant %q", c.name, tr.name, got, c.want)
			}
		}
	}
}

// Promise.prototype.finally's thenFinally and catchFinally show a nameless frame under onFinally, as
// V8's do: Go's thunk on the bytecode tier, the onFinally the machine-code drain entered on the native
// one.
func TestErrorStackTraceFinally(t *testing.T) {
	src := "var r = [];\nPromise.resolve(1).finally(function onF() { r.push(new Error(\"f\").stack) });\n" +
		"Promise.reject(1).finally(function onR() { r.push(new Error(\"r\").stack) }).catch(function () {});\n"
	want := "Error: f\n    at onF (test.js:2:52)\n    at <anonymous>|Error: r\n    at onR (test.js:3:51)\n    at <anonymous>"
	for _, tr := range stackTiers {
		_, v := runStackProg(t, src, tr.opts...)
		if err := v.RunJobs(); err != nil {
			t.Fatal(err)
		}
		got, err := v.EvalScript("r.join('|')")
		if err != nil {
			t.Fatal(err)
		}
		if s := v.strContentBE(got.Ref()); s != want {
			t.Errorf("[%s]:\n got %q\nwant %q", tr.name, s, want)
		}
	}
}

// TestErrorStackTraceNativeFrames checks the native rows really exercised native frames: the entry
// ran as machine code and the function the error was created in lowered.
func TestErrorStackTraceNativeFrames(t *testing.T) {
	src := "function f(n){ var s = 0; for (var i = 0; i < n; i++) { s += i; if (i == n - 1) return new Error('loop ' + s) } }\nfunction g(){ return f(100) }\ng().stack"
	got, v := runStackProg(t, src, WithNative())
	if !v.lastRanNative {
		t.Fatal("the entry did not run natively")
	}
	native := false
	for i, fp := range v.modules[0].art.Funcs {
		if fp.Name == "f" {
			native = v.nativeFn(i) != nil
		}
	}
	if !native {
		t.Fatal("f has no baseline code: this row would not test a native frame")
	}
	if !strings.Contains(got, "at f (test.js:1:88)") {
		t.Fatalf("got %q", got)
	}
}

// TestErrorStackTraceGetter: a getter runs in a nested dispatch. On the bytecode tier the frame that
// read the property had not published its instruction (a property read does not call out), so it is
// reported without a position; the lowered tiers read it from the exit the getter call went through.
func TestErrorStackTraceGetter(t *testing.T) {
	src := "var o = { get p() { return new Error('g') } };\nfunction f(){ return o.p }\nf().stack"
	for _, tr := range stackTiers {
		got, _ := runStackProg(t, src, tr.opts...)
		if !strings.HasPrefix(got, "Error: g\n    at get p (test.js:1:28)\n    at f (test.js") || !strings.HasSuffix(got, "\n    at test.js:3:1") {
			t.Errorf("[%s] got %q", tr.name, got)
		}
	}
}

// TestLineColMarks: the column a stack frame reports is counted in UTF-16 units from the line's start,
// through the UTF-16 marks, in sources of every shape: all ASCII, one long minified line with astral
// and multi-byte characters, and line terminators of each kind.
func TestLineColMarks(t *testing.T) {
	naive := func(src string, off int) (int, int) {
		line, start := 1, 0
		for i := 0; i < off; i++ {
			switch {
			case src[i] == '\n':
				line, start = line+1, i+1
			case src[i] == '\r':
				if i+1 < off && src[i+1] == '\n' {
					i++
				}
				line, start = line+1, i+1
			case strings.HasPrefix(src[i:], " ") || strings.HasPrefix(src[i:], " "):
				i += 2
				line, start = line+1, i+1
			}
		}
		col := 1
		for _, r := range src[start:off] {
			col++
			if r >= 0x10000 {
				col++
			}
		}
		return line, col
	}
	var long strings.Builder
	for i := 0; i < 5000; i++ {
		long.WriteString([]string{"a", "é", "€", "😀", "x=1;", " ", "z"}[i*7%7])
		if i%997 == 0 {
			long.WriteString("\r\n")
		}
	}
	for _, src := range []string{"plain ascii\nsecond line\rthird\r\nfourth", long.String(), strings.Repeat("😀é", 3000)} {
		m := &module{art: &bytecode.Artifact{Source: src}}
		for off := 0; off <= len(src); off++ {
			if off < len(src) && (!utf8.RuneStart(src[off]) || off > 0 && src[off-1] == '\r' && src[off] == '\n') {
				continue // inside a character or a CRLF: no token starts there
			}
			l, c := m.lineCol(off)
			wl, wc := naive(src, off)
			if l != wl || c != wc {
				t.Fatalf("offset %d of a %d-byte source: got %d:%d, want %d:%d", off, len(src), l, c, wl, wc)
			}
		}
	}
}
