//go:build amd64 || arm64

package runtime

// Canary + oracle tests for the direct-call closure splice (compiler/splicelocal.go): a local closure
// `const c = <FuncLit>` whose only references are direct calls is never materialized (no OpMakeClosure, no
// upvalue boxes, no call frame); each call inlines the body, and a captured local used only by the inlined
// closure stays unboxed.
//
// The closure exists on no tier, so native == bytecode must agree bit-exact (runSRATiers /
// assertSRANumber). WIN cases also assert MAKECLOSURE is gone (BOXLOCAL for the
// compounding case); ESCAPE cases assert the tiers agree and MAKECLOSURE is still emitted, since a wrongly
// spliced escaping closure is a silent miscompile.

import (
	"strings"
	"testing"
)

// A spliced closure is never compiled into its own function proto: the disassembly has no `func f/`
// sub-function. A closure with no free variables uses MAKEFUNC, not MAKECLOSURE, so proto presence is the
// robust discriminator.

// assertSpliced fails if the `const f = …` closure was compiled into its own proto — i.e. NOT spliced.
func assertSpliced(t *testing.T, dis, src string) {
	t.Helper()
	if strings.Contains(dis, "func f/") {
		t.Fatalf("splice did not fire — `func f/` proto still compiled (src: %s):\n%s", src, dis)
	}
}

// assertNotSpliced fails if the `const f = …` closure was inlined — i.e. the mark WRONGLY fired on an
// escaping closure (its own proto must remain).
func assertNotSpliced(t *testing.T, dis, src string) {
	t.Helper()
	if !strings.Contains(dis, "func f/") {
		t.Fatalf("splice WRONGLY fired on an escaping closure — `func f/` proto missing (src: %s):\n%s", src, dis)
	}
}

func TestSpliceWinArrowLoop(t *testing.T) {
	src := `(function(){ var s = 0, n = 5; for (var i = 0; i < 50; i = i + 1) { const f = x => x + n; s = s + f(i); } return s; })()`
	assertSRANumber(t, src, 1475)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
	// The ONLY nested function was the spliced arrow, so the captured `n` must be unboxed (no BOXLOCAL).
	if strings.Contains(dis, "BOXLOCAL") {
		t.Fatalf("compounding unbox failed — BOXLOCAL still emitted (src: %s):\n%s", src, dis)
	}
}

func TestSpliceWinStatementBody(t *testing.T) {
	src := `(function(){ var s = 0, n = 1; for (var i = 0; i < 50; i = i + 1) { const f = function(){ return i + n; }; s = s + f(); } return s; })()`
	assertSRANumber(t, src, 1275)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
}

func TestSpliceWinSideEffectBody(t *testing.T) {
	src := `(function(){ var c = 0, n = 2; for (var i = 0; i < 50; i = i + 1) { const f = function(){ c = c + n; }; f(); } return c; })()`
	assertSRANumber(t, src, 100)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
}

// Spliced arithmetic in a hot loop across all SSE binary ops, a guard for native codegen dst==B aliasing: a
// spliced body `a OP k` binds the parameter to a transient call-temp, so compileBinaryExpr targets the right
// operand (`MUL r5,r4,r5`) and the lowering must not compute `a OP a`. Runs native and pins the exact sum.
func TestSpliceWinArithNative(t *testing.T) {
	cases := []struct {
		name string
		body string
		want float64
	}{
		{"mul", "a * 3", 14850},
		{"sub", "a - 1", 4850},
		{"div", "a / 2", 2475},
		{"add", "a + 3", 5250},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "(function(){ var f = function(a){ return " + tc.body + " }; var s = 0; for (var i = 0; i < 100; i = i + 1) s = s + f(i); return s; })()"
			assertSRANumber(t, src, tc.want) // bit-exact bytecode == native == emulator
			_, _, dis := runSRATiers(t, src)
			assertSpliced(t, dis, src)
		})
	}
}

