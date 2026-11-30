//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSetIndexKeyed: index writes of an interned name or a symbol take the keyed inline cache (the
// own way, the chain arm of an append) and write what node writes for an entry past the direct block,
// a setter or a read-only property on the prototype, keys colliding in the cache, the keys the bytecode
// tier watches, frozen objects, arrays, functions and keys not interned.
func TestSetIndexKeyed(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		handoffs        int
	}{
		{"own write", `function f(o, k, v) { o[k] = v; } var o = {a: 1, b: 2, c: 3}, r = 0; for (var i = 0; i < 60; i++) { f(o, "c", i); r += o.c; } r + JSON.stringify(o)`, `1770{"a":1,"b":2,"c":59}`, 0},
		{"two layouts", `function f(o, k, v) { o[k] = v; } var p = {c: 1}, q = {a: 0, b: 0, c: 2}, r = 0; for (var i = 0; i < 60; i++) { f(i % 2 ? p : q, "c", i); r += p.c + q.c; } r`, `3482`, 0},
		{"past the direct block", `function f(o, k, v) { o[k] = v; } var o = {}; for (var k = 0; k < 14; k++) o["p" + k] = k; var r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete o.p2; f(o, "p12", i); r += o.p12; } r`, `1770`, -1},
		{"appends", `function f(k, v) { var o = {}; o[k] = v; return o; } var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(f(i % 2 ? "a" : "b", i)) + JSON.stringify(f("c", 1)); r`, `{"a":59}{"c":1}`, 0},
		{"copying props", `function copy(src) { var p = {}; for (var k in src) p[k] = src[k]; return p; } var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(copy({x: i, y: 2, z: 3})); r`, `{"x":59,"y":2,"z":3}`, 0},
		{"setter added to the prototype", `var hits = 0; function f(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(Object.prototype, "zq", {set(v) { hits++; }, configurable: true}); var o = {}; f(o, "zq", i); r += o.hasOwnProperty("zq") ? 1 : 0; } delete Object.prototype.zq; r * 1000 + hits`, `30030`, -1},
		{"read-only on the prototype", `var P = {}; Object.defineProperty(P, "ro", {value: 1, writable: false}); function f(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 60; i++) { var o = Object.create(P); f(o, "ro", 5); r += o.ro + (o.hasOwnProperty("ro") ? 10 : 0); } r`, `60`, -1},
		{"colliding keys and a prototype setter", `var P = {set m(v) { this.mm = v * 2; }}, names = []; for (var k = 0; k < 1500; k++) names.push(Object.keys({["s" + k]: 0})[0]); function f(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 2; i++) for (var j = 0; j < names.length; j++) { var o = Object.create(P); f(o, names[j], 1); f(o, "m", 3); r += o.mm + (o.hasOwnProperty("m") ? 100 : 0) + o[names[j]]; } r`, `21000`, -1},
		{"colliding keys and three prototypes", `var P1 = {set m(v) { this.mm = 1; }}, P2 = {set m(v) { this.mm = 2; }}, P3 = {set m(v) { this.mm = 4; }}, names = []; for (var k = 0; k < 1500; k++) names.push(Object.keys({["t" + k]: 0})[0]); function f(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 2; i++) for (var j = 0; j < names.length; j++) { var a = Object.create(P1), b = Object.create(P2), c = Object.create(P3); f(c, names[j], 1); f(a, "m", 0); f(b, "m", 0); f(c, "m", 0); r += a.mm + b.mm + c.mm + (c.hasOwnProperty("m") ? 100 : 0); } r`, `21000`, -1},
		{"length and return keys", `function f(o, k, v) { o[k] = v; } var r = ""; for (var i = 0; i < 60; i++) { var o = {}; f(o, "length", i); f(o, "return", 2); f(o, "retval", 3); r = JSON.stringify(o); } r`, `{"length":59,"return":2,"retval":3}`, -1},
		{"frozen", `function f(o, k, v) { o[k] = v; } var o = Object.freeze({a: 1}), r = 0; for (var i = 0; i < 60; i++) { f(o, "a", 9); f(o, "b", 9); r += o.a + (o.b === undefined ? 1 : 0); } r`, `120`, -1},
		{"symbol keys", `var s = Symbol("s"); function f(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 60; i++) { var o = {a: 1}; f(o, s, i); f(o, s, i + 1); r += o[s]; } r`, `1830`, 0},
		{"array named key", `function f(o, k, v) { o[k] = v; } var a = [1, 2], r = 0; for (var i = 0; i < 60; i++) { f(a, "foo", i); r += a.foo + a.length; } r`, `1890`, -1},
		{"function receiver", `function g() {} function f(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 60; i++) { f(g, "prototype", {x: i}); f(g, "tag", 1); r += g.prototype.x + g.tag; } r`, `1830`, -1},
		{"fresh keys", `function f(o, k, v) { o[k] = v; } var r = 0; for (var i = 0; i < 60; i++) { var o = {}; f(o, "k" + i, i); r += o["k" + i]; } r`, `1770`, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			if got := runGetPropProgram(t, p, false); got != c.want {
				t.Fatalf("bytecode %q, want %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpSetIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q, want %q", got, c.want)
			}
			if c.handoffs >= 0 && n > c.handoffs {
				t.Fatalf("%d SETINDEX handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
