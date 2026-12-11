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
	fc.recordInlineRun(bytecode.InlineRun{Pos: pos, Method: method, Spliced: spliced, Callee: callee}, emit)
}

// recordInlineRun records run, the code emit emits, when it emits any.
func (fc *funcCompiler) recordInlineRun(run bytecode.InlineRun, emit func()) {
	start := fc.e.Len()
	emit()
	if end := fc.e.Len(); end > start {
		run.Start, run.End = uint32(start), uint32(end)
		fc.inlineRuns = append(fc.inlineRuns, run)
	}
}