func TestSpliceMultiCallSite(t *testing.T) {
	assertSRANumber(t, `(function(){ const f = x => x * 2; return f(3) + f(4); })()`, 14)
	_, _, dis := runSRATiers(t, `(function(){ const f = x => x * 2; return f(3) + f(4); })()`)
	assertSpliced(t, dis, `f(3)+f(4)`)

	assertSRANumber(t, `(function(){ var n = 0; function tick(){ n = n + 1; return n; } const f = (a, b) => a * 10 + b; return f(tick(), tick()); })()`, 12)

	assertSRANumber(t, `(function(){ var k = 7; const f = () => k + 1; return f() + f(); })()`, 16)

	// The argument is evaluated (with its side effect on a free var) before the body reads that var, as in a real call.
	assertSRANumber(t, `(function(){ var n = 0; const f = a => a + n; return f(n = 5); })()`, 10)

	assertSRANumber(t, `(function(){ var x = 100; const f = x => x + 1; return f(3) + x; })()`, 104)
}

// A spliced closure whose body directly calls a non-spliced (real) closure: the inlined body reads it from its unboxed enclosing slot.
func TestSpliceNestedCall(t *testing.T) {
	assertSRANumber(t, `(function(){ var d = 1; const f = x => x + d; const g = () => f(2); return g(); })()`, 3)
}

// ESCAPE cases: each must stay correct and leave the closure materialized.
func TestSpliceEscapeCorrectness(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"return", `(function(){ function mk(){ const f = x => x + 1; return f; } return mk()(7); })()`, 8},
		{"alias", `(function(){ const f = x => x + 1; var g = f; return g(3); })()`, 4},
		{"call_arg", `(function(){ function use(fn){ return fn(3); } const f = x => x + 1; return use(f); })()`, 4},
		{"prop_read", `(function(){ const f = x => x + 1; return f.name.length + f(3); })()`, 5}, // f.name="f" (len 1) + f(3)=4
		{"optional_call", `(function(){ const f = x => x + 1; return f?.(3); })()`, 4},
		{"spread_call", `(function(){ const f = (a, b) => a + b; var arr = [1, 2]; return f(...arr); })()`, 3},
		{"recursive", `(function(){ const f = n => n <= 1 ? 1 : n * f(n - 1); return f(5); })()`, 120},
		{"arity_mismatch", `(function(){ const f = (a, b) => a; return f(3); })()`, 3},
		{"reassign", `(function(){ var f = x => x + 1; f = x => x + 2; return f(3); })()`, 5},
		{"cross_capture", `(function(){ function mk(){ const f = x => x + 1; const g = function(){ return f(2); }; return g; } return mk()(); })()`, 3},
		{"nested_fn_body", `(function(){ const f = x => (y => x + y); return f(1)(2); })()`, 3},
		// A `"use strict"` directive: splicing would drop the FuncLit's strict mode into a non-strict parent (a
		// strictness/`.caller` hazard, test262 15.3.5.4_2-*gs).
		{"use_strict_directive", `(function(){ const f = function(a){ "use strict"; return a + 1 }; return f(2); })()`, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertNotSpliced(t, dis, tc.src)
		})
	}
}

func TestSpliceWithEvalDisable(t *testing.T) {
	// A direct eval anywhere in the function disables the splice (eval could observe f by name).
	src := `(function(){ function mk(){ const f = x => x + 1; var z = eval("1"); return f(3) + z - 1; } return mk(); })()`
	assertSRANumber(t, src, 4)
	_, _, dis := runSRATiers(t, src)
	assertNotSpliced(t, dis, src)
}

func TestSpliceShadowSuppressed(t *testing.T) {
	src := `(function(){ function outer(f){ return f(1); } const g = x => x + 100; return outer(g); })()`
	assertSRANumber(t, src, 101)
}

// A leading `var` prologue in the spliced body: WIN cases must splice (0 MAKECLOSURE); ESCAPE cases must keep the closure real.

