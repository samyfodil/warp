//go:build arm64 || amd64

package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
)

// Programs run with every function the native tier calls on baseline code give the interpreter's
// results, and baseline code ran: the native tier entered a linked function, and every function but
// the main program's body is one. The programs load with no optimized code, so every call finds its
// callee undecided, and call through a function value the bytecode compiler cannot inline.
func TestBaselineRuns(t *testing.T) {
	rows := []struct{ name, src, want string }{
		{"add", `function add(a, b) { return a + b } var fs = [add]; var s = 0; for (var i = 0; i < 100; i++) s = fs[0](s, i); s`, "4950"},
		{"props", `function f(o) { return o.x + o.y } var fs = [f], o = {x: 1, y: 2}; var s = 0; for (var i = 0; i < 10; i++) s += fs[0](o); s`, "30"},
		{"loop", `function loop(n) { var s = 0; for (var i = 0; i < n; i++) s += i; return s } loop(1000)`, "499500"},
		{"fib", `function fib(n) { return n < 2 ? n : fib(n - 1) + fib(n - 2) } fib(15)`, "610"},
		{"upvals", `function mk() { var n = 0; return function () { n++; return n } } var c = mk(); c(); c(); c()`, "3"},
		{"strings", `function g(s, n) { var r = s; for (var i = 0; i < n; i++) r = r + "!"; return r.length } g("ab", 5)`, "7"},
		{"objects", `function mkp(x, y) { var p = {x: x, y: y}; p.z = x * y; return p } var fs = [mkp], t = 0; for (var i = 0; i < 50; i++) t += fs[0](i, 2).z; t`, "2450"},
		{"closure_birth", `function mk(n) { var k = n; return function () { return k + 1 } } var fs = [mk], s = 0; for (var i = 0; i < 20; i++) s += fs[0](i)(); s`, "210"},
		{"inner_function", `function g(n) { function h(x) { return x * 2 } var s = 0; for (var i = 0; i < n; i++) s += h(i); return s } var fs = [g]; fs[0](10)`, "90"},
		{"template", "function t(a, b) { return `${a}-${b}!` } var fs = [t], r = ''; for (var i = 0; i < 3; i++) r += fs[0](i, i * 2); r", "0-0!1-2!2-4!"},
		{"typeof", `function t(x) { return typeof x } var f = [t][0]; [f({}), f("s"), f(1), f(undefined), f(f), f(null), f(true)].join()`, "object,string,number,undefined,function,object,boolean"},
		{"string_call", `function s(x) { return String(x) + String(x).length } var f = [s][0]; [f(Symbol("z")), f(12)].join()`, "Symbol(z)9,122"},
		{"try_catch", `function g(x) { if (x > 2) throw x * 10; return x } function t(n) { var s = 0, k = 0; for (var i = 0; i < n; i++) { try { k = i; s += [g][0](i) } catch (e) { s += e + k } finally { s += 100 } } return s } [t][0](5)`, "580"},
		{"try_nested", `function t(v) { var log = ""; try { try { log += "a"; if (v) throw "x"; log += "b" } finally { log += "f" } } catch (e) { log += e } return log } var f = [t][0]; f(0) + "," + f(1)`, "abf,afx"},
		{"cross_unit", "function f(x) { return x * 3 } var g = Function(\"a\", \"return f(a) + 1\"); var s = 0; for (var i = 0; i < 5; i++) s += g(i); s", "35"},
		{"for_in", `function f(o) { var ks = []; for (var k in o) ks.push(k); return ks.join() } [f][0]({a: 1, b: 2, c: 3})`, "a,b,c"},
		{"destructure", `function f(a) { var [x, y, ...r] = a; return x + y + r.length } [f][0]([1, 2, 3, 4])`, "5"},
		{"for_of_break", `function f(a) { var x; for (x of a) { if (x > 1) break } return x } [f][0]([1, 2, 3])`, "2"},
		{"proto_literal", `function f(p) { return {__proto__: p, z: 1} } var o = [f][0]({q: 5}); o.q + o.z`, "6"},
		{"super_call", `class A { constructor(x) { this.x = x } } class B extends A { constructor(x) { var s = () => super(x * 2); s(); this.y = 1 } } function mk(n) { return new B(n) } var b = [mk][0](4); b.x + b.y`, "9"},
		{"super_throws", `class A { constructor(v) { if (v) throw "boom"; this.v = 1 } } class B extends A { constructor(v) { var r, s = () => super(v); try { s(); r = "ok" } catch (e) { r = e } return {r: r} } } function mk(v) { return new B(v).r } var f = [mk][0]; f(true) + "," + f(false)`, "boom,ok"},
		{"env_mode", `function f() { var a = 1; eval("var a = 2"); return a } var env = {b: 3}, r; with (env) { r = [function () { return b }][0]() } function add(x, y) { return x + y } [add][0]([f][0](), r)`, "5"},
		{"try_return", `var g = 0; function f(x) { try { if (x) return 1 } finally { g++ } return 2 } function t() { throw 5 } var ff = [f][0], out; ff(1); ff(0); try { [t][0]() } catch (e) { out = e } out + ":" + g`, "5:2"},
		{"iter_throw", `var n = 0, r = 0; var it = {next: function () { n++; throw 7 }, return: function () { r++ }}; var able = {[Symbol.iterator]: function () { return it }}; function f() { try { var [a, b] = able } catch (e) { return e } } var c; function g() { try { 0, [...c] = able } catch (e) { return e } } var res = [f][0]() + [g][0]() + ":" + n + ":" + r; it.return(); res`, "14:2:0"},
		{"throw", `function f(x) { throw x } var r = []; for (var v of ["x", 1, null]) { try { [f][0](v) } catch (e) { r.push(e) } } r.join()`, "x,1,"},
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
				entered := 0
				FuncEntryHook = func(_, idx uint32, native bool) {
					if native && v.nativeFn(int(idx)) != nil {
						entered++
					}
				}
				got, err := v.Run()
				FuncEntryHook = nil
				if err != nil {
					t.Fatalf("gc stress %v: %v", stress, err)
				}
				if s := v.ToString(got); s != tc.want {
					t.Fatalf("gc stress %v: got %q, want %q", stress, s, tc.want)
				}
				if entered == 0 {
					t.Fatalf("no function ran on baseline code")
				}
				for idx := 1; idx < len(p.Funcs); idx++ {
					if p.Funcs[idx].EnvRole != bytecode.EnvNone {
						continue // an env-mode function runs on the bytecode tier
					}
					if v.nativeFn(idx) == nil {
						t.Errorf("function %d (%s) is not baseline code", idx, p.Funcs[idx].Name)
					}
				}
			}
		})
	}
}

