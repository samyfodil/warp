package runtime

// Tests for plain classes: constructor + instance/static methods + accessors, desugared to a
// constructor function whose .prototype carries the instance methods. Class members are
// non-enumerable (unlike object-literal members).

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// runClass drives parse → compile → run with the host builtins installed (so Object.* is
// available), failing the test on any error.
func runClass(t *testing.T, src string) value.Value {
	t.Helper()
	v := loadVM(t, mem.New(1<<20, 1<<16), src)
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run(%q): %v", src, err)
	}
	return got
}

func TestRunClassNumeric(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Constructor + `this`.
		{"ctor sets field", `class C { constructor(x) { this.x = x; } } new C(7).x`, 7},
		{"ctor default field", `class C { constructor() { this.v = 42; } } new C().v`, 42},
		{"ctor two args", `class P { constructor(a, b) { this.a = a; this.b = b; } } var p = new P(3, 4); p.a * 10 + p.b`, 34},

		// Instance methods (installed on the prototype, `this` is the receiver).
		{"instance method", `class C { constructor() { this.v = 3; } m() { return this.v * 2; } } new C().m()`, 6},
		{"method takes args", `class Adder { constructor(b) { this.b = b; } add(a) { return a + this.b; } } new Adder(10).add(5)`, 15},
		{"method chaining via this", `class C { constructor() { this.n = 0; } inc() { this.n++; return this; } } var c = new C(); c.inc().inc().inc(); c.n`, 3},
		{"two methods", `class C { constructor() { this.v = 2; } dbl() { return this.v * 2; } sq() { return this.v * this.v; } } var c = new C(); c.dbl() + c.sq()`, 8},

		// Static methods (own properties of the constructor).
		{"static method", `class C { static s(a) { return a + 1; } } C.s(41)`, 42},
		{"static and instance same name", `class C { constructor() { this.v = 1; } static v() { return 2; } } new C().v + C.v()`, 3},

		// Accessors.
		{"getter", `class C { constructor() { this.v = 5; } get double() { return this.v * 2; } } new C().double`, 10},
		{"setter", `class C { set x(v) { this.stored = v * 2; } } var c = new C(); c.x = 4; c.stored`, 8},
		{"getter+setter pair", `class C { get x() { return this._x; } set x(v) { this._x = v + 1; } } var c = new C(); c.x = 10; c.x`, 11},

		// Constructor return-override (OpCtorResult): returning an object replaces the instance.
		{"ctor returns object", `class C { constructor() { return { v: 99 }; } } new C().v`, 99},

		// Class expressions.
		{"class expression", `var C = class { m() { return 9; } }; new C().m()`, 9},
		{"named class expression", `var D = class Named { m() { return 3; } }; new D().m()`, 3},

		// Computed member keys.
		{"computed method key", `var k = "foo"; class C { [k]() { return 11; } } new C().foo()`, 11},
		{"computed getter key", `var k = "g"; class C { constructor() { this.v = 6; } get [k]() { return this.v; } } new C().g`, 6},

		// Non-enumerable members: for-in over an instance sees nothing the class defines as a method.
		{"methods non-enumerable in for-in", `class C { m() {} n() {} } var c = new C(); var count = 0; for (var k in c) count++; count`, 0},
		{"Object.keys excludes methods", `class C { m() {} } Object.keys(C.prototype).length`, 0},
		{"static methods non-enumerable", `class C { static s() {} } Object.keys(C).length`, 0},
		// But the method IS present (just hidden): getOwnPropertyNames lists constructor + m.
		{"getOwnPropertyNames includes method", `class C { m() {} } Object.getOwnPropertyNames(C.prototype).length`, 2},

		// Empty class still constructs.
		{"empty class field after construct", `class C {} var c = new C(); c.added = 5; c.added`, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

// Instance fields, static fields, static blocks.
func TestRunClassFields(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Instance fields run per construction, in source order, before the constructor body.
		{"instance field", `class C { x = 5; } new C().x`, 5},
		{"two instance fields", `class C { a = 1; b = 2; } var c = new C(); c.a * 10 + c.b`, 12},
		{"field sees earlier field via this", `class C { a = 2; b = this.a * 3; } new C().b`, 6},
		{"fields run before ctor body", `class C { x = 1; constructor() { this.y = this.x + 1; } } var c = new C(); c.x * 10 + c.y`, 12},
		{"field with expression init", `class C { v = 3 * 4 + 1; } new C().v`, 13},
		{"computed instance field key", `var k = "f"; class C { [k] = 9; } new C().f`, 9},
		{"field plus method", `class C { v = 10; m() { return this.v * 2; } } new C().m()`, 20},

		// Static fields/blocks run once at class definition with `this` = the class.
		{"static field", `class C { static x = 7; } C.x`, 7},
		{"static field sees earlier via this", `class C { static a = 3; static b = this.a + 1; } C.b`, 4},
		{"static block", `class C { static x; static { this.x = 42; } } C.x`, 42},
		{"static block computes", `class C { static total; static { this.total = 1 + 2 + 3; } } C.total`, 6},
		{"static field then block", `class C { static n = 1; static { this.n = this.n + 9; } } C.n`, 10},
		{"computed static field key", `var k = "s"; class C { static [k] = 8; } C.s`, 8},

		// Fields are enumerable own properties (methods are not), so Object.keys sees only fields.
		{"instance field enumerable in keys", `class C { x = 1; m() {} } Object.keys(new C()).length`, 1},
		{"static field enumerable in keys", `class C { static x = 1; static s() {} } Object.keys(C).length`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

func TestRunClassFieldBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"field with no init is undefined", `class C { x; } new C().x === undefined`, true},
		{"instance field enumerable", `class C { x = 1; } Object.getOwnPropertyDescriptor(new C(), "x").enumerable`, true},
		{"static field enumerable", `class C { static x = 1; } Object.getOwnPropertyDescriptor(C, "x").enumerable`, true},

		// An anonymous function or class a field holds is named by the field's key (Named Evaluation).
		{"computed field names arrow", `var k = "f"; class C { [k] = () => 1; } new C().f.name === "f"`, true},
		{"computed static field names function", `var k = "s"; class C { static [k] = function () {}; } C.s.name === "s"`, true},
		{"computed field names by symbol", `var s = Symbol("d"); class C { [s] = () => 1; } new C()[s].name === "[d]"`, true},
		{"computed field names class", `var k = 7; class C { static [k] = class {}; } C[7].name === "7"`, true},
		{"computed field keeps own name", `var k = "f"; class C { [k] = function g() {}; } new C().f.name === "g"`, true},
		{"private field names arrow", `class C { #p = () => 1; n() { return this.#p.name; } } new C().n() === "#p"`, true},

		// Computed keys are evaluated in source order, fields' and methods' interleaved.
		{"computed keys in source order", `var log = []; function k(n) { log.push(n); return n; } class C { [k("f1")] = 1; [k("m1")]() {} static [k("sf")] = 2; get [k("g1")]() { return 1; } [k("f2")] = 3; static [k("sm")]() {} } var o = new C(); log.join() === "f1,m1,sf,g1,f2,sm" && o.f1 === 1 && o.f2 === 3 && C.sf === 2 && o.g1 === 1 && typeof C.sm === "function"`, true},
		{"computed keys converted in source order", `var log = []; function key(n) { return {toString() { log.push(n); return n; }}; } class C { [key("a")] = 1; [key("b")]() { return 2; } static [key("c")] = 3; } log.join() === "a,b,c" && new C().a === 1 && new C().b() === 2 && C.c === 3`, true},
		{"computed keys yield in source order", `var it = (function* () { class C { [yield "f"] = 1; [yield "m"]() { return 5; } } return new C(); })(); var a = it.next().value, b = it.next("x").value, o = it.next("y").value; a === "f" && b === "m" && o.x === 1 && o.y() === 5`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

// extends + super (inheritance, super.method/super.prop, super(), this-from-super).
func TestRunClassExtends(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Inherited methods + overriding.
		{"inherited method", `class A { m() { return 1; } } class B extends A {} new B().m()`, 1},
		{"override method", `class A { m() { return 1; } } class B extends A { m() { return 2; } } new B().m()`, 2},

		// super.method().
		{"super.method", `class A { m() { return 1; } } class B extends A { m() { return super.m() + 10; } } new B().m()`, 11},
		{"super.method two levels", `class A { m() { return 1; } } class B extends A { m() { return super.m() + 10; } } class C extends B { m() { return super.m() + 100; } } new C().m()`, 111},
		{"super.method passes this", `class A { v() { return this.x; } } class B extends A { constructor() { super(); this.x = 7; } go() { return super.v(); } } new B().go()`, 7},

		// super(args) in a derived constructor.
		{"super forwards args", `class A { constructor(x) { this.x = x; } } class B extends A { constructor(x) { super(x * 2); } } new B(5).x`, 10},
		{"default derived ctor forwards", `class A { constructor(x, y) { this.s = x + y; } } class B extends A {} new B(3, 4).s`, 7},
		{"derived adds own field in ctor", `class A { constructor() { this.a = 1; } } class B extends A { constructor() { super(); this.b = 2; } } var o = new B(); o.a * 10 + o.b`, 12},

		// this-from-super: derived field initializers run after super() and see super-set state.
		{"derived field after super", `class A { constructor() { this.a = 5; } } class B extends A { b = this.a + 1; } new B().b`, 6},
		{"derived field with explicit ctor", `class A { constructor() { this.a = 3; } } class B extends A { b = 10; constructor() { super(); this.c = this.b + this.a; } } new B().c`, 13},

		// Static inheritance (the constructor object's own prototype chain).
		{"inherited static method", `class A { static s() { return 42; } } class B extends A {} B.s()`, 42},
		{"super in static method", `class A { static s() { return 5; } } class B extends A { static s() { return super.s() + 1; } } B.s()`, 6},
		{"inherited static field", `class A { static x = 9; } class B extends A {} B.x`, 9},

		// super.prop write: inherited setter fires with this; else an own data property of this.
		{"super.prop = own", `class A {} class B extends A { m() { super.foo = 9; return this.foo; } } new B().m()`, 9},
		{"super.prop = inherited setter", `class A { set v(x) { this._v = x * 2; } } class B extends A { m() { super.v = 5; return this._v; } } new B().m()`, 10},

		// super.prop read resolves on the super prototype (not the instance).
		{"super.prop read from proto", `class A { get g() { return 8; } } class B extends A { m() { return super.g; } } new B().m()`, 8},

		// return-override from a derived constructor.
		{"derived ctor object return", `class A {} class B extends A { constructor() { super(); return { v: 99 }; } } new B().v`, 99},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

func TestRunClassExtendsBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"instanceof base", `class A {} class B extends A {} new B() instanceof A`, true},
		{"instanceof derived", `class A {} class B extends A {} new B() instanceof B`, true},
		{"prototype chain linked", `class A {} class B extends A {} Object.getPrototypeOf(B.prototype) === A.prototype`, true},
		{"static chain linked", `class A {} class B extends A {} Object.getPrototypeOf(B) === A`, true},

		// this-from-super TDZ and once-only semantics.
		{"this before super throws", `class A {} class B extends A { constructor() { this.x = 1; super(); } } var t = false; try { new B(); } catch (e) { t = e instanceof ReferenceError; } t`, true},
		{"super twice throws", `class A {} class B extends A { constructor() { super(); super(); } } var t = false; try { new B(); } catch (e) { t = e instanceof ReferenceError; } t`, true},
		{"derived returns before super throws", `class A {} class B extends A { constructor() {} } var t = false; try { new B(); } catch (e) { t = e instanceof ReferenceError; } t`, true},
		// extends null: the super-constructor is %Function.prototype%, which is not a constructor, so super() throws a TypeError
		{"extends null super throws TypeError", `class C extends null { constructor() { super(); } } var t = false; try { new C(); } catch (e) { t = e instanceof TypeError; } t`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

// Private fields (#x) + the brand check (#x in obj).
func TestRunClassPrivate(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"read private field", `class C { #x = 5; get() { return this.#x; } } new C().get()`, 5},
		{"write private field", `class C { #x = 1; set(v) { this.#x = v; } get() { return this.#x; } } var c = new C(); c.set(9); c.get()`, 9},
		{"private no init then set", `class C { #x; init() { this.#x = 7; return this.#x; } } new C().init()`, 7},
		{"private compound assign", `class C { #x = 10; inc() { this.#x += 5; return this.#x; } } new C().inc()`, 15},
		{"private logical assign", `class C { #x = 0; m() { this.#x ||= 8; return this.#x; } } new C().m()`, 8},
		{"two private fields", `class C { #a = 1; #b = 2; sum() { return this.#a * 10 + this.#b; } } new C().sum()`, 12},
		{"private field init sees earlier private", `class C { #a = 3; #b = this.#a + 1; getb() { return this.#b; } } new C().getb()`, 4},
		{"private set in ctor", `class C { #x = 0; constructor(v) { this.#x = v; } get() { return this.#x; } } new C(42).get()`, 42},
		{"private of another same-class instance", `class C { #x = 0; constructor(v) { this.#x = v; } add(o) { return this.#x + o.#x; } } new C(3).add(new C(4))`, 7},
		{"private inherited via base", `class A { #x = 5; getx() { return this.#x; } } class B extends A {} new B().getx()`, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

// Private methods (#m), stored on the prototype and resolved by a chain walk.
func TestRunClassPrivateMethods(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"private method call", `class C { #m() { return 7; } go() { return this.#m(); } } new C().go()`, 7},
		{"private method uses this", `class C { constructor() { this.v = 5; } #m() { return this.v * 2; } go() { return this.#m(); } } new C().go()`, 10},
		{"private method args", `class C { #add(a, b) { return a + b; } go() { return this.#add(3, 4); } } new C().go()`, 7},
		{"private method calls private method", `class C { #a() { return 1; } #b() { return this.#a() + 10; } go() { return this.#b(); } } new C().go()`, 11},
		{"private method + private field", `class C { #v = 3; #m() { return this.#v * 4; } go() { return this.#m(); } } new C().go()`, 12},
		{"static private method", `class C { static #m() { return 42; } static go() { return C.#m(); } } C.go()`, 42},
		{"private method on another instance", `class C { #v = 0; constructor(x) { this.#v = x; } sum(o) { return this.#get() + o.#get(); } #get() { return this.#v; } } new C(3).sum(new C(4))`, 7},
		{"inherited private method", `class A { #m() { return 9; } use() { return this.#m(); } } class B extends A {} new B().use()`, 9},
		{"private method shared across instances", `class C { #m() { return 1; } go() { return this.#m; } } var a = new C(), b = new C(); a.go() === b.go() ? 1 : 0`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

// Private accessors (get/set #x) — stored on the prototype as a PropPrivate accessor entry.
func TestRunClassPrivateAccessors(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"private getter", `class C { #v = 5; get #x() { return this.#v * 2; } go() { return this.#x; } } new C().go()`, 10},
		{"private setter", `class C { #v = 0; set #x(n) { this.#v = n + 1; } go(n) { this.#x = n; return this.#v; } } new C().go(4)`, 5},
		{"private get+set", `class C { #v = 0; get #x() { return this.#v; } set #x(n) { this.#v = n * 3; } go(n) { this.#x = n; return this.#x; } } new C().go(2)`, 6},
		{"private getter compound", `class C { #v = 10; get #x() { return this.#v; } set #x(n) { this.#v = n; } go() { this.#x += 5; return this.#v; } } new C().go()`, 15},
		{"static private accessor", `class C { static #v = 7; static get #x() { return C.#v; } static go() { return C.#x; } } C.go()`, 7},
		{"inherited private accessor", `class A { #v = 3; get #x() { return this.#v; } use() { return this.#x; } } class B extends A {} new B().use()`, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

func TestRunClassPrivateMethodBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"#m in instance", `class C { #m() {} has(o) { return #m in o; } } var c = new C(); c.has(c)`, true},
		{"#m not in plain object", `class C { #m() {} has(o) { return #m in o; } } new C().has({})`, false},
		{"private method TypeError on wrong object", `class C { #m() { return 1; } call(o) { return o.#m(); } } var t = false; try { new C().call({}); } catch (e) { t = e instanceof TypeError; } t`, true},
		{"private method not enumerable", `class C { #m() {} } Object.getOwnPropertyNames(C.prototype).length === 1`, true}, // only "constructor"
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestRunClassPrivateBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"brand present", `class C { #x = 1; has(o) { return #x in o; } } var c = new C(); c.has(c)`, true},
		{"brand absent on plain object", `class C { #x = 1; has(o) { return #x in o; } } new C().has({})`, false},
		{"brand absent on other class", `class C { #x = 1; has(o) { return #x in o; } } class D { #x = 1; } new C().has(new D())`, false},
		{"TypeError on missing brand", `class C { #x = 1; get(o) { return o.#x; } } var t = false; try { new C().get({}); } catch (e) { t = e instanceof TypeError; } t`, true},
		{"invisible to Object.keys", `class C { #x = 1; pub = 2; } Object.keys(new C()).length === 1`, true},
		{"invisible to getOwnPropertyNames", `class C { #x = 1; pub = 2; } Object.getOwnPropertyNames(new C()).length === 1`, true},
		{"not reachable via string key", `class C { #x = 5; get() { return this["#x"]; } } new C().get() === undefined`, true},
		{"invisible to for-in", `class C { #x = 1; } var n = 0; var c = new C(); for (var k in c) n++; n === 0`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

func TestRunClassBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"instanceof", `class C {} new C() instanceof C`, true},
		{"constructor backlink", `class C {} new C().constructor === C`, true},
		{"prototype method shared", `class C { m() {} } var a = new C(), b = new C(); a.m === b.m`, true},
		{"typeof instance is object", `class C {} typeof new C() === "object"`, true},
		{"typeof class is function", `class C {} typeof C === "function"`, true},

		// Exact member attributes: methods are writable + configurable but NOT enumerable.
		{"method not enumerable", `class C { m() {} } Object.getOwnPropertyDescriptor(C.prototype, "m").enumerable`, false},
		{"method writable", `class C { m() {} } Object.getOwnPropertyDescriptor(C.prototype, "m").writable`, true},
		{"method configurable", `class C { m() {} } Object.getOwnPropertyDescriptor(C.prototype, "m").configurable`, true},
		{"getter not enumerable", `class C { get x() { return 1; } } Object.getOwnPropertyDescriptor(C.prototype, "x").enumerable`, false},
		{"static method not enumerable", `class C { static s() {} } Object.getOwnPropertyDescriptor(C, "s").enumerable`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}

// TestClassMethodDefineOwn checks class methods install via [[DefineOwnProperty]] (OpDefineMethod),
// so a member overrides the constructor's auto-created non-writable own props — and the method
// attributes stay {writable, configurable, non-enumerable}.
func TestClassMethodDefineOwn(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"static name() overrides .name", `class C { static name() { return 1; } }; typeof C.name === "function"`, true},
		{"static length() overrides .length", `class C { static length() {} }; typeof C.length === "function"`, true},
		{"plain class .name unchanged", `class C { m(){} static s(){} }; C.name === "C"`, true},
		{"method non-enumerable", `class C { m(){} }; C.prototype.propertyIsEnumerable("m") === false`, true},
		{"method writable+configurable", `class C { m(){} }; var d = Object.getOwnPropertyDescriptor(C.prototype, "m"); d.writable && d.configurable && !d.enumerable`, true},
		{"static name still non-writable for default", `class C {}; Object.getOwnPropertyDescriptor(C, "name").writable === false`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := runClass(t, tc.src), value.Bool(tc.want); got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}
