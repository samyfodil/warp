//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"
)

// TestHasOwnSymbolKernel: hasOwnProperty and Object.hasOwn of a Symbol key, called directly and
// through uncurryThis, answer in machine code (handOwnKey) as node does: an own symbol, an
// inherited one, a deleted one, on a function, a typed array and an array. The want is what node
// v26.0.0 prints.
func TestHasOwnSymbolKernel(t *testing.T) {
	src := `var out = ""; const s = Symbol("s"), t = Symbol.for("t"), u = Symbol("u");
const hasOwn = Function.prototype.call.bind(Object.prototype.hasOwnProperty);
const base = {[u]: 1}; const o = {__proto__: base, [s]: 0, x: 1}; function F() {} F[t] = 2;
const d = {[s]: 1}; delete d[s]; let n = 0;
for (let i = 0; i < 3000; i++) { n += hasOwn(o, s) + o.hasOwnProperty(s) * 2 + hasOwn(o, u) * 4 + Object.hasOwn(F, t) * 8 + hasOwn(d, s) * 16 + F.hasOwnProperty(u) * 32 + hasOwn(o, "x") * 64; }
const ta = new Uint8Array(2); ta[s] = 1; const arr = [1]; arr[t] = 3;
out = [n, hasOwn(ta, s), hasOwn(arr, t), hasOwn(arr, s), hasOwn(Symbol.prototype, Symbol.toPrimitive), hasOwn(Array.prototype, Symbol.iterator), hasOwn(Object(s), "description")].join();`
	const want = "225000,true,true,false,true,true,false"
	if got := runToOut(t, src, false); got != want {
		t.Fatalf("bytecode %q\nnode %q", got, want)
	}
	got, census := runCensused(t, src)
	if got != want {
		t.Fatalf("baseline %q\nnode %q", got, want)
	}
	n := 0
	for k, c := range census {
		if strings.Contains(k, "hasOwn") {
			n += c
		}
	}
	if n > 40 {
		t.Fatalf("%d hasOwnProperty / hasOwn calls handed off, want at most 40: %v", n, census)
	}
}
