package runtime

import "testing"

// TestKeptUpvals runs closures whose upvalue reads and writes go through the array OpLoadUpvals keeps
// in a register (three or more sites, or one in a loop) on both tiers: plain and ref values written,
// a captured let read in its dead zone, nested and transitive captures, a generator and an arrow.
func TestKeptUpvals(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"reads", `(function(){ var a = 1, b = 2, c = 3; function f(x) { return a + b * c + x } return String(f(4) + f(5)) })()`, "23"},
		{"loop writes", `(function(){ var n = 0, s = ""; function f(k) { for (var i = 0; i < k; i++) { n += i; s += i } return n } f(4); return f(3) + "|" + s })()`, "9|0123012"},
		{"ref writes", `(function(){ var o = null, p = 0; function f() { o = {v: p}; p = o; p = o.v; o = [o, p]; return o.length } return f() + ":" + typeof o[0] })()`, "2:object"},
		{"dead zone", `(function(){ function g() { return x + x + x } var r; try { g() } catch (e) { r = e.name } let x = 2; return r + g() })()`, "ReferenceError6"},
		{"dead zone write", `(function(){ function g() { x = 1; x = 2; return x + x } var r; try { g() } catch (e) { r = e.name } let x = 0; return r + g() })()`, "ReferenceError4"},
		{"transitive", `(function(){ var a = 1, b = 10; function outer() { return function inner() { a++; b--; return a + b + a } } var f = outer(); f(); return String(f()) })()`, "14"},
		{"generator", `(function(){ var a = 1, b = 2, c = 3; function* g() { yield a; yield b; yield c; a = 7; yield a } return [...g()].join() })()`, "1,2,3,7"},
		{"arrow", `(function(){ var k = 3, m = [1, 2, 3]; return m.map(v => v * k + k - k).join() })()`, "3,6,9"},
		{"sure single reads", `(function(a){ var b = 2; function h() { return 3 } function g() { return a + b + h() } return String(g()) })(1)`, "6"},
		{"sure single write", `(function(){ var b = 2; function g(v) { b = v } g(5); g(7); return String(b) })()`, "7"},
		{"derived this in its dead zone", `(function(){ class A {} class B extends A { constructor() { var f = () => this; var r; try { f() } catch (e) { r = e.name } super(); this.r = r } } return new B().r })()`, "ReferenceError"},
		{"own boxes", `(function(p){ var v = 1; let w = 2; function g() { v++; w++; p++ } g(); var r = v + w + p; g(); return String(r + v + w + p) })(5)`, "25"},
		{"own box in its dead zone", `(function(){ var r; function g() { return w } try { r = w } catch (e) { r = e.name } let w = 3; return r + g() })()`, "ReferenceError3"},
		{"many upvalues", `(function(){ var v0=0,v1=1,v2=2,v3=3,v4=4,v5=5,v6=6,v7=7,v8=8,v9=9; function f() { return v0+v1+v2+v3+v4+v5+v6+v7+v8+v9 } return String(f()) })()`, "45"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalStrTier(t, tc.src); got != tc.want {
				t.Errorf("bytecode: %q, want %q", got, tc.want)
			}
			if got := evalStrTier(t, tc.src, WithNative()); got != tc.want {
				t.Errorf("native: %q, want %q", got, tc.want)
			}
		})
	}
}
