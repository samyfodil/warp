//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestIterStepKernel: array patterns the indexed fast path leaves to the iterator protocol (defaults,
// nesting, rest, elisions, an assignment pattern) step array iterators and close them in machine code
// (handIterStep, handIterClose) and give what the bytecode tier gives, and node: values of every kind,
// running out, closing an unfinished iterator. A hole, a typed array, a generator, a string, a Map, an
// iterator stepped by hand before and a `return` defined on %ArrayIteratorPrototype% hand off. The
// `want` is what node v26.0.0 prints; steps bounds the ITERSTEPs and ITERCLOSEs a case hands off (-1:
// unbounded).
func TestIterStepKernel(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		steps           int
	}{
		{"arrays", `var out = ""; function f(i) { let r = ""; const arr = [i, "s", {k: 1}], dbl = [1.5, 2.5, 3.5];
				const [a = 1, b] = arr; r += a + b;
				const [x, [y, z = "z"]] = [1, [2]]; r += x + y + z;
				let [p, , q = p] = dbl; r += p + q;
				const [m = 0, ...rest] = arr; r += m + rest.length;
				const [e1, e2 = "x", e3 = "y"] = [i]; r += e1 + e2 + e3;
				const [o1 = 9] = [i, 2, 3]; r += o1;
				const o = {}; [o.u = 1, o.v] = dbl; r += o.u + o.v;
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);`,
			"299s3z5301299xy2994", 0},
		{"handed off", `var out = "", log = ""; function* gen() { yield 1; yield 2; }
			function f(i) { let r = "";
				const [h1 = "d", h2] = [, 5]; r += h1 + h2;
				const [t0 = 0, t1] = new Uint8Array([7, 8]); r += t0 + t1;
				const [g1 = 0, g2] = gen(); r += g1 + g2;
				const [s1 = "", s2] = "ab"; r += s1 + s2;
				const [k1 = 0, [k2, v2] = []] = new Map([[3, 4]]); r += k1 + k2 + v2;
				const it = [5, 6][Symbol.iterator](); it.next(); const [n1 = 0, n2 = "n"] = it; r += n1 + n2;
				if (i === 250) { const AIP = Object.getPrototypeOf([][Symbol.iterator]()); AIP.return = function () { log += "R"; return {}; }; }
				const [c1 = 0] = [i, 1]; r += c1;
				return r; }
			for (var i = 0; i < 300; i++) out = f(i);
			out += log.length;`,
			"d5153ab3,4undefinedundefined6n299148", -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := runToOut(t, c.src, false); got != c.want {
				t.Fatalf("bytecode %q\nnode %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpIterStep || op == bytecode.OpIterClose {
					n++
				}
			}
			got := runToOut(t, c.src, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q\nnode %q", got, c.want)
			}
			if c.steps >= 0 && n > c.steps {
				t.Fatalf("%d ITERSTEPs and ITERCLOSEs handed off, want at most %d", n, c.steps)
			}
		})
	}
}
