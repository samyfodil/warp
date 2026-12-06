//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestLazyFuncMeta: a function born with its length and name deferred (value.FuncFlagLazyMeta) answers
// every observation of them as one born with them would, on both tiers, each case run often enough
// that the machine-code tier makes the functions and reads their keys. Each body returns 1 when all
// its assertions hold.
func TestLazyFuncMeta(t *testing.T) {
	cases := []struct{ name, body string }{
		{"read", `var f = function foo(a, b, c) {}; return f.length === 3 && f.name === "foo" ? 1 : 0`},
		{"inferred", `var bar = function () {}; var arrow = (x) => x; return bar.name === "bar" && arrow.name === "arrow" && arrow.length === 1 ? 1 : 0`},
		{"computed_name", `var k = "zz"; var o = {[k]: function () {}}; return o.zz.name === "zz" ? 1 : 0`},
		{"method_name", `var o = {m(a) {}, get g() { return 1 }}; var d = Object.getOwnPropertyDescriptor(o, "g"); return o.m.name === "m" && o.m.length === 1 && d.get.name === "get g" ? 1 : 0`},
		{"keyed_read", `var f = function foo(a) {}; var k = "name", l = "length"; return f[k] === "foo" && f[l] === 1 && f["name"] === "foo" ? 1 : 0`},
		{"order_strict", `"use strict"; var f = function (a, b) {}; f.a = 1; f.prototype; var n = Object.getOwnPropertyNames(f); return n.join() === "length,name,prototype,a" ? 1 : 0`},
		{"order_arrow", `var g = (a, b, c) => 0; g.x = 1; g.y = 2; return Object.getOwnPropertyNames(g).join() === "length,name,x,y" ? 1 : 0`},
		{"order_symbol", `var g = () => 0; var s = Symbol("s"); g[s] = 1; var k = Reflect.ownKeys(g); return k.length === 3 && k[0] === "length" && k[1] === "name" && k[2] === s ? 1 : 0`},
		{"keys_skip", `var g = () => 0; g.own = 3; var n = 0; for (var k in g) n++; return Object.keys(g).join() === "own" && n === 1 ? 1 : 0`},
		{"has", `var f = function foo() {}; return ("name" in f) && f.hasOwnProperty("name") && f.hasOwnProperty("length") && Object.hasOwn(f, "name") ? 1 : 0`},
		{"delete_name", `var f = function foo(a) {}; var ok = delete f.name; return ok && f.name === "" && !f.hasOwnProperty("name") && f.length === 1 ? 1 : 0`},
		{"delete_length", `var f = function foo(a) {}; delete f.length; return f.length === 0 && !f.hasOwnProperty("length") && f.name === "foo" ? 1 : 0`},
		{"assign_sloppy", `var f = function foo() {}; f.name = "x"; f.length = 9; return f.name === "foo" && f.length === 0 ? 1 : 0`},
		{"assign_strict", `"use strict"; var f = function foo() {}; try { f.name = "x"; return 0 } catch (e) { return e instanceof TypeError && f.name === "foo" ? 1 : 0 }`},
		{"assign_keyed", `var f = function foo() {}; var k = "name"; f[k] = "x"; return f.name === "foo" ? 1 : 0`},
		{"define", `var f = function foo() {}; Object.defineProperty(f, "name", {value: "q"}); return f.name === "q" && Object.getOwnPropertyNames(f)[1] === "name" ? 1 : 0`},
		{"descriptor", `var f = function (a, b) {}; var d = Object.getOwnPropertyDescriptor(f, "length"); return d.value === 2 && !d.writable && !d.enumerable && d.configurable ? 1 : 0`},
		{"bind", `function foo(a, b) {} var b = foo.bind(null, 1); return b.name === "bound foo" && b.length === 1 ? 1 : 0`},
		{"bind_after_prop", `var f = function foo(a, b, c) {}; f.x = 1; var b = f.bind(null); return b.name === "bound foo" && b.length === 3 && f.name === "foo" ? 1 : 0`},
		{"bind_deleted", `var f = function foo(a) {}; delete f.name; return f.bind(null).name === "bound " ? 1 : 0`},
		{"freeze", `var f = function foo(a) {}; Object.freeze(f); return Object.isFrozen(f) && f.name === "foo" && f.length === 1 ? 1 : 0`},
		{"prevent_extensions", `"use strict"; var f = function foo(a) {}; Object.preventExtensions(f); try { f.z = 1 } catch (e) {} return f.z === undefined && f.name === "foo" && Object.getOwnPropertyNames(f).join() === "length,name,prototype" ? 1 : 0`},
		{"inherited", `var f = function foo(a, b) {}; var o = Object.create(f); var p = {}; Object.setPrototypeOf(p, f); return o.name === "foo" && o.length === 2 && p.name === "foo" && ("name" in o) && !o.hasOwnProperty("name") ? 1 : 0`},
		{"shadow_through_chain", `var f = function foo() {}; var o = Object.create(f); o.name = "x"; return o.name === "foo" && !o.hasOwnProperty("name") ? 1 : 0`},
		{"async", `async function af(a) {} return af.name === "af" && af.length === 1 && Object.getOwnPropertyNames(af).join() === "length,name" ? 1 : 0`},
		{"class_static", `class C { static m(a) {} } return C.m.name === "m" && C.m.length === 1 && C.name === "C" ? 1 : 0`},
		{"many_props", `"use strict"; var f = function foo() {}; for (var i = 0; i < 10; i++) f["u" + i] = i; var n = Object.getOwnPropertyNames(f); return n[0] === "length" && n[1] === "name" && n[2] === "prototype" && n[3] === "u0" && n[12] === "u9" && f.u9 === 9 ? 1 : 0`},
		{"construct", `function F(x) { this.x = x } F.prototype.m = function () { return this.x }; F.extra = 1; var o = new F(3); return o.m() === 3 && o instanceof F && F.name === "F" ? 1 : 0`},
		{"construct_new_target", `class A { constructor() { this.a = 1 } } function F() {} F.prototype.k = 5; var o = Reflect.construct(A, [], F); return o.k === 5 && o.a === 1 && Object.getPrototypeOf(o) === F.prototype ? 1 : 0`},
		{"tostring", `var f = function foo(a) { return a }; return String(f) === "function foo(a) { return a }" ? 1 : 0`},
	}
	for _, tc := range cases {
		src := fmt.Sprintf(`(function () { var r = 0; for (var i = 0; i < 300; i++) { r = (function () { %s })(); if (r !== 1) return -i } return r })()`, tc.body)
		for _, native := range []bool{false, true} {
			p := compileProgram(t, src)
			m := mem.New(1<<28, 1<<20)
			var opts []Option
			if native {
				opts = append(opts, WithNative())
			}
			v := New(m, opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatalf("%s: load: %v", tc.name, err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("%s: builtins: %v", tc.name, err)
			}
			g, err := v.Run()
			if err != nil {
				t.Fatalf("%s (native=%v): %v", tc.name, native, err)
			}
			if g.Number() != 1 {
				t.Errorf("%s (native=%v) = %v, want 1", tc.name, native, g.Number())
			}
		}
	}
}
