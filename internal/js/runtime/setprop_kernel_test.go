//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// TestSetPropWalk: property writes give what the bytecode tier gives, and the kernel finishes them:
// own data properties wherever they are stored, a function's, and a new property appended to a plain
// object whose chain does not intercept it, in its direct block or an extension cell up to the hash
// index's threshold. A setter, a read-only inherited property, a proxy, a full
// direct block, a non-extensible object and a watched key hand off.
func TestSetPropWalk(t *testing.T) {
	for _, c := range []struct {
		name, src string
		handoffs  int
	}{
		{"own direct", `function f(o, v) { o.b = v; } var o = {a: 1, b: 2}, r = 0; for (var i = 0; i < 50; i++) { f(o, i); r += o.b; } r`, 0},
		{"own extension cell", `function mk() { var o = {}; for (var i = 0; i < 14; i++) o["p" + i] = i; return o; }
			function f(o, v) { o.p12 = v; } var o = mk(), r = 0; for (var i = 0; i < 50; i++) { f(o, {i: i}); r += o.p12.i; } r`, 0},
		{"own hash index", `function mk() { var o = {}; for (var i = 0; i < 40; i++) o["p" + i] = i; return o; }
			function f(o, v) { o.p37 = v; } var o = mk(), r = 0; for (var i = 0; i < 50; i++) { f(o, i); r += o.p37; } r`, 0},
		{"function", `function g() {} g.count = 0; function f(h) { h.count = h.count + 1; } for (var i = 0; i < 50; i++) f(g); g.count`, 1}, // the first count, an append to a function
		{"class static", `class K { static n = 0; } function f(k, v) { k.n = v; } var r = 0; for (var i = 0; i < 50; i++) { f(K, i); r += K.n; } r`, 0},
		{"constructor appends", `class P { constructor(x, y) { this.x = x; this.y = y; this.s = "p" + x; } } var r = 0;
			for (var i = 0; i < 50; i++) { var p = new P(i, i * 2); r += p.x + p.y + p.s.length; } r + Object.keys(new P(1, 2)).join()`, 0},
		{"function appends", `function P(x) { this.x = x; this.z = {x: x}; } var r = 0; for (var i = 0; i < 50; i++) { var p = new P(i); r += p.z.x; } r`, 0},
		{"literal then append", `function f(i) { var o = {a: i}; o.b = i + 1; o.c = [i]; return o; } var r = 0; for (var i = 0; i < 50; i++) { var o = f(i); r += o.a + o.b + o.c[0]; } r`, 0},
		{"setter on proto", `var n = 0; var proto = {set v(x) { n += x; }}; function f(o, x) { o.v = x; } for (var i = 0; i < 50; i++) f(Object.create(proto), i); n`, 50},
		{"read-only on proto", `var proto = {}; Object.defineProperty(proto, "v", {value: 7, writable: false}); function f(o, x) { o.v = x; return o.v; }
			var r = 0; for (var i = 0; i < 50; i++) r += f(Object.create(proto), i); r`, 50},
		{"read-only strict", `"use strict"; var proto = Object.freeze({v: 1}); function f(o, x) { try { o.v = x; return 0; } catch (e) { return 1; } }
			var r = 0; for (var i = 0; i < 50; i++) r += f(Object.create(proto), i); r`, 50},
		{"proxy on proto", `var log = 0; var p = new Proxy({}, {set(t, k, v) { log++; t[k] = v; return true; }}); function f(o, x) { o.w = x; } for (var i = 0; i < 50; i++) f(Object.create(p), i); log`, 50},
		{"full direct block", `function f(o) { o.q9 = 1; } var r = 0; for (var i = 0; i < 50; i++) { var o = {a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8}; f(o); r += o.q9; } r`, 50},
		{"non-extensible", `function f(o, x) { o.w = x; return o.w; } var r = 0; for (var i = 0; i < 50; i++) r += f(Object.preventExtensions({}), i) === undefined ? 1 : 0; r`, 50},
		{"length key", `function f(o, x) { o.length = x; } var r = 0; for (var i = 0; i < 50; i++) { var o = {}; f(o, i); r += o.length; } r`, 50},
		{"appends into extension cells", `function S(i) { this.a = i; this.b = i; this.c = i; this.d = i; this.e = i; this.f = i; this.g = i; this.h = i;
				this.i = i; this.j = i; this.k = i; this.l = i; this.m = i; this.n = i; this.o = i; this.p = i; this.q = i; this.r = i; }
			var r = 0; for (var i = 0; i < 30; i++) { var s = new S(i); r += s.a + s.r + s.q + Object.keys(s).length; } r`, 0},
		{"appends up to the hash index", `function T(i) { this.a = i; this.b = i; this.c = i; this.d = i; this.e = i; this.f = i; this.g = i; this.h = i;
				this.i = i; this.j = i; this.k = i; this.l = i; this.m = i; this.n = i; this.o = i; this.p = i; this.q = i; this.r = i;
				this.s = i; this.t = i; this.u = i; this.v = i; this.w = i; this.x = i; this.y = i; this.z = i; this.A = i; this.B = i;
				this.C = i; this.D = i; this.E = i; this.F = i; this.G = i; this.H = i; this.I = i; this.J = i; }
			var r = 0; for (var i = 0; i < 10; i++) { var t = new T(i); r += t.a + t.J + t.F + Object.keys(t).join("").length; } r`, 50}, // the five appends past hkAppendMax
		{"array length shrinks", `function f(a, n) { a.length = n; } var r = "";
			for (var i = 0; i < 20; i++) { var a = [1, 2, 3, 4, i], d = [1.5, 2.5, i + 0.5]; f(a, 2); f(d, 1); r += a.join() + d.join() + a.length;
				f(a, 0); a.push(i); r += a.join() + "|"; } r`, 0},
		{"array of anything length shrinks", `function f(a, n) { a.length = n; } var r = "";
			for (var i = 0; i < 20; i++) { var a = [{}, "s", i, null, [i]]; f(a, 3); r += a.length + typeof a[3] + (3 in a); f(a, 3);
				f(a, 0); a.push(i, "x"); a[3] = 1; r += a.join() + a.length + (2 in a) + "|"; } r`, 0},
		{"array with named properties", `function f(a, n) { a.length = n; } var r = "";
			for (var i = 0; i < 20; i++) { var a = Object.assign([1, "x", {}], {k: i}); f(a, 1); var m = /(a)(b)?/.exec("xab" + i); f(m, 1);
				r += a.length + a.k + "," + m.length + m.index + m.input + m[1] + "|"; } r`, 0},
		{"array element descriptor", `function f(a, n) { a.length = n; } var r = "";
			for (var i = 0; i < 20; i++) { var a = [1, "x", 3, 4]; Object.defineProperty(a, 1, {value: "y", configurable: false}); f(a, 0);
				var b = [1, "x", 3]; Object.defineProperty(b, 2, {value: i, writable: false}); f(b, 1); r += a.length + a.join() + b.length; } r`, 40},
		{"array index-named property", `function f(a, n) { a.length = n; } var r = "";
			for (var i = 0; i < 20; i++) { var a = [1, "x"], b = [1, "x", {}];
				Object.defineProperty(a, "9", {get() { return i; }, configurable: true}); b[4294967294] = i; f(a, 1); f(b, 2);
				r += a.length + "," + (9 in a) + b.length + "," + (4294967294 in b) + "|"; } r`, 40},
		{"object length", `function f(o, n) { o.length = n; } var o = {length: 3}, r = 0; for (var i = 0; i < 20; i++) { f(o, i); r += o.length; } r`, 0},
		{"array length hands off", `"use strict"; function f(a, n) { try { a.length = n; return a.length; } catch (e) { return e.name; } }
			var r = []; for (var i = 0; i < 2; i++) { var h = [1, , 3], fr = Object.freeze([1, 2]), named = [1, 2, 3]; named.x = 1;
				r.push(f(h, 1), f(fr, 0), f(named, 1), f([1, 2], 5), f([1, 2], 1.5), f([1, 2, 3], "1")); } r.join()`, 14}, // and named.x, an array's named append
		{"inherited writable shadowed", `var proto = {v: 1}; function f(o, x) { o.v = x; } var r = 0; for (var i = 0; i < 50; i++) { var o = Object.create(proto); f(o, i); r += o.v + proto.v; } r`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			n := 0
			ZZBaselineStepHook = func(op bytecode.Op) {
				if op == bytecode.OpSetProp {
					n++
				}
			}
			got := runGetPropProgram(t, p, true)
			ZZBaselineStepHook = nil
			if got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if n > c.handoffs {
				t.Fatalf("%d SETPROP handoffs, want at most %d", n, c.handoffs)
			}
		})
	}
}

// TestSetPropLazyTailLink: a lazy function on a receiver's chain hands off its tail keys, whose
// entries it has not made yet: its own read-only caller and arguments are found once
// Function.prototype's accessors no longer hide them.
func TestSetPropLazyTailLink(t *testing.T) {
	p := compileProgram(t, `delete Function.prototype.caller; delete Function.prototype.arguments; var r = [];
		function set(o, k, x) { try { o[k] = x; return ""; } catch (e) { return e.name; } }
		function f(o, x) { return set(o, "caller", x) + set(o, "arguments", x) + set(o, "prototype", x); }
		for (var i = 0; i < 40; i++) { var o = Object.create(function F() {}); r.push(f(o, i) + Object.keys(o).join("")); } r.join()`)
	want := runGetPropProgram(t, p, false)
	if got := runGetPropProgram(t, p, true); got != want {
		t.Fatalf("native %q, bytecode %q", got, want)
	}
}