// TestSpliceWinLocalVar: a single prologue `var t = x*n; return t+1;`, the one-local-one-use shape.
func TestSpliceWinLocalVar(t *testing.T) {
	src := `(function(){ var s=0, n=3; for (var i=0;i<50;i=i+1){ const f = x => { var t = x * n; return t + 1; }; s = s + f(i); } return s; })()`
	assertSRANumber(t, src, 3725)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("splice did not fire — MAKECLOSURE still emitted (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinLocalVarMultiDecl: the second prologue decl reads the first, so decls bind in source order.
func TestSpliceWinLocalVarMultiDecl(t *testing.T) {
	src := `(function(){ var s=0; for (var i=0;i<50;i=i+1){ const f = a => { var u = a + 1; var w = u * 2; return w; }; s = s + f(i); } return s; })()`
	assertSRANumber(t, src, 2550)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("splice did not fire — MAKECLOSURE still emitted (src: %s):\n%s", src, dis)
	}
}

// The prologue is true var hoisting: a forward reference reads the hoisted `undefined`, never an enclosing
// same-named binding. `var p = q` (q declared later, shadowing the enclosing q=7) must read f's hoisted q;
// a per-decl bind-then-init would read 7.
func TestSpliceVarHoistForwardRef(t *testing.T) {
	src := `(function(){ var q = 7; const f = x => { var p = q; var q = x; return (typeof p === "undefined") ? 1 : 0; }; return f(5); })()`
	assertSRANumber(t, src, 1)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
}

// An early return must skip the statements after it: the closure mutates an enclosing counter `hit` only on
// the fall-through path, so f(-1) leaves hit at 0.
func TestSpliceWinEarlyReturnSkipsEffect(t *testing.T) {
	src := `(function(){ var hit = 0; const f = x => { if (x < 0) return 0; hit = hit + 1; return x; }; var a = f(-1); var b = f(2); return a * 100 + b * 10 + hit; })()`
	assertSRANumber(t, src, 21)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
}

// Multiple spliced call sites each with an early return, driven in a loop (register reuse across sites and
// the native result-slot pattern); f clamps negatives to 0.
func TestSpliceWinEarlyReturnLoopNative(t *testing.T) {
	src := `(function(){ var s = 0; for (var i = -3; i < 4; i = i + 1) { const f = x => { if (x < 0) return 0; return x * x; }; s = s + f(i); } return s; })()`
	assertSRANumber(t, src, 14)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
}

// TestSpliceEscapeVarPrologue: each case must stay correct and keep the closure real (the mark must not fire).
func TestSpliceEscapeVarPrologue(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// `let` local — block-scoped/TDZ'd, not a hoistable plain register.
		{"let_local", `(function(){ const f = x => { let t = x; return t; }; return f(5); })()`, 5},
		{"const_local", `(function(){ const f = x => { const t = x; return t; }; return f(5); })()`, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertNotSpliced(t, dis, tc.src)
		})
	}
}

// Multi / early return: funcCompiler.spliceRet redirects every `return` inside a spliced body to a shared
// result slot plus a jump to the join point, instead of OpReturn. WIN cases must splice (0 MAKECLOSURE);
// ESCAPE cases must keep the closure real.

