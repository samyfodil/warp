package compiler

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
)

// A class desugars to a constructor function (MAKEFUNC) whose .prototype (read with GETPROP) carries
// the instance methods and whose own properties carry the static methods. Each member is installed
// with the ordinary define op (SETPROP / DEFINEGETTER / ...) then made non-enumerable with CLEARENUM.
func TestCompileClassGolden(t *testing.T) {
	art := compileSrc(t, "class C { m() {} static s() {} }")
	// A class binding is a script-level lexical: TDZ-hoisted (LOADTDZ + SETGLOBALLEX) and defined onto
	// the global lexical record (SETGLOBALLEX), not the global object. The named class also binds its own
	// name as an immutable lexical INSIDE the class (r0: LOADTDZ + BOXLOCAL, then SETBOX to the class once
	// built) — a captured box the members would close over; emitted even when unreferenced (see compileClass).
	want := "func <main>/0 (regs=4):\n" +
		"  0000  LOADTDZ     r0\n" +
		"  0001  SETGLOBALLEX g0, r0\n" +
		"  0002  LOADTDZ     r0\n" + // the inner class-name binding (TDZ until the class is built)
		"  0003  BOXLOCAL    r0\n" +
		"  0004  MAKEFUNC    r1, fn1\n" + // the constructor (its .prototype is auto-created at runtime)
		"  0005  GETPROP     r2, r1, k1  ; \"prototype\"\n" +
		"  0006  SETBOX      r0, r1\n" + // initialize the class-name binding to the class
		"  0007  MAKEFUNC    r3, fn2\n" + // instance method m → onto the prototype, define-own non-enumerable
		"  0008  DEFINEMETHOD r2, k2, r3  ; \"m\"\n" +
		"  0009  MAKEFUNC    r3, fn3\n" + // static method s → onto the constructor, define-own non-enumerable
		"  0010  DEFINEMETHOD r1, k3, r3  ; \"s\"\n" +
		"  0011  MOV         r0, r1\n" + // collapse the class value onto the key-region base
		"  0012  SETGLOBALLEX g0, r0\n" +
		"  0013  LOADUNDEF   r0\n" +
		"  0014  RETURN      r0\n" +
		"func C/0 (regs=1):\n" +
		"  0000  NOP         \n" +
		"  0001  LOADUNDEF   r0\n" +
		"  0002  RETURN      r0\n" +
		"func m/0 (regs=1):\n" +
		"  0000  NOP         \n" +
		"  0001  LOADUNDEF   r0\n" +
		"  0002  RETURN      r0\n" +
		"func s/0 (regs=1):\n" +
		"  0000  NOP         \n" +
		"  0001  LOADUNDEF   r0\n" +
		"  0002  RETURN      r0\n"
	if got := bytecode.Disassemble(art); got != want {
		t.Errorf("disassembly mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

// Classes cover plain classes + fields/static blocks + extends/super + private fields/methods/
// accessors (rest params, generator AND async methods too, computed super).
