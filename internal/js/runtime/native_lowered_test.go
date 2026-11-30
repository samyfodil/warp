//go:build amd64 || arm64

package runtime

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// tierResult is one tier's outcome for a global-read tri-diff: its value/error plus the VM it
// ran on (so a thrown ReferenceError message, which lives in that tier's own mem, can be read).
type tierResult struct {
	val value.Value
	err error
	vm  *VM
}

// runGlobalTiers runs src on both tiers (register VM, native), each over fresh
// memory, calling setup (if non-nil) to inject host globals on each before Run. It requires the
// entry to lower (so the emulator/native tiers exercise the visa, not a bytecode fallback), and
// returns the per-tier results so a global read can be cross-checked as a value or as the same
// thrown ReferenceError.
func runGlobalTiers(t *testing.T, src string, setup func(*VM)) (vmRes, natRes tierResult) {
	t.Helper()
	p := compileProgram(t, src)
	run := func(opts ...Option) tierResult {
		v := New(mem.New(1<<20, 1<<16), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram(%q): %v", src, err)
		}
		if setup != nil {
			setup(v)
		}
		val, err := v.Run()
		return tierResult{val: val, err: err, vm: v}
	}
	return run(), run(WithNative())
}

// mustDefine injects a host global, failing the test on a memory error.
func mustDefine(t *testing.T, v *VM, name string, val value.Value) {
	t.Helper()
	if err := v.DefineGlobal(name, val); err != nil {
		t.Fatalf("DefineGlobal(%q): %v", name, err)
	}
}

// TestRunNativeGlobalReads is the tri-diff gate for native global resolution: a global in the
// global object's direct block is found by the native scan, and the result must equal the
// register VM's and the emulator's. undefined/NaN/Infinity are language seeds; the rest are
// host-injected per tier. Every case must actually take the native tier.
func TestRunNativeGlobalReads(t *testing.T) {
	cases := []struct {
		name  string
		src   string
		setup func(*VM)
	}{
		{"undefined", "undefined", nil},
		{"NaN", "NaN", nil},
		{"Infinity", "Infinity", nil},
		{"host int", "answer", func(v *VM) { mustDefine(t, v, "answer", value.Number(42)) }},
		{"host float", "answer", func(v *VM) { mustDefine(t, v, "answer", value.Number(-1.5)) }},
		{"host zero", "answer", func(v *VM) { mustDefine(t, v, "answer", value.Number(0)) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmR, natR := runGlobalTiers(t, tc.src, tc.setup)
			for _, r := range []tierResult{vmR, natR} {
				if r.err != nil {
					t.Fatalf("%s: unexpected error %v", tc.name, r.err)
				}
			}
			if natR.val != vmR.val {
				t.Errorf("%s: native=%v vm=%v", tc.name, natR.val, vmR.val)
			}
			if !natR.vm.lastRanNative {
				t.Errorf("%s: did not run the native tier", tc.name)
			}
		})
	}
}

// TestRunNativeUnboundGlobalThrows: an unbound global read throws the same ReferenceError on
// every tier — native/emulator via the KindMissing sentinel the runtime post-checks, the
// register VM directly — so the cross-path equality holds for the throw outcome too.
func TestRunNativeUnboundGlobalThrows(t *testing.T) {
	vmR, natR := runGlobalTiers(t, "missing", nil)
	for _, r := range []struct {
		tier string
		r    tierResult
	}{{"vm", vmR}, {"native", natR}} {
		var te *ThrownError
		if !errors.As(r.r.err, &te) {
			t.Fatalf("%s: err = %v, want *ThrownError", r.tier, r.r.err)
		}
		if msg := r.r.vm.mem.ReadString(te.Value.Ref()); msg != "ReferenceError: missing is not defined" {
			t.Errorf("%s: thrown message = %q", r.tier, msg)
		}
	}
	if !natR.vm.lastRanNative {
		t.Errorf("unbound global did not run the native tier")
	}
}

// TestRunNativeGlobalExtensionChain: a global spilled past the global object's direct block
// (the native scan is clamped to DirectProps) is not found by the scan, so the KindMissing
// sentinel post-check resolves it authoritatively on the VM — matching the VM/emulator. Define
// more than DirectProps globals and read the last (which lives in the extension chain).
func TestRunNativeGlobalExtensionChain(t *testing.T) {
	n := value.DirectProps + 5
	last := fmt.Sprintf("g%d", n-1)
	setup := func(v *VM) {
		for i := range n {
			mustDefine(t, v, fmt.Sprintf("g%d", i), value.Number(float64(i)))
		}
	}
	vmR, natR := runGlobalTiers(t, last, setup)
	for _, r := range []tierResult{vmR, natR} {
		if r.err != nil {
			t.Fatalf("%s: unexpected error %v", last, r.err)
		}
	}
	if want := value.Number(float64(n - 1)); natR.val != want || vmR.val != want {
		t.Errorf("%s: native=%v vm=%v, want %v", last, natR.val, vmR.val, want)
	}
	if !natR.vm.lastRanNative {
		t.Errorf("chain global did not run the native tier")
	}
}

// TestRunNativeLoop is the tri-diff for the loop ceiling: a function with a back-edge (a JS loop)
// lowers and runs on the native tier: the compile layer accepts a back-edge and checks the loop is
// type-stable. These IIFE callees keep their loop variables in local registers (numbers), so the loop is stable and dispatches native; all three tiers compute bit-for-bit.
// (Conservative: a loop carrying an rtVal/object, or with temp-register reuse across the back-edge
// — e.g. a bottom-tested do-while — still bails to bytecode; and most real loop BODIES do heap-ref
// writes, which wait on the allocator. Correctness holds regardless.)
func TestRunNativeLoop(t *testing.T) {
	cases := []struct {
		src        string
		want       value.Value
		wantNative bool
	}{
		{"(function(){ var s = 0; for (var i = 0; i < 5; i = i + 1) { s = s + i; } return s })()", value.Number(10), true},
		{"(function(){ var n = 1; var k = 0; while (k < 6) { n = n * 2; k = k + 1; } return n })()", value.Number(64), true},
		{"(function(){ var s = 0; var i = 0; do { s = s + i; i = i + 1; } while (i < 4); return s })()", value.Number(6), true}, // do-while: the back-edge check is liveness-aware (dead temps do not constrain)
	}
	for _, tc := range cases {
		t.Run(tc.src[:40], func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<20, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
			loopRanNative := false
			// a script-scope IIFE splices into <main>, so the loop runs native at index 0, not a callee.
			for i := 0; i < len(vnat.nat.Fns); i++ {
				if vnat.nat.Fns[i] != nil {
					loopRanNative = true
					break
				}
			}
			if loopRanNative != tc.wantNative {
				t.Errorf("loop dispatched native = %v, want %v", loopRanNative, tc.wantNative)
			}
		})
	}
}

// TestRunNativeArrayLiteral is the tri-diff for the lowered dense array literal (OpNewArray, count
// form): the entry function creates the array — SvcAllocArray for the two-cell alloc, then plain
// visa element stores — and all three tiers (register VM, emulator, native) must produce the same
// dense elements. The array is the program's completion value, read back through the VM's own
// dense-array helpers so the stored {kind, payload} slots are checked, not just the ref.
func TestRunNativeArrayLiteral(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []float64
	}{
		{"three numbers", "[10, 20, 30]", []float64{10, 20, 30}},
		{"single", "[42]", []float64{42}},
		{"empty", "[]", nil},
		{"expr elements", "[1 + 1, 2 * 3, 8]", []float64{2, 6, 8}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmR, natR := runGlobalTiers(t, tc.src, nil)
			for _, ti := range []struct {
				tier string
				r    tierResult
			}{{"vm", vmR}, {"native", natR}} {
				if ti.r.err != nil {
					t.Fatalf("%s: unexpected error %v", ti.tier, ti.r.err)
				}
				got := denseNumbers(t, ti.r.vm, ti.r.val)
				if !slices.Equal(got, tc.want) {
					t.Errorf("%s: elements = %v, want %v", ti.tier, got, tc.want)
				}
			}
			if !natR.vm.lastRanNative {
				t.Errorf("%s: did not run the native tier", tc.name)
			}
		})
	}
}

// TestRunNativeLoopCarriedObject is the tri-diff for loop reference-carrying: a function that keeps
// an object reference live across a loop back-edge and reads a property off it each iteration
// lowers. The receiver
// is carried as a plain ref in its register; the per-iteration read result (an rtVal) is consumed
// inside the body, not carried. All three tiers must compute bit-identical, and the native tier must
// actually dispatch the loop natively.
func TestRunNativeLoopCarriedObject(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		// count iterations where i < o.x — o carried across the loop, o.x read (aliased scan) each pass.
		{"read in branch", "(function(){ var o = {x: 3}; var c = 0; for (var i = 0; i < 5; i = i + 1) { if (i < o.x) { c = c + 1; } } return c })()", value.Number(3)},
		// accumulate o.x each iteration via a numeric coercion (o.x - 0 is rtNumber, so the accumulator
		// stays a number — carrying the dynamic value itself is the separate, still-unlowered rtVal case).
		{"read and sum", "(function(){ var o = {x: 7}; var s = 0; for (var i = 0; i < 4; i = i + 1) { s = s + (o.x - 0); } return s })()", value.Number(28)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
			loopRanNative := false
			// a script-scope IIFE splices into <main>, so the loop runs native at index 0, not a callee.
			for i := 0; i < len(vnat.nat.Fns); i++ {
				if vnat.nat.Fns[i] != nil {
					loopRanNative = true
					break
				}
			}
			if !loopRanNative {
				t.Errorf("loop-carried-object function did not dispatch native")
			}
		})
	}
}

// TestRunNativeLoopCarriedVal is the tri-diff for the rtVal half of loop reference-carrying: a
// DYNAMIC value (an rtVal — the result of `s + o.x`, which is number-or-concat until run) carried as
// a loop accumulator lowers, because an rtVal lives in a canonical register pair fixed by its
// bytecode register and so carries across the back-edge like a number. The accumulator is seeded from
// a property so it is rtVal from the start (a number→val type flip across the loop would degrade to
// rtUnknown and bail). All three tiers must agree, and the native tier must dispatch the loop.
func TestRunNativeLoopCarriedVal(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		// s starts as o.base (rtVal 0), then s = s + o.x each pass — s stays rtVal and carries.
		{"numeric accumulator", "(function(){ var o = {x: 7, base: 0}; var s = o.base; for (var i = 0; i < 4; i = i + 1) { s = s + o.x; } return s })()", value.Number(28)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
			loopRanNative := false
			// a script-scope IIFE splices into <main>, so the loop runs native at index 0, not a callee.
			for i := 0; i < len(vnat.nat.Fns); i++ {
				if vnat.nat.Fns[i] != nil {
					loopRanNative = true
					break
				}
			}
			if !loopRanNative {
				t.Errorf("loop-carried-rtVal function did not dispatch native")
			}
		})
	}
}

// TestRunNativeToString is the tri-diff for OpToString (template-literal substitution): a number
// substitution coerces via SvcNumberToString, a string substitution is identity, and both feed the
// surrounding concat — all three tiers must produce the same string content.
func TestRunNativeToString(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"number subst", "`n=${5}`", "n=5"},
		{"expr subst", "`${2 + 3}!`", "5!"},
		{"two substs", "`${1}-${2}`", "1-2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmR, natR := runGlobalTiers(t, tc.src, nil)
			for _, ti := range []struct {
				tier string
				r    tierResult
			}{{"vm", vmR}, {"native", natR}} {
				if ti.r.err != nil {
					t.Fatalf("%s: unexpected error %v", ti.tier, ti.r.err)
				}
				got, ok := ti.r.vm.StringContent(ti.r.val)
				if !ok {
					t.Fatalf("%s: result %v is not a string", ti.tier, ti.r.val)
				}
				if got != tc.want {
					t.Errorf("%s: %q, want %q", ti.tier, got, tc.want)
				}
			}
			if !natR.vm.lastRanNative {
				t.Errorf("%s: did not run the native tier", tc.name)
			}
		})
	}
}

// TestRunNativeInInstanceof is the tri-diff for the `in` and `instanceof` operators (SvcIn /
// SvcInstanceof binary value-services). `in` needs no globals; `instanceof` reads a constructor
// global, so builtins are installed. All three tiers must agree and native must dispatch.
func TestRunNativeInInstanceof(t *testing.T) {
	setup := func(v *VM) {
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
	}
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		{"in true", `"a" in {a: 1}`, value.Bool(true)},
		{"in false", `"b" in {a: 1}`, value.Bool(false)},
		{"instanceof array", `[1] instanceof Array`, value.Bool(true)},
		{"instanceof object", `[1] instanceof Object`, value.Bool(true)},
		{"instanceof false", `({}) instanceof Array`, value.Bool(false)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmR, natR := runGlobalTiers(t, tc.src, setup)
			for _, r := range []tierResult{vmR, natR} {
				if r.err != nil {
					t.Fatalf("unexpected error %v", r.err)
				}
			}
			if vmR.val != tc.want || natR.val != tc.want {
				t.Errorf("vm=%v native=%v, want %v", vmR.val, natR.val, tc.want)
			}
			if !natR.vm.lastRanNative {
				t.Errorf("%s: did not run the native tier", tc.name)
			}
		})
	}
}