// TestSpliceWinEarlyReturnIf: the return is not the final statement (it is nested inside an `if`).
func TestSpliceWinEarlyReturnIf(t *testing.T) {
	src := `(function(){ var s=0; for(var i=-3;i<3;i=i+1){ const f = x => { if (x < 0) return 0; return x * 2; }; s = s + f(i); } return s; })()`
	assertSRANumber(t, src, 6)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("splice did not fire — MAKECLOSURE still emitted (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinMultiReturnIfElseBlock: two returns, one nested in a braced if-body, one after it; both land on
// the same shared result slot.
func TestSpliceWinMultiReturnIfElseBlock(t *testing.T) {
	src := `(function(){ var s=0; for (var i=0;i<5;i=i+1){ const f = x => { if (x === 0) { return 100; } return x + 1; }; s = s + f(i); } return s; })()`
	assertSRANumber(t, src, 114)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("splice did not fire — MAKECLOSURE still emitted (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinIfBlockBodyWithPrologue: a var prologue feeding an `if` whose THEN arm is a block with a
// reassignment and a `return`, plus a trailing `return`.
func TestSpliceWinIfBlockBodyWithPrologue(t *testing.T) {
	src := `(function(){ var s=0; for (var i=0;i<5;i=i+1){ const f = x => { var t = x + 1; if (t > 3) { t = t + 1; return t; } return 0; }; s = s + f(i); } return s; })()`
	assertSRANumber(t, src, 11)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("splice did not fire — MAKECLOSURE still emitted (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinFallOffEndUndefined: a path that never reaches a `return` yields undefined from the result
// slot's pre-initialized value.
func TestSpliceWinFallOffEndUndefined(t *testing.T) {
	src := `(function(){ const f = x => { if (x > 0) return x; }; return (f(-5) === undefined) ? 42 : 0; })()`
	assertSRANumber(t, src, 42)
	_, _, dis := runSRATiers(t, src)
	assertSpliced(t, dis, src)
}

// TestSpliceWinNestedReturns: `outer` splices; its body calls `inner`, whose name is referenced from inside
// outer's FuncLit, which nestedCaptureNames sees as a capture by a nested closure, so `inner` stays a plain
// MAKEFUNC function. outer's own `return`s must still redirect to outer's result slot via
// funcCompiler.spliceRet across a nested compileFunc boundary. Strict: a sloppy outer making a real call is
// refused by spliceableFuncLit, since inner's legacy .caller would read the enclosing function.
func TestSpliceWinNestedReturns(t *testing.T) {
	src := `(function(){ "use strict"; const inner = a => { if (a > 0) return a; return -a; }; const outer = b => { return inner(b) + 1; }; return outer(-4); })()`
	assertSRANumber(t, src, 5)
	_, _, dis := runSRATiers(t, src)
	if strings.Contains(dis, "func outer/") {
		t.Fatalf("outer did not splice — `func outer/` proto still compiled (src: %s):\n%s", src, dis)
	}
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("expected 0 MAKECLOSURE (inner has no free vars, so MAKEFUNC even unspliced) (src: %s):\n%s", src, dis)
	}
}

// TestSpliceEscapeControlFlow: a switch/try/labeled/with/using, or any non-`var` declaration (including one
// reachable only through an if-branch or nested block) must bail: spliceStmtOK rejects the shape
// structurally and spliceHasForbidden rejects the decl node on its own (defense in depth). Each case must
// stay correct and keep the closure real.
func TestSpliceEscapeControlFlow(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// a `let` inside a nested block — block-scoped/TDZ'd, never a hoistable plain register (VAR-ONLY).
		{"let_in_block", `(function(){ const f = x => { { let t = x; return t; } }; return f(5); })()`, 5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertNotSpliced(t, dis, tc.src)
		})
	}
}

// TestSpliceWinLoopAndVarAnywhere: loops, and a `var` declared anywhere (not only in a leading prologue), splice.
func TestSpliceWinLoopAndVarAnywhere(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"loop_in_body", `(function(){ const f = x => { var s = 0; for (var i=0;i<x;i=i+1) s = s + i; return s; }; return f(5); })()`, 10},
		{"var_in_if_branch", `(function(){ const f = x => { if (x > 0) { var t = x; return t; } return 0; }; return f(5); })()`, 5},
		{"decl_after_stmt", `(function(){ var out = 0; const f = x => { out = out + x; var t = x; return out + t; }; return f(5); })()`, 10},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertSpliced(t, dis, tc.src)
		})
	}
}

// Nested splice (spliceNestedClosures): a local closure `mk` whose body declares exactly one nested
// `var c = <FuncLit>` (itself direct-call-only, dominated, spliceable) splices too, and every `c(args)`
// inside it inlines again, so neither gets a proto / MAKECLOSURE / MAKEFUNC.

