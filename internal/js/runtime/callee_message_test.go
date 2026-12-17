package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A call whose callee is not callable, or a new whose callee is not a constructor, names the callee as
// V8's CallPrinter prints it; a builtin that cannot call its callback names the value by type. Each row
// is node 26's message.
func TestCalleeMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{`var o = {}; o.f()`, "TypeError: o.f is not a function"},
		{`var o = {}; o['g']()`, "TypeError: o.g is not a function"},
		{`var o = {}; o[0]()`, "TypeError: o[0] is not a function"},
		{`var o = {}; o[1.5]()`, "TypeError: o[1.5] is not a function"},
		{`var o = {}; var k = 'x'; o[k]()`, "TypeError: o[k] is not a function"},
		{`var o = {}; o['a b']()`, "TypeError: o.a b is not a function"},
		{`var o = {}; o["it's"]()`, "TypeError: o.it's is not a function"},
		{`var o = {}; o[Symbol.iterator]()`, "TypeError: o[Symbol.iterator] is not a function"},
		{`var o = {}, k = 'x'; o[k + 1]()`, "TypeError: o[(k + 1)] is not a function"},
		{`var o = { a: {} }; o.a.f()`, "TypeError: o.a.f is not a function"},
		{`var u; u()`, "TypeError: u is not a function"},
		{`var o = {}; o?.f()`, "TypeError: o?.f is not a function"},
		{`var o = { a: {} }; o?.a.f()`, "TypeError: o?.a.f is not a function"},
		{`var o = { a: {} }; o.a?.f()`, "TypeError: o.a?.f is not a function"},
		{`var s = {}; (s?.has)(1)`, "TypeError: (intermediate value) is not a function"},
		{`var o = { a: {} }; (o?.a).f()`, "TypeError: (intermediate value).f is not a function"},
		{`var o = { a: {} }; (o?.a.f)()`, "TypeError: (intermediate value) is not a function"},
		{`var o = { a: {} }; (o?.a)?.f()`, "TypeError: (intermediate value)?.f is not a function"},
		{`var o = { a: {} }; new (o?.a)()`, "TypeError: (intermediate value) is not a constructor"},
		{`var o = { a: {} }; (o?.a)[0]()`, "TypeError: (intermediate value)[0] is not a function"},
		{`var o = { a: { b: {} } }; (o?.a).b.f()`, "TypeError: (intermediate value).b.f is not a function"},
		{`var o = { g() { return 1 } }; o.g()()`, "TypeError: o.g(...) is not a function"},
		{`var o = { g() { return {} } }; o.g().h()`, "TypeError: o.g(...).h is not a function"},
		{`var o = { g() { return {} } }; o.g(1, 2).h(3)`, "TypeError: o.g(...).h is not a function"},
		{`var o = {}; (0, o.f)()`, "TypeError: (0 , o.f) is not a function"},
		{`var o = {}; (1, 2, o.f)()`, "TypeError: (1 , 2 , o.f) is not a function"},
		{`var o = {}; (o.f)()`, "TypeError: o.f is not a function"},
		{`var a = 1, b = 2; (a + b)()`, "TypeError: (a + b) is not a function"},
		{`var a = 1, b = 2; (a < b)()`, "TypeError: (a < b) is not a function"},
		{`var a = 1, b = 2; (a && b)()`, "TypeError: (a && b) is not a function"},
		{`var a = 1, b = 2; (a ?? b)()`, "TypeError: (a ?? b) is not a function"},
		{`var a = 1, b = 2; (a ? b : a)()`, "TypeError: (intermediate value)(intermediate value)(intermediate value) is not a function"},
		{`var a = 1; (typeof a)()`, "TypeError: (typeof a) is not a function"},
		{`var a = 1; (void a)()`, "TypeError: (void a) is not a function"},
		{`var a = 1; (!a)()`, "TypeError: (!a) is not a function"},
		{`var a = 1; (-a)()`, "TypeError: (-a) is not a function"},
		{`var a = 1; (a++)()`, "TypeError: (a++) is not a function"},
		{`var a = 1; (++a)()`, "TypeError: (++a) is not a function"},
		{`var a = 1, b = 2; (a = b)()`, "TypeError: a is not a function"},
		{`var a = 1; (a += 1)()`, "TypeError: a is not a function"},
		{`1()`, "TypeError: 1 is not a function"},
		{`'str'()`, "TypeError: \"str\" is not a function"},
		{`null()`, "TypeError: null is not a function"},
		{`true()`, "TypeError: true is not a function"},
		{`(1n)()`, "TypeError: (intermediate value) is not a function"},
		{`[1, 2]()`, "TypeError: [1,2] is not a function"},
		{`[1, 2].f()`, "TypeError: [1,2].f is not a function"},
		{`[].f()`, "TypeError: [].f is not a function"},
		{`({}).f()`, "TypeError: {}.f is not a function"},
		{`({ a: 1, b: 2 }).f()`, "TypeError: {(intermediate value)(intermediate value)}.f is not a function"},
		{`(function () {}).f()`, "TypeError: (intermediate value).f is not a function"},
		{`(function () {})()()`, "TypeError: (intermediate value)(...) is not a function"},
		{`(() => 1)()()`, "TypeError: (intermediate value)(...) is not a function"},
		{`(() => { var x = 1; return x })()()`, "TypeError: (intermediate value)(intermediate value)(...) is not a function"},
		{`(class {}).f()`, "TypeError: (intermediate value).f is not a function"},
		{`new (class {})().f()`, "TypeError: (intermediate value).f is not a function"},
		{`/re/g.f()`, "TypeError: /re/g.f is not a function"},
		{"`t`.f()", "TypeError: \"t\".f is not a function"},
		{"`a${1}b`.f()", "TypeError: 1.f is not a function"},
		{`this.f()`, "TypeError: this.f is not a function"},
		{`globalThis.f()`, "TypeError: globalThis.f is not a function"},
		{"var o = {}; o.f`x`", "TypeError: o.f is not a function"},
		{`var u; new u()`, "TypeError: u is not a constructor"},
		{`var o = {}; new o.C()`, "TypeError: o.C is not a constructor"},
		{`var o = {}; new o['C']()`, "TypeError: o.C is not a constructor"},
		{`var o = {}; new o.C`, "TypeError: o.C is not a constructor"},
		{`var o = { g() { return {} } }; new (o.g())()`, "TypeError: o.g(...) is not a constructor"},
		{`var o = { g() { return {} } }; new o.g().h()`, "TypeError: o.g is not a constructor"},
		{`new 1()`, "TypeError: 1 is not a constructor"},
		{`new (function () { return 1 })().f()`, "TypeError: (intermediate value).f is not a function"},
		{`var C = class { m() { return super.x() } }; new C().m()`, "TypeError: (intermediate value).x is not a function"},
		{`var C = class { static m() { return super.m2() } }; C.m()`, "TypeError: (intermediate value).m2 is not a function"},
		{`var C = class { #p = 1; m() { return this.#p() } }; new C().m()`, "TypeError: this[#p] is not a function"},
		{`var o = { f: 1 }; o.f()`, "TypeError: o.f is not a function"},
		{`var o = { f: 'x' }; o.f(...[1])`, "TypeError: o.f is not a function"},
		{`function* g() { yield 1 } var it = g(); it.next().value()`, "TypeError: it.next(...).value is not a function"},
		{`var o = { f: {} }; o.f.call()`, "TypeError: o.f.call is not a function"},
		{`var arr = [1]; arr.map(o => o.f())`, "TypeError: o.f is not a function"},
	}
	for _, c := range cases {
		for _, tr := range stackTiers {
			got, _ := runStackProg(t, `var r; try { `+c.src+` } catch (e) { r = e.constructor.name + ": " + e.message } r`, tr.opts...)
			if got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, c.want)
			}
		}
	}
}

