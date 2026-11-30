//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestConstructKernel: new of a JavaScript base constructor its table entry marks runs in machine code
// with the instance it allocates of the constructor's own prototype: a class and a function, an object
// a constructor returns overriding the instance and a primitive not, a throw caught with the target
// left as it was, a prototype replaced and one not an object. A class with fields, a derived class, a
// constructor reading new.target and a function whose prototype is still lazy hand off and give what
// the bytecode tier gives.
func TestConstructKernel(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"instances", `class P { constructor(x) { this.x = x; } get two() { return this.x * 2; } } function F(a, b) { this.s = a + b; }
			F.prototype.m = function () { return this.s; }; new F(0, 0);
			function R() { this.k = 1; return {r: 2}; } function Q() { this.k = 3; return 7; } new R(); new Q();
			var r = 0; for (var i = 0; i < 50; i++) { var p = new P(i), f = new F(i, 1), o = new R(), q = new Q();
				r += p.two + f.m() + (p instanceof P) + (f instanceof F) + o.r + (o.k === undefined) + q.k; } r`, 4}, // the first news, which make the lazy prototypes or take the class's instance capacity
		{"throw caught", `class T { constructor(x) { if (x % 2) throw new Error("odd"); this.x = x; } } new T(0);
			var r = []; for (var i = 0; i < 20; i++) { var v = "kept"; try { v = new T(i); } catch (e) { r.push(e.message + v); continue; } r.push(v.x); } r.join()`, 11}, // new Error, a builtin, and T's first new, which takes its instance capacity
		{"prototype replaced", `function F() { this.a = 1; } new F(); var r = [];
			for (var i = 0; i < 20; i++) { if (i == 10) F.prototype = {b: 2}; if (i == 15) F.prototype = 5; var f = new F(); r.push(f.a + ":" + f.b + ":" + (Object.getPrototypeOf(f) === Object.prototype)); } r.join()`, 6}, // the first new and the five with no object prototype
		{"handoffs", `class Fd { y = 2; constructor() { this.x = 1; } } class B { constructor() { this.b = 1; } } class D extends B { constructor() { super(); this.d = 2; } }
			function NT() { this.t = new.target === NT; } var r = 0;
			for (var i = 0; i < 10; i++) { var lz = function () { this.z = 1; }; r += new Fd().y + new D().d + new NT().t + new lz().z; } r`, 40},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpConstruct {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d construct handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestWeakCollectionNew: new WeakMap() and new WeakSet() are their kernels' births, which hold weak
// keys as the bytecode tier's do; an iterable hands off.
func TestWeakCollectionNew(t *testing.T) {
	p := compileProgram(t, `var r = 0, keys = []; for (var i = 0; i < 40; i++) { var k = {i: i}; keys.push(k); var w = new WeakMap(), s = new WeakSet();
			w.set(k, i); s.add(k); r += w.get(k) + s.has(k) + w.has({}) + (w instanceof WeakMap) + (s instanceof WeakSet); }
		var it = new WeakMap([[keys[0], 1]]); r + it.get(keys[0])`)
	want := runGetPropProgram(t, p, false)
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpConstruct {
			n++
		}
	}
	got := runGetPropProgram(t, p, true)
	ZZBaselineStepHook = nil
	if got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
	if n > 1 { // the one with an iterable
		t.Fatalf("%d construct handoffs, want at most 1", n)
	}
}
