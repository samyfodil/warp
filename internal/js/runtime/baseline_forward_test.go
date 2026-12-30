//go:build arm64 || amd64

package runtime

import (
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestBaselineForwardsResults: baseline code that hands an instruction's result to the next in the
// forward registers (baseline.Linker forwardTo) gives node's answers, with and without GC stress: a
// read at a branch's target, which other code reaches, chains of moves and property reads, a getter's
// landing, handoffs and throws coming back to a forwarded result's reload, upvalues and boxes (one in
// its TDZ), globals, constants, returns, the function object, slots past an LDP's reach, accessors and
// deleted properties, Booleans tested and negated (compares, typeof tests, !, kernels' answers), and
// arithmetic, compares, strict equality and bitwise operators of forwarded Numbers, strings, BigInts
// and objects, and call results: of JavaScript, generator, eval-using and builtin callees, and
// throws.
func TestBaselineForwardsResults(t *testing.T) {
	var locals []string
	for i := range 40 {
		locals = append(locals, fmt.Sprintf("a%d = {v: %d}", i, i))
	}
	farLocals := strings.Join(locals, ", ")
	rows := []struct{ name, src, want string }{
		{"targets", `function f(o, x) { var p = o.a; if (x) p = o; return p.b } var g = [f][0], s = 0; for (var i = 0; i < 10; i++) s += g({a: {b: 1}, b: 2}, i & 1); s`, "15"},
		{"conditions", `function f(x, y) { var r = 0; if (x === y) r += 1; if (x !== y) r += 2; if (!x) r += 4; if (x < y) r += 8; if (x >= y) r += 16; var t = x; if (t) r += 32; if (!t) r += 64; return r } var g = [f][0], out = []; for (var v of [[1, 1], [0, 2], ['a', 'b'], ['b', 'a'], [null, undefined], [{}, {}], [NaN, NaN], ['', 0], [2n, 3n], [-0, 0]]) out.push(g(v[0], v[1])); out.join()`, "49,78,42,50,70,50,70,86,42,85"},
		{"typeofs", `function f(x) { var r = ''; if (typeof x === 'string') r += 's'; if (typeof x !== 'number') r += 'n'; if (x == null) r += 'u'; var q = x; if (typeof q === 'object') r += 'o'; return r } var g = [f][0]; [g('a'), g(1), g(null), g(undefined), g({}), g(f)].join()`, "sn,,nuo,nu,no,n"},
		{"nots", `function f(x) { var a = !x; var b = !a; var c = x; var d = !c; return [a, b, d, !!x].join('') } var g = [f][0]; [g(0), g(1), g('s'), g(''), g(null), g({}), g(NaN), g(1n), g(0n), g(Symbol())].join()`, "truefalsetruefalse,falsetruefalsetrue,falsetruefalsetrue,truefalsetruefalse,truefalsetruefalse,falsetruefalsetrue,truefalsetruefalse,falsetruefalsetrue,truefalsetruefalse,falsetruefalsetrue"},
		{"loops", `function f(a) { var s = 0; for (var i = 0; i < a.length; i++) { var v = a[i]; if (v === 2) continue; if (!v) s += 100; else s += v } return s } [f][0]([1, 2, 3, 0, '', 4, null])`, "308"},
		{"numbers", `function f(o, a) { var s = 0; for (var i = 0; i < a.length; i++) { var v = a[i]; var w = o.k; s += v * w; s -= o.k; var y = o.v; s += y * y; s += (o.v | 0) + (~o.v) + (o.v << 2) + (o.v >>> 1); if (o.v > i) s += 1; if (i >= o.v) s += 2; o.n++; var z = o.n; z--; s += z } return s + ':' + o.n } var g = [f][0], r = []; for (var o of [{k: 2, v: 3, n: 0}, {k: 'x', v: 2.5, n: 1}, {k: 1n, v: -7, n: 'a'}]) { try { r.push(g(o, [1, 2, 3])) } catch (e) { r.push(e.name) } } r.join()`, "75:3,NaN:4,TypeError"},
		{"strcmp", `function f(a, b) { var x = a.s; var r = 0; if (x < b) r += 1; if (b > x) r += 2; var y = x + b; return r + y } var g = [f][0]; [g({s: 'a'}, 'b'), g({s: 2}, '10'), g({s: undefined}, 1)].join()`, "3ab,3210,NaN"},
		{"stricteq", `function f(o, q) { var r = ''; if (q === o.a) r += 'a'; if (q !== o.a) r += 'b'; var e = o.a === q; var n = o.a !== q; var p = o.a; if (p === p) r += 'c'; var x = o.a; var y = x === x; return r + e + n + y } var g = [f][0], k = {}, out = []; for (var v of [[{a: 1}, 1], [{a: NaN}, NaN], [{a: -0}, 0], [{a: 'xy'}, 'x' + 'y'], [{a: k}, k], [{a: {}}, {}], [{a: null}, undefined], [{a: 2n}, 2n], [{a: true}, 1], [{}, undefined]]) out.push(g(v[0], v[1])); out.join()`, "actruefalsetrue,bfalsetruefalse,actruefalsetrue,actruefalsetrue,actruefalsetrue,bcfalsetruetrue,bcfalsetruetrue,actruefalsetrue,bcfalsetruetrue,actruefalsetrue"},
		{"calls", `function mk(v) { return {x: v, ok: v > 1} } function* gen() { yield 5 } function ev(s, v) { return eval(s) } function f(v) { var r = mk(v).x; if (mk(v).ok) r += 10; var m = Math.max(v, 3); r += m; var g = gen().next().value; r += g; var e = ev('v * 2', v); r += e; var s = String(v).length; return r + s } var h = [f][0], out = []; for (var i = 0; i < 4; i++) out.push(h(i)); out.join()`, "9,12,25,28"},
		{"call_throws", `function t(v) { if (v) throw new Error('e' + v); return v } function f(v) { try { var r = t(v); return r } catch (e) { return e.message } } var g = [f][0]; [g(0), g(1), g(0), g(2)].join()`, "0,e1,0,e2"},
		{"call_return", `function id(x) { return x } function f(o) { return id(o).k } function k(o) { return id(id(o)) } var g = [f][0], h = [k][0]; g({k: 4}) + h(5)`, "9"},
		{"chain", `function f(o) { var p = o; return p.a.b.c } var g = [f][0], s = 0; for (var i = 0; i < 30; i++) s += g({a: {b: {c: i}}}); s`, "435"},
		{"proto", `class A { constructor(n) { this.n = n } m() { return this.n } } A.prototype.o = {k: 3}; function f(c) { var p = c.o; var q = p; return q.k + c.m() } function h(c) { return c.o } var g = [f][0], r = [h][0], c = new A(4), s = 0; for (var i = 0; i < 30; i++) s += g(c) + r(c).k; s`, "300"},
		{"farproto", "class A {} A.prototype.o = {k: 3}; function far(c) { var " + farLocals + "; a39 = c.o; a38 = a39; return a38.k + a0.v } var f = [far][0], c = new A(), s = 0; for (var i = 0; i < 30; i++) s += f(c); s", "90"},
		{"getter", `var o = {get a() { return {b: 7} }}; function f(o) { var p = o; return p.a.b } var g = [f][0], s = 0; for (var i = 0; i < 10; i++) s += g(o); s`, "70"},
		{"handoffs", `function f(x) { var p = x; var n = p.length; var q = p; return n + ':' + q.toString() } var g = [f][0]; [g('abc'), g([1, 2]), g(12.5)].join()`, "3:abc,2:1,2,undefined:12.5"},
		{"throws", `function f(x) { var p = x; try { return p.a.b } catch (e) { return e instanceof TypeError } } var g = [f][0]; [g(null), g({}), g({a: {b: 3}}), g(undefined)].join()`, "true,true,3,true"},
		{"upvals", `function mk(o) { var n = 0; return function () { n++; var t = n; return o.a.b + t } } var c = mk({a: {b: 10}}); c(); c(); c()`, "13"},
		{"tdz", `function f() { var r = []; try { r.push(g()) } catch (e) { r.push(e.name) } let z = {q: 4}; function g() { return z.q } r.push(g()); return r.join() } [f][0]()`, "ReferenceError,4"},
		{"globals", `var G = {k: {v: 9}}; function f() { var x = G.k; return x.v + G.k.v } var g = [f][0], s = 0; for (var i = 0; i < 5; i++) s += g(); s`, "90"},
		{"consts", `function f(x) { var s = 'str'; var t = s; var u = 1.5; var w = u; return t + w + x } [f][0](2)`, "str1.52"},
		{"returns", `function f(o) { var y = o.p; return y } function h(o) { return o } var g = [f][0], k = [h][0]; g({p: 5}) + k(6)`, "11"},
		{"funcobj", `function f(n) { var me = f; return n > 0 ? me.name + me.length + f(n - 1) : '' } [f][0](2)`, "f1f1"},
		{"far", "function far(o) { var " + farLocals + "; var p = o; var q = p; a39 = q; a37 = a36; return a39.k + a38.v + a37.v + a36.v } var f = [far][0], s = 0; for (var i = 0; i < 20; i++) s += f({k: i}); s", "2390"},
		{"accessors", `var o = {_x: 1, get x() { return this._x }, set x(v) { this._x = v }}; function f(o) { var p = o; p.x = p.x + 1; var q = p.x; return q } var g = [f][0]; g(o); g(o); g(o)`, "4"},
		{"deleted", `function f(o) { var p = o; var v = p.a; delete p.a; var w = p.a; return v + ':' + w } var g = [f][0]; g({a: 1, b: 2}) + ',' + g({b: 2, a: 3})`, "1:undefined,3:undefined"},
	}
	defer SetBaselineForTest(true)()
	for _, tc := range rows {
		t.Run(tc.name, func(t *testing.T) {
			for _, stress := range []bool{false, true} {
				p := compileProgram(t, tc.src)
				v := New(mem.New(1<<24, 1<<18), WithNative())
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				v.mem.SetGCStress(stress)
				got, err := v.Run()
				if err != nil {
					t.Fatalf("gc stress %v: %v", stress, err)
				}
				if s := v.ToString(got); s != tc.want {
					t.Fatalf("gc stress %v: got %q, want %q", stress, s, tc.want)
				}
			}
		})
	}
}
