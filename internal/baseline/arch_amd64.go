//go:build amd64

package baseline

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/codegen/amd64"
	"github.com/samyfodil/warp/internal/jitcore"
)

// The backend's templates, exits and baseline pieces.
type (
	baselineCheck    = amd64.BaselineCheck
	template         = amd64.Template
	templateEdgeKind = amd64.TemplateEdgeKind
	birth            = amd64.Birth
	templateBuf      = amd64.TemplateBuf
	kernelRef        = amd64.KernelRef
	site             = amd64.Site
	loopLoad         = amd64.LoopLoad
	constOperand     = amd64.Const
)

// HotSite is what a tier-2 relink knows of an instruction's site, and HotCallee a call's callee.
type (
	HotSite   = amd64.HotSite
	HotCallee = amd64.HotCallee
)

const (
	yieldExitFlag = amd64.YieldExitFlag
	edgeToNext    = amd64.EdgeToNext
	edgeToTarget  = amd64.EdgeToTarget
	edgeToReturn  = amd64.EdgeToReturn
	edgeSite      = amd64.EdgeSite
)

func baselineEntry() baselineCheck    { return amd64.BaselineEntry() }
func baselineBackEdge() baselineCheck { return amd64.BaselineBackEdge() }

func baselineEntryCounting(constDisp, counterDisp, weight uint32) baselineCheck {
	return amd64.BaselineEntryCounting(constDisp, counterDisp, weight)
}

func baselineBackEdgeCounting(constDisp, counterDisp uint32) baselineCheck {
	return amd64.BaselineBackEdgeCounting(constDisp, counterDisp)
}

func emitTemplate(op bytecode.Op, a, b, c, d, numRegs uint16, u jitcore.Unit) (template, bool) {
	return amd64.EmitTemplate(op, a, b, c, d, numRegs, u)
}

func handoffTemplate() template { return amd64.HandoffTemplate() }
func emitLoopTest(loads []loopLoad, op bytecode.Op, b, c, numRegs uint16) (template, bool) {
	return amd64.EmitLoopTest(loads, op, b, c, numRegs)
}

func emitSwitch(disc, temp uint16, values []int16) (template, bool) {
	return amd64.EmitSwitch(disc, temp, values)
}

func emitBirth(a uint16, b birth, u jitcore.Unit) (template, bool) { return amd64.EmitBirth(a, b, u) }

func emitConcat(dst, base uint16, segs []uint16) (template, bool) {
	return amd64.EmitConcat(dst, base, segs)
}

func baselineStubs(metaBase uint16, end jitcore.HandKernel) ([]byte, int, int) {
	return amd64.BaselineStubs(metaBase, end)
}

// patchWord sets the 32-bit field at code[at:] to x.
func patchWord(code []byte, at int, x uint64) { amd64.PatchImm32(code, at, uint32(x)) }

// patchHandoff sets the exit code of the handoff at code[at:] to HandoffExit(pc, next), a call's
// with HandoffCallFlag.
func patchHandoff(code []byte, at int, pc uint32, next int32, call, owed, ret bool) {
	x := amd64.HandoffExit(pc, next)
	if call {
		x |= amd64.HandoffCallFlag
	}
	if owed {
		x |= amd64.HandoffOwedFlag
	}
	if ret {
		x |= amd64.HandoffReturnFlag
	}
	amd64.PatchImm64(code, at, x)
}

// intrReach is how far an interrupt branch reaches: a rel32's.
const intrReach = 1 << 31

// patchIntr points the rel32 at code[at:] to code[target:], which it always reaches.
func patchIntr(code []byte, at, target int) bool {
	amd64.PatchRel32(code, at, target)
	return true
}

// patchSite writes off, a call's resume offset, into the record word1 its template loads at code[at:].
func patchSite(code []byte, at int, off uint32) { amd64.PatchSite(code, at, off) }

// patchEdge points the rel32 at code[at:] to code[target:].
func patchEdge(code []byte, at, target int) { amd64.PatchRel32(code, at, target) }

// nextJmp is a jump to the next instruction, its rel32 at nextJmpEdge: a template's last code when
// it ends its fast path, and what ends its cold part in the island.
var nextJmp = [...]byte{0xE9, 0, 0, 0, 0}

const nextJmpEdge = 1

// islandSpan is the most code the instructions run between islands, and the most an island gathers
// before it is placed. A rel32 reaches any island, so a function's cold parts all go after its code:
// the code the instructions run stays dense, in as few cache lines and pages as it can.
const islandSpan = 1 << 30

// patchCold points the rel32 at code[at:], of a jump between a template's cold part and the rest, to
// code[target:]; a rel32 reaches any.
func patchCold(code []byte, at, target int) bool {
	amd64.PatchRel32(code, at, target)
	return true
}

// coldTarget is where the rel32 at code[at:] of a template's code goes.
func coldTarget(code []byte, at int) int {
	return at + 4 + int(int32(binary.LittleEndian.Uint32(code[at:])))
}

// patchEntryJump overwrites the first five bytes of code with a JMP rel32 to code[target:].
func patchEntryJump(code []byte, target int) {
	code[0] = 0xE9
	amd64.PatchRel32(code, 1, target)
}

// patchSkip overwrites the five bytes at code[at:] with a JMP to code[target:].
func patchSkip(code []byte, at, target int) {
	code[at] = 0xE9
	amd64.PatchRel32(code, at+1, target)
}

// The operands an instruction reads from the forward registers.
const (
	fwdA = amd64.FwdA
	fwdB = amd64.FwdB
	fwdC = amd64.FwdC
)

func forwardIn(op bytecode.Op) uint8     { return amd64.ForwardIn(op) }
func forwardBoolIn(op bytecode.Op) uint8 { return amd64.ForwardBoolIn(op) }