// A site that throws again names its callee as it did the first time, from the text found then.
func TestCalleeMessageRepeated(t *testing.T) {
	src := `var r = [];
function f(o) { try { o.g() } catch (e) { r.push(e.message) } try { new o.C() } catch (e) { r.push(e.message) } }
for (var i = 0; i < 50; i++) f(i % 2 ? {} : { g: 1, C: 'x' });
r.slice(0, 4).join('|') + ' ' + r.every((m, i) => m === r[i % 2])`
	want := "o.g is not a function|o.C is not a constructor|o.g is not a function|o.C is not a constructor true"
	for _, tr := range stackTiers {
		got, vm := runStackProg(t, src, tr.opts...)
		if got != want {
			t.Errorf("[%s]: got %q, want %q", tr.name, got, want)
		}
		if len(vm.callees) != 2 {
			t.Errorf("[%s]: %d call sites kept, want 2", tr.name, len(vm.callees))
		}
	}
}

// TestCompileFunctionCallee: a TypeError in the body of a CompileFunction function (a CommonJS
// module's) names its callee as the source has it, as in any other function.
//
// Ablate: drop the CompileFunction fallback of siteSource ("undefined is not a function").
func TestCompileFunctionCallee(t *testing.T) {
	for _, native := range []bool{false, true} {
		v := New(mem.New(1<<24, 1<<18), boolOpt(native)...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		fn, _, err := v.CompileFunction(0, "const s = 'x';\ns.foo();", ScriptOrigin{Name: "m.js"}, []string{"exports"}, nil)
		if err != nil {
			t.Fatalf("CompileFunction: %v", err)
		}
		_, err = v.Call(fn, value.Undefined, nil)
		var te *ThrownError
		if !errors.As(err, &te) {
			t.Fatalf("native=%v: no throw: %v", native, err)
		}
		if got, _ := v.toStringErr(te.Value); got != "TypeError: s.foo is not a function" {
			t.Errorf("native=%v: %s", native, got)
		}
	}
}

// TestCalleeFuncBodies checks how a function literal in a callee prints, one "(intermediate value)"
// per statement of the body V8's parser makes of it, against node 26: a generator's initial yield, the
// initialization block of parameters that are not simple, and the one block the rest of the body
// becomes when its var scope declares a name, in sloppy and in strict code.
func TestCalleeFuncBodies(t *testing.T) {
	checkNodeFixture(t, "callee_func_bodies")
}
