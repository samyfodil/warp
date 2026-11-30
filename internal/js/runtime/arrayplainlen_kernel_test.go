//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestArrayPlainLenKernel: a trailing spread and an apply over holey-format arrays (any element not a
// plain number) read the length in machine code (handArrayPlainLen's slot scan) and give what the
// bytecode tier gives, and node: objects, strings, undefined, a hole, an accessor element and an
// element read through the prototype. The `want` is what node v26.0.0 prints; no ARRAYPLAINLEN hands
// off.
func TestArrayPlainLenKernel(t *testing.T) {
	src := `var out = ""; function g(a, b, c) { return arguments.length + ":" + typeof a + typeof b + typeof c; }
		function f(i) { const o = {i}; let s = "";
			s += g(...[o]) + g(...["x", o]) + g(...[undefined, null, o]) + g.apply(null, [o, "y"]) + g(...[]);
			const holes = [o, , o]; s += g(...holes) + g.apply(null, holes);
			const acc = [1, 2]; Object.defineProperty(acc, 1, {get() { return "got"; }}); s += g(...acc) + g.apply(null, acc);
			Array.prototype[1] = "proto"; const h = [o, , o]; s += g(...h); delete Array.prototype[1];
			const big = []; for (let k = 0; k < 40; k++) big.push(k & 1 ? o : "s"); s += g(...big) + g.apply(null, big);
			return s; }
		for (var i = 0; i < 300; i++) out = f(i);`
	want := "1:objectundefinedundefined2:stringobjectundefined3:undefinedobjectobject2:objectstringundefined0:undefinedundefinedundefined" +
		"3:objectundefinedobject3:objectundefinedobject2:numberstringundefined2:numberstringundefined3:objectstringobject" +
		"40:stringobjectstring40:stringobjectstring"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode %q", got, want)
	}
	n := 0
	ZZBaselineStepHook = func(op bytecode.Op) {
		if op == bytecode.OpArrayPlainLen {
			n++
		}
	}
	got := runToOut(t, src, true)
	ZZBaselineStepHook = nil
	if got != want {
		t.Fatalf("native %q\nnode %q", got, want)
	}
	if n != 0 {
		t.Fatalf("%d ARRAYPLAINLENs handed off, want 0", n)
	}
}
