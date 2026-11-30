package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// `new F()` on the lowered tiers: vm.construct drives a base ctor natively when the callee has
// usable vcode.
//
// A derived ctor is refused, and that is load-bearing: its `this` is unbound until super() binds it,
// so readThis yields Missing and the TDZ arm goes live. The SUPERCALL lowering bail is not a
// sufficient guard, because a derived ctor without super() lowers fine and throws at runtime.
// TestConstructRefusesDerived pins that.
func TestConstructNative(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      value.Value
	}{
		{"ordinary fn ctor", `(function(){ function F(a){ this.x = a * 2 } return (new F(21)).x })()`, value.Number(42)},
		{"base class ctor", `(function(){ class C { constructor(a){ this.x = a + 1 } } return (new C(41)).x })()`, value.Number(42)},
		// An explicit object return overrides the instance; a primitive return does not.
		{"object return overrides", `(function(){ function F(){ this.x = 1; return {x: 9} } return (new F()).x })()`, value.Number(9)},
		{"primitive return ignored", `(function(){ function F(){ this.x = 7; return 123 } return (new F()).x })()`, value.Number(7)},
		// The prototype chain must be the constructor's, not Object.prototype.
		{"proto is the ctor's", `(function(){ class C { constructor(){ this.x = 1 } m(){ return 5 } } return (new C()).m() })()`, value.Number(5)},
		// Class instance-field initializers run before the body.
		{"field init runs first", `(function(){ class C { y = 10; constructor(){ this.x = this.y + 1 } } return (new C()).x })()`, value.Number(11)},
		// new.target inside a base ctor is the constructor itself — the fourth metadata slot has to
		// carry the real value here, not the undefined a plain call gets.
		{"new.target is the ctor", `(function(){ function F(){ this.ok = (new.target === F) ? 1 : 0 } return (new F()).ok })()`, value.Number(1)},
		{"class new.target is the class", `(function(){ class C { constructor(){ this.ok = (new.target === C) ? 1 : 0 } } return (new C()).ok })()`, value.Number(1)},
		// Constructed in a loop: the ctor becomes hot and the direct-call stub warms around it.
		{"hot construct loop", `(function(){ function F(i){ this.v = i } var t = 0; for (var i = 0; i < 50; i = i + 1) { t = t + (new F(i)).v } return t })()`, value.Number(1225)},
		// A ctor that itself constructs — two construct frames stacked.
		{"nested construct", `(function(){ function A(v){ this.v = v } function B(v){ this.a = new A(v); this.v = this.a.v + 1 } return (new B(5)).v })()`, value.Number(6)},
		// A throwing ctor still propagates, and the handler state unwinds cleanly.
		{"throwing ctor", `(function(){ function F(){ throw new TypeError("x") } var n = 0; try { new F() } catch (e) { n = e instanceof TypeError ? 1 : 2 } return n })()`, value.Number(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			bc, nat := run(), run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// The bytecode tier must not compile or run machine code for `new`.
//
// nativeCalleeCf compiles from vcode whatever the configured tier, so the native construct path is
// gated on vm.useNative explicitly; otherwise the bytecode leg of every tri-tier comparison would
// run compiled code and compare against itself.
func TestConstructBytecodeTierStaysBytecode(t *testing.T) {
	const src = `(function(){ function F(a){ this.x = a * 2 } var t = 0;
		for (var i = 0; i < 5; i = i + 1) { t = t + (new F(i)).x } return t })()`
	p := compileProgram(t, src)
	ctor := -1
	for i := range p.Funcs {
		if p.Funcs[i].Name == "F" {
			ctor = i
		}
	}
	if ctor < 0 {
		t.Fatal("constructor not found")
	}
	v := New(mem.New(1<<22, 1<<16)) // no WithNative
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if got != value.Number(20) {
		t.Fatalf("got %v, want 20", got)
	}
	if v.nativeFn(ctor) != nil {
		t.Fatalf("the BYTECODE tier compiled and ran fn%d as native code — construct's native path is not gated on useNative", ctor)
	}
}

// The native construct path must actually RUN — tri-tier agreement is satisfied by a silent
// fallback to bytecode, so assert the driver resolved the constructor as a native callee.
func TestConstructActuallyRunsNative(t *testing.T) {
	const src = `(function(){ function F(a){ this.x = a * 2 } var t = 0;
		for (var i = 0; i < 30; i = i + 1) { t = t + (new F(i)).x } return t })()`
	p := compileProgram(t, src)
	ctor := -1
	for i := range p.Funcs {
		if p.Funcs[i].Name == "F" {
			ctor = i
		}
	}
	if ctor < 0 {
		t.Fatal("constructor not found")
	}
	v := New(mem.New(1<<22, 1<<16), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatal(err)
	}
	if got != value.Number(870) {
		t.Fatalf("got %v, want 870", got)
	}
	if v.nativeFn(ctor) == nil {
		t.Fatalf("constructor fn%d never ran natively — construct fell back to bytecode", ctor)
	}
}

// A DERIVED constructor must NOT take the native construct path, whether or not it calls super().
// The one without super() is the dangerous shape: it lowers fine (no OpSuperCall to bail on) and its
// `this` is Missing for the whole body.
func TestConstructRefusesDerived(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      value.Value
	}{
		{"derived with super", `(function(){ class A { constructor(v){ this.v = v } } class B extends A { constructor(v){ super(v + 1) } } return (new B(41)).v })()`, value.Number(42)},
		{"derived without super throws", `(function(){ class A {} class B extends A { constructor(){ } } var n = 0; try { new B() } catch (e) { n = 1 } return n })()`, value.Number(1)},
		{"derived reads this after super", `(function(){ class A { constructor(){ this.a = 1 } } class B extends A { constructor(){ super(); this.b = this.a + 1 } } return (new B()).b })()`, value.Number(2)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			for _, opts := range [][]Option{nil, {WithNative()}} {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				if got != tc.want {
					t.Fatalf("%T: got %v, want %v", opts, got, tc.want)
				}
			}
		})
	}
}
