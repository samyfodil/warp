package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// An object literal compiles to NEWOBJECT followed by a DEFINEPROP per data property — a
// CreateDataProperty ([[DefineOwnProperty]], not [[Set]]) so an inherited read-only/accessor name
// does not interfere; each property name is a string constant (k-indexed), like OpSetProp.
func TestCompileObjectLiteralGolden(t *testing.T) {
	art := compileSrc(t, "({a: 1, b: 2})")
	want := "func <main>/0 (regs=2):\n" +
		"  0000  NEWOBJECT   r0\n" +
		"  0001  LOADSMALLINT r1, #1\n" +
		"  0002  DEFINEPROP  r0, k0, r1\n" +
		"  0003  LOADSMALLINT r1, #2\n" +
		"  0004  DEFINEPROP  r0, k1, r1\n" +
		"  0005  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
	if len(art.Strings) != 2 || art.Strings[0] != "a" || art.Strings[1] != "b" {
		t.Fatalf("Strings = %q, want [a b]", art.Strings)
	}
}

// Static member read is GETPROP with dst reusing the object register; the name is a constant.
func TestCompileMemberReadGolden(t *testing.T) {
	art := compileSrc(t, "var o = {}; o.x")
	want := "func <main>/0 (regs=1):\n" +
		"  0000  LOADUNDEF   r0\n" +
		"  0001  SETGLOBAL   g0, r0  ; \"o\"\n" +
		"  0002  NEWOBJECT   r0\n" +
		"  0003  SETGLOBAL   g0, r0  ; \"o\"\n" +
		"  0004  GETGLOBAL   r0, g0  ; \"o\"\n" +
		"  0005  GETPROP     r0, r0, k1  ; \"x\"\n" +
		"  0006  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// Member assignment is SETPROP and evaluates to the assigned value.
func TestCompileMemberWriteGolden(t *testing.T) {
	art := compileSrc(t, "var o = {}; o.x = 5")
	want := "func <main>/0 (regs=2):\n" +
		"  0000  LOADUNDEF   r0\n" +
		"  0001  SETGLOBAL   g0, r0  ; \"o\"\n" +
		"  0002  NEWOBJECT   r0\n" +
		"  0003  SETGLOBAL   g0, r0  ; \"o\"\n" +
		"  0004  GETGLOBAL   r0, g0  ; \"o\"\n" +
		"  0005  LOADSMALLINT r1, #5\n" +
		"  0006  SETPROP     r0, k1, r1  ; \"x\"\n" +
		"  0007  MOV         r0, r1\n" + // collapse the assignment result to one temp (so f(o.x=v) passes v, not o)
		"  0008  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}
