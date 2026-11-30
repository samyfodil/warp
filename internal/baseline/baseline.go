// Package baseline builds a function's machine code from a hand-written template per bytecode
// instruction (docs/71): the template's few inline bytes, or a call to a hand-written jitcore, or a
// handoff that steps the instruction on the bytecode tier in the function's frame.
package baseline

import "github.com/samyfodil/warp/internal/bytecode"

// isJump reports whether op jumps to the target its A operand names.
func isJump(op bytecode.Op) bool {
	switch op {
	case bytecode.OpJump, bytecode.OpJumpIfTrue, bytecode.OpJumpIfFalse, bytecode.OpJumpIfNotNullish,
		bytecode.OpJumpIfNotLt, bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte,
		bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		return true
	}
	return false
}