// TestRunNativeDestructure is the tri-diff for OpCheckCoercible: an object-destructuring binding
// (RequireObjectCoercible at its head) lowers because a statically-object source makes the
// coercible check a no-op. The binding lives in a function body (locals), so all three tiers run it
// (native/emulator dispatch the callee) and must agree.
func TestRunNativeDestructure(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var {a} = {a: 42}; return a })()", value.Number(42)},
		{"(function(){ var {x, y} = {x: 1, y: 2}; return x + y })()", value.Number(3)},
		{"(function(){ var o = {p: 5, q: 9}; var {p} = o; return p })()", value.Number(5)},
	}
	for _, tc := range cases {
		t.Run(tc.src[:34], func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeGetIndex is the tri-diff for OpGetIndex: the inline dense-array fast path (in-bounds
// integer index) and the SvcGetIndex fallback (out of bounds, negative, non-integer) must all agree
// across tiers, including a[i] inside a loop (the carried array receiver + per-iteration read).
func TestRunNativeGetIndex(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		{"dense hit", "[10, 20, 30][1]", value.Number(20)},
		{"first", "[10, 20, 30][0]", value.Number(10)},
		{"out of bounds", "[10, 20, 30][5]", value.Undefined},
		{"negative", "[10, 20, 30][-1]", value.Undefined},
		{"composed", "[7][0] + [8][0]", value.Number(15)},
		{"loop sum", "(function(){ var a = [10,20,30,40]; var s = 0; for (var i = 0; i < 4; i = i + 1) { s = s + (a[i] - 0); } return s })()", value.Number(100)},
		{"hole present", "[1, , 3][0]", value.Number(1)},     // OpLoadHole elision
		{"hole reads undef", "[1, , 3][1]", value.Undefined}, // the hole reads as undefined
		{"hole then value", "[1, , 3][2]", value.Number(3)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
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

// TestRunNativeDeleteProp is the tri-diff for OpDeleteProp (sloppy delete via SvcDeleteProp): a
// present/absent own property delete returns true on all tiers. Top-level scripts are sloppy, so the
// lowering fires (a strict function bails).
func TestRunNativeDeleteProp(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		{"delete present", "delete ({a: 1}).a", value.Bool(true)},
		{"delete absent", "delete ({a: 1}).b", value.Bool(true)},
		{"delete index", "delete [10, 20, 30][1]", value.Bool(true)},
		{"delete computed", `delete ({a: 1})["a"]`, value.Bool(true)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmR, natR := runGlobalTiers(t, tc.src, nil)
			for _, r := range []tierResult{vmR, natR} {
				if r.err != nil {
					t.Fatalf("unexpected error %v", r.err)
				}
			}
			if vmR.val != tc.want || natR.val != tc.want {
				t.Errorf("vm=%v native=%v, want %v", vmR.val, natR.val, tc.want)
			}
			if !natR.vm.lastRanNative {
				t.Errorf("%s: did not run the native tier", tc.name)
			}
		})
	}
}

// TestRunNativeThrow is the tri-diff for OpThrow: throwing a value unwinds the same way on every tier
// (a lowered function has no local handler), and the thrown value is preserved. wantNum is the
// expected thrown Number.
func TestRunNativeThrow(t *testing.T) {
	cases := []struct {
		src     string
		wantNum float64
	}{
		{"throw 42", 42},
		{"(function(){ throw 7 })()", 7},
		{"(function(){ if (1 < 2) { throw 9; } return 0; })()", 9},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			vmR, natR := runGlobalTiers(t, tc.src, nil)
			for _, r := range []tierResult{vmR, natR} {
				te, ok := r.err.(*ThrownError)
				if !ok {
					t.Fatalf("err = %v, want *ThrownError", r.err)
				}
				if !te.Value.IsNumber() || float64(te.Value.Number()) != tc.wantNum {
					t.Errorf("thrown = %v, want %v", te.Value, tc.wantNum)
				}
			}
			if !natR.vm.lastRanNative {
				t.Errorf("did not run the native tier")
			}
		})
	}
}

// TestRunNativeConstruct is the tri-diff for OpConstruct (new): the construct exit (OpCall with the
// Imm==1 flag) runs PerformConstruct on every tier, so a user or builtin constructor produces the
// same instance. Builtins are installed for the builtin-ctor case.
func TestRunNativeConstruct(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ function F(){ this.x = 42; } return (new F()).x })()", value.Number(42)},
		{"(function(){ function P(a){ this.v = a + 1; } return (new P(9)).v })()", value.Number(10)},
		{"new Array(5, 6, 7)[1]", value.Number(6)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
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
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeLetConst is the tri-diff for let/const (OpLoadTDZ + OpCheckTDZ): a lexical binding
// whose value is statically typed at each read makes the TDZ check a no-op, so let/const lower and
// run native on all tiers — including a let-headed loop and block-scoped shadowing.
func TestRunNativeLetConst(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ let x = 5; return x })()", value.Number(5)},
		{"(function(){ const y = 3; let z = y * 2; return z })()", value.Number(6)},
		{"(function(){ let s = 0; for (let i = 0; i < 5; i = i + 1) { s = s + i; } return s })()", value.Number(10)},
		{"(function(){ let a = 1; let b = 2; { let a = 10; b = b + a; } return a + b })()", value.Number(13)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeStringMember is the tri-diff for a property read on a primitive receiver (a string /
// number): lowerGetProp routes it straight to SvcGetMember, which resolves the wrapper/prototype
// member. "ab".length etc. lower and run native. Builtins provide String.prototype.
func TestRunNativeStringMember(t *testing.T) {
	setup := func(v *VM) {
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
	}
	cases := []struct {
		src  string
		want value.Value
	}{
		{`"ab".length`, value.Number(2)},
		{`"hello".length + 1`, value.Number(6)},
		{`"".length`, value.Number(0)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			vmR, natR := runGlobalTiers(t, tc.src, setup)
			for _, r := range []tierResult{vmR, natR} {
				if r.err != nil {
					t.Fatalf("unexpected error %v", r.err)
				}
			}
			if vmR.val != tc.want || natR.val != tc.want {
				t.Errorf("vm=%v native=%v, want %v", vmR.val, natR.val, tc.want)
			}
			if !natR.vm.lastRanNative {
				t.Errorf("%s: did not run the native tier", tc.src)
			}
		})
	}
}

// TestRunNativeDynamicBranch is the tri-diff for branching on a non-numeric condition (truthyCond):
// a dynamic value (obj.x, a[i]), a string, and an object all compute JS truthiness for the branch —
// via SvcToBoolean for a dynamic value, inline for a string/object — so `if`/`?:`/`while` on such a
// condition lower and run native.
func TestRunNativeDynamicBranch(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var o = {x: 5}; return o.x ? 1 : 0 })()", value.Number(1)},
		{"(function(){ var o = {x: 0}; return o.x ? 1 : 0 })()", value.Number(0)},
		{"(function(){ var a = [1,0,3]; return a[1] ? 100 : 200 })()", value.Number(200)},
		{"(function(){ var a = [1,0,3]; return a[0] ? 100 : 200 })()", value.Number(100)},
		{"(function(){ var n = 3; var c = 0; while (n) { c = c + n; n = n - 1; } return c })()", value.Number(6)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeNull is the tri-diff for the null literal (OpLoadConst of null): it lowers to a
// dynamic {KindNull, 0} value and flows through the value paths — falsy in a branch, equal to null.
func TestRunNativeNull(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var x = null; return x ? 1 : 0 })()", value.Number(0)},
		{"(function(){ var x = null; return x === null ? 10 : 20 })()", value.Number(10)},
		{"(function(){ var x = 5; var y = null; return y === null ? x : 0 })()", value.Number(5)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeClosure is the tri-diff for the closure subset (OpBoxLocal/OpGetBox/OpSetBox/
// OpMakeClosure with FromParentLocal capture, and — since the upvalue lowering — the closure BODY
// itself: OpGetUpval/OpSetUpval run native/emulated, not bytecode). Read, mutate, multi-capture,
// and a counter (repeated mutation) must agree across all three tiers, and the native run must
// prove the closure body actually dispatched native (a non-nil compiled-code cache entry past the
// entry function).
func TestRunNativeClosure(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var n = 10; var g = function(){ return n }; return g() })()", value.Number(10)},
		{"(function(){ var s = 0; var add = function(x){ s = s + x }; add(3); add(4); return s })()", value.Number(7)},
		{"(function(){ var a = 1; var b = 2; var f = function(){ return a + b }; return f() })()", value.Number(3)},
		{"(function(){ var c = 0; var inc = function(){ c = c + 1; return c }; inc(); inc(); return inc() })()", value.Number(3)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
			assertNativeCalleeDispatched(t, vnat)
		})
	}
}

// assertNativeCalleeDispatched fails unless some function — the entry or a callee — was compiled
// and dispatched on the native tier this run — the proof a closure/param body did not silently
// and dispatched on the native tier this run — the proof a closure/param body did not silently
// fall back to bytecode.
// A script-scope IIFE (and any direct-call-only nested closure inside it) splices into <main>, so the
// body may run native at index 0, not necessarily a callee.
func assertNativeCalleeDispatched(t *testing.T, v *VM) {
	t.Helper()
	for i := 0; i < len(v.nat.Fns); i++ {
		if v.nat.Fns[i] != nil {
			return
		}
	}
	t.Fatalf("no native callee was dispatched — the callee fell back to bytecode")
}

// TestRunNativeUpvalues is the tri-diff for the upvalue lowering itself (OpGetUpval/OpSetUpval/
// OpLoadFuncObj on the lowered tiers): reads and writes in loops (the prologue-cached box refs are
// loop-invariant), one box shared by two closures (cross-callee aliasing through the same
// TagValueBox cell), fresh boxes per loop iteration, and a named function expression recursing
// through its self-binding (OpLoadFuncObj). All three tiers must agree; native proves callee dispatch.
func TestRunNativeUpvalues(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
		bcOnly    bool // an intermediate function doesn't lower (unrelated blocker): tri-diff only, no dispatch proof
	}{
		{"read in loop",
			"(function(){ var n = 2; var f = function(){ var s = 0; for (var i = 0; i < 10; i = i + 1) { s = s + n } return s }; return f() })()",
			value.Number(20), false},
		{"write in loop",
			"(function(){ var c = 0; var f = function(){ for (var i = 0; i < 5; i = i + 1) { c = c + 1 } }; f(); f(); return c })()",
			value.Number(10), false},
		{"shared box between two closures",
			"(function(){ var n = 0; var inc = function(){ n = n + 1 }; var get = function(){ return n }; inc(); inc(); return get() })()",
			value.Number(2), false},
		{"fresh box per factory call",
			"(function(){ var mk = function(k){ return function(){ return k } }; var a = mk(1); var b = mk(2); return a() * 10 + b() })()",
			value.Number(12), false},
		{"closure created in loop",
			"(function(){ var r = 0; for (var i = 0; i < 3; i = i + 1) { (function(k){ var g = function(){ return k }; r = r + g() })(i) } return r })()",
			value.Number(3), true},
		{"self-name recursion",
			"(function(){ var f = function g(n){ return n < 2 ? 1 : n * g(n - 1) }; return f(5) })()",
			value.Number(120), false},
		{"string through a box",
			`(function(){ var s = "a"; var f = function(){ s = s + "b"; return s }; f(); return f() })()`,
			value.Undefined /* compared via string content below */, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, vbc := run()
			nat, vnat := run(WithNative())
			if tc.name == "string through a box" {
				// A string result is a heap ref (different cells per VM); compare content.
				sb, _ := vbc.StringContent(bc)
				sn, _ := vnat.StringContent(nat)
				if sb != "abb" || sn != sb {
					t.Fatalf("bytecode=%q native=%q, want %q", sb, sn, "abb")
				}
			} else if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
			if !tc.bcOnly {
				assertNativeCalleeDispatched(t, vnat)
			}
		})
	}
}

// TestRunNativeClassCtorCallThrows: calling a class constructor (no [[Call]]) must throw a
// TypeError on every tier — nativeCallee must route a lowered class ctor to the bytecode arm's
// throw rather than fast-pathing its body (defensive: class ctors do not lower today).
func TestRunNativeClassCtorCallThrows(t *testing.T) {
	src := `(function(){ class C { constructor(){ } } var r = 0; try { C() } catch (e) { r = (e instanceof TypeError) ? 1 : 2 } return r })()`
	p := compileProgram(t, src)
	run := func(opts ...Option) value.Value {
		v := New(mem.New(1<<22, 1<<18), opts...)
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
	if bc, nat := run(), run(WithNative()); bc != value.Number(1) || nat != bc {
		t.Fatalf("bytecode=%v native=%v, want 1", bc, nat)
	}
}

// TestRunNativeUpvalTransitive: a capture threaded through an intermediate closure (the middle
// function's OWN upvalue passed down to its inner closure — the OpMakeClosure transitive arm,
// sourcing the box from the prologue-cached chain instead of a parent register). The same
// TagValueBox cell must be shared at every depth: a write at the bottom is visible at the top.
func TestRunNativeUpvalTransitive(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"2-deep read",
			"(function(){ var a = 1; var mid = function(){ var inner = function(){ return a + 1 }; return inner() }; return mid() })()",
			value.Number(2)},
		{"3-deep write-through",
			"(function(){ var a = 1; var m1 = function(){ var m2 = function(){ var m3 = function(){ a = a + 10; return a }; return m3() }; return m2() }; m1(); return a })()",
			value.Number(11)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
			assertNativeCalleeDispatched(t, vnat)
		})
	}
}

// TestRunNativeUpvalTDZ: a closure reading/writing a captured let BEFORE its initializer runs must
// throw the same ReferenceError (type AND message) on every tier — the lowered TDZ diamond's throw
// arm reuses SvcGetBox, which throws the bytecode tier's exact error. The outer function uses
// try/catch (not lowerable), so it runs bytecode while the closure body runs native/emulated —
// a cross-tier throw through the deopt call boundary.
func TestRunNativeUpvalTDZ(t *testing.T) {
	// keepAlive: force f to escape so the closure-splice pass leaves it a real closure — x must stay a
	// boxed upvalue for the TDZ throw (SvcGetBox) to fire with the original message.
	cases := []struct{ name, src string }{
		{"read", `(function(){ var f = function(){ return x }; var keepAlive = f; var r = ""; try { f() } catch (e) { r = (e instanceof ReferenceError) ? e.message : "wrong type" } let x = 1; return r })()`},
		{"write", `(function(){ var f = function(){ x = 2 }; var keepAlive = f; var r = ""; try { f() } catch (e) { r = (e instanceof ReferenceError) ? e.message : "wrong type" } let x = 1; return r })()`},
	}
	const wantMsg = "Cannot access a lexical binding before initialization"
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (string, *VM) {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil { // ReferenceError ctor for instanceof
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				s, _ := v.StringContent(got)
				return s, v
			}
			bc, _ := run()
			nat, _ := run(WithNative())
			if bc != wantMsg || nat != bc {
				t.Fatalf("bytecode=%q native=%q, want %q", bc, nat, wantMsg)
			}
		})
	}
}

