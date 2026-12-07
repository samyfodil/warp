//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestSetPropOwnWrites: machine code's writes of a plain object's own entries read back what the
// bytecode tier reads: a writable data entry in place, a read-only, accessor or frozen one through
// the bytecode tier, and a reference written into an entry of a tenured object, one the builtins
// made, reaching the remembered set, so a collection at every allocation keeps it.
func TestSetPropOwnWrites(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"own writable", `function f(o, x) { o.v = x; return o.v; } var o = {v: 0}, r = 0; for (var i = 0; i < 50; i++) r += f(o, i); r`, 0},
		{"own read-only", `var o = {}; Object.defineProperty(o, "v", {value: 1, writable: false, enumerable: true, configurable: true});
			function f(o, x) { o.v = x; return o.v; } var r = 0; for (var i = 0; i < 50; i++) r += f(o, i); r`, 50},
		{"own accessor", `var n = 0, o = {get v() { return n; }, set v(x) { n += x; }};
			function f(o, x) { o.v = x; return o.v; } var r = 0; for (var i = 0; i < 50; i++) r += f(o, i); r`, 50},
		{"frozen later", `function f(o, x) { o.v = x; return o.v; } var o = {v: 0}, r = 0;
			for (var i = 0; i < 50; i++) { if (i == 25) Object.freeze(o); r += f(o, i); } r`, 25},
		{"tenured receiver", `function g() { return JSON.parse; } g(); function f(x) { JSON.parse = x; } var r = 0;
			for (var i = 0; i < 50; i++) { f({k: i}); var junk = [i, i, i]; r += JSON.parse.k; } r`, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpSetProp {
					n++
				}
			}
			got := runStressed(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d SETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestSetPropNamedOrdinary: machine code writes the named properties of an object whose internal
// cell holds internal slots only (value.NamedOrdinaryCells: a regexp's lastIndex, a key a map, a date
// or a promise gains) as it writes a plain object's, and still hands off a non-writable lastIndex, a
// frozen regexp and the exotic objects whose cells answer named keys of their own.
func TestSetPropNamedOrdinary(t *testing.T) {
	loop := func(mk, body string) string {
		return `var o = ` + mk + `; function f(o, x) { ` + body + ` } var r = 0; for (var i = 0; i < 50; i++) r += f(o, i); r`
	}
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"regexp lastIndex", loop(`/a/y`, `o.lastIndex = x; return o.lastIndex;`), 0},
		{"regexp gains", loop(`/a/g`, `o.k = x; return o.k + o.lastIndex;`), 0},
		{"map gains", loop(`new Map`, `o.k = x; return o.k + o.size;`), 0},
		{"date gains", loop(`new Date(0)`, `o.k = x; return o.k + o.getTime();`), 0},
		{"promise gains", loop(`Promise.resolve(1)`, `o.k = x; return o.k;`), 0},
		{"regexp lastIndex read-only", `var o = /a/y; Object.defineProperty(o, "lastIndex", {writable: false});
			function f(o, x) { o.lastIndex = x; return o.lastIndex; } var r = 0; for (var i = 0; i < 50; i++) r += f(o, i); r`, 50},
		{"regexp read-only strict", `var o = /a/y; Object.defineProperty(o, "lastIndex", {value: 7, writable: false});
			function f(o, x) { "use strict"; try { o.lastIndex = x; } catch (e) { return e instanceof TypeError ? 1 : 100; } return 1000; }
			var r = 0; for (var i = 0; i < 50; i++) r += f(o, i); r + o.lastIndex`, 50},
		{"regexp frozen later", `var o = /a/y; function f(o, x) { o.k = x; return o.k; } var r = 0;
			for (var i = 0; i < 50; i++) { if (i == 25) Object.freeze(o); r += f(o, i); } r`, 25},
		{"typed array", loop(`new Uint8Array(4)`, `o.Infinity = x; o[1] = x; return o.Infinity + o[1];`), 50},
		{"string box", loop(`new String("abc")`, `o.length = x; return o.length;`), 50},
		{"array", loop(`[1, 2, 3]`, `o.k = x; return o.k + o.length;`), 50},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runStressed(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpSetProp {
					n++
				}
			}
			got := runStressed(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs && boundsHold() {
				t.Fatalf("%d SETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// runStressed is runGetPropProgram with a collection at every allocation exit and sweep poisoning.
func runStressed(t *testing.T, p *bytecode.Artifact, native bool) string {
	t.Helper()
	v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	v.mem.SetGCStress(true)
	v.mem.SetSweepPoison(true)
	r, err := v.Run()
	v.mem.SetGCStress(false)
	if err != nil {
		return "THROW: " + err.Error()
	}
	return v.ToString(value.Value(r))
}
