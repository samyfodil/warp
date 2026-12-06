//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestGetPropWalk: the property reads the kernel answers read what the bytecode tier reads, and
// never hand the read to it; the reads it does not answer (a getter, a proxy, a boxed string's length)
// hand off and still read the same.
func TestGetPropWalk(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int // GETPROP handoffs allowed over the run
	}{
		{"own direct", `function f(o) { return o.b; } var r = 0; for (var i = 0; i < 50; i++) r += f({a: 1, b: i}); r`, 0},
		{"own extension cell", `function mk() { var o = {}; for (var i = 0; i < 14; i++) o["p" + i] = i; return o; }
			function f(o) { return o.p12; } var o = mk(), r = 0; for (var i = 0; i < 50; i++) r += f(o); r`, 0},
		{"own hash index", `function mk() { var o = {}; for (var i = 0; i < 40; i++) o["p" + i] = i; return o; }
			function f(o) { return o.p37; } var o = mk(), r = 0; for (var i = 0; i < 50; i++) r += f(o); r`, 0},
		{"deep prototype", `class A { m() { return 2; } } class B extends A {} class C extends B {}
			function f(o) { return o.m; } var c = new C(), r = 0; for (var i = 0; i < 50; i++) r += f(c).call(c); r`, 0},
		{"missing", `function f(o) { return o.nope; } var r = ""; for (var i = 0; i < 50; i++) r = typeof f({a: 1}); r`, 0},
		{"array length", `function f(a) { return a.length; } var r = 0; for (var i = 0; i < 50; i++) r += f([1, 2, i]); r`, 0},
		{"array method", `function f(a) { return a.push; } var r = 0; for (var i = 0; i < 50; i++) r += f([]) === Array.prototype.push ? 1 : 0; r`, 0},
		{"string length ascii", `function f(s) { return s.length; } var r = 0; for (var i = 0; i < 50; i++) r += f("ab" + i); r`, 0},
		{"string length non-ascii", `function f(s) { return s.length; } var r = 0; for (var i = 0; i < 50; i++) r += f("hé😀" + i); r`, 0},
		{"string method", `function f(s) { return s.charCodeAt; } var r = 0; for (var i = 0; i < 50; i++) r += f("x" + i) === String.prototype.charCodeAt ? 1 : 0; r`, 0},
		{"number method", `function f(n) { return n.toFixed; } var r = 0; for (var i = 0; i < 50; i++) r += f(i + 0.5) === Number.prototype.toFixed ? 1 : 0; r`, 0},
		{"boolean method", `function f(b) { return b.valueOf; } var r = 0; for (var i = 0; i < 50; i++) r += f(i % 2 == 0) === Boolean.prototype.valueOf ? 1 : 0; r`, 0},
		{"map method", `function f(m) { return m.get; } var m = new Map(), r = 0; for (var i = 0; i < 50; i++) r += f(m) === Map.prototype.get ? 1 : 0; r`, 0},
		// The first read of a name deferred at the function's birth makes it on the bytecode tier.
		{"function name", `function g() {} function f(h) { return h.name; } var r = ""; for (var i = 0; i < 50; i++) r = f(g); r`, 1},
		{"typed array length", `function f(t) { return t.length; } var r = 0; for (var i = 0; i < 50; i++) r += f(new Uint8Array(i)); r`, 0},
		{"typed array length shadowed", `var t = new Uint8Array(4); Object.defineProperty(t, "length", {value: 9});
			function f(t) { return t.length; } var r = 0; for (var i = 0; i < 50; i++) r += f(t); r`, 0},
		{"shared slot", `var g = 7; function f(o) { return o.g; } var r = 0; for (var i = 0; i < 50; i++) r += f(globalThis); r`, 0},
		{"getter", `var o = {get x() { return 3; }}; function f(o) { return o.x; } var r = 0; for (var i = 0; i < 50; i++) r += f(o); r`, 50},
		{"proxy", `var p = new Proxy({}, {get: () => 4}); function f(o) { return o.x; } var r = 0; for (var i = 0; i < 50; i++) r += f(p); r`, 50},
		{"boxed string length", `function f(s) { return s.length; } var r = 0; for (var i = 0; i < 50; i++) r += f(new String("abc")); r`, 50},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d GETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

func runGetPropProgram(t *testing.T, p *bytecode.Artifact, native bool) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	r, err := v.Run()
	if err != nil {
		return "THROW: " + err.Error()
	}
	return v.ToString(value.Value(r))
}