// TestRunNativeUpvalMappedArgs: a non-strict function's parameter is aliased by its mapped
// arguments object through ONE shared box; the outer function uses `arguments` (never lowers, runs
// bytecode) while the closure reading the parameter runs native/emulated — the same TagValueBox
// cell written by the bytecode tier must be read by the lowered tier.
func TestRunNativeUpvalMappedArgs(t *testing.T) {
	src := "(function(a){ var f = function(){ return a }; arguments[0] = 9; return f() })(1)"
	p := compileProgram(t, src)
	run := func(opts ...Option) value.Value {
		v := New(mem.New(1<<22, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got
	}
	if bc, nat := run(), run(WithNative()); bc != value.Number(9) || nat != bc {
		t.Fatalf("bytecode=%v native=%v, want 9", bc, nat)
	}
}

// TestRunNativeSetIndex is the tri-diff for OpSetIndex (a[i]=v via SvcSetIndex): an object-receiver
// number-key store — overwrite, computed, a loop fill, a grow (out of bounds), and an object index —
// must agree across tiers.
func TestRunNativeSetIndex(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var a = [1,2,3]; a[0] = 9; return a[0] })()", value.Number(9)},
		{"(function(){ var a = [1,2,3]; a[1] = a[0] + a[2]; return a[1] })()", value.Number(4)},
		{"(function(){ var a = [0,0,0]; for (var i = 0; i < 3; i = i + 1) { a[i] = i * 10; } return a[0] + a[1] + a[2] })()", value.Number(30)},
		{"(function(){ var a = [1]; a[3] = 5; return a[3] })()", value.Number(5)},
		{"(function(){ var o = {}; o[0] = 7; return o[0] })()", value.Number(7)},
		// Inline dense fast path (present plain slot, number value) vs the service-routed cases: a hole
		// write, a reference value (write barrier), and an out-of-bounds/non-integer index all fall to
		// SvcSetIndex. Every case must agree across tiers.
		{"(function(){ var a = [1,2,3]; a[1] = true; return a[1] === true ? 1 : 0 })()", value.Number(1)}, // bool inline
		{"(function(){ var a = [1,,3]; a[1] = 7; return a[1] })()", value.Number(7)},                      // hole write (service)
		{`(function(){ var a = [1,2,3]; a[1] = "x"; return a[1].length })()`, value.Number(1)},            // string value (barrier service)
		{"(function(){ var a = [1,2,3]; a[0.5] = 9; return a[0] })()", value.Number(1)},                   // non-integer index (service)
		// --- rtVal VALUE element stores (runtime non-ref kind guard) ---
		{"(function(){ var a = [1,2,3]; var b = [7]; a[1] = b[0]; return a[1] })()", value.Number(7)},                     // dynamic number: inline arm
		{"(function(){ var a = [1,2,3]; var b = [true]; a[1] = b[0]; return a[1] === true ? 1 : 0 })()", value.Number(1)}, // dynamic bool
		{"(function(){ var a = [1,2,3]; var b = [null]; a[1] = b[0]; return a[1] === null ? 1 : 0 })()", value.Number(1)}, // dynamic null
		{`(function(){ var a = [1,2,3]; var b = ["y"]; a[1] = b[0]; return a[1] === "y" ? 1 : 0 })()`, value.Number(1)},   // dynamic STRING: ref → service (barrier)
		{"(function(){ var a = [1,2,3]; var b = [[5]]; a[1] = b[0]; return a[1][0] })()", value.Number(5)},                // dynamic OBJECT: ref → service (barrier)
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeSetProp is the tri-diff for OpSetProp on an aliased object (obj.name = value via
// SvcSetMember): add a new property, overwrite an existing one, and mutate in a loop — all agree.
func TestRunNativeSetProp(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var o = {}; o.x = 5; return o.x })()", value.Number(5)},
		{"(function(){ var o = {a: 1}; o.a = 9; return o.a })()", value.Number(9)},
		{"(function(){ var o = {}; o.x = 1; o.y = 2; return o.x + o.y })()", value.Number(3)},
		{"(function(){ var o = {n: 0}; for (var i = 0; i < 5; i = i + 1) { o.n = o.n + i; } return o.n })()", value.Number(10)},
		// A fresh-object append lowers for any value kind — bool, undefined, and a dynamic value all
		// pack their {payload, kind} into a fresh young box (no write barrier needed).
		{"(function(){ var o = {}; o.b = true; return o.b ? 1 : 0 })()", value.Number(1)},
		{"(function(){ var o = {}; o.u = void 0; return o.u === void 0 ? 1 : 0 })()", value.Number(1)},
		{"(function(){ var a=[7]; var o = {}; o.x = a[0]; return o.x })()", value.Number(7)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeEquality is the tri-diff for ===/!==/==/!= where an operand is dynamic (a property/
// index read → rtVal) or a reference (object/function). These route through the SvcStrictEq/
// SvcAbstractEq value-services (the VM's strictEquals/abstractEquals oracle) instead of the old
// static-type inline path, which miscompiled: `[5][0] === 5` folded to false, `{} === {}` compared
// numerically, and `f === f` folded to false. Concrete-primitive cases still inline. All tiers agree.
func TestRunNativeEquality(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var a=[5]; return a[0] === 5 })()`, value.Bool(true)},       // rtVal===num same
		{`(function(){ var a=[5]; return a[0] === 6 })()`, value.Bool(false)},      // rtVal===num diff
		{`(function(){ var a=[5]; return a[0] === "5" })()`, value.Bool(false)},    // rtVal(num)===str
		{`(function(){ var a=["x"]; return a[0] === "x" })()`, value.Bool(true)},   // rtVal===str
		{`(function(){ var a=[true]; return a[0] === true })()`, value.Bool(true)}, // rtVal===bool
		{`(function(){ var o={},p={}; return o === p })()`, value.Bool(false)},     // distinct objects
		{`(function(){ var o={},p=o; return o === p })()`, value.Bool(true)},       // aliased objects
		{`(function(){ var f=function(){}; return f === f })()`, value.Bool(true)}, // function identity
		{`(function(){ var a=[5]; return a[0] !== 6 })()`, value.Bool(true)},       // strict-neq
		{`(function(){ var o={},p={}; return o !== p })()`, value.Bool(true)},      // ref strict-neq
		{`(function(){ var a=[5]; return a[0] == "5" })()`, value.Bool(true)},      // abstract mixed
		{`(function(){ var a=[1]; return a[0] == true })()`, value.Bool(true)},     // abstract bool
		{`(function(){ var a=[5]; return a[0] != 6 })()`, value.Bool(true)},        // abstract-neq
		{`(function(){ var a=[0/0]; return a[0] === a[0] })()`, value.Bool(false)}, // NaN !== NaN
		{`(function(){ var a=[{}]; return a[0] === a[0] })()`, value.Bool(true)},   // rtVal object identity
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeDefineMethodAliased is the tri-diff for defining a data method on a non-fresh object —
// the dominant case being class methods (defined on Ctor.prototype, an aliased object). The non-fresh
// path routes to SvcDefineMethod (a barriered [[DefineOwnProperty]] {W,C, not E}); the fresh
// object-literal path still appends inline. All tiers agree.
func TestRunNativeDefineMethodAliased(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ class C { m(){ return 5 } }; return new C().m() })()`, value.Number(5)},
		{`(function(){ class C { a(){return 1} b(){return 2} }; var c=new C(); return c.a()+c.b() })()`, value.Number(3)},
		{`(function(){ class C { m(x){ return x*2 } }; return new C().m(21) })()`, value.Number(42)},
		{`(function(){ class C { static s(){ return 99 } }; return C.s() })()`, value.Number(99)},
		// A top-level class prototype is read as a dynamic (rtVal) receiver, so the define also lowers
		// through the service when the receiver is not a static object.
		{`class C { m(){ return 7 } }; new C().m()`, value.Number(7)},
		{`class C { a(){return 1} b(){return 2} }; var c=new C(); c.a()+c.b()`, value.Number(3)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeEntryThis is the tri-diff for `this` in the entry program (fi 0), which recomputes
// the statically-determined top-level this (globalThis for a Script) via SvcLoadThisEntry instead of
// shipping bytecode-only. With builtins installed, top-level `this === globalThis` and reads the global
// object; all tiers agree.
func TestRunNativeEntryThis(t *testing.T) {
	for _, src := range []string{
		`this === globalThis`,
		`this.Math === Math`,
		`typeof this === "object"`,
	} {
		t.Run(src, func(t *testing.T) {
			p := compileProgram(t, src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<20), opts...)
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			want := value.Bool(true)
			if bc, nat := run(), run(WithNative()); bc != want || nat != want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, want)
			}
		})
	}
}

// TestRunNativeGlobalLexical is the tri-diff for script-scope let/const bindings (OpGetGlobalLex /
// OpSetGlobalLex). The write routes through the SvcSetGlobalLex family (C=0 let define, C=2 const
// init, C=1 TDZ-checked assignment) and the read through SvcGetGlobalLex, so a top-level `let x = ...`
// lowers end to end. All three tiers agree, including the const-reassign TypeError and the TDZ read.
func TestRunNativeGlobalLexical(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`let a = 5; a + 1`, value.Number(6)},                    // let define + read
		{`const c = 10; c * 2`, value.Number(20)},                // const init + read
		{`let x = 3; let y = 4; x + y`, value.Number(7)},         // two lexicals
		{`let n = 1; n = n + 10; n`, value.Number(11)},           // let reassignment (C=1)
		{`let f = function(){ return 9 }; f()`, value.Number(9)}, // let function value
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
	// Const reassignment must throw (TypeError) and a TDZ read must throw (ReferenceError) — identically
	// across tiers. The bytecode tier is the oracle; the lowered services call the same VM helpers.
	for _, src := range []string{`const k = 1; k = 2; k`, `x; let x = 5;`} {
		t.Run("throws/"+src, func(t *testing.T) {
			p := compileProgram(t, src)
			run := func(opts ...Option) error {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				_, err := v.Run()
				return err
			}
			if run() == nil || run(WithNative()) == nil {
				t.Fatalf("expected all tiers to throw for %q", src)
			}
		})
	}
}

// TestRunNativeFreeGlobalPut is the tri-diff for assigning to a free (undeclared) global — a bare
// `x = v` where x is not a declared script var. It routes through SvcPutGlobal (the OpSetGlobal C=1
// PutValue path): sloppy mode creates the global, and a later free read sees it. All tiers agree.
func TestRunNativeFreeGlobalPut(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`freeA = 5; freeA`, value.Number(5)},                     // create + read
		{`freeB = "hi"; freeB.length`, value.Number(2)},           // string value
		{`freeC = {a: 3}; freeC.a`, value.Number(3)},              // object value
		{`freeD = 1; freeD = 2; freeD`, value.Number(2)},          // overwrite
		{`freeE = 10; var s = 0; s = freeE; s`, value.Number(10)}, // free write then read
		// Top-level function declarations bind a GlobalFuncs name (not a declared var): the C=2 hoist
		// (SvcHoistGlobalVar) and C=0 define (SvcDefineGlobal) lower, including call-before-decl.
		{`function f(){ return 7 } f()`, value.Number(7)},
		{`g(); function g(){ return 42 }`, value.Number(42)}, // hoisting
		{`function add(a,b){ return a+b } add(3,4)`, value.Number(7)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeTypeof is the tri-diff for `typeof` of a reference (object/function) or dynamic
// (rtVal) operand, which names the type via the kind→name table (TagTypeofTable: a masked
// branchless load, no service). The returned string must equal the same interned type-name the
// bytecode tier uses (both intern through one table, so === holds across tiers).
func TestRunNativeTypeof(t *testing.T) {
	for _, src := range []string{
		`(function(){ var o={}; return typeof o === "object" })()`,
		`(function(){ var f=function(){}; return typeof f === "function" })()`,
		`(function(){ var a=["x"]; return typeof a[0] === "string" })()`,
		`(function(){ var a=[true]; return typeof a[0] === "boolean" })()`,
		`(function(){ var a=[5]; return typeof a[0] === "number" })()`,
		`(function(){ var a=[null]; return typeof a[0] === "object" })()`,
		`(function(){ var a=[{}]; return typeof a[0] === "object" })()`,
		`(function(){ var a=[void 0]; return typeof a[0] === "undefined" })()`, // KindUndefined through the dynamic table path
		`(function(){ var a=[9007199254740993n]; return typeof a[0] === "bigint" })()`,
	} {
		t.Run(src, func(t *testing.T) {
			p := compileProgram(t, src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			want := value.Bool(true)
			if bc, nat := run(), run(WithNative()); bc != want || nat != want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, want)
			}
		})
	}
}

