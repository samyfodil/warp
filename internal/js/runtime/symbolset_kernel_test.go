//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSymbolKeyedSet: obj[sym] = v writes and appends as a property write does, in machine code; a
// setter or a read-only property up the chain hands off, and the results are the bytecode tier's.
func TestSymbolKeyedSet(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"append then write", `var s = Symbol("s"), u = Symbol("u"); function f(o, v) { o[s] = v; o[u] = v + 1; } var r = 0;
			for (var i = 0; i < 50; i++) { var o = {a: 1}; f(o, i); f(o, i * 2); r += o[s] + o[u]; } r + ":" + Object.getOwnPropertySymbols({}).length`, 0},
		{"class instance", `var kState = Symbol("kState"); class S { constructor() { this[kState] = {n: 0}; } bump() { this[kState] = {n: this[kState].n + 1}; } }
			var o = new S(); for (var i = 0; i < 50; i++) o.bump(); o[kState].n`, 0},
		{"function receiver", `var k = Symbol("k"); function g() {} function f(h, v) { h[k] = v; } g[k] = 0; for (var i = 0; i < 50; i++) f(g, i); g[k]`, 1},
		{"setter up the chain", `var k = Symbol("k"), n = 0; var proto = {}; Object.defineProperty(proto, k, {set(v) { n += v; }}); function f(o, v) { o[k] = v; }
			for (var i = 0; i < 50; i++) f(Object.create(proto), i); n`, 50},
		{"well-known", `function f(o, v) { o[Symbol.toStringTag] = v; } var r = ""; for (var i = 0; i < 50; i++) { var o = {}; f(o, "T" + (i % 3)); r = Object.prototype.toString.call(o); } r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpSetIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d SETINDEX handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
