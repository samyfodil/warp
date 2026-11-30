//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestDefineIndexKeyed: OpDefineIndex of an interned name or a symbol (an object literal's computed key,
// a class field) appends in machine code, and a duplicate, an index, "length", "return", a key not
// interned, a non-extensible receiver and an own accessor define what node defines.
func TestDefineIndexKeyed(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
		handoffs        int
	}{
		{"computed name", `function f(k, v) { return {[k]: v}; } var r = 0; for (var i = 0; i < 60; i++) r += f("a", i).a; r`, `1770`, 0},
		{"symbol key", `var s = Symbol("s"); function f(v) { return {[s]: v, b: 1}; } var r = 0; for (var i = 0; i < 60; i++) { var o = f(i); r += o[s] + o.b; } r`, `1830`, 0},
		{"class fields", `class A { x = 1; y = 2; } var r = 0; for (var i = 0; i < 60; i++) { var a = new A(); r += a.x + a.y; } r`, `180`, 0},
		{"computed class field", `var k = "z"; class A { [k] = 3; w = 4; } var r = 0; for (var i = 0; i < 60; i++) { var a = new A(); r += a.z * a.w; } r + JSON.stringify(Object.keys(new A()))`, `720["z","w"]`, 0},
		{"descriptor", `function f(k) { return {[k]: 1}; } var r = ""; for (var i = 0; i < 60; i++) { var d = Object.getOwnPropertyDescriptor(f("a"), "a"); r = [d.value, d.writable, d.enumerable, d.configurable].join(); } r`, `1,true,true,true`, 0},
		{"duplicate key", `function f(v) { return {a: 1, b: 2, ["a"]: v}; } var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(f(i)); r`, `{"a":59,"b":2}`, -1},
		{"proto key", `function f(v) { return {["__proto__"]: v}; } var r = ""; for (var i = 0; i < 60; i++) { var o = f(i); r = [o.__proto__, Object.getPrototypeOf(o) === Object.prototype, JSON.stringify(Object.keys(o))].join(); } r`, `59,true,["__proto__"]`, 0},
		{"index keys", `function f() { return {x: 2, ["5"]: 1, ["y"]: 3}; } var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(Object.keys(f())); r`, `["5","x","y"]`, -1},
		{"length and return", `function f() { return {["length"]: 3, ["return"]: 4, ["retval"]: 5}; } var r = 0; for (var i = 0; i < 60; i++) { var o = f(); r += o.length * 100 + o.return * 10 + o.retval; } r`, `20700`, -1},
		{"fresh keys", `function f(i) { return {["k" + i]: i}; } var r = 0; for (var i = 0; i < 60; i++) r += f(i)["k" + i]; r`, `1770`, -1},
		{"many keys", `var ks = ["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n"]; function f(v) { return {[ks[0]]: v, [ks[1]]: 1, [ks[2]]: 2, [ks[3]]: 3, [ks[4]]: 4, [ks[5]]: 5, [ks[6]]: 6, [ks[7]]: 7, [ks[8]]: 8, [ks[9]]: 9, [ks[10]]: 10, [ks[11]]: 11, [ks[12]]: 12, [ks[13]]: 13}; } var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(f(i)); r`, `{"a":59,"b":1,"c":2,"d":3,"e":4,"f":5,"g":6,"h":7,"i":8,"j":9,"k":10,"l":11,"m":12,"n":13}`, 0},
		{"not extensible", `class B { constructor() { Object.preventExtensions(this); } } class D extends B { x = 1; } var r = ""; for (var i = 0; i < 60; i++) { try { new D(); r = "none"; } catch (e) { r = e.constructor.name; } } r`, `TypeError`, -1},
		{"over an accessor", `class B { constructor() { Object.defineProperty(this, "x", {get() { return 1; }, configurable: true}); } } class D extends B { x = 2; } var r = 0; for (var i = 0; i < 60; i++) { var d = new D(); r += d.x + (Object.getOwnPropertyDescriptor(d, "x").writable ? 10 : 0); } r`, `720`, -1},
		{"prototype setter", `var hits = 0; Object.defineProperty(Object.prototype, "zq", {set(v) { hits++; }, configurable: true}); function f(v) { return {["zq"]: v}; } var r = 0; for (var i = 0; i < 60; i++) r += f(i).zq; delete Object.prototype.zq; r * 1000 + hits`, `1770000`, 0},
		{"split keys", `var ks = "abcdefghijklmn".split(""); function f(v) { return {[ks[0]]: v, [ks[1]]: 1, [ks[2]]: 2, [ks[3]]: 3, [ks[4]]: 4, [ks[5]]: 5, [ks[6]]: 6, [ks[7]]: 7, [ks[8]]: 8, [ks[9]]: 9, [ks[10]]: 10, [ks[11]]: 11, [ks[12]]: 12, [ks[13]]: 13}; } var r = ""; for (var i = 0; i < 60; i++) r = JSON.stringify(f(i)); r`, `{"a":59,"b":1,"c":2,"d":3,"e":4,"f":5,"g":6,"h":7,"i":8,"j":9,"k":10,"l":11,"m":12,"n":13}`, -1},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			if got := runGetPropProgram(t, p, false); got != c.want {
				t.Fatalf("bytecode %q, want %q", got, c.want)
			}
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpDefineIndex {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != c.want {
				t.Fatalf("native %q, want %q", got, c.want)
			}
			if c.handoffs >= 0 && n > c.handoffs {
				t.Fatalf("%d DEFINEINDEX handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}