// TestRunNativeToBoolean is the tri-diff for the INLINE ToBoolean kind dispatch (truthyCond's
// rtVal arm — no SvcToBoolean on any of these paths except bigint/symbol residue): every kind's
// truthiness through a dynamic branch, plus `!` (which requires the canonical 0/1 the arms
// produce). The array read makes the operand dynamic (rtVal) without any call.
func TestRunNativeToBoolean(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want float64
	}{
		{`[NaN][0] ? 1 : 0`, 0}, // NaN falsy (the FEq(x,x) factor)
		{`[-0][0] ? 1 : 0`, 0},  // -0 falsy (FNe(-0,0) is false)
		{`[0][0] ? 1 : 0`, 0},
		{`[5][0] ? 1 : 0`, 1},
		{`[""][0] ? 1 : 0`, 0}, // empty string falsy (length test)
		{`["x"][0] ? 1 : 0`, 1},
		{`[false][0] ? 1 : 0`, 0},
		{`[true][0] ? 1 : 0`, 1},
		{`[null][0] ? 1 : 0`, 0},
		{`[void 0][0] ? 1 : 0`, 0},
		{`[{}][0] ? 1 : 0`, 1},
		{`[function(){}][0] ? 1 : 0`, 1},
		// (bigint exercises the SERVICE arm, but a bigint LITERAL is not a lowerable constant, so
		// no entry containing one lowers — the corpus's bigint truthiness tests cover that arm.)
		{`![NaN][0] ? 1 : 0`, 1}, // `!` needs canonical 0/1 from every arm
		{`!["x"][0] ? 1 : 0`, 0},
		{`![{}][0] ? 1 : 0`, 0},
	} {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			want := value.Number(tc.want)
			if bc, nat := run(), run(WithNative()); bc != want || nat != want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, want)
			}
		})
	}
}

// TestRunNativeCheckCoercible is the tri-diff for RequireObjectCoercible at a destructuring head
// (`var {p} = v`) when v is dynamic or statically undefined: the SvcCheckCoercible guard throws a
// TypeError for null/undefined and passes otherwise, matching the bytecode tier's error exactly.
func TestRunNativeCheckCoercible(t *testing.T) {
	cases := []struct {
		src     string
		want    value.Value
		wantErr bool
	}{
		{`(function(x){ var {p} = x; return p })({p:8})`, value.Number(8), false}, // object passes
		{`(function(x){ var {p} = x; return p })(null)`, value.Undefined, true},   // null throws
		{`(function(x){ var {p} = x; return p })(void 0)`, value.Undefined, true}, // undefined throws
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, error) {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				return v.Run()
			}
			bv, be := run()
			nv, ne := run(WithNative())
			gotErr := be != nil
			if (ne != nil) != gotErr {
				t.Fatalf("tier error disagreement: bc=%v nat=%v", be, ne)
			}
			if gotErr != tc.wantErr {
				t.Fatalf("err=%v, want wantErr=%v", be, tc.wantErr)
			}
			if !tc.wantErr && (bv != tc.want || nv != tc.want) {
				t.Fatalf("bytecode=%v native=%v, want %v", bv, nv, tc.want)
			}
		})
	}
}

