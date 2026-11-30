//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestHasOwnKernel: hasOwnProperty, called or forwarded by Function.prototype.call, and Object.hasOwn
// answer an interned name's own entry in machine code: own and inherited, absent, deleted and
// accessor names, an array's length, a class instance's fields. call forwards any builtin kernel that
// makes no frame, its operands copied past the out slot; a forwarded kernel that hands off (a numeric
// key, a non-ASCII string, a null this, a lazy function) and call of call step the call as written.
func TestHasOwnKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"hasOwnProperty", `class A { constructor() { this.a = 1; } get g() { return 1; } } var o = new A(), p = {x: 1, y: 2}, arr = [1];
			Object.defineProperty(p, "z", {get() { return 3; }}); delete p.y; var hop = Object.prototype.hasOwnProperty;
			var ks = ["a", "g", "x", "y", "z", "length", "toString", "nope"], r = "";
			for (var i = 0; i < 40; i++) for (var j = 0; j < ks.length; j++) { var k = ks[j];
				r += +o.hasOwnProperty(k) + +p.hasOwnProperty(k) + +arr.hasOwnProperty(k) + +hop.call(o, k) + +hop.call(p, k) + +Object.hasOwn(arr, k) + +Object.hasOwn(p, k); } r`, 1}, // defineProperty
		{"forwarded", `var m = new Map([[1, "a"]]), s = new Set([2]), r = "";
			for (var i = 0; i < 40; i++) r += String.prototype.indexOf.call("abcabc", "c") + Map.prototype.get.call(m, 1) + Array.isArray.call(null, [])
				+ Set.prototype.has.call(s, 2) + String.prototype.startsWith.call("abc", "a") + Boolean.call(null, i); r`, 0},
		{"forwarded handoffs", `var hop = Object.prototype.hasOwnProperty, f = function () {}, r = [];
			function t(g) { try { return g(); } catch (e) { return e.name; } }
			for (var i = 0; i < 10; i++) r.push(String.prototype.indexOf.call("héllo", "l"), hop.call([1], 0), t(() => hop.call(null, "x")), hop.call(f, "prototype"),
				Function.prototype.call.call(function (a) { return this.v + a; }, {v: 1}, 2), hop.call({}, "x")); r.join()`, 80},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpCall {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d call handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestUncurriedBuiltins: Function.prototype.call bound to a builtin (Node's primordials, uncurryThis)
// runs the builtin's kernel as call does, and a kernel that hands off steps the call as written.
func TestUncurriedBuiltins(t *testing.T) {
	p := compileProgram(t, `var call = Function.prototype.call, hop = call.bind(Object.prototype.hasOwnProperty),
			starts = call.bind(String.prototype.startsWith), idx = call.bind(String.prototype.indexOf), get = call.bind(Map.prototype.get);
		var m = new Map([[1, "x"]]), o = {a: 1}, r = "";
		for (var i = 0; i < 40; i++) r += +hop(o, "a") + +hop(o, "b") + +starts("abc", "a") + idx("abcabc", "c") + get(m, 1) + idx("héllo", "l") + +hop(o, i % 2);
		r`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpCall {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	if n > 4+80 { // the binds; the non-ASCII indexOf and the numeric key, which hand off
		t.Fatalf("%d call handoffs, want at most %d", n, 4+80)
	}
}