// assertProtoAbsent fails if a `func <name>/` proto appears in the disassembly, the same discriminator as
// assertSpliced/assertNotSpliced for a caller-chosen name.
func assertProtoAbsent(t *testing.T, dis, name, src string) {
	t.Helper()
	if strings.Contains(dis, "func "+name+"/") {
		t.Fatalf("splice did not fully fire — `func %s/` proto still compiled (src: %s):\n%s", name, src, dis)
	}
}

// assertProtoPresent fails if a `func <name>/` proto is missing: the outer closure (mk) must stay real when its
// nested candidate (c) fails a gate.
func assertProtoPresent(t *testing.T, dis, name, src string) {
	t.Helper()
	if !strings.Contains(dis, "func "+name+"/") {
		t.Fatalf("splice WRONGLY fired — `func %s/` proto missing (src: %s):\n%s", name, src, dis)
	}
}

// TestSpliceWinNestedVarPrologueClosure: a single `var g = function(){...}; return g();` prologue decl in f's
// body, where g reads f's parameter `x`. Once f splices, x is f's own register in the same frame, so g's
// inlined body needs no closure or box.
func TestSpliceWinNestedVarPrologueClosure(t *testing.T) {
	src := `(function(){ const f = x => { var g = function(){ return x; }; return g(); }; return f(5); })()`
	assertSRANumber(t, src, 5)
	_, _, dis := runSRATiers(t, src)
	assertProtoAbsent(t, dis, "f", src)
	assertProtoAbsent(t, dis, "g", src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinNestedClosureExactShape: `mk` is direct-call-only in a loop and declares a nested closure `c`;
// both splice, so the whole loop body is closure-free.
func TestSpliceWinNestedClosureExactShape(t *testing.T) {
	src := `(function(){ var s=0; var mk = function(i){ var c = function(x){ return x + 1; }; return c(i); }; for (var j=0;j<50;j=j+1){ s = s + mk(j); } return s })()`
	assertSRANumber(t, src, 1275)
	_, _, dis := runSRATiers(t, src)
	assertProtoAbsent(t, dis, "mk", src)
	assertProtoAbsent(t, dis, "c", src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinNestedClosureArrow: the arrow-body variant, with c capturing a free variable `n` from outside mk.
func TestSpliceWinNestedClosureArrow(t *testing.T) {
	src := `(function(){ var s=0, n=5; var mk = function(i){ var c = x => x + n; return c(i); }; for (var j=0;j<50;j=j+1){ s = s + mk(j); } return s })()`
	assertSRANumber(t, src, 1475)
	_, _, dis := runSRATiers(t, src)
	assertProtoAbsent(t, dis, "mk", src)
	assertProtoAbsent(t, dis, "c", src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", src, dis)
	}
	if strings.Contains(dis, "BOXLOCAL") {
		t.Fatalf("compounding unbox failed — BOXLOCAL still emitted for `n` (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinNestedClosureVarPrologueEarlyReturn: the nested closure's own body hoists a `var t` and returns
// early on one path.
func TestSpliceWinNestedClosureVarPrologueEarlyReturn(t *testing.T) {
	src := `(function(){ var mk = function(i){ var c = function(x){ var t = x*2; if (t<0) return 0; return t; }; return c(i); }; return mk(-3) + mk(4); })()`
	assertSRANumber(t, src, 8)
	_, _, dis := runSRATiers(t, src)
	assertProtoAbsent(t, dis, "mk", src)
	assertProtoAbsent(t, dis, "c", src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinNestedClosureTwoLevels: mk -> c -> d, a two-level nested-splice chain.
func TestSpliceWinNestedClosureTwoLevels(t *testing.T) {
	src := `(function(){ var mk = function(i){ var c = function(x){ var d = function(y){ return y * 2; }; return d(x) + 1; }; return c(i); }; return mk(3) + mk(10); })()`
	assertSRANumber(t, src, 28)
	_, _, dis := runSRATiers(t, src)
	assertProtoAbsent(t, dis, "mk", src)
	assertProtoAbsent(t, dis, "c", src)
	assertProtoAbsent(t, dis, "d", src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", src, dis)
	}
}

// TestSpliceWinNestedClosureLoopBody: the nested closure c's own body may contain a loop.
func TestSpliceWinNestedClosureLoopBody(t *testing.T) {
	src := `(function(){ var mk = function(){ var c = function(x){ var s=0; for(var k=0;k<x;k=k+1) s=s+k; return s; }; return c(4); }; return mk(); })()`
	assertSRANumber(t, src, 6)
	_, _, dis := runSRATiers(t, src)
	assertProtoAbsent(t, dis, "mk", src)
	assertProtoAbsent(t, dis, "c", src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", src, dis)
	}
}

// TestSpliceEscapeNestedClosure: mk must stay a real closure (proto present) in each case, while remaining correct.
func TestSpliceEscapeNestedClosure(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Two nested FuncLit prologue decls: spliceNestedClosures bails (sibling-capture hazard: `b`'s body could
		// reference `a`, or vice versa).
		{"two_nested_decls", `(function(){ var mk = function(){ var a = function(){ return 1; }; var b = function(){ return 2; }; return a()+b(); }; return mk(); })()`, 3},
		// The nested closure escapes (mk returns c itself): the counting invariant (strCount[c] != 1+callCount[c])
		// catches it.
		{"nested_escapes", `(function(){ var mk = function(){ var c = function(){ return 9; }; return c; }; return mk()(); })()`, 9},
		// The nested closure is self-referential: nestedCaptureNames descends into c's own body and sees the
		// `c(x-1)` reference.
		{"nested_recursive", `(function(){ var mk = function(){ var c = function f(x){ return x<=1?1:x*c(x-1); }; return c(5); }; return mk(); })()`, 120},
		// The nested closure has a non-spliceable body (a `switch`): spliceableFuncLit(c) fails, so mk stays real.
		{"nested_nonspliceable_body", `(function(){ var mk = function(){ var c = function(x){ switch(x) { case 4: return 6; default: return 0; } }; return c(4); }; return mk(); })()`, 6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertProtoPresent(t, dis, "mk", tc.src)
		})
	}
}

// IIFE splice (splicelocal.go): a directly-invoked FuncLit `(function(){...})()` / `(()=>{...})()` inlines its
// body at its own call site via compileSplicedCall. An IIFE callee is never name-bound, so it cannot escape:
// only spliceability (spliceableFuncLit), exact arity and the non-optional/no-spread gate apply.
//
// Every test source is wrapped in an outer `(function(){ ... })()` at script scope; a spliceable nested IIFE
// splices where it stands (spliceNestedIIFEs), so a WIN case splices both levels into `<main>` (exactly one
// `func ` proto) and an ESCAPE case keeps three.

// assertProtoCount fails unless dis contains exactly n occurrences of "func " (one per compiled function,
// including `<main>`): WIN = 1, ESCAPE = 3 for the single-outer-wrapper shape used below.
func assertProtoCount(t *testing.T, dis string, n int, src string) {
	t.Helper()
	if got := strings.Count(dis, "func "); got != n {
		t.Fatalf("proto count = %d, want %d (src: %s):\n%s", got, n, src, dis)
	}
}

// TestSpliceIIFEWin: WIN cases — the inner IIFE must splice, and with it the wrapper (1 proto: <main>).
func TestSpliceIIFEWin(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"nested_iife", `(function(){ return (function(){ return 7; })(); })()`, 7},
		{"iife_with_arg", `(function(){ return (function(a){ return a+1; })(41); })()`, 42},
		{"two_arrow_iifes", `(function(){ return (() => 5)() + (() => 6)(); })()`, 11},
		{"var_prologue", `(function(){ return (function(){ var t = 3; return t*t; })(); })()`, 9},
		{"early_return", `(function(){ return (function(a){ if(a<0) return 0; return a+1; })(-5); })()`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertProtoCount(t, dis, 1, tc.src)
			if strings.Contains(dis, "MAKECLOSURE") {
				t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", tc.src, dis)
			}
		})
	}
}

// TestSpliceIIFEWinInLoop: an IIFE called every loop iteration, capturing the loop variable `i`, which is used
// only by the spliced IIFE and so never gets boxed. The wrapper uses MAKEFUNC (zero free vars), so "no
// MAKECLOSURE anywhere" is the guard that the IIFE spliced and its capture unboxed.
func TestSpliceIIFEWinInLoop(t *testing.T) {
	src := `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s = s + (function(){ return i+1; })(); } return s; })()`
	assertSRANumber(t, src, 1275)
	_, _, dis := runSRATiers(t, src)
	assertProtoCount(t, dis, 1, src)
	if strings.Contains(dis, "MAKECLOSURE") {
		t.Fatalf("splice/unbox did not fully fire — MAKECLOSURE still emitted (src: %s):\n%s", src, dis)
	}
}

// TestSpliceIIFEEscape: ESCAPE / no-fire cases — the inner IIFE must NOT splice (3 protos: <main> + outer
// wrapper + the inner IIFE's own proto), while remaining correct on plain sloppy-mode semantics.
func TestSpliceIIFEEscape(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"spread_call", `(function(){ return (function(){ return 9; })(...[]); })()`, 9},
		{"optional_call", `(function(){ return (function(){ return 8; })?.(); })()`, 8},
		{"arity_mismatch", `(function(){ return (function(a,b){ return (a||0)+(b||0); })(3); })()`, 3},
		// Uses `this`: spliceableFuncLit rejects any this/arguments/super/new.target reference (splicing would rebind
		// `this` to the enclosing function's).
		{"uses_this", `(function(){ return (function(){ return this === undefined ? 1 : 2; })(); })()`, 2},
		// A named function expression IIFE: fn.Name != "" is rejected (a named FuncLit binds its own name inside its
		// body, a self-reference channel splicing does not model).
		{"named_iife", `(function(){ return (function fac(n){ return n; })(4); })()`, 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertProtoCount(t, dis, 3, tc.src)
		})
	}
}

// Loops and var-hoisting in a spliceable body (named-local, nested or IIFE alike): `for`/`while`/`do-while`
// loops and `var` declarations anywhere. These cases use the IIFE form, which needs no counting-invariant or
// dominance proof, so only the body-shape rules gate splicing.

// TestSpliceIIFEWinV21LoopsAndVars: WIN cases: the inner IIFE splices, and with it the wrapper (1 proto: <main>).
func TestSpliceIIFEWinV21LoopsAndVars(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"loop_sum", `(function(){ return (function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+i; } return s; })(); })()`, 1225},
		// A `var` declared inside the loop body is hoisted to one slot, reused across iterations.
		{"loop_body_var", `(function(){ return (function(){ var s=0; for(var i=0;i<10;i=i+1){ var t=i*2; s=s+t; } return s; })(); })()`, 90},
		{"while_loop", `(function(){ return (function(){ var n=5, f=1; while(n>1){ f=f*n; n=n-1; } return f; })(); })()`, 120},
		// A `var` in a nested block inside the loop, plus an early `return` from inside the loop (spliceRet
		// composing with loop support).
		{"nested_block_var_early_return", `(function(){ return (function(a){ var s=0; for(var i=0;i<a;i=i+1){ if(i==3) return s; { var q=i; s=s+q; } } return s; })(6); })()`, 3},
		// Forward-ref hoist across a loop: x is hoisted to undefined before the loop and stays undefined throughout,
		// since `var x=10` only runs after it.
		{"forward_ref_across_loop", `(function(){ return (function(){ var s=0; for(var i=0;i<3;i=i+1){ s = s + (typeof x === "undefined" ? 1 : 0); } var x=10; return s; })(); })()`, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertProtoCount(t, dis, 1, tc.src)
			if strings.Contains(dis, "MAKECLOSURE") {
				t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", tc.src, dis)
			}
		})
	}
}