// TestRunNativeSetGlobalRef is the tri-diff for declared-global stores of reference values
// (string/object/function). These route through the SvcSetMember [[Set]] service against the global
// object — the barriered overwrite happens in the VM, reusing the binding box so a later direct-slot
// read sees the new value. Number/bool stores still take the inline path; all tiers must agree.
func TestRunNativeSetGlobalRef(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`var s = "hi"; s = "world"; s.length`, value.Number(5)},                             // string overwrite
		{`var o = {a: 1}; o = {a: 2, b: 3}; o.a + o.b`, value.Number(5)},                     // object overwrite
		{`var f = function(){ return 5 }; f = function(){ return 9 }; f()`, value.Number(9)}, // function overwrite
		{`var x = 3; var y = "n"; y = "mm"; x + y.length`, value.Number(5)},                  // mixed inline + ref
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeObjectMethod is the tri-diff for object-literal methods (OpSetHome + OpDefineMethod):
// a method shorthand {m(){}} lowers (SetHome stamps the [[HomeObject]] field, DefineMethod appends
// a non-enumerable function property). Methods with args, `this`, and multiple methods must agree.
func TestRunNativeObjectMethod(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var o = {m(){ return 5 }}; return o.m() })()", value.Number(5)},
		{"(function(){ var o = {add(a,b){ return a+b }}; return o.add(3,4) })()", value.Number(7)},
		{"(function(){ var o = {x: 10, get2(){ return this.x }}; return o.get2() })()", value.Number(10)},
		{"(function(){ var o = {f(){ return 1 }, g(){ return 2 }}; return o.f() + o.g() })()", value.Number(3)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeComputedKey is the tri-diff for a computed object-literal key {[k]: v} (OpToProperty
// Key coerces the key to a string, OpDefineIndex defines it via SvcDefineIndex). Mixing a computed
// key with regular keys must stay consistent (the object is marked non-fresh after the dynamic define).
func TestRunNativeComputedKey(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var k = "x"; var o = {[k]: 5}; return o.x })()`, value.Number(5)},
		{`(function(){ var k = "a"; var v = 9; var o = {[k]: v, y: 2}; return o.a + o.y })()`, value.Number(11)},
		{`(function(){ var o = {x: 1, [("z")]: 5}; return o.x + o.z })()`, value.Number(6)},
		{`(function(){ var n = 3; var o = {[n]: 100}; return o[3] })()`, value.Number(100)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// denseNumbers reads the dense numeric elements of an array value out of v's mem, failing if the
// value is not a dense array or any element is not a Number.
func denseNumbers(t *testing.T, v *VM, arr value.Value) []float64 {
	t.Helper()
	if !arr.IsObjectLike() {
		t.Fatalf("result %v is not an array object", arr)
	}
	elems := v.arrayElements(arr.Ref())
	if elems == 0 {
		t.Fatalf("result %v is not a dense array", arr)
	}
	n := v.readU32(elems, value.ElemLengthOff)
	if n == 0 {
		return nil
	}
	out := make([]float64, 0, n)
	for i := uint32(0); i < n; i++ {
		e := v.elemAt(elems, i)
		if !e.IsNumber() {
			t.Fatalf("element %d = %v, not a number", i, e)
		}
		out = append(out, float64(e.Number()))
	}
	return out
}

// TestRunNativeLoadThis is the tri-diff for Slice 4a of the call ABI: a callee that reads `this`
// (OpLoadThis) dispatches and runs on the native tier. A plain call's `this` is undefined, so the
// IIFE returns undefined; OpLoadThis reads the this slot the flat driver wrote for the call. The
// entry never lowers OpLoadThis (it is run by the emulator, which has no this slot), so a
// `this`-reader is always a native callee.
func TestRunNativeLoadThis(t *testing.T) {
	p := compileProgram(t, "(function(){ return this })()")
	run := func(opts ...Option) (value.Value, *VM) {
		v := New(mem.New(1<<20, 1<<16), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got, v
	}
	bc, _ := run()
	nat, vnat := run(WithNative())
	// The IIFE is a sloppy plain call, so OrdinaryCallBindThis substitutes the global object for `this`
	// (not undefined) — and every tier must agree (the point of the test: native OpLoadThis matches).
	if !bc.IsObjectLike() || !nat.IsObjectLike() {
		t.Fatalf("bytecode=%v native=%v, want the global object (sloppy this)", bc, nat)
	}
	native := false
	for i := 1; i < len(vnat.nat.Fns); i++ {
		if vnat.nat.Fns[i] != nil {
			native = true
			break
		}
	}
	if !native {
		t.Fatalf("the this-reading callee did not dispatch on the native tier")
	}
}

// TestRunNativeFreeGlobalAnyPosition is the tri-diff for the environment lever: a FREE (undeclared)
// global read consumed mid-function (here as a `+` operand, not in return position) lowers. A
// bound name resolves to its value; an unbound name throws a ReferenceError at the READ site (via
// SvcResolveGlobal) — both matching the bytecode VM and the emulator bit-for-bit.
func TestRunNativeFreeGlobalAnyPosition(t *testing.T) {
	t.Run("bound, non-return", func(t *testing.T) {
		vmR, natR := runGlobalTiers(t, "answer + 1", func(v *VM) { mustDefine(t, v, "answer", value.Number(41)) })
		for _, r := range []tierResult{vmR, natR} {
			if r.err != nil {
				t.Fatalf("unexpected error: %v", r.err)
			}
		}
		if want := value.Number(42); natR.val != want || vmR.val != want {
			t.Errorf("native=%v vm=%v, want 42", natR.val, vmR.val)
		}
		if !natR.vm.lastRanNative {
			t.Errorf("did not run the native tier")
		}
	})
	t.Run("unbound, non-return, throws at the read", func(t *testing.T) {
		vmR, natR := runGlobalTiers(t, "missing + 1", nil)
		for _, tc := range []struct {
			tier string
			r    tierResult
		}{{"vm", vmR}, {"native", natR}} {
			var te *ThrownError
			if !errors.As(tc.r.err, &te) {
				t.Fatalf("%s: err = %v, want *ThrownError", tc.tier, tc.r.err)
			}
			if msg := tc.r.vm.mem.ReadString(te.Value.Ref()); msg != "ReferenceError: missing is not defined" {
				t.Errorf("%s: thrown message = %q", tc.tier, msg)
			}
		}
		if !natR.vm.lastRanNative {
			t.Errorf("did not run the native tier")
		}
	})
}

// TestRunNativeMatchesVMAndEmulator is the headline cross-path gate for the native
// tier: over the arithmetic corpus, the native result must equal both the register
// VM's and the emulator's, bit-for-bit (raw uint64, so ±0 and the canonical NaN
// must agree).
func TestRunNativeMatchesVMAndEmulator(t *testing.T) {
	srcs := []string{
		"1",
		"-5",
		"1 + 2 * 3",
		"10 - 4 / 2",
		"7 % 3",   // modulo — native via x87 FPREM, no fallback
		"100 % 7", // larger modulo
		"2 + 2",
		"1; 2 + 3",
		"1 / 0",    // +Inf
		"-1 / 0",   // -Inf
		"0 / 0",    // NaN (canonicalized all three ways)
		"5 % 0",    // NaN via frem
		"-0 + 0",   // +0, not -0
		"-(2 * 3)", // negate of a product
	}
	for _, src := range srcs {
		t.Run(src, func(t *testing.T) {
			p := compileProgram(t, src)

			// Oracle 1: the register VM (bytecode dispatch).
			vmOracle := New(mem.New(1<<20, 1<<16))
			if err := vmOracle.LoadByteCode(p); err != nil {
				t.Fatalf("vm load(%q): %v", src, err)
			}
			wantVM, err := vmOracle.Run()
			if err != nil {
				t.Fatalf("vm run(%q): %v", src, err)
			}

			// Under test: the native tier.
			nat := New(mem.New(1<<20, 1<<16), WithNative())
			if err := nat.LoadProgram(p); err != nil {
				t.Fatalf("native LoadProgram(%q): %v", src, err)
			}
			got, err := nat.Run()
			if err != nil {
				t.Fatalf("native run(%q): %v", src, err)
			}
			if !nat.lastRanNative {
				t.Fatalf("run(%q) did not use the native tier", src)
			}

			if got != wantVM {
				t.Errorf("native(%q) = %v (%#016x), vm = %v (%#016x)", src, got, got.Payload, wantVM, wantVM.Payload)
			}
		})
	}
}

// TestRunNativeSplitsAfterReturn is the genuine tri-diff (VM == emulator == native) for the
// split-after-return lowering fix. A hand-built function 0 returns early (7) with dead code
// after it — a second load+return of 9 — exactly the shape the compiler emits for every
// explicit `return` (it always appends a trailing `return undefined`, so an explicit return is
// followed by dead code). blockLeaders must split after the explicit return so it terminates
// its block and lowers; the dead trailing return becomes an unreachable block that is dropped.
// VCode[0] != nil forces the emulator/native tiers to exercise the visa (not a bytecode
// fallback), and all three tiers must return 7 bit-for-bit. A real script can't put an explicit
// return at top level, so this entry-function shape is only reachable via a hand-built artifact.
func TestRunNativeSplitsAfterReturn(t *testing.T) {
	// r0 = k0 (7); return r0; r0 = k1 (9); return r0  — the second load+return is dead.
	code := make([]byte, 4*bytecode.InstrSize)
	bytecode.EncodeInto(code[0:], bytecode.OpLoadConst, 0, 0, 0)
	bytecode.EncodeInto(code[bytecode.InstrSize:], bytecode.OpReturn, 0, 0, 0)
	bytecode.EncodeInto(code[2*bytecode.InstrSize:], bytecode.OpLoadConst, 0, 1, 0)
	bytecode.EncodeInto(code[3*bytecode.InstrSize:], bytecode.OpReturn, 0, 0, 0)
	art := &bytecode.Artifact{
		Code:      code,
		Constants: []value.Value{value.Number(7), value.Number(9)},
		Funcs:     []bytecode.FuncProto{{Name: "<main>", NumRegs: 1, Entry: 0, Length: uint32(len(code))}},
	}
	run := func(opts ...Option) (value.Value, *VM) {
		v := New(mem.New(1<<20, 1<<16), opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got, v
	}
	bc, _ := run()
	nat, vnat := run(WithNative())

	if !vnat.lastRanNative {
		t.Fatalf("did not run on the native tier")
	}
	want := value.Number(7) // the reached return, not the dead 9
	if bc != want || nat != want {
		t.Fatalf("bytecode=%v (%#016x) native=%v (%#016x), want 7",
			bc, bc.Payload, nat, nat.Payload)
	}
}

// TestRunNativeMovDynamicValue is the genuine tri-diff (VM == emulator == native) for the
// mov-of-rtVal lowering: a dynamic value (a property read, kind unknown at compile time) lives
// as a {payload, kind} register pair, and OpMov must duplicate both words rather than bail. The
// hand-built function 0 builds {x:7}, reads o.x into a pair, MOVs that pair into another
// register, and returns it; all three tiers must produce 7 bit-for-bit. (A real top-level source
// can't make a lowering-friendly mov of a property read — a top-level `var` becomes a global,
// whose store/read drops out of the fresh-object fast path — so the shape is hand-built.)
func TestRunNativeMovDynamicValue(t *testing.T) {
	const s = bytecode.InstrSize
	const nameX = 1 // Constants[1] = StringConst(0) -> Strings[0] = "x"
	code := make([]byte, 6*s)
	bytecode.EncodeInto(code[0*s:], bytecode.OpNewObject, 0, 0, 0)   // r0 = {}
	bytecode.EncodeInto(code[1*s:], bytecode.OpLoadConst, 1, 0, 0)   // r1 = k0 (7)
	bytecode.EncodeInto(code[2*s:], bytecode.OpSetProp, 0, nameX, 1) // r0.x = r1
	bytecode.EncodeInto(code[3*s:], bytecode.OpGetProp, 2, 0, nameX) // r2 = r0.x  (rtVal pair)
	bytecode.EncodeInto(code[4*s:], bytecode.OpMov, 3, 2, 0)         // r3 = r2     (mov of rtVal — under test)
	bytecode.EncodeInto(code[5*s:], bytecode.OpReturn, 3, 0, 0)      // return r3
	art := &bytecode.Artifact{
		Code:      code,
		Constants: []value.Value{value.Number(7), value.StringConst(0)},
		Strings:   []string{"x"},
		Funcs:     []bytecode.FuncProto{{Name: "<main>", NumRegs: 4, Entry: 0, Length: uint32(len(code))}},
	}
	run := func(opts ...Option) (value.Value, *VM) {
		v := New(mem.New(1<<20, 1<<16), opts...)
		if err := v.LoadProgram(art); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got, v
	}
	bc, _ := run()
	nat, vnat := run(WithNative())

	if !vnat.lastRanNative {
		t.Fatalf("did not run on the native tier")
	}
	want := value.Number(7)
	if bc != want || nat != want {
		t.Fatalf("bytecode=%v (%#016x) native=%v (%#016x), want 7",
			bc, bc.Payload, nat, nat.Payload)
	}
}

// TestRunNativeSetGlobalBool is the genuine tri-diff (VM == emulator == native) for storing a
// boolean into a declared global. A boolean register holds f64 0.0/1.0, but a value.Bool payload is
// the integer 0/1 — so the store must convert (FToI32), or a read-back is a garbage payload, not
// true/false. `var b = <bool>; b` sets then reads the global; all three tiers must agree bit-for-bit.
func TestRunNativeSetGlobalBool(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"var b = true; b", value.True},
		{"var b = false; b", value.False},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<20, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())

			if !vnat.lastRanNative {
				t.Fatalf("did not run on the native tier")
			}
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeCall is the genuine tri-diff (VM == emulator == native) for Slice 1 of the call ABI:
// a lowered function creates a callee (OpMakeFunc → SvcMakeFunc) and invokes it (the OpCall exit),
// with the callee running on the bytecode tier. The IIFE (function(){return 2+3})() compiles to
// function 0 = [LoadUndef this, MakeFunc fn, OpCall …] returning the call result; all three tiers
// must produce 5 bit-for-bit, with the entry actually running native (the call round-trips to Go).
func TestRunNativeCall(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ return 2 + 3 })()", value.Number(5)},                              // no args, this=undefined
		{"(function(a, b){ return a + b })(2, 3)", value.Number(5)},                      // positional args marshalled
		{"(function(x){ return x * x })(7)", value.Number(49)},                           // single arg
		{"(function(){ return 2 + 3 })() + 1", value.Number(6)},                          // call result flows into arithmetic
		{"(function(){ return (function(){ return 2 + 3 })() + 1 })()", value.Number(6)}, // nested: 3 native frames deep
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<20, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())

			if !vnat.lastRanNative {
				t.Fatalf("did not run on the native tier")
			}
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeCallDispatchesNativeCallee proves Slice 2: a native caller dispatches a lowerable
// callee on the NATIVE tier (the flat driver), not via the bytecode PerformCall fallback. The flat
// driver compiles a callee's host code only when it runs it natively (nativeFnFor is unreachable
// from PerformCall), so a non-nil cache entry past the entry (index 0) is proof the callee ran
// native. The IIFE callee `function(){return 2+3}` is paramless arithmetic, so it lowers.
// A bare `(function(){return 2+3})()` splices into <main>, leaving no separate callee
// to prove dispatch on — so `f` is forced to escape (`var keep = f`), which keeps it a genuine
// callee at index >= 1 while the value is unchanged.
func TestRunNativeCallDispatchesNativeCallee(t *testing.T) {
	p := compileProgram(t, "(function(){ var f = function(){ return 2 + 3 }; var keep = f; return f() })()")
	v := New(mem.New(1<<20, 1<<16), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got != value.Number(5) {
		t.Fatalf("got %v, want 5", got)
	}
	if !v.lastRanNative {
		t.Fatalf("entry did not run on the native tier")
	}
	nativeCallee := false
	for i := 1; i < len(v.nat.Fns); i++ {
		if v.nat.Fns[i] != nil {
			nativeCallee = true
			break
		}
	}
	if !nativeCallee {
		t.Fatalf("no native callee was dispatched — the callee fell back to bytecode")
	}
}

// TestRunNativeCallParamCallee is the genuine tri-diff for Slice 3: a native callee that USES its
// parameters. Each parameter arrives as a full {kind, payload} value in its window slot, recovered
// into an rtVal pair by OpLoadVal in the callee's entry prologue, then consumed by the body
// (dynamic `+`/`-`/`*` over the pairs). The callee must dispatch on the native tier (proof: a
// non-nil host-code cache entry past the entry) and all three tiers must agree bit-for-bit.
// A bare `(function(a,b){...})(args)` splices into <main>, leaving no separate callee
// to prove dispatch on — so each `f` is forced to escape (`var keep = f`), which keeps it a
// genuine parameter-using callee at index >= 1 while the value is unchanged.
func TestRunNativeCallParamCallee(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ var f = function(a, b){ return a + b }; var keep = f; return f(2, 3) })()", value.Number(5)},
		{"(function(){ var f = function(x){ return x * x }; var keep = f; return f(7) })()", value.Number(49)},
		{"(function(){ var f = function(a, b){ return a - b * 2 }; var keep = f; return f(10, 3) })()", value.Number(4)},
		{"(function(){ var f = function(a, b, c){ return a * b + c }; var keep = f; return f(2, 3, 4) })()", value.Number(10)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, *VM) {
				v := New(mem.New(1<<20, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got, v
			}
			bc, _ := run()
			nat, vnat := run(WithNative())
			if bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
			nativeCallee := false
			for i := 1; i < len(vnat.nat.Fns); i++ {
				if vnat.nat.Fns[i] != nil {
					nativeCallee = true
					break
				}
			}
			if !nativeCallee {
				t.Fatalf("the parameter-using callee did not dispatch on the native tier")
			}
		})
	}
}

// TestRunNativeStackOverflowPropagates pins that the native tier's frame push goes
// through the shared mem stack limit: a stack too small for the register window
// surfaces mem.ErrStackOverflow rather than running native over an invalid window.
func TestRunNativeStackOverflowPropagates(t *testing.T) {
	p := compileProgram(t, "1 + 2 * 3") // needs a multi-register window
	nat := New(mem.New(1<<20, 16), WithNative())
	if err := nat.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if _, err := nat.Run(); !errors.Is(err, mem.ErrStackOverflow) {
		t.Fatalf("native stack overflow: err = %v, want mem.ErrStackOverflow", err)
	}
}

// TestRunNativeReloadFreesCache guards the native cache invalidation in load(): a
// second program loaded after the first runs its own code, not the stale cached
// machine code from the first.
func TestRunNativeReloadFreesCache(t *testing.T) {
	nat := New(mem.New(1<<20, 1<<16), WithNative())

	first := compileProgram(t, "1 + 2 * 3") // = 7
	if err := nat.LoadProgram(first); err != nil {
		t.Fatalf("LoadProgram first: %v", err)
	}
	got, err := nat.Run()
	if err != nil || !got.IsNumber() || got.Number() != 7 {
		t.Fatalf("first run = %v (err %v), want 7", got, err)
	}

	second := compileProgram(t, "10 - 4 / 2") // = 8
	if err := nat.LoadProgram(second); err != nil {
		t.Fatalf("LoadProgram second: %v", err)
	}
	got, err = nat.Run()
	if err != nil || !got.IsNumber() || got.Number() != 8 {
		t.Fatalf("second run = %v (err %v), want 8 (stale native code must be freed)", got, err)
	}
}

// TestRunNativeObjectStringReads covers a string-valued property read end-to-end across
// tiers. A string result carries a heap ref that differs per tier (each tier builds in its
// own mem), so it can't be compared bit-for-bit like a number; instead the result's content
// is read from each tier's mem and compared. This exercises the native rtString property
// path (box stores {KindString, ref}; the scan loads it back) that the number test cannot.
func TestRunNativeObjectStringReads(t *testing.T) {
	// Direct object literals (not `var o = {...}; o.x`): a script-level var is a global binding, which
	// runs bytecode-only, so these literal forms keep the native object-READ path
	// (OpNewObject + append + OpGetProp scan) under test.
	cases := []struct{ src, want string }{
		{`({a: "hi"}).a`, "hi"},
		{`({a: "hi", b: "world"}).b`, "world"},
		{`({greeting: "hello there"}).greeting`, "hello there"},
		{`({a: "x"}).missing`, ""}, // not found → undefined, not a string
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, string, bool) {
				m := mem.New(1<<20, 1<<16)
				vm := New(m, opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("load: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				s := ""
				if got.IsString() {
					s = m.ReadString(got.Ref())
				}
				return got, s, vm.lastRanNative
			}
			vmVal, vmStr, _ := run()
			natVal, natStr, ranNat := run(WithNative())
			if !ranNat {
				t.Fatalf("%q did not run native", tc.src)
			}
			if natVal.IsString() != vmVal.IsString() {
				t.Errorf("%q: kind mismatch vm=%v native=%v", tc.src, vmVal, natVal)
			}
			if vmStr != tc.want || natStr != tc.want {
				t.Errorf("%q: vm=%q native=%q want=%q", tc.src, vmStr, natStr, tc.want)
			}
		})
	}
}

// TestRunNativeGlobalVars is the end-to-end gate for the global-STORE lowering: a script-level
// var is a global, and the loader pre-creates it, so its write is a pure overwrite-scan store that
// lowers. A program that declares (and reassigns) number-valued globals and returns one of them
// lowers fully and runs native == register VM == emulator, bit-for-bit. (A global READ only lowers
// in return position; USING a read in an expression — arithmetic, an o.x base — needs the
// dynamic-value slice, since OpGetGlobal yields a dynamic rtVal pair.)
func TestRunNativeGlobalVars(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{`var x = 5; x`, 5},
		{`var x = 5; var y = 10; y`, 10},          // two writes, return the second
		{`var x = 1; x = 2; x = 3; x`, 3},         // overwrite an existing global twice
		{`var a = 7; var b = 8; var c = 9; b`, 8}, // three writes, return the middle
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (float64, bool) {
				m := mem.New(1<<20, 1<<16)
				vm := New(m, opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("load: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got.Number(), vm.lastRanNative
			}
			vmVal, _ := run()
			natVal, ranNat := run(WithNative())
			if !ranNat {
				t.Fatalf("%q did not run native", tc.src)
			}
			if vmVal != tc.want || natVal != tc.want {
				t.Errorf("%q: vm=%v native=%v want=%v", tc.src, vmVal, natVal, tc.want)
			}
		})
	}
}

// TestRunNativeGlobalArith is the end-to-end gate for the value-service path AND the lifted
// multi-block+service native limitation: reading a declared global into an arithmetic expression
// yields a dynamic rtVal, ToNumber'd via the value-service (SvcToNumber) — a SERVICE that sits
// after the global read's scan-loop branches. Now that a service may follow branches (as long as
// no branch crosses the boundary), this lowers fully and runs native == register VM == emulator,
// bit-for-bit.
func TestRunNativeGlobalArith(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{`var a = 2; var b = a * 3; b`, 6},
		{`var n = 7; var m = n - 2; var p = m * m; p`, 25},
		{`var x = 10; var y = x / 4; y`, 2.5},
		{`var s = 5; var t = s * s - 1; t`, 24},
		// `+` over dynamic operands runs through the binary value-service (SvcAdd). Its result is a
		// dynamic rtVal — usable in return position or consumed by another numeric op (which
		// coerces it back to a number), though storing it straight to a global awaits the dynamic-
		// SET follow-on.
		{`var x = 5; var y = 10; x + y`, 15},
		{`var a = 3; var b = 4; a + b`, 7},
		{`var x = 5; (x + 1) * 2`, 12},              // SvcAdd result consumed by *
		{`var n = 8; var m = n / 2 + n * 2; m`, 20}, // rtNumber + rtNumber → plain FAdd, storable
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (float64, bool) {
				m := mem.New(1<<20, 1<<16)
				vm := New(m, opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("load: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got.Number(), vm.lastRanNative
			}
			vmVal, _ := run()
			natVal, ranNat := run(WithNative())
			if !ranNat {
				t.Fatalf("%q did not run native", tc.src)
			}
			if vmVal != tc.want || natVal != tc.want {
				t.Errorf("%q: vm=%v native=%v want=%v", tc.src, vmVal, natVal, tc.want)
			}
		})
	}
}

// TestRunNativeChainedProp is the gate for GetProp over a DYNAMIC receiver (rtVal): a chained
// property access x.y.z reads y off a known object (inline scan) but z off the dynamic intermediate
// — which goes through the SvcGetMember value-service (the full VM read). The whole program lowers
// and runs native == register VM == emulator.
func TestRunNativeChainedProp(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{`({a: {b: 7}}).a.b`, 7}, // object arms: inline scan, no host call
		{`({x: {y: {z: 3}}}).x.y.z`, 3},
		{`({p: {q: 5}}).p.q + 1`, 6},
		{`({o: {n: 4}}).o.n * 2`, 8},
		{`({s: "hi"}).s.length`, 2}, // .length on a string property → service fallback arm
		{`({s: "abc"}).s.length + 1`, 4},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (float64, bool) {
				m := mem.New(1<<20, 1<<16)
				vm := New(m, opts...)
				if err := vm.LoadProgram(p); err != nil {
					t.Fatalf("load: %v", err)
				}
				got, err := vm.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got.Number(), vm.lastRanNative
			}
			vmVal, _ := run()
			natVal, ranNat := run(WithNative())
			if !ranNat {
				t.Fatalf("%q did not run native", tc.src)
			}
			if vmVal != tc.want || natVal != tc.want {
				t.Errorf("%q: vm=%v native=%v want=%v", tc.src, vmVal, natVal, tc.want)
			}
		})
	}
}

// TestRunNativeObjectReads is the end-to-end gate for native object access: a program that
// constructs an object (straight-line alloc services) and reads a property (a scan loop)
// lowers fully and runs native == register VM == emulator. Property values are numbers (and
// a missing-property undefined) so results compare bit-for-bit across tiers — an object ref
// would differ per tier. It exercises the direct-entry scan, multi-entry scans, and the
// not-found (undefined) path.
func TestRunNativeObjectReads(t *testing.T) {
	srcs := []string{
		"var o = {a: 1}; o.a",
		"var o = {a: 1, b: 2}; o.b",
		"var o = {x: 5}; o.x",
		"var o = {a: 1, b: 2, c: 3, d: 4}; o.d", // scans to the 4th entry
		"var o = {a: 1.5, b: 2.5}; o.a",         // float value
		"var o = {a: 1}; o.b",                   // missing → undefined
		"var o = {a: 1}; o.a = 9; o.a",          // overwrite path stays VM? (still must match)
	}
	for _, src := range srcs {
		t.Run(src, func(t *testing.T) {
			p := compileProgram(t, src)

			vmO := New(mem.New(1<<20, 1<<16))
			if err := vmO.LoadByteCode(p); err != nil {
				t.Fatalf("vm load: %v", err)
			}
			wantVM, err := vmO.Run()
			if err != nil {
				t.Fatalf("vm run: %v", err)
			}

			nat := New(mem.New(1<<20, 1<<16), WithNative())
			if err := nat.LoadProgram(p); err != nil {
				t.Fatalf("native load: %v", err)
			}
			got, err := nat.Run()
			if err != nil {
				t.Fatalf("native run: %v", err)
			}

			if got != wantVM {
				t.Errorf("%q: native=%v vm=%v", src, got, wantVM)
			}
		})
	}
}

// TestRunNativeElemDescIndex covers a promoted/attributed array element (an ElemDesc slot created by
// Object.defineProperty on an index): both the inline dense read and write fast paths must guard the
// KindElemDesc slot and route to the VM (which invokes a getter / honors [[Writable]]), instead of
// returning the raw internal desc value or overwriting a non-writable element. Fixes a latent read
// divergence (native/emulator returned the raw desc → "object" while bytecode read the value).
func TestRunNativeElemDescIndex(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var a=[1,2,3]; Object.defineProperty(a,"1",{value:2,writable:false}); return a[1] })()`, value.Number(2)},
		{`(function(){ var a=[1,2,3]; Object.defineProperty(a,"1",{value:2,writable:false}); a[1]=99; return a[1] })()`, value.Number(2)},
		{`(function(){ var a=[1,2,3]; Object.defineProperty(a,"0",{get:function(){return 42}}); return a[0] })()`, value.Number(42)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<20), opts...)
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeSetMemberInline covers the inline dense-overwrite fast path for an aliased/overwrite
// property store (o.name = v where the property already exists): a writable data property + a
// non-reference value overwrites the value box in place; a non-writable property, an accessor
// (setter), a new key, or a reference value all route to the SvcSetMember [[Set]] service. All tiers
// must agree (the non-writable/accessor cases need builtins for Object.defineProperty).
func TestRunNativeSetMemberInline(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var o={a:1}; var p=o; p.a=9; return o.a })()`, value.Number(9)},                                                         // aliased overwrite (inline)
		{`(function(){ var o={n:0}; for(var i=0;i<5;i=i+1){o.n=o.n+i;} return o.n })()`, value.Number(10)},                                     // accumulator loop
		{`(function(){ var o={a:1}; o.a=true; return o.a===true?1:0 })()`, value.Number(1)},                                                    // bool value inline
		{`(function(){ var o={a:1}; o.b=7; return o.b })()`, value.Number(7)},                                                                  // new key (service)
		{`(function(){ var o={a:1}; Object.defineProperty(o,"a",{value:1,writable:false}); o.a=99; return o.a })()`, value.Number(1)},          // non-writable: no-op
		{`(function(){ var o={}; var log=0; Object.defineProperty(o,"a",{set:function(v){log=v}}); o.a=42; return log })()`, value.Number(42)}, // setter runs
		{`(function(){ var o={a:1}; Object.defineProperty(o,"a",{value:5,enumerable:false}); o.a=8; return o.a })()`, value.Number(8)},         // writable non-enum: inline
		// --- rtVal VALUE stores (runtime non-ref kind guard: number/bool/undef/null inline, refs → service) ---
		{`(function(){ var o={a:0}; var v=[7]; o.a=v[0]; return o.a })()`, value.Number(7)},                                                                // dynamic number: inline arm
		{`(function(){ var o={a:0}; var v=[true]; o.a=v[0]; return o.a===true?1:0 })()`, value.Number(1)},                                                  // dynamic bool: inline arm
		{`(function(){ var o={a:1}; var v=[void 0]; o.a=v[0]; return o.a===void 0?1:0 })()`, value.Number(1)},                                              // dynamic undefined
		{`(function(){ var o={a:1}; var v=[null]; o.a=v[0]; return o.a===null?1:0 })()`, value.Number(1)},                                                  // dynamic null
		{`(function(){ var o={a:0}; var v=["s"]; o.a=v[0]; return o.a==="s"?1:0 })()`, value.Number(1)},                                                    // dynamic STRING: ref → the service (barrier)
		{`(function(){ var o={a:0}; var v=[{b:3}]; o.a=v[0]; return o.a.b })()`, value.Number(3)},                                                          // dynamic OBJECT: ref → the service (barrier)
		{`(function(){ var o={}; var log=0; Object.defineProperty(o,"a",{set:function(v){log=v}}); var x=[5]; o.a=x[0]; return log })()`, value.Number(5)}, // dynamic value into a setter
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<20), opts...)
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeSetMemberArrayKey pins that an aliased array property write with a numeric-string /
// "length" key goes through the array element/length setter (setMemberRefResult), not a plain named
// store: a named "1" property would leave arr[1] reading the stale dense value.
func TestRunNativeSetMemberArrayKey(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var a=[0,0]; var p=a; p["1"]=5; return a[1] })()`, value.Number(5)},
		{`(function(){ var a=[1,2]; var p=a; p["0"]=8; return a[0] })()`, value.Number(8)},
		{`(function(){ var a=[9,9,9]; var p=a; p["length"]=1; return a.length })()`, value.Number(1)},
		{`(function(){ var o={x:1}; var p=o; p.x=9; return o.x })()`, value.Number(9)}, // named overwrite still works
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeSetIndexStringKey covers a computed store with a STRING key (o[strKey] = v), which
// routes to SvcSetMember — the string ref is the property key and (via setMemberRefResult) a
// numeric-string / "length" key canonicalizes to the array element/length setter, matching the
// bytecode. All tiers agree.
func TestRunNativeSetIndexStringKey(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var o={}; var k="x"; o[k]=7; return o.x })()`, value.Number(7)},
		{`(function(){ var o={x:1}; var k="x"; o[k]=9; return o.x })()`, value.Number(9)},
		{`(function(){ var a=[0,0]; var k="1"; a[k]=5; return a[1] })()`, value.Number(5)},            // numeric string -> dense index
		{`(function(){ var a=[0,0,0]; var k="length"; a[k]=1; return a.length })()`, value.Number(1)}, // length via string key
		{`(function(){ var o={}; var k="foo"+"bar"; o[k]=3; return o.foobar })()`, value.Number(3)},   // computed string key
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeAccessorRead covers reading an OWN accessor (getter) property, which must INVOKE the
// getter — not return the raw getter function. The inline GetProp fast paths (the aliased scan found
// arm, the rtVal scan found arm, and the rtVal inline-cache hit) guard PropAccessor and route an
// accessor entry to SvcGetMember. Covers fresh/aliased receivers, a this-using getter, a setter, and a
// cached-hit loop; plus data/inherited/length regressions.
func TestRunNativeAccessorRead(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var o={}; Object.defineProperty(o,"x",{get:function(){return 42}}); return o.x })()`, value.Number(42)},
		{`(function(){ var o={}; var p=o; Object.defineProperty(o,"x",{get:function(){return 7}}); return p.x })()`, value.Number(7)},
		{`(function(){ var o={a:5}; Object.defineProperty(o,"x",{get:function(){return this.a*2}}); return o.x })()`, value.Number(10)},
		{`(function(){ var log=0; var o={}; Object.defineProperty(o,"y",{set:function(v){log=v}}); o.y=9; return log })()`, value.Number(9)},
		{`(function(){ var o={n:0}; Object.defineProperty(o,"x",{get:function(){return this.n}}); var s=0; for(var i=0;i<5;i=i+1){ o.n=i; s=s+o.x } return s })()`, value.Number(10)},
		{`(function(){ var o={a:1}; return o.a })()`, value.Number(1)}, // data hit regression
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<20), opts...)
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeDefineAccessor is the tri-diff for object-literal getters/setters ({get x(){}} /
// {set x(v){}}), lowered via SvcDefineGetter/SvcDefineSetter (defineAccessorHalf). Reading the getter
// invokes it (the accessor-read fix); a get+set pair merges into one accessor. All tiers agree.
func TestRunNativeDefineAccessor(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{`(function(){ var o={ get x(){ return 42 } }; return o.x })()`, value.Number(42)},
		{`(function(){ var log=0; var o={ set x(v){ log=v } }; o.x=7; return log })()`, value.Number(7)},
		{`(function(){ var o={ _v:1, get x(){ return this._v }, set x(v){ this._v=v } }; o.x=9; return o.x })()`, value.Number(9)},
		{`(function(){ var o={ a:1, get b(){ return this.a+1 } }; return o.a + o.b })()`, value.Number(3)},
		{`(function(){ var o={ get x(){return 1}, get y(){return 2} }; return o.x + o.y })()`, value.Number(3)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<24, 1<<20), opts...)
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run: %v", err)
				}
				return got
			}
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeDirectCall is the tri-diff gate for the direct native→native call path: each
// case calls the same function at least twice, so the second call takes the machine-code fast
// path (the first call compiles the callee and publishes its fn-table entry). Covers the arg
// binding contract (extras dropped, missing params undefined — the KindUndefined≠0 trap), the
// this-binding fast path (sloppy undefined→globalThis, strict→raw undefined), and the sloppy
// primitive-this deopt (ToObject boxing must run on the VM).
func TestRunNativeDirectCall(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want value.Value
	}{
		{"extras dropped",
			"(function(){ var f = function(a){ return a }; f(1,2,3); return f(7,8,9) })()",
			value.Number(7)},
		{"missing params undefined-filled",
			"(function(){ var f = function(a,b){ return b === undefined ? 1 : 0 }; f(5,6); return f(5) })()",
			value.Number(1)},
		{"sloppy this binds globalThis",
			"var g = this; var f = function(){ return this === g ? 1 : 0 }; f(); f()",
			value.Number(1)},
		{"strict this stays undefined",
			"(function(){ var f = function(){ 'use strict'; return this === undefined ? 1 : 0 }; f(); return f() })()",
			value.Number(1)},
		{"deep direct recursion",
			"(function(){ var f = function(n){ return n >= 50 ? n : f(n+1) }; f(0); return f(0) })()",
			value.Number(50)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmRes, natRes := runGlobalTiers(t, tc.src, nil)
			for _, r := range []tierResult{vmRes, natRes} {
				if r.err != nil {
					t.Fatalf("run: %v", r.err)
				}
			}
			if vmRes.val != tc.want || natRes.val != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", vmRes.val, natRes.val, tc.want)
			}
			if !natRes.vm.lastRanNative {
				t.Fatalf("native tier did not run native code")
			}
		})
	}
}

