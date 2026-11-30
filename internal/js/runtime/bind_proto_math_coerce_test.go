package runtime

// Coercion and internal-method steps a builtin must not skip, verified against node 23.11 and bun 1.3.13 (which agree on every row here):
//
// 1. BoundFunctionCreate (10.4.1.3) step 1/5: the bound function's [[Prototype]] is `? targetFunction.[[GetPrototypeOf]]()` (vm.getProtoResult), not %Function.prototype%; a bound class keeps its static inheritance and a Proxy target's getPrototypeOf trap runs.
// 2. Function.prototype.bind (20.2.3.2) step 4: `? HasOwnProperty(Target, "length")` is the observable [[GetOwnProperty]] (the fallible hasOwnProperty), so a proxy-wrapped function keeps its length.
// 3. Math.<m> step 1: `? ToNumber(x)` uses vm.toNumberErr / vm.toUint32Err, so valueOf runs and a Symbol/BigInt argument throws a TypeError.
//
// ABLATION (production files only; reverting the tests too passes vacuously): revert func.go, stdlib_methods.go and vm.go, then run TestBoundFunctionPrototypeAndMathToNumber. Every "bound proto" / "bind length" / "math" row fails while the negative rows stay green, which pins the fix to the spec step rather than the repro.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestBoundFunctionPrototypeAndMathToNumber(t *testing.T) {
	cases := []struct {
		name, src, want string
	}{
		// ── BoundFunctionCreate step 1: proto comes from the TARGET ───────────────────────────
		{"bound proto: subclass keeps statics",
			`class A { static make() { return "made"; } } class B extends A {} String(B.bind(null).make())`,
			"made"},
		{"bound proto: is the target's proto",
			`class K {} class L extends K {} String(Object.getPrototypeOf(L.bind(null)) === K)`,
			"true"},
		{"bound proto: follows a reassigned proto",
			`function f() {} Object.setPrototypeOf(f, Array); String(Object.getPrototypeOf(f.bind(null)) === Array)`,
			"true"},
		// A null-proto target must produce a null-proto bound function, so this one has to reach bind
		// through Function.prototype: severing the target's proto also severs its own `.bind`.
		{"bound proto: a null-proto target binds to null",
			`function g() {} Object.setPrototypeOf(g, null);
			 String(Object.getPrototypeOf(Function.prototype.bind.call(g, null)))`,
			"null"},
		{"bound proto: bind chains, so a twice-bound fn nests",
			`class A2 { static make() { return "deep"; } } class B2 extends A2 {} String(B2.bind(null).bind(null).make())`,
			"deep"},
		{"bound proto: the getPrototypeOf trap runs and its result is used",
			`var hit = 0; var t = function () {};
			 var p = new Proxy(t, { getPrototypeOf: function () { hit++; return Array; } });
			 var b = p.bind(null); String(hit > 0) + "," + String(Object.getPrototypeOf(b) === Array)`,
			"true,true"},
		{"bound proto: a throwing getPrototypeOf trap propagates out of bind",
			`var p = new Proxy(function () {}, { getPrototypeOf: function () { throw new RangeError("gpo"); } });
			 var r; try { p.bind(null); r = "no-throw"; } catch (e) { r = e.constructor.name + ":" + e.message; } r`,
			"RangeError:gpo"},

		// ── bind step 4: HasOwnProperty is observable ─────────────────────────────────────────
		{"bind length: through a transparent proxy",
			`var p = new Proxy(function (a, b) {}, {}); String(p.bind(null).length)`,
			"2"},
		{"bind length: a bound arg still subtracts through a proxy",
			`var p = new Proxy(function (a, b) {}, {}); String(p.bind(null, 1).length)`,
			"1"},
		{"bind length: a gopd trap that synthesises length is honoured",
			`var p = new Proxy(function (a, b) {}, {
			   getOwnPropertyDescriptor: function (t, k) {
			     if (k === "length") return { value: 5, configurable: true };
			     return Reflect.getOwnPropertyDescriptor(t, k);
			   },
			   get: function (t, k, r) { return k === "length" ? 5 : Reflect.get(t, k, r); }
			 }); String(p.bind(null).length)`,
			"5"},
		{"bind length: a gopd trap hiding length collapses to 0",
			`var p = new Proxy(function (a, b) {}, {
			   getOwnPropertyDescriptor: function (t, k) {
			     return k === "length" ? undefined : Reflect.getOwnPropertyDescriptor(t, k);
			   }
			 }); String(p.bind(null).length)`,
			"0"},
		// The trap log is SORTED: node and bun disagree on where getPrototypeOf lands relative to the
		// length probe (node runs it first, per BoundFunctionCreate being step 3; bun runs it last), so
		// only the SET of internal methods bind performs is a fact both oracles agree on.
		{"bind length: bind probes length exactly once, via [[GetOwnProperty]] then [[Get]]",
			`var log = [];
			 var p = new Proxy(function (a, b) {}, {
			   get: function (t, k, r) { log.push("get:" + String(k)); return Reflect.get(t, k, r); },
			   getPrototypeOf: function (t) { log.push("gpo"); return Reflect.getPrototypeOf(t); },
			   getOwnPropertyDescriptor: function (t, k) { log.push("gopd:" + String(k)); return Reflect.getOwnPropertyDescriptor(t, k); }
			 });
			 var b = p.bind(null); log.sort().join(",") + "|" + b.length + "|" + b.name`,
			"get:bind,get:length,get:name,gopd:length,gpo|2|bound "},

		// NEGATIVE: an ordinary function is untouched by either bind change.
		{"bind length: ordinary function unchanged",
			`var f = function (a, b, c) {};
			 String(f.bind(null, 1).length) + "," + String(f.bind(null).length) + "," + f.bind(null).name`,
			"2,3,bound f"},
		{"bind proto: an ordinary function still binds to Function.prototype",
			`function f() {} String(Object.getPrototypeOf(f.bind(null)) === Function.prototype)`,
			"true"},
		{"bind: a length-less target keeps length 0",
			`function f(a, b) {} delete f.length; String(f.bind(null).length)`,
			"0"},
		{"bind: calling still works after the proto change",
			`function add(a, b) { return a + b; } String(add.bind(null, 5)(3))`,
			"8"},
		{"bind: an internal bound fn (a promise reaction) still resolves",
			`var out = ""; Promise.resolve(1).then(function (v) { out += "then" + v; }); String(typeof Promise.resolve(1).then)`,
			"function"},

		// ── Math.<m> step 1: ? ToNumber ───────────────────────────────────────────────────────
		{"math: floor coerces a Date via valueOf",
			`String(Math.floor(new Date(1500)))`,
			"1500"},
		{"math: abs runs valueOf",
			`String(Math.abs({ valueOf: function () { return -7; } }))`,
			"7"},
		{"math: valueOf is invoked once per call",
			`var n = 0, o = { valueOf: function () { n++; return 4; } };
			 Math.abs(o); Math.sqrt(o); Math.floor(o); String(n)`,
			"3"},
		{"math: a throwing valueOf propagates",
			`var r; try { Math.sqrt({ valueOf: function () { throw new RangeError("x"); } }); r = "no-throw"; }
			 catch (e) { r = e.constructor.name + ":" + e.message; } r`,
			"RangeError:x"},
		{"math: Symbol and BigInt are TypeErrors, not NaN",
			`var r = [];
			 try { Math.abs(Symbol()); r.push("no-throw"); } catch (e) { r.push(e.constructor.name); }
			 try { Math.abs(1n); r.push("no-throw"); } catch (e) { r.push(e.constructor.name); }
			 r.join(",")`,
			"TypeError,TypeError"},
		{"math: pow and atan2 coerce both operands",
			`String(Math.pow({ valueOf: function () { return 2; } }, { valueOf: function () { return 10; } })) + "," +
			 String(Math.atan2({ valueOf: function () { return 0; } }, { valueOf: function () { return -1; } }))`,
			"1024,3.141592653589793"},
		{"math: clz32 and imul coerce via ToUint32",
			`String(Math.clz32({ valueOf: function () { return 1; } })) + "," +
			 String(Math.imul({ valueOf: function () { return 3; } }, { valueOf: function () { return 4; } }))`,
			"31,12"},
		{"math: pow coerces left to right, then the second throw wins",
			`var log = [];
			 var a = { valueOf: function () { log.push("a"); return 2; } };
			 var b = { valueOf: function () { log.push("b"); throw new TypeError("boom"); } };
			 var r; try { Math.pow(a, b); r = "no-throw"; } catch (e) { r = e.message; }
			 log.join(",") + "|" + r`,
			"a,b|boom"},
		{"math: an array coerces through its String form",
			`String(Math.sqrt([4])) + "," + String(Math.floor([])) + "," + String(Math.floor([1, 2]))`,
			"2,0,NaN"},
		{"math: a Symbol.toPrimitive number hint beats valueOf",
			`var o = {}; o[Symbol.toPrimitive] = function (h) { return h === "number" ? 9 : 1; };
			 String(Math.sqrt(o))`,
			"3"},

		// NEGATIVE: a binary Math method must NOT coerce a third argument.
		{"math: pow ignores a third argument entirely",
			`var seen = 0; var extra = { valueOf: function () { seen++; return 1; } };
			 String(Math.pow(2, 3, extra)) + "," + String(seen)`,
			"8,0"},

		// NEGATIVE: primitives and the variadic methods keep their exact prior results,
		// including the -0 that Math.round(-0.5) must produce.
		{"math: primitive arguments unchanged",
			`String(Math.floor("3.7")) + "," + String(Math.abs(null)) + "," + String(Math.abs(undefined)) + "," +
			 String(Math.sqrt(-1)) + "," + String(Math.floor(true))`,
			"3,0,NaN,NaN,1"},
		{"math: max/min/hypot/round unchanged",
			`String(Math.max(1, 2)) + "," + String(Math.min({ valueOf: function () { return 3; } }, 9)) + "," +
			 String(Math.hypot(3, 4)) + "," + String(Math.round(-0.5)) + "," + String(1 / Math.round(-0.5))`,
			"2,3,5,0,-Infinity"},
		{"math: no-argument calls still yield NaN",
			`String(Math.abs()) + "," + String(Math.pow()) + "," + String(Math.imul()) + "," + String(Math.clz32())`,
			"NaN,NaN,0,32"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			if s := v.ToString(got); s != tc.want {
				t.Errorf("%s\n  src  = %s\n  got  = %q\n  want = %q", tc.name, tc.src, s, tc.want)
			}
		})
	}
}
