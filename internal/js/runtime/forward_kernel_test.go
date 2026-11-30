//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestForwardingKernels: Function.prototype.call and apply and Reflect.apply calling a JavaScript
// function from machine code (handCallJS) give what the bytecode tier gives: this as a sloppy or
// strict callee sees it, the arguments however many the callee takes (rest parameters and
// arguments.length included), throws, stack traces, and the lists CreateListFromArrayLike reads,
// handing off holes, accessors, unboxed doubles, array-likes, arguments objects and every callee
// that is not a plain JavaScript function.
func TestForwardingKernels(t *testing.T) {
	const prelude = `var o = {k: "o"}; function sl(a, b) { return (this === globalThis ? "G" : typeof this === "object" ? this.k : typeof this) + ":" + a + ":" + b; }
		function st(a, b) { "use strict"; return String(this) + ":" + a + ":" + b; } function re(a, ...r) { return a + "/" + r.join(); }
		function cnt() { return arguments.length; } function full() { return Array.prototype.join.call(arguments); }
		function tr() { return new Error("e").stack.split("\n").slice(1, 3).join("|"); }
		function th(x) { if (x) throw new Error("t" + x); return "ok"; } var out = "";
		function run(f) { for (let i = 0; i < 3; i++) { let r; try { r = f(i); } catch (e) { r = e.constructor.name + ":" + e.message; } out += r + ";"; } }`
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"call", `run(i => sl.call(o, i, 2)); run(i => sl.call(null, i)); run(i => sl.call()); run(i => st.call(i, "x")); run(i => st.call());
			run(i => re.call(o, 1, 2, 3, i)); run(i => re.call(o)); run(i => cnt.call(o, 1, 2, i)); run(i => tr.call(o)); run(i => th.call(o, i));`, 12},
		{"call handed off", `run(i => sl.call(5, i)); run(i => full.call(o, 1, i)); run(i => Math.max.call(null, 1, i));
			run(i => sl.bind(o).call(null, i)); class C {} run(i => C.call(o)); function* g() { yield this.k; } run(i => g.call(o).next().value);
			async function as() { return this.k; } run(i => typeof as.call(o));`, 30},
		{"apply", `run(i => sl.apply(o, [i, 2])); run(i => sl.apply(o)); run(i => sl.apply(o, null)); run(i => st.apply(i, [o, "s"]));
			run(i => re.apply(null, [1, "a", {}, i])); run(i => cnt.apply(o, [1, 2, 3, 4, 5, 6, 7, i])); run(i => th.apply(o, [i]));
			run(i => sl.apply(o, Array.from({length: 40}, (_, j) => j + i)));`, 9},
		{"apply handed off", `run(i => sl.apply(o, [1, , 3])); run(i => sl.apply(o, [1.5, i + 0.5])); run(i => sl.apply(o, {length: 2, 0: "a", 1: i}));
			function args() { return sl.apply(o, arguments); } run(i => args(i, 2)); var acc = [1, 2]; Object.defineProperty(acc, 1, {get() { return "g"; }});
			run(i => sl.apply(o, acc)); var ro = [o, 2]; Object.defineProperty(ro, 1, {value: "w", writable: false}); run(i => sl.apply(o, ro));
			run(i => sl.apply(o, "ab")); run(i => re.apply(o, Array.from({length: 80}, (_, j) => j)).length);`, 32},
		{"Reflect.apply", `run(i => Reflect.apply(sl, o, [i, 2])); run(i => Reflect.apply(st, undefined, [i])); run(i => Reflect.apply(re, o, []));
			run(i => Reflect.apply(th, o, [i])); run(i => Reflect.apply(tr, o, [])); var RA = Reflect.apply; run(i => RA(sl, null, [i, "p"]));`, 18},
		{"Reflect.apply handed off", `run(i => Reflect.apply(sl, o)); run(i => Reflect.apply(sl, o, "ab")); run(i => Reflect.apply(Math.max, null, [1, i]));
			run(i => Reflect.apply(5, o, [])); run(i => Reflect.apply(sl, o, undefined));`, 15},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, prelude+c.src+"; out")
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
				t.Fatalf("native %q\nbytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d call handoffs, want at most %d", n, c.handoffs)
			}
			if testing.Verbose() {
				t.Logf("%d call handoffs", n)
			}
		})
	}
}
