//go:build arm64 || amd64

package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestGoCallLayouts: machine code makes in place the construct of a host constructor with no kernel
// of its own, the call of a host function with none that Function.prototype.call or apply or
// Reflect.apply forwards to, from a list that does not fold the apply into a call (more than 4
// elements, Reflect.apply of an arguments object), or that a bound function calls (with bound
// arguments or none), and the call of a host getter with none or whose kernel declines (the
// census counts them after "GOCALL "). Each agrees with the bytecode tier: a throw out of the call is
// caught where the instruction stands, a callee may call back into JS, a constructor that makes its
// own this returns it, a non-constructor's construct hands off and throws, a call from JS a host
// constructor runs (new Map's iteration) sees no new.target of its own, and a call from another
// module's code (an indirect eval's) runs in that module, a throw out of it caught by that code's
// handler.
func TestGoCallLayouts(t *testing.T) {
	for _, c := range []struct{ name, src, key string }{
		{"construct", `var r = []; for (var i = 0; i < 300; i++) { var e = new Error("m" + i), d = new Date(i * 1000);
			r.push(e.message, e instanceof Error, d.getTime(), new ArrayBuffer(i & 7).byteLength) } r.join()`, "CONSTRUCT host Error"},
		{"self this", `var r = []; for (var i = 0; i < 300; i++) { var v = new DataView(new ArrayBuffer(8), i & 3);
			r.push(v.byteOffset, v instanceof DataView) } r.join()`, "CONSTRUCT host DataView"},
		{"construct throws", `var r = []; for (var i = 0; i < 300; i++) { try { new ArrayBuffer(i % 3 ? 4 : -1); r.push("ok") }
			catch (e) { r.push(e.name) } } r.join()`, "CONSTRUCT host ArrayBuffer"},
		{"not a constructor", `var r = []; for (var i = 0; i < 300; i++) { try { new Symbol() } catch (e) { r.push(e.name) } } r.join()`, ""},
		{"under a host construct", `var it = { [Symbol.iterator]() { var n = 0; return { next() { var s = typeof Date();
				return n++ < 2 ? { value: [s + n, n], done: false } : { done: true } } } } }, r = [];
			for (var i = 0; i < 300; i++) r.push([...new Map(it).keys()].join()); r.join("|")`, "CALL host Date"},
		{"other module", `var g = (0, eval)("(function g(s) {\n var e = new Error(s);\n return JSON.parse(s) > 0 ? e : e })");
			var r = []; for (var i = 0; i < 300; i++) r.push(g(String(i)).stack.split("\n")[1]); r.slice(0, 3).join("|") + r.length`, "CONSTRUCT host Error"},
		{"reflect apply", `var map = Array.prototype.map, dbl = function (x) { return x * 2 }, r = [];
			for (var i = 0; i < 300; i++) r.push(Reflect.apply(map, [i, 2], [dbl]).join("-")); r.join()`, "CALL host apply"},
		{"apply", `var map = Array.prototype.map, inc = function (x) { return x + 1 }, r = [];
			for (var i = 0; i < 300; i++) r.push(map.apply([i, 1], [inc, null, 0, 0, 0]).join("-")); r.join()`, "CALL host apply"},
		{"call", `var parse = JSON.parse, r = [];
			for (var i = 0; i < 300; i++) r.push(parse.call(JSON, "[" + i + "]")[0]); r.join()`, "CALL host call"},
		{"apply arguments", `function f() { return Reflect.apply(JSON.parse, JSON, arguments) } var r = [];
			for (var i = 0; i < 300; i++) r.push(f("[" + i + "]")[0]); r.join()`, "CALL host apply"},
		{"other module throws", `var g = (0, eval)("(function g(s) {\n try { return JSON.parse.call(JSON, s) } catch (e) { return e.name + e.stack.split('\\n')[1] } })");
			var r = []; for (var i = 0; i < 300; i++) r.push(g(i % 3 ? "1" : "{")); r.slice(0, 3).join("|") + r.length`, "CALL host call"},
		{"forward throws", `var parse = JSON.parse, r = [];
			for (var i = 0; i < 300; i++) { try { r.push(parse.call(JSON, i % 5 ? "1" : "{")) } catch (e) { r.push(e.name) } } r.join()`, "CALL host call"},
		{"bound", `var parse = JSON.parse.bind(JSON), r = [];
			for (var i = 0; i < 300; i++) r.push(parse("[" + i + "]")[0]); r.join()`, "CALL bound"},
		{"bound arguments", `var r = []; for (var i = 0; i < 300; i++) { var parse = JSON.parse.bind(null, "[" + i + ", 2]");
			r.push(parse(function (k, v) { return typeof v === "number" ? v * 3 : v }).join("-")) } r.join()`, "CALL bound"},
		{"bound throws", `var parse = JSON.parse.bind(JSON), r = [];
			function read(s) { return parse(s) }
			for (var i = 0; i < 300; i++) { try { r.push(read(i % 5 ? "1" : "{")) } catch (e) { r.push(e.name + e.stack.split("\n").slice(1, 3).join("|")) } }
			r.slice(0, 6).join()`, "CALL bound"},
		{"kernel declines", `var r = []; for (var i = 0; i < 300; i++) r.push(("a/b" + i + "/").replace(/\/$/i, "")); r.join()`, "CALL host replace"},
		{"kernel declines, calls back", `var r = []; for (var i = 0; i < 300; i++) r.push(("ab" + i).replace(/b(\d)/, function (m, d) { return d + m.length }));
			r.join()`, "CALL host replace"},
		{"kernel declines, throws", `var n = 0, s = { [Symbol.replace](x, y) { if (n++ % 3 == 0) throw new RangeError("r" + n); return x + y } }, r = [];
			for (var i = 0; i < 300; i++) { try { r.push("x".replace(s, i)) } catch (e) { r.push(e.name + e.message) } } r.join()`, "CALL host replace"},
		{"kernel declines, stringify", `var r = []; for (var i = 0; i < 300; i++) r.push(JSON.stringify([i, "a" + i, { k: i }])); r.join()`, "CALL host stringify"},
		{"getter", `var re = /a+b/gi, r = []; for (var i = 0; i < 300; i++) r.push(re.flags + i); r.join()`, "GETPROP"},
		{"getter throws", `var n = 0, o = { get global() { if (n++ % 3 == 0) throw new RangeError("g"); return true } }, r = [];
			Object.defineProperty(o, "flags", Object.getOwnPropertyDescriptor(RegExp.prototype, "flags"));
			for (var i = 0; i < 300; i++) { try { r.push(o.flags) } catch (e) { r.push(e.name) } } r.join()`, "GETPROP"},
		{"getter kernel declines", `var r = []; for (var i = 0; i < 300; i++) r.push(RegExp.prototype.source + i); r.slice(-2).join()`, "GETPROP"},
		{"getter kernel declines, throws", `var o = Object.create(RegExp.prototype), r = [];
			for (var i = 0; i < 300; i++) { try { r.push(o.source) } catch (e) { r.push(e.name) } } r.slice(-2).join()`, "GETPROP"},
		{"getter kernel declines, detached", `var ab = new ArrayBuffer(8), dv = new DataView(ab, 2), r = []; ab.transfer();
			for (var i = 0; i < 300; i++) { try { r.push(dv.byteLength) } catch (e) { r.push(e.name) } } r.slice(-2).join()`, "GETPROP"},
		{"getter calls back", `var n = 0, o = { global: true, get sticky() { n++; return n % 2 == 0 } }, r = [];
			Object.defineProperty(o, "flags", Object.getOwnPropertyDescriptor(RegExp.prototype, "flags"));
			for (var i = 0; i < 300; i++) r.push(o.flags); r.join() + n`, "GETPROP"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			want := runGetPropProgram(t, p, false)
			if got := runGetPropProgram(t, p, true); got != want {
				t.Fatalf("native %q, bytecode %q", got, want)
			}
			if c.key == "" {
				return
			}
			v := New(mem.New(1<<24, 1<<18), append(boolOpt(true), WithHandoffCensus())...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			if _, err := v.Run(); err != nil {
				t.Fatal(err)
			}
			in := 0
			for k, n := range v.HandoffCensus() {
				if strings.HasPrefix(k, "GOCALL "+c.key) {
					in += n
				}
			}
			if in < 250 {
				t.Fatalf("%d of 300 %s made in place, census %v", in, c.key, v.HandoffCensus())
			}
		})
	}
}
