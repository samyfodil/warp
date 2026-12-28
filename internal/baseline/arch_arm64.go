//go:build arm64

package baseline

import (
	"encoding/binary"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/codegen/arm64"
	"github.com/samyfodil/warp/internal/jitcore"
)

// The backend's templates, exits and baseline pieces.
type (
	baselineCheck    = arm64.BaselineCheck
	template         = arm64.Template
	templateEdgeKind = arm64.TemplateEdgeKind
	birth            = arm64.Birth
	templateBuf      = arm64.TemplateBuf
	kernelRef        = arm64.KernelRef
	site             = arm64.Site
	loopLoad         = arm64.LoopLoad
	constOperand     = arm64.Const
)

// HotSite is what a tier-2 relink knows of an instruction's site, and HotCallee a call's callee.
type (
	HotSite   = arm64.HotSite
	HotCallee = arm64.HotCallee
)

const (
	yieldExitFlag = arm64.YieldExitFlag
	edgeToNext    = arm64.EdgeToNext
	edgeToTarget  = arm64.EdgeToTarget
	edgeToReturn  = arm64.EdgeToReturn
	edgeSite      = arm64.EdgeSite
)

func baselineEntry() baselineCheck    { return arm64.BaselineEntry() }
func baselineBackEdge() baselineCheck { return arm64.BaselineBackEdge() }

func baselineEntryCounting(constDisp, counterDisp, weight uint32) baselineCheck {
	return arm64.BaselineEntryCounting(constDisp, counterDisp, weight)
}

func baselineBackEdgeCounting(constDisp, counterDisp uint32) baselineCheck {
	return arm64.BaselineBackEdgeCounting(constDisp, counterDisp)
}

func emitTemplate(op bytecode.Op, a, b, c, d, numRegs uint16, u jitcore.Unit) (template, bool) {
	return arm64.EmitTemplate(op, a, b, c, d, numRegs, u)
}

func handoffTemplate() template { return arm64.HandoffTemplate() }
func emitLoopTest(loads []loopLoad, op bytecode.Op, b, c, numRegs uint16) (template, bool) {
	return arm64.EmitLoopTest(loads, op, b, c, numRegs)
}

func emitSwitch(disc, temp uint16, values []int16) (template, bool) {
	return arm64.EmitSwitch(disc, temp, values)
}

func emitBirth(a uint16, b birth, u jitcore.Unit) (template, bool) { return arm64.EmitBirth(a, b, u) }

func emitConcat(dst, base uint16, segs []uint16) (template, bool) {
	return arm64.EmitConcat(dst, base, segs)
}

func baselineStubs(metaBase uint16, end jitcore.HandKernel) ([]byte, int, int) {
	return arm64.BaselineStubs(metaBase, end)
}

// patchWord sets the movz/movk chain at code[at:] to x.
func patchWord(code []byte, at int, x uint64) { arm64.PatchChain(code, at, x) }

// patchHandoff sets the exit code of the handoff at code[at:] to HandoffExit(pc, next), a call's
// with HandoffCallFlag.
func patchHandoff(code []byte, at int, pc uint32, next int32, call, owed, ret bool) {
	x := arm64.HandoffExit(pc, next)
	if call {
		x |= arm64.HandoffCallFlag
	}
	if owed {
		x |= arm64.HandoffOwedFlag
	}
	if ret {
		x |= arm64.HandoffReturnFlag
	}
	arm64.PatchChain(code, at, x)
}

// intrReach is how far an interrupt branch reaches: a CBNZ's 19-bit offset.
const intrReach = 1 << 20

// patchIntr points the CBNZ at code[at:] to code[target:], false when that is past its 19-bit reach.
func patchIntr(code []byte, at, target int) bool { return patchCold(code, at, target) }

// patchSite writes off, a call's resume offset, into the record word1 its template loads at code[at:].
func patchSite(code []byte, at int, off uint32) { arm64.PatchSite(code, at, off) }

// patchEdge points the B at code[at:] to code[target:].
func patchEdge(code []byte, at, target int) {
	binary.LittleEndian.PutUint32(code[at:], 0x14000000|uint32((target-at)/4)&0x03FFFFFF)
}

// nextJmp is a branch to the next instruction, patched at nextJmpEdge: a template's last code when it
// ends its fast path, and what ends its cold part in the island.
var nextJmp = [...]byte{0, 0, 0, 0x14}

const nextJmpEdge = 0

// islandSpan is the most code the instructions run between islands, and the most an island gathers
// before it is placed: a TBZ (32 KiB) and a B.cond (1 MiB) between a part and its island stay in
// reach, and the code the instructions run stays dense.
const islandSpan = 12 << 10

// patchCold points the branch at code[at:], between a template's cold part and the rest, to
// code[target:], false when that is past its reach.
func patchCold(code []byte, at, target int) bool { return arm64.PatchBranch(code, at, target) }

// coldTarget is where the branch at code[at:] of a template's code goes.
func coldTarget(code []byte, at int) int { return arm64.BranchTarget(code, at) }

// patchSkip overwrites the instruction at code[at:] with a B to code[target:].
func patchSkip(code []byte, at, target int) { patchEdge(code, at, target) }

// patchEntryJump overwrites the first instruction of code with a B to code[target:].
func patchEntryJump(code []byte, target int) { patchEdge(code, 0, target) }

// The operands an instruction reads from the forward registers.
const (
	fwdA = arm64.FwdA
	fwdB = arm64.FwdB
	fwdC = arm64.FwdC
)

func forwardIn(op bytecode.Op) uint8     { return arm64.ForwardIn(op) }
func forwardBoolIn(op bytecode.Op) uint8 { return arm64.ForwardBoolIn(op) }
