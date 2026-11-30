//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestGetIndexKeyed: index reads of an interned name or a symbol take the keyed inline cache (own
// ways, proto arms, the chain arm) and read what node reads when an entry moves, is deleted or turns
// into an accessor, a prototype gains the key, keys collide in the cache, and for the length and tail
// keys, getters, the global object, arrays, null-prototype objects, proxies and keys not interned.
func TestGetIndexKeyed(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		handoffs        int
	}{
		{"own hit", `function f(o, k) { return o[k]; } var o = {a: 1, b: 2, c: 3}, r = 0; for (var i = 0; i < 60; i++) r += f(o, "c"); r`, `180`, 0},
		{"two layouts", `function f(o, k) { return o[k]; } var p = {c: 1}, q = {a: 0, b: 0, c: 2}, r = 0; for (var i = 0; i < 60; i++) r += f(i % 2 ? p : q, "c"); r`, `90`, 0},
		{"three layouts", `function f(o, k) { return o[k]; } var os = [{c: 1}, {a: 0, c: 2}, {a: 0, b: 0, c: 3}], r = 0; for (var i = 0; i < 90; i++) r += f(os[i % 3], "c"); r`, `180`, 0},
		{"entry moved", `function f(o, k) { return o[k]; } var o = {a: 1, b: 2, c: 3}, r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete o.a; r += f(o, "c"); } r`, `180`, 0},
		{"entry deleted", `function f(o, k) { return o[k]; } var o = {a: 1, b: 2, c: 3}, r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete o.c; var x = f(o, "c"); r += x === undefined ? 100 : x; } r`, `3090`, 0},
		{"turned accessor", `function f(o, k) { return o[k]; } var o = {a: 1, b: 2, c: 3}, r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.defineProperty(o, "c", {get() { return 7; }}); r += f(o, "c"); } r`, `300`, -1},
		{"prototype method", `class C { m() { return 2; } } function f(o, k) { return o[k]; } var c = new C(), r = 0; c.x = 1; for (var i = 0; i < 60; i++) r += f(c, "m").call(c); r`, `120`, 0},
		{"chain method", `class A { m() { return 3; } } class B extends A {} class D extends B {} function f(o, k) { return o[k]; } var d = new D(), r = 0; for (var i = 0; i < 60; i++) r += f(d, "m").call(d); r`, `180`, 0},
		{"absent then on the prototype", `function f(o, k) { return o[k]; } var o = {a: 1}, r = 0; for (var i = 0; i < 60; i++) { if (i == 30) Object.prototype.zq = 5; var x = f(o, "zq"); r += x === undefined ? 1 : x; } delete Object.prototype.zq; r`, `180`, 0},
		{"absent then own", `function f(o, k) { return o[k]; } var o = {a: 1}, r = 0; for (var i = 0; i < 60; i++) { if (i == 30) o.zq = 7; var x = f(o, "zq"); r += x === undefined ? 1 : x; } r`, `240`, 0},
		{"prototype gains it", `class A { m() { return 1; } } class B extends A {} function f(o, k) { return o[k]; } var b = new B(), r = 0; for (var i = 0; i < 60; i++) { if (i == 30) B.prototype.m = function () { return 10; }; r += f(b, "m").call(b); } r`, `330`, 0},
		{"symbol keys", `var s = Symbol("s"), t = Symbol("t"); class C { [t]() { return 4; } } function f(o, k) { return o[k]; } var c = new C(), r = 0; c[s] = 2; for (var i = 0; i < 60; i++) r += f(c, s) + f(c, t).call(c); r`, `360`, 0},
		{"colliding keys", `var big = {}; for (var k = 0; k < 1500; k++) big["key" + k] = k; var ks = Object.keys(big); function f(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 4; i++) for (var j = 0; j < ks.length; j++) r += f(big, ks[j]); r`, `4497000`, -1},
		{"colliding keys small objects", `var objs = [], names = []; for (var k = 0; k < 1500; k++) { var o = {}; o["n" + k] = k; o.z = 1; objs.push(o); names.push(Object.keys(o)[0]); } function f(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 3; i++) for (var j = 0; j < objs.length; j++) r += f(objs[j], names[j]) + f(objs[j], "z") + (f(objs[j], names[(j + 1) % objs.length]) === undefined ? 1 : 0); r`, `3381750`, 0},
		{"colliding absent and present", `var o = {a: 1}, names = []; for (var k = 0; k < 1500; k++) names.push(Object.keys({["m" + k]: 0})[0]); function f(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 2; i++) for (var j = 0; j < names.length; j++) { if (f(o, names[j]) === undefined) r++; if (typeof f(o, "toString") === "function") r += 2; if (typeof f(o, "valueOf") === "function") r += 4; } r`, `21000`, 0},
		{"colliding absent and three prototypes", `var P1 = {m: 1}, P2 = {m: 2}, P3 = {m: 4}, o1 = Object.create(P1), o2 = Object.create(P2), o3 = Object.create(P3), names = []; for (var k = 0; k < 1500; k++) names.push(Object.keys({["q" + k]: 0})[0]); function f(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 2; i++) for (var j = 0; j < names.length; j++) { var x = f(o3, names[j]); r += (x === undefined ? 8 : 0) + f(o1, "m") + f(o2, "m") + f(o3, "m"); } r`, `45000`, 0},
		{"length keys", `function f(o, k) { return o[k]; } var a = [1, 2, 3], o = {length: 9}, r = 0; for (var i = 0; i < 60; i++) r += f(a, "length") + f(o, "length"); r`, `720`, 0},
		{"tail keys", `function g() {} function f(o, k) { return o[k]; } var r = ""; for (var i = 0; i < 60; i++) { r = typeof f(g, "prototype") + typeof f(g, "name") + f(g, "length"); } r`, `objectstring0`, -1},
		{"getter on the prototype", `class C { get v() { return this.x * 2; } } function f(o, k) { return o[k]; } var c = new C(), r = 0; c.x = 3; for (var i = 0; i < 60; i++) r += f(c, "v"); r`, `360`, -1},
		{"global object", `var gv = 5; function f(o, k) { return o[k]; } var r = 0; for (var i = 0; i < 60; i++) r += f(globalThis, "gv"); r`, `300`, -1},
		{"array named key", `function f(o, k) { return o[k]; } var a = [1, 2]; a.foo = 6; var r = 0; for (var i = 0; i < 60; i++) r += f(a, "foo") + (f(a, "bar") === undefined ? 1 : 0); r`, `420`, 0},
		{"null prototype", `function f(o, k) { return o[k]; } var o = Object.create(null); o.a = 4; var r = 0; for (var i = 0; i < 60; i++) r += f(o, "a") + (f(o, "toString") === undefined ? 1 : 0); r`, `300`, 0},
		{"proxy", `function f(o, k) { return o[k]; } var p = new Proxy({a: 1}, {get(t, k) { return k === "a" ? 8 : 0; }}), r = 0; for (var i = 0; i < 60; i++) r += f(p, "a"); r`, `480`, -1},
		{"concatenated key", `function f(o, k) { return o[k]; } var o = {onClick: 2}, r = 0; for (var i = 0; i < 60; i++) r += f(o, "on" + "Click".slice(0)) + f(o, "on" + i) === undefined ? 0 : 1; r`, `60`, -1},
		{"receiver alternates key", `function f(o, k) { return o[k]; } var o = {a: 1, b: 2, c: 3, d: 4}, ks = ["a", "b", "c", "d"], r = 0; for (var i = 0; i < 80; i++) r += f(o, ks[i % 4]); r`, `200`, 0},
		{"own entry past the direct block", `function f(o, k) { return o[k]; } var o = {}; for (var k = 0; k < 14; k++) o["p" + k] = k; var r = 0; for (var i = 0; i < 60; i++) { if (i == 30) delete o.p2; r += f(o, "p12"); } r`, `720`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			if got := runGetPropProgram(t, p, false); got != c.want {
				t.Fatalf("bytecode %q, want %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpGetIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q, want %q", got, c.want)
			}
			if c.handoffs >= 0 && n > c.handoffs {
				t.Fatalf("%d GETINDEX handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