// TestSpliceIIFEEscapeV21: ESCAPE cases: the inner IIFE must NOT splice (3 protos: <main>, outer wrapper, the
// inner IIFE; 4 if the un-spliced IIFE compiles a further nested function), while remaining correct.
func TestSpliceIIFEEscapeV21(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		want   float64
		protos int
	}{
		// `for-of`: spliceStmtOK has no case for *ast.ForOfStmt, so its default rejects the whole body.
		{"for_of", `(function(){ return (function(){ var s=0; for (var v of [1,2,3]) { s=s+v; } return s; })(); })()`, 6, 3},
		// `let` in a for-head: spliceVarDeclOK rejects any Kind != "var", so the whole body bails.
		{"let_in_loop_header", `(function(){ return (function(){ var s=0; for(let i=0;i<3;i=i+1){ s=s+i; } return s; })(); })()`, 3, 3},
		// A nested function declaration in the body is forbidden as an IIFE-splice blocker (spliceStmtOK's default
		// case / spliceHasForbidden's *ast.FuncDecl case). g itself is spliced (funcdecl_splice.go rewrites an
		// eligible top-level `function g(){...}` into the `var g = <FuncLit>` form), leaving <main>, the outer
		// wrapper and the un-spliced inner IIFE.
		{"nested_func_decl", `(function(){ return (function(){ function g(){return 2;} return g()+1; })(); })()`, 3, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertProtoCount(t, dis, tc.protos, tc.src)
		})
	}
}

