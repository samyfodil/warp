package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/parser"
)

// A local-free program compiles with no hoist-init and temporaries starting at r0, so the
// expression-only golden path the tri-diff oracle depends on is undisturbed.
func TestCompileNoLocalsUnchanged(t *testing.T) {
	art := compileSrc(t, "1 % 2 * 3")
	want := "func <main>/0 (regs=1):\n" +
		"  0000  LOADSMALLINT r0, #3\n" +
		"  0001  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// A script-level var is a global binding (real script semantics — a nested function sees it
// without a closure): it is hoisted to undefined, its initializer is a SETGLOBAL, and a read is a
// GETGLOBAL, all keyed by the interned name. (A function-local var still takes a register slot.)
func TestCompileVarGolden(t *testing.T) {
	art := compileSrc(t, "var x = 5; x")
	want := "func <main>/0 (regs=1):\n" +
		"  0000  LOADUNDEF   r0\n" +
		"  0001  SETGLOBAL   g0, r0  ; \"x\"\n" +
		"  0002  LOADSMALLINT r0, #5\n" +
		"  0003  SETGLOBAL   g0, r0  ; \"x\"\n" +
		"  0004  GETGLOBAL   r0, g0  ; \"x\"\n" +
		"  0005  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	// Constants: just the interned global name "x" (the 5 rides the instruction as a small int).
	if len(art.Constants) != 1 || !art.Constants[0].IsStringConst() {
		t.Fatalf("constants = %v, want [StringConst]", art.Constants)
	}
}

// An identifier with no local binding compiles to a GETGLOBAL keyed by the interned name.
func TestCompileGlobalReadGolden(t *testing.T) {
	art := compileSrc(t, "undefined")
	want := "func <main>/0 (regs=1):\n" +
		"  0000  GETGLOBAL   r0, g0  ; \"undefined\"\n" +
		"  0001  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if len(art.Strings) != 1 || art.Strings[0] != "undefined" {
		t.Fatalf("Strings = %q, want [undefined]", art.Strings)
	}
}

// Assignment to an undeclared name compiles to SETGLOBAL; a later read is GETGLOBAL on the
// same interned name.
func TestCompileGlobalAssignGolden(t *testing.T) {
	art := compileSrc(t, "g = 5; g")
	want := "func <main>/0 (regs=1):\n" +
		"  0000  LOADSMALLINT r0, #5\n" +
		"  0001  SETGLOBAL   g0, r0  ; \"g\"\n" +
		"  0002  GETGLOBAL   r0, g0  ; \"g\"\n" +
		"  0003  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	// The 5 rides the instruction as a small int; the global name "g" rides the constant pool as a
	// StringConst (constant 0, Strings[0]) exactly like a property name, so a native global
	// read can materialize its ref with OpStrConst.
	if len(art.Constants) != 1 || !art.Constants[0].IsStringConst() || len(art.Strings) != 1 || art.Strings[0] != "g" {
		t.Fatalf(`constants / strings = %v / %q, want [StringConst "g"]`, art.Constants, art.Strings)
	}
}

// The statement spine compiles without error for the supported forms.
func TestCompileStatements(t *testing.T) {
	srcs := []string{
		"var x = 1;",
		"var a = 1, b = 2; a + b",
		"let y = 2; const z = 3; y + z",
		"var x; x",
		"var x = 1; x = x + 1; x",
		";;;",
		"var x = 0; if (x < 1) { x = 5; } x",
		"var r; if (1 > 2) { r = 1; } else { r = 2; } r",
		"throw 1",
		"var x = 5; if (x === 5) { throw x; }",
		"{ var x = 1; }",
		"{ using r = { [Symbol.dispose]() {} }; }",
		"{ using a = null, b = null; }",
	}
	for _, src := range srcs {
		t.Run(src, func(t *testing.T) {
			prog, err := parser.Parse("test.js", src)
			if err != nil {
				t.Fatalf("parse(%q): %v", src, err)
			}
			if _, err := Compile(prog); err != nil {
				t.Fatalf("compile(%q): %v", src, err)
			}
		})
	}
}