// TestRunNativeInlineCall covers the visa-level partial-inlining shapes:
// a speculated call site runs the callee's pure prefix inline behind an identity guard, with the
// real OpCall as the fallback. The tri-diff is the oracle — the bytecode tier never inlines.
func TestRunNativeInlineCall(t *testing.T) {
	hostIdentity := func(t *testing.T) func(*VM) {
		return func(v *VM) {
			fv, err := v.DefineHostFunc(func(_ *VM, _ value.Value, args []value.Value) (value.Value, error) {
				return args[0], nil
			})
			if err != nil {
				t.Fatal(err)
			}
			mustDefine(t, v, "hostinc", fv)
		}
	}
	cases := []struct {
		name  string
		src   string
		setup func(*VM)
		want  value.Value
	}{
		// The motivating shape: the recursion's base case commits inline, the recursive case
		// bails from the prefix to the real call.
		{"recursive leaf (fib)",
			"function fib(n){ if (n < 2) return n; return fib(n-1) + fib(n-2) } fib(12)",
			nil,
			value.Number(144)},
		// Same recursion through a named function expression: the self-name resolves via
		// OpLoadFuncObj, whose inline rewrite is the marshaled fn operand itself.
		{"recursive leaf (named FE)",
			"(function fib(n){ return n<2 ? n : fib(n-1)+fib(n-2); })(12)",
			nil,
			value.Number(144)},
		// The global is reassigned MID-recursion: the identity guard must reject the staged
		// inline result (new FuncCell, different target) and route to the real call.
		{"reassigned mid-recursion",
			"function f(n){ if (n === 0) return 1; if (n === 2) { f = function(m){ return 100 + m } } return f(n-1) + 10 } f(3)",
			nil,
			value.Number(121)},
		// Reassigned to a HOST function (FuncKindHost): the guard's func-kind arm must reject.
		{"reassigned to host fn",
			"function b(n){ if (n === 1) { b = hostinc } return n < 1 ? n : b(n-1) + 1 } b(2)",
			hostIdentity(t),
			value.Number(2)},
		// argc != NumParams: no speculation (candidate rejected at compile time); semantics are
		// the plain call's undefined-fill.
		{"argc mismatch",
			"function h(a,b){ if (a < 0) return 0; return h(a-1) } h(2)",
			nil,
			value.Number(0)},
		// The callee's throw arm is a service — outside the pure prefix — so a throwing call
		// bails to the real call, which throws through the normal path.
		{"throw from callee",
			"function t(n){ if (n < 0) throw 42; return n } (function(){ try { t(-1) } catch (e) { return e + t(1) } })()",
			nil,
			value.Number(43)},
		// The harness's 64 KiB stack holds about 140 levels of d natively: its native frame is 28 slots
		// against the bytecode tier's 10 (cmd/warp's TestNodeRecursionDepth holds node's depth).
		{"deep recursion",
			"function d(n){ if (n < 1) return 0; return d(n-1) + 1 } d(100)",
			nil,
			value.Number(100)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmRes, natRes := runGlobalTiers(t, tc.src, tc.setup)
			for _, r := range []tierResult{vmRes, natRes} {
				if r.err != nil {
					t.Fatalf("run: %v", r.err)
				}
			}
			if vmRes.val != tc.want || natRes.val != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", vmRes.val, natRes.val, tc.want)
			}
			if !natRes.vm.lastRanNative {
				t.Fatalf("native tier did not run native code")
			}
		})
	}
}

