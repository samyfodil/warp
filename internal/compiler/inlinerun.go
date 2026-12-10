package compiler

import "github.com/samyfodil/warp/internal/bytecode"

// inlineRun records the code emit emits as an inlined call made at the current call's position
// (bytecode.InlineRun): an Array.prototype method's loop (method, an ArrayMethod id), a builtin's
// (callee), or, spliced, the body of the function named callee.
func (fc *funcCompiler) inlineRun(method uint16, spliced bool, callee string, emit func()) {
	fc.inlineRunAt(fc.callPos, method, spliced, callee, emit)
}

// inlineRunAt is inlineRun for a call made at source position pos.
func (fc *funcCompiler) inlineRunAt(pos uint32, method uint16, spliced bool, callee string, emit func()) {
	start := fc.e.Len()
	emit()
	if end := fc.e.Len(); end > start {
		fc.inlineRuns = append(fc.inlineRuns, bytecode.InlineRun{Start: uint32(start), End: uint32(end), Pos: pos,
			Method: method, Spliced: spliced, Callee: callee})
	}
}
