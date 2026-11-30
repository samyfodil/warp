//go:build amd64 || arm64

package runtime

// Regression tests for compileExpr's register-layout contract: a compiled expression consumes exactly one
// temp slot, leaving its value in the register that was the temp cursor on entry. Every consecutive-register
// window builder (call arguments, `new` arguments, `super()` arguments, array-literal elements,
// OpConcatTemplate's substitutions) compiles its children in a loop and names the window by its base
// register, ignoring what each child's compileExpr returned, so a child that lands one slot higher shifts
// the whole window down by one.
//
// Two producers broke that contract:
//
//   - compileSplicedCall (splicelocal.go) allocated its result slot above the inlined call's argument
//     slots, so `f(x)` with one argument returned base+1. In a template that made `${f(n)}${"D"}${f(n)}`
//     read [raw n, "7", "D"]; with a number in the first slot (ref-word 0) the string flattener walked heap
//     cell 0 and panicked, with a string or object it silently produced a wrong string. The same shift hit
//     ordinary calls: `h(f(n))` passed h the value of f's argument.
//   - a plain `obj.#x = v` returned the value register at robj+1 instead of collapsing onto robj (the
//     compound `obj.#x += v` form always collapsed correctly).
//
// compiler.TestCompileExprLayout guards the contract structurally over a wider set of shapes; these cases
// pin the observable consequence, tier by tier. The layout is decided in the compiler, so all three tiers
// inherit any error: the pinned result, not the tier agreement, catches it. assertTierString lives in
// splice_lexical_this_test.go.

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// A template whose first and last substitutions are spliced 1-argument calls, with a number argument: the
// shifted window put the raw number where a string ref was expected (`slice bounds out of range [8:0]`).
func TestSpliceWindowTemplateNumberArg(t *testing.T) {
	src := "(function(n){ var f = o => o + 1; return `${f(n)}${\"D\"}${f(n)}`; })(6)"
	assertTierString(t, src, "7D7")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

// The silent miscompile: the same shape with a string argument reads a valid string cell, so nothing faults
// and the template evaluates to the wrong text ("xx!D" for "x!Dx!"). test262's
// intl402/Temporal/PlainDate/from/hebrew-keviah.js failed this way.
func TestSpliceWindowTemplateStringArg(t *testing.T) {
	src := "(function(s){ var f = o => o + \"!\"; return `${f(s)}${\"D\"}${f(s)}`; })(\"x\")"
	assertTierString(t, src, "x!Dx!")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

// One substitution is enough: the fault is about the window's base. `${f(s)}` alone read f's argument slot.
func TestSpliceWindowTemplateSingleSub(t *testing.T) {
	src := "(function(s){ var f = o => o + \"!\"; return `${f(s)}`; })(\"x\")"
	assertTierString(t, src, "x!")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

// BOUNDARY: a zero-argument spliced call always worked (its result slot was the base).
func TestSpliceWindowTemplateZeroArg(t *testing.T) {
	src := "(function(){ var f = () => \"q\"; return `${f()}${\"D\"}${f()}`; })()"
	assertTierString(t, src, "qDq")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

// Ordinary call arguments: `h(f(n), 5)` passed h (f's argument, f's result) instead of (f's result, 5).
func TestSpliceWindowCallArgs(t *testing.T) {
	src := `(function(n){ var f = o => o + 1; function h(a, b){ return a * 100 + b; } return h(f(n), 5); })(6)`
	assertTierString(t, src, "705")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

func TestSpliceWindowCallArgsSecond(t *testing.T) {
	src := `(function(n){ var f = o => o + 1; function h(a, b){ return a * 100 + b; } return h(5, f(n)); })(6)`
	assertTierString(t, src, "507")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

func TestSpliceWindowArrayLiteral(t *testing.T) {
	src := `(function(n){ var f = o => o + 1; return [f(n), 5, f(n)].join(","); })(6)`
	assertTierString(t, src, "7,5,7")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

func TestSpliceWindowNewArgs(t *testing.T) {
	src := `(function(n){ var f = o => o + 1; function C(a, b){ this.v = a * 100 + b; } return new C(f(n), 5).v; })(6)`
	assertTierString(t, src, "705")
	assertSpliced(t, bytecode.Disassemble(compileProgram(t, src)), src)
}

// A spliced call as the argument of another spliced call shifted the outer one's own parameter binding.
func TestSpliceWindowNestedSplicedArg(t *testing.T) {
	src := `(function(n){ var f = o => o + 1; var h = a => a * 100; return h(f(n)); })(6)`
	assertTierString(t, src, "700")
}

func TestSpliceWindowSuperArgs(t *testing.T) {
	src := `(function(n){
		class B { constructor(a, b){ this.v = a * 100 + b; } }
		class D extends B { constructor(k){ var f = o => o + 1; super(f(k), 5); } }
		return new D(n).v;
	})(6)`
	assertTierString(t, src, "705")
}

// An IIFE splice is the same producer under a different mark: `(function(t){...})(n)` as an argument.
func TestSpliceWindowIIFEArg(t *testing.T) {
	src := `(function(n){ function h(a, b){ return a * 100 + b; } return h((function(t){ return t + 1; })(n), 5); })(6)`
	assertTierString(t, src, "705")
}

// The second producer: a plain `obj.#x = v` left the object's dead register under its result, so
// `h(this.#x = 7, 5)` passed h (the object, 7).
func TestPrivateAssignWindowCallArgs(t *testing.T) {
	src := `(function(){
		class C { #x = 0; m(){ function h(a, b){ return a * 100 + b; } return h(this.#x = 7, 5); } }
		return new C().m();
	})()`
	assertTierString(t, src, "705")
}

// The same producer in a template window: the object landed in substitution 0 and the last was lost.
func TestPrivateAssignWindowTemplate(t *testing.T) {
	src := "(function(){\n" +
		"\tclass C { #x = 0; m(){ return `${this.#x = 7}${\"D\"}${this.#x = 3}`; } }\n" +
		"\treturn new C().m();\n" +
		"})()"
	assertTierString(t, src, "7D3")
}

// A private accessor takes the same plain-assign path (OpSetPrivateMethod rather than OpSetPrivate).
func TestPrivateAccessorAssignWindowCallArgs(t *testing.T) {
	src := `(function(){
		class C { #v = 0; get #g(){ return this.#v; } set #g(x){ this.#v = x; }
			m(){ function h(a, b){ return a * 100 + b; } return h(this.#g = 7, 5); } }
		return new C().m();
	})()`
	assertTierString(t, src, "705")
}

// BOUNDARY: the compound form `obj.#x += v` always collapsed correctly.
func TestPrivateCompoundAssignWindowCallArgs(t *testing.T) {
	src := `(function(){
		class C { #x = 1; m(){ function h(a, b){ return a * 100 + b; } return h(this.#x += 6, 5); } }
		return new C().m();
	})()`
	assertTierString(t, src, "705")
}