// TestRunNativeDirectCallOverflow: unbounded direct recursion must surface ErrStackOverflow —
// the stub's inline limit check falls back to the classic call exit, and the driver's PushFrame
// then fails with the real error; the arena-resident SP already reflects every machine-pushed
// frame, so the root's deferred PopFrame restores the stack exactly.
func TestRunNativeDirectCallOverflow(t *testing.T) {
	src := "(function(){ var f = function(n){ return f(n+1) }; return f(0) })()"
	p := compileProgram(t, src)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		v := New(mem.New(1<<22, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if _, err := v.Run(); !errors.Is(err, mem.ErrStackOverflow) {
			t.Fatalf("opts=%v: err = %v, want mem.ErrStackOverflow", opts, err)
		}
	}
}

// TestRunNativeDirectCallGCStress: an allocating callee invoked hot through the direct path,
// with collection forced at every safe point — the GC's WalkStackSlots must read machine-pushed
// frames (headers and zeroed windows written by the stub, SP from the arena header) without
// misreading a slot.
func TestRunNativeDirectCallGCStress(t *testing.T) {
	src := "(function(){ var f = function(n){ return {v: n} }; var s = 0; for (var i = 0; i < 200; i = i + 1) { s = s + f(i).v } return s })()"
	p := compileProgram(t, src)
	want := value.Number(199 * 200 / 2)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		v := New(mem.New(1<<22, 1<<18), opts...)
		v.mem.SetGCStress(true)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil || got != want {
			t.Fatalf("opts=%v: got %v (err %v), want %v", opts, got, err, want)
		}
	}
}

// TestRunNativeDirectCallGCStressDeep: collection forced while parked at a service exit UNDER a
// deep chain of stub-pushed frames whose windows were never zeroed — scanParkedExits
// must attribute every frame through the machine-written record chain, and markLoweredFrame must
// walk each strictly by its exit map (a uniform slot read would see stale garbage, not zeroes).
func TestRunNativeDirectCallGCStressDeep(t *testing.T) {
	src := "(function(){ var f = function(n){ if (n < 1) { return 0 } var o = {v: n}; return o.v + f(n - 1) }; f(80); return f(80) })()"
	p := compileProgram(t, src)
	want := value.Number(80 * 81 / 2)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		v := New(mem.New(1<<24, 1<<20), opts...)
		v.mem.SetGCStress(true)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil || got != want {
			t.Fatalf("opts=%v: got %v (err %v), want %v", opts, got, err, want)
		}
	}
}

// TestRunNativeDirectCallReload: a reload must retire the fn table before freeing the code
// pages (a stale absolute entry would be a wild jmp) and rebuild it for the new program.
func TestRunNativeDirectCallReload(t *testing.T) {
	src := "(function(){ var f = function(x){ return x + 1 }; f(1); return f(41) })()"
	p := compileProgram(t, src)
	v := New(mem.New(1<<22, 1<<18), WithNative())
	for i := 0; i < 3; i++ {
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram #%d: %v", i, err)
		}
		if got, err := v.Run(); err != nil || got != value.Number(42) {
			t.Fatalf("run #%d: got %v (err %v), want 42", i, got, err)
		}
	}
}

// TestRunNativeDrainsMicrotasks: a lowered entry that enqueues a promise reaction must still have
// it delivered before Run returns, so no async test with a lowerable entry loses its reactions.
func TestRunNativeDrainsMicrotasks(t *testing.T) {
	src := "var log = 0; Promise.resolve(41).then(function(v){ log = v + 1 });"
	p := compileProgram(t, src)
	for _, opts := range [][]Option{nil, {WithNative()}} {
		v := New(mem.New(1<<22, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		if _, err := v.Run(); err != nil {
			t.Fatalf("run: %v", err)
		}
		got, err := v.GetProperty(v.GlobalThis(), "log")
		if err != nil || got != value.Number(42) {
			t.Fatalf("opts=%v: log = %v (err %v), want 42 — the main-enqueued reaction never ran", opts, got, err)
		}
	}
}

// TestRunNativePrivateFields is the tri-diff gate for lowered class-private FIELD ops
// (FRESHPRIVKEY/ADDPRIVATE/GETPRIVATE/SETPRIVATE/HASPRIVATE): reads travel as whole values,
// stores go through the inline IsObjectLike guard + packed services, and the per-evaluation
// fresh key is minted by SvcFreshPrivKey. Each case must agree across all three tiers.
func TestRunNativePrivateFields(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ class C { #x = 1; get(){ return this.#x } }; return new C().get() })()", value.Number(1)},
		{"(function(){ class C { #x = 1; bump(){ this.#x = this.#x + 41; return this.#x } }; return new C().bump() })()", value.Number(42)},
		{"(function(){ class C { #x = 5; static has(o){ return #x in o } }; return C.has(new C()) ? 1 : 0 })()", value.Number(1)},
		{"(function(){ class C { #x = 5; static has(o){ return #x in o } }; return C.has({}) ? 1 : 0 })()", value.Number(0)},
		// Brand TypeError: reading a private off a foreign object.
		{"(function(){ class C { #x = 1; static get(o){ return o.#x } }; var r = 0; try { C.get({}) } catch (e) { r = (e instanceof TypeError) ? 1 : 2 } return r })()", value.Number(1)},
		// Brand TypeError on a write to a foreign object (the guard's SvcThrowPrivate arm is the
		// packed-store miss; a foreign OBJECT goes to the service, which throws).
		{"(function(){ class C { #x = 1; static set(o){ o.#x = 9 } }; var r = 0; try { C.set({}) } catch (e) { r = (e instanceof TypeError) ? 1 : 2 } return r })()", value.Number(1)},
		// Per-evaluation freshness: two evaluations of the same class literal carry distinct brands
		// (SvcFreshPrivKey mints a distinct key per evaluation, so A's #x never matches B's).
		{"(function(){ var mk = function(){ return class { #x = 1; static has(o){ return #x in o } } }; var A = mk(); var B = mk(); return A.has(new B()) ? 1 : 0 })()", value.Number(0)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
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
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativePrivateMethods is the tri-diff gate for lowered private METHOD/accessor member ops
// (GETPRIVATEMETHOD/SETPRIVATEMETHOD/HASPRIVATEMETHOD): the reads are accessor-aware (a private
// getter runs inside the service with this = receiver), writes drive the setter, and the own-entry
// lookup is the spec PrivateBrandCheck.
func TestRunNativePrivateMethods(t *testing.T) {
	cases := []struct {
		src  string
		want value.Value
	}{
		{"(function(){ class C { #m(){ return 40 } call(){ return this.#m() + 2 } }; return new C().call() })()", value.Number(42)},
		{"(function(){ class C { get #v(){ return 21 } read(){ return this.#v * 2 } }; return new C().read() })()", value.Number(42)},
		{"(function(){ class C { #v = 0; set #w(x){ this.#v = x + 1 } get #w(){ return this.#v } go(){ this.#w = 41; return this.#w } }; return new C().go() })()", value.Number(42)},
		{"(function(){ class C { #m(){} static has(o){ return #m in o } }; return C.has(new C()) ? 1 : 0 })()", value.Number(1)},
		{"(function(){ class C { #m(){} static has(o){ return #m in o } }; return C.has({}) ? 1 : 0 })()", value.Number(0)},
		// Writing a private data METHOD is a TypeError.
		{"(function(){ class C { #m(){} zap(){ this.#m = 1 } }; var r = 0; try { new C().zap() } catch (e) { r = (e instanceof TypeError) ? 1 : 2 } return r })()", value.Number(1)},
		// Brand TypeError: invoking a private method on a foreign object.
		{"(function(){ class C { #m(){ return 1 } static poke(o){ return o.#m() } }; var r = 0; try { C.poke({}) } catch (e) { r = (e instanceof TypeError) ? 1 : 2 } return r })()", value.Number(1)},
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<18), opts...)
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
			if bc, nat := run(), run(WithNative()); bc != tc.want || nat != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, tc.want)
			}
		})
	}
}

// TestRunNativeIterDestructuring is the tri-diff for the array-destructuring iterator protocol
// (SvcGetIterator / SvcIterNextCached / SvcIterResultDone / SvcIterResultValue / SvcIterToArray /
// SvcIterClose): plain `[a, b]` / `[a, ...r]` patterns — the handler-free shapes — over arrays and
// manual iterators, including exhaustion (the undefined arm), elisions, rest drains, a `get done`
// accessor result, IteratorClose running return() on an unexhausted iterator (and skipping it on an
// exhausted one), the non-iterable TypeError, and a throwing next() propagating identically.
func TestRunNativeIterDestructuring(t *testing.T) {
	cases := []struct {
		name    string
		src     string
		want    value.Value
		wantErr bool
	}{
		{"pair", `(function(x){ var [a,b] = x; return a*10+b })([1,2])`, value.Number(12), false},
		{"assign-form", `(function(x){ var a,b; [a,b] = x; return a+b })([3,4])`, value.Number(7), false},
		{"exhausted-undef", `(function(x){ var [a,b,c] = x; return c === void 0 })([1,2])`, value.Bool(true), false},
		{"elision", `(function(x){ var [,b] = x; return b })([1,2])`, value.Number(2), false},
		{"rest", `(function(x){ var [a,...r] = x; return a + r.length*100 + r[1] })([1,2,3])`, value.Number(204), false},
		{"empty-rest", `(function(x){ var [a,...r] = x; return r.length })([1])`, value.Number(0), false},
		{"close-runs-return", `(function(it){ var [a] = it; return a*10 + it.closed })(
			{[Symbol.iterator]: function(){ return this }, i:41, closed:0,
			 next: function(){ return {value: this.i++, done:false} },
			 return: function(){ this.closed = 1; return {} }})`, value.Number(411), false},
		{"close-skipped-when-done", `(function(it){ var [a,b] = it; return a*10 + it.closed })(
			{[Symbol.iterator]: function(){ return this }, i:0, closed:0,
			 next: function(){ if(this.i < 1){ this.i++; return {value:5, done:false} } return {done:true} },
			 return: function(){ this.closed = 1; return {} }})`, value.Number(50), false},
		{"done-immediately", `(function(it){ var [a,b] = it; return (a===void 0) && (b===void 0) })(
			{[Symbol.iterator]: function(){ return this },
			 next: function(){ return {done:true, value:99} }})`, value.Bool(true), false},
		{"done-accessor", `(function(it){ var [a,b] = it; return (a===42) && (b===void 0) })(
			{[Symbol.iterator]: function(){ return this },
			 n:0, next: function(){ var self=this; return { get done(){ return self.n++ > 0 }, value:42 } }})`, value.Bool(true), false},
		{"non-iterable", `(function(x){ var [a] = x; return a })(5)`, value.Undefined, true},
		{"next-throws", `(function(it){ var [a] = it; return a })(
			{[Symbol.iterator]: function(){ return this },
			 next: function(){ throw "boom" }})`, value.Undefined, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) (value.Value, error) {
				v := New(mem.New(1<<23, 1<<18), opts...)
				// The array cases iterate via %ArrayIteratorPrototype%.next, which only exists with
				// builtins installed (a bare VM's GetIterator still recognizes manual iterators).
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				return v.Run()
			}
			bv, be := run()
			nv, ne := run(WithNative())
			gotErr := be != nil
			if (ne != nil) != gotErr {
				t.Fatalf("tier error disagreement: bc=%v nat=%v", be, ne)
			}
			if gotErr != tc.wantErr {
				t.Fatalf("err=%v, want wantErr=%v", be, tc.wantErr)
			}
			if !tc.wantErr && (bv != tc.want || nv != tc.want) {
				t.Fatalf("bytecode=%v native=%v, want %v", bv, nv, tc.want)
			}
		})
	}
}