// Script-scope IIFE splice (splicelocal.go): a directly-invoked `(function(){...})()` at program scope
// (parent==nil) splices, erasing the outer call frame. Sound because an IIFE callee is never name-bound: its
// `var`s hoist to <main>-frame register slots and its free vars resolve to globals. A named script-scope
// `var c = fn` stays gated (c is a global the counting invariant cannot fully see). Plain scripts only
// (modules / eval excluded in compiler.go). These tests are bare, so a spliced case is 1 proto (<main> only).

// TestSpliceIIFEScriptScopeWin: a bare script-scope IIFE must splice (1 proto, no MAKECLOSURE), correct value.
func TestSpliceIIFEScriptScopeWin(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"trivial", `(function(){ return 42; })()`, 42},
		{"loop_sum", `(function(){ var s=0; for(var i=0;i<50;i=i+1){ s=s+i; } return s; })()`, 1225},
		{"free_var_to_global", `var g=5; (function(){ return g+1; })()`, 6},
		{"own_var_shadows_global", `var s=100; (function(){ var s=1; return s; })()`, 1},
		{"while_and_body_var", `(function(){ var n=5, f=1; while(n>1){ var d=n; f=f*d; n=n-1; } return f; })()`, 120},
		{"with_arg", `(function(a){ return a*a; })(7)`, 49},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertProtoCount(t, dis, 1, tc.src)
			if strings.Contains(dis, "MAKECLOSURE") {
				t.Fatalf("expected 0 MAKECLOSURE (src: %s):\n%s", tc.src, dis)
			}
		})
	}
}

// TestSpliceIIFEScriptScopeNoFire: shapes that must NOT splice at script scope — a NAMED script-scope closure
// (c is a global — escape-unsound, stays gated), and a `this`-using IIFE (spliceableFuncLit rejects this).
// Each keeps its own proto (>= 2 total) and stays correct on plain sloppy Node semantics.
func TestSpliceIIFEScriptScopeNoFire(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		want   float64
		protos int
	}{
		{"named_local_at_script", `var c = function(){ return 1; }; c() + c();`, 2, 2},
		{"iife_uses_this", `(function(){ return this === undefined ? 1 : 2; })()`, 2, 2},
		// A nested IIFE inside the outer body splices where it stands, and the outer with it (1 proto). The inner
		// `var s` shadows the outer's only inside the inner body.
		{"nested_iife_both_splice", `(function(){ var s=100; var t=(function(){ var s=1; return s; })(); return s+t; })()`, 101, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertSRANumber(t, tc.src, tc.want)
			_, _, dis := runSRATiers(t, tc.src)
			assertProtoCount(t, dis, tc.protos, tc.src)
		})
	}
}
