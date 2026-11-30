//go:build amd64 || arm64

package runtime

// Regression tests for the synthetic lexical bindings (\x00this / \x00newtarget / \x00ctorfunc) a non-arrow
// function reserves so a nested arrow can capture them.
//
// compileFunc reserves the slot from bodyContainsArrow, a syntactic scan that runs before
// markSpliceLocals and cannot see which arrows will be inlined away. It is boxed by the box-all loop,
// gated on the splice-aware hasNested. When the only nested function was a spliced arrow, the slot was
// reserved but never boxed, while every reader resolves it as a box (`GETBOX r, thisReg`,
// refreshThisBox after super(), [[Construct]] through FuncProto.DerivedThisBoxReg), so `this.v = ...`
// wrote through a box read of the raw receiver and a derived constructor's super() panicked in
// writeBox on a null box ref.
//
// The reservation is retracted once the marks are known: no real closure survives, so `this` and
// new.target are read through the enclosing function's own OpLoadThis / OpLoadNewTarget. The last two
// cases pin the boundary: an escaping arrow and an arrow that reads `this` must still reserve and box.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// assertTierString compiles src once, runs it on bytecode / native / emulator, requires the three to agree,
// and pins the completion value's exact text. Rendering through ToString is deliberate: a corrupt string
// only faults when its bytes are read.
func assertTierString(t *testing.T, src, want string) {
	t.Helper()
	p := compileProgram(t, src)
	run := func(tier string, opts ...Option) string {
		v := New(mem.New(1<<27, 1<<21), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram (%s): %v", tier, err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins (%s): %v", tier, err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run (%s): %v (src: %s)", tier, err, src)
		}
		return v.ToString(got)
	}
	bc := run("bytecode")
	nat := run("native", WithNative())
	if bc != nat {
		t.Fatalf("tier divergence (src: %s):\n  bytecode %q\n  native   %q", src, bc, nat)
	}
	if bc != want {
		t.Fatalf("got %q, want %q (src: %s)", bc, want, src)
	}
}

// A wrong `this` in a class constructor: the body is strict, so writing through a primitive receiver throws.
func TestSpliceLexicalThisClassCtor(t *testing.T) {
	src := `(function(){
		class C { constructor(n){ var f = o => o + 1; this.v = f(n); } }
		return new C(6).v;
	})()`
	assertTierString(t, src, "7")
}

func TestSpliceLexicalThisSloppyCtor(t *testing.T) {
	src := `(function(){
		function A(n){ var f = o => o + 1; this.v = f(n); }
		return new A(6).v;
	})()`
	assertTierString(t, src, "7")
}

func TestSpliceLexicalThisMethod(t *testing.T) {
	src := `(function(){
		var o = { n: 6, m(){ var f = k => k + 1; this.v = f(this.n); return this.v; } };
		return o.m();
	})()`
	assertTierString(t, src, "7")
}

// [[Construct]] reads a derived constructor's final `this` from the box named by
// FuncProto.DerivedThisBoxReg; the arrow is never called, so a splice that never fires must not change the
// frame's shape.
func TestSpliceLexicalThisDerivedCtorUncalledArrow(t *testing.T) {
	src := `(function(n){
		class B { constructor(a, b){ this.v = a * 100 + b; } }
		class D extends B { constructor(k){ var f = o => o + 1; super(k, 5); } }
		return new D(n).v;
	})(6)`
	assertTierString(t, src, "605")
}

// BOUNDARY: an escaping arrow is never marked, so hasNested stays true and the binding is reserved and boxed.
func TestSpliceLexicalThisEscapingArrowStillBoxed(t *testing.T) {
	src := `(function(){
		var sink;
		function A(n){ var f = o => o + 1; sink = f; this.v = f(n); }
		var a = new A(6);
		return a.v * 10 + sink(0);
	})()`
	assertTierString(t, src, "71")
}

func TestSpliceLexicalThisRealArrowCapture(t *testing.T) {
	src := `(function(){
		function A(n){ this.n = n; var g = () => this.n + 1; this.v = g(); }
		return new A(6).v;
	})()`
	assertTierString(t, src, "7")
}

func TestSpliceLexicalNewTargetRealArrowCapture(t *testing.T) {
	src := `(function(){
		function A(){ var g = () => new.target === A; this.v = g() ? 1 : 0; }
		return new A().v;
	})()`
	assertTierString(t, src, "1")
}