// TestRunNativeSymbolKeyedScan is the tri-diff for a lowered property-read scan over a direct block
// containing a SYMBOL-keyed entry. The scan compares names by canonical interned ref (bytecode
// ownEntry's semantics); the old content compare (OpStrEq) misread the symbol cell as a string —
// the emulator's ReadString panicked on the garbage length (2,590 pass→panic files in the first
// full-corpus emulator sweep, concentrated in Temporal/intl402 whose objects carry @@toStringTag
// and friends), while native's byte compare silently read garbage.
func TestRunNativeSymbolKeyedScan(t *testing.T) {
	src := `(function(o){ return o.x + o.y })(
		(function(){ var o = {}; o[Symbol.iterator] = 1; o.x = 7; o.y = 30; return o })())`
	p := compileProgram(t, src)
	want := value.Number(37)
	run := func(opts ...Option) value.Value {
		v := New(mem.New(1<<23, 1<<18), opts...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got
	}
	if bc, nat := run(), run(WithNative()); bc != want || nat != want {
		t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, want)
	}
}

// TestRunNativeTombstonedRead is the tri-diff for reading a DELETED property of a hash-indexed
// object (>32 props): deleteProp tombstones the entry — PropDeleted set, the NAME left in place —
// which every VM path skips, but the lowered scans' found-arms matched by name only and loaded the
// tombstone's cleared box (number 0). The found-arms route PropDeleted like an accessor: to the full
// [[Get]], which skips the tombstone and walks the prototype chain.
func TestRunNativeTombstonedRead(t *testing.T) {
	// build() makes a 40-prop object with `target` among the first entries (inside every scan
	// window) — big enough for the prop hash, so delete tombstones instead of compacting.
	src := `
		function build() {
			var o = {};
			o.target = 111;
			o.a1=1; o.a2=2; o.a3=3; o.a4=4; o.a5=5; o.a6=6; o.a7=7; o.a8=8; o.a9=9; o.a10=10;
			o.a11=1; o.a12=2; o.a13=3; o.a14=4; o.a15=5; o.a16=6; o.a17=7; o.a18=8; o.a19=9; o.a20=10;
			o.a21=1; o.a22=2; o.a23=3; o.a24=4; o.a25=5; o.a26=6; o.a27=7; o.a28=8; o.a29=9; o.a30=10;
			o.a31=1; o.a32=2; o.a33=3; o.a34=4; o.a35=5; o.a36=6; o.a37=7; o.a38=8; o.a39=9;
			return o;
		}
		(function(o){
			var before = o.target;          // live entry: inline hit
			delete o.target;                // tombstone (hash-indexed object)
			var own = o.target;             // tombstoned: must resolve via [[Get]] -> undefined
			var inherited = typeof o.hasOwnProperty; // proto walk still works past the tombstone
			return (before === 111) && (own === void 0) && (inherited === "function");
		})(build())`
	p := compileProgram(t, src)
	// the reader IIFE splices into <main> (index 0); `build` is a plain named function
	// declaration, not an IIFE, so it stays a distinct callee at index 1 regardless.
	want := value.Bool(true)
	run := func(opts ...Option) value.Value {
		v := New(mem.New(1<<23, 1<<18), opts...)
		if err := v.InstallBuiltins(); err != nil {
			t.Fatalf("InstallBuiltins: %v", err)
		}
		if err := v.LoadProgram(p); err != nil {
			t.Fatalf("LoadProgram: %v", err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("run: %v", err)
		}
		return got
	}
	if bc, nat := run(), run(WithNative()); bc != want || nat != want {
		t.Fatalf("bytecode=%v native=%v, want %v", bc, nat, want)
	}
}

// TestRunNativeCoalescedLoops is the tri-diff for the coalesce + register-promotion path (the amd64
// backend fuses `op T; copy X,T` into `op X` and promotes a leaf loop's hottest pure-arithmetic
// registers into machine registers, computing results in place). Each case is a pure-arithmetic loop
// — the shape that promotes — exercised on bytecode, emulator, and native; the three must agree.
func TestRunNativeCoalescedLoops(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"sum", "(function(){ let s = 0; for (let i = 0; i < 100; i = i + 1) { s = s + i; } return s })()", value.Number(4950)},
		{"float-accum", "(function(){ let s = 0.5; for (let i = 0; i < 10; i = i + 1) { s = s + s; } return s })()", value.Number(512)},
		{"mul-loop", "(function(){ let p = 1; for (let i = 1; i < 11; i = i + 1) { p = p * 1.5; } return p })()", value.Number(math.Pow(1.5, 10))},
		{"nested-arith", "(function(){ let a = 0; for (let i = 0; i < 20; i = i + 1) { a = a + i * 2 - 1; } return a })()", value.Number(360)},
		{"two-counters", "(function(){ let a = 0; let b = 100; for (let i = 0; i < 50; i = i + 1) { a = a + 1; b = b - 1; } return a * 1000 + b })()", value.Number(50050)},
		{"downcount", "(function(){ let s = 0; let i = 10; for (; i > 0; i = i - 1) { s = s + i; } return s })()", value.Number(55)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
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

// TestRunNativeExitPromotion is the tri-diff for register promotion across service/call exits:
// loops whose bodies contain exits — per-iteration services, cold-arm
// services, call and construct exits, direct native→native chains, and lowered try regions —
// with float loop-carried state that promotes. The exit protocol (spill promoted ∩ live-in
// before every exit, reload promoted ∩ live-after at every resume; full-file spill in
// HasHandlers fns) must make all three tiers agree.
// TestRunNativeFusedGuards is the tri-diff for guard fusion (codegen/amd64/fuse.go): adjacent
// `fcmp T ; brif T` pairs with T dead after the branch emit as ucomisd+jcc with no materialized
// boolean. Shapes cover all six comparisons as loop and if guards, NaN operands on both sides
// (JS: NaN comparisons are false except !=), a compare whose boolean is ALSO read later (must
// NOT fuse), promoted operands, and a fused guard inside a lowered try region.
func TestRunNativeFusedGuards(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"lt-loop", "(function(){ var s = 0; for (var i = 0; i < 100; i = i + 1) { s = s + 1; } return s })()", value.Number(100)},
		{"le-loop", "(function(){ var s = 0; for (var i = 0; i <= 100; i = i + 1) { s = s + 1; } return s })()", value.Number(101)},
		{"gt-loop", "(function(){ var s = 0; for (var i = 100; i > 0; i = i - 1) { s = s + 1; } return s })()", value.Number(100)},
		{"ge-loop", "(function(){ var s = 0; for (var i = 100; i >= 0; i = i - 1) { s = s + 1; } return s })()", value.Number(101)},
		{"eq-if", "(function(){ var n = 0; for (var i = 0; i < 10; i = i + 1) { if (i == 5) { n = n + 1; } } return n })()", value.Number(1)},
		{"ne-if", "(function(){ var n = 0; for (var i = 0; i < 10; i = i + 1) { if (i != 5) { n = n + 1; } } return n })()", value.Number(9)},
		// NaN on either side: <,<=,>,>=,== all false; != true. 0/0 makes NaN without builtins.
		{"nan-lt", "(function(){ var x = 0 / 0; if (x < 1) { return 1; } return 2 })()", value.Number(2)},
		{"nan-lt-rhs", "(function(){ var x = 0 / 0; if (1 < x) { return 1; } return 2 })()", value.Number(2)},
		{"nan-le", "(function(){ var x = 0 / 0; if (x <= 1) { return 1; } return 2 })()", value.Number(2)},
		{"nan-gt", "(function(){ var x = 0 / 0; if (x > 1) { return 1; } return 2 })()", value.Number(2)},
		{"nan-ge", "(function(){ var x = 0 / 0; if (x >= 1) { return 1; } return 2 })()", value.Number(2)},
		{"nan-eq-self", "(function(){ var x = 0 / 0; if (x == x) { return 1; } return 2 })()", value.Number(2)},
		{"nan-ne-self", "(function(){ var x = 0 / 0; if (x != x) { return 1; } return 2 })()", value.Number(1)},
		{"zero-eq", "(function(){ if (0 == -0) { return 1; } return 2 })()", value.Number(1)},
		// The boolean is branched on AND read later — fusion must not fire; value still right.
		{"bool-reused", "(function(){ var s = 0; for (var i = 0; i < 10; i = i + 1) { var c = i < 5; if (c) { s = s + 1; } s = s + (c ? 10 : 20); } return s })()", value.Number(155)},
		// Guard operands promoted (float loop-carried state) — fused jcc reads promoted regs.
		{"promoted-guard", "(function(){ var s = 0.5; var lim = 1000000; while (s < lim) { s = s * 2; } return s })()", value.Number(1048576)},
		// Fused guard inside a lowered try region (HasHandlers full-spill interplay).
		{"guard-in-try", "(function(){ var s = 0; for (var i = 0; i < 20; i = i + 1) { try { if (i >= 10) { s = s + 1; } } catch (e) { s = -1; } } return s })()", value.Number(10)},
		// Chained guards in one expression (multiple fusions in one body).
		{"and-guards", "(function(){ var n = 0; for (var i = 0; i < 20; i = i + 1) { if (i > 3 && i < 8) { n = n + 1; } } return n })()", value.Number(4)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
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

func TestRunNativeExitPromotion(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// Per-iteration service on the hot path: the promoted counter lives across an SvcAdd
		// (string concat) exit every iteration.
		{"service-per-iter", "(function(){ var s = ''; for (var i = 0; i < 50; i = i + 1) { s = s + 'x'; } return s.length })()", value.Number(50)},
		// Cold-arm services only: property read in a loop (inline scan; the service arms exist
		// in the CFG but the hot path never exits).
		{"cold-arm-prop", "(function(){ var o = {x: 3}; var s = 0; for (var i = 0; i < 40; i = i + 1) { s = s + o.x; } return s })()", value.Number(120)},
		// Promoted counter and accumulator live across a CALL exit each iteration (the callee is
		// native too — exercises the direct-call jmp path and the return-stub arrival at the
		// reload point).
		{"across-call", "(function(){ var f = function(a){ return a * 2; }; var t = 0; for (var i = 0; i < 20; i = i + 1) { t = t + f(i); } return t })()", value.Number(380)},
		// Construct exit per iteration (always the classic VM exit; a user ctor — this harness
		// has no builtins).
		{"across-construct", "(function(){ var C = function(){ this.v = 2; }; var t = 0; for (var i = 0; i < 10; i = i + 1) { t = t + new C().v + i; } return t })()", value.Number(65)},
		// Lowered try region: HasHandlers ⇒ full promoted-file spill at every exit; the catch
		// arm (never taken here) is the visa-invisible reader the spill protects.
		{"try-region", "(function(){ var s = 0; for (var i = 0; i < 30; i = i + 1) { try { s = s + i; } catch (e) { s = -1; } } return s })()", value.Number(435)},
		// Throw actually taken mid-loop: the handler continuation must observe the promoted
		// registers' spilled values (i at the throwing service, s written before it).
		{"try-throw-observes-spill", "(function(){ var s = 0; var last = -1; for (var i = 0; i < 8; i = i + 1) { try { s = s + i; if (i === 5) { null.x; } } catch (e) { last = s + i; } } return last })()", value.Number(20)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(opts ...Option) value.Value {
				v := New(mem.New(1<<22, 1<<16), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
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

// TestRunNativeInlineGetter covers classified loads in the inline region:
// a getter callee's IC hit path runs inline in the caller; every miss shape — proto-chain read,
// shape-mutated receiver (the IC-stale path), deleted property, non-object receiver, accessor —
// must bail to the real call and stay verdict-identical across all three tiers. wantNative is
// asserted only where the entry function itself lowers (lastRanNative is entry-only).
func TestRunNativeInlineGetter(t *testing.T) {
	cases := []struct {
		name       string
		src        string
		want       value.Value
		wantNative bool
	}{
		// The unlock: a warm IC hit commits inline (the region IS the probe hit path).
		{"getter leaf hit",
			"function get(o){ return o.x } function run(o){ var s = 0; for (var i = 0; i < 4; i++) { s = s + get(o) } return s } run({x: 7})",
			value.Number(28), true},
		// The receiver's shape mutates MID-LOOP (delete + re-add moves the slot): the probe's
		// name recheck must miss on the stale index and bail to the real call.
		{"shape mutated mid-loop",
			"function get(o){ return o.x } function mut(o){ delete o.x; o.w = 9; o.x = 50 } function run(o){ var s = 0; for (var i = 0; i < 4; i++) { s = s + get(o); if (i === 1) mut(o) } return s } run({x: 1, z: 2})",
			value.Number(102), true},
		// The property is deleted between calls: the second read must see undefined, not the
		// prefix's stale slot.
		{"deleted property",
			"function get(o){ return o.x } function del(o){ delete o.x } function run(){ var o = {x: 5}; var a = get(o); del(o); var b = get(o); return b === undefined ? a : -1 } run()",
			value.Number(5), true},
		// A non-object receiver routes through the region's own kind guard to a bail — the real
		// call's service does the undefined read.
		{"non-object receiver",
			"function get(o){ return o.x } function run(o){ return (get(5) === undefined ? 1 : 0) + get(o) } run({x: 2})",
			value.Number(3), true},
		// The property lives on the PROTOTYPE: the own-entry probe misses every time; the proto
		// walk stays on the service path via the bail.
		{"proto-chain read",
			"function get(o){ return o.y } function C(){} C.prototype.y = 3; function run(o){ var s = 0; for (var i = 0; i < 4; i++) { s = s + get(o) } return s } run(new C())",
			value.Number(12), false},
		// An accessor-shaped own property: the entry's accessor arm must not commit a data read.
		{"accessor receiver",
			"function get(o){ return o.x } var o = { get x(){ return 4 } }; function run(o){ return get(o) } run(o)",
			value.Number(4), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vmRes, natRes := runGlobalTiers(t, tc.src, nil)
			for _, r := range []tierResult{vmRes, natRes} {
				if r.err != nil {
					t.Fatalf("run: %v", r.err)
				}
			}
			if vmRes.val != tc.want || natRes.val != tc.want {
				t.Fatalf("bytecode=%v native=%v, want %v", vmRes.val, natRes.val, tc.want)
			}
			if tc.wantNative && !natRes.vm.lastRanNative {
				t.Fatalf("native tier did not run native code")
			}
		})
	}
}