// TestBaselineCodeRunsItsHandlers: a baseline function that catches a throw, from a callee or from its
// own instruction, takes the catch in its own code, so no activation finishes on the bytecode tier.
// Covered: catch, catch with finally, a finally that rethrows to the caller's catch, and returns
// through one and two finallys (which the compiler routes through the finally blocks itself,
// emitReturnCrossing). The callees are called through variables, which the inliner does not see
// through. The answers are the interpreter's, with and without GC stress.
func TestBaselineCodeRunsItsHandlers(t *testing.T) {
	const src = `function thrower(i) { if (i % 2) throw new Error("x" + i); return i }
var th = [thrower][0]
function f(n) { var s = 0; for (var i = 0; i < n; i++) { try { s += th(i) } catch (e) { s += e.message.length } } return s }
function g(n) { var s = ""; for (var i = 0; i < n; i++) { try { if (i % 3 == 0) null.x; s += i } catch (e) { s += "c" } finally { s += "," } } return s }
var fin = 0
function h(i) { try { if (i % 2) throw i } finally { fin++ } return i }
var hh = [h][0]
function k(n) { var s = 0; for (var i = 0; i < n; i++) { try { s += hh(i) } catch (e) { s -= e } } return s }
var fin2 = 0
function r(x) { try { if (x % 2) return x * 2; x++ } finally { fin2 += x } return -x }
function q(x) { try { try { return x } finally { fin2++ } } finally { fin2 += 10 } }
var rr = [r][0], qq = [q][0]
function m(n) { var s = 0; for (var i = 0; i < n; i++) s += rr(i) + qq(i); return s }
[f][0](2000) + "/" + [g][0](30) + "/" + [k][0](20) + "/" + fin + "/" + [m][0](40) + "/" + fin2`
	p := compileProgram(t, src)
	run := func(stress bool, opts ...Option) (string, *VM) {
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		v.mem.SetGCStress(stress)
		got, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		return v.ToString(got), v
	}
	want, _ := run(false)
	defer SetBaselineForTest(true)()
	for _, stress := range []bool{false, true} {
		got, v := run(stress, WithNative())
		if got != want {
			t.Fatalf("gc stress %v: got %q, want the interpreter's %q", stress, got, want)
		}
		for _, name := range []string{"thrower", "f", "g", "h", "k", "r", "q", "m"} {
			for i, fn := range p.Funcs {
				if fn.Name == name && !v.baselineFn(i) {
					t.Fatalf("%s has no baseline code", name)
				}
			}
		}
		if v.loweredConts != 0 {
			t.Fatalf("gc stress %v: %d activations finished on the bytecode tier, want none", stress, v.loweredConts)
		}
	}
}
