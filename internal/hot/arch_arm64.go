//go:build arm64

package hot

import "github.com/samyfodil/warp/internal/codegen/arm64"

// The backend's assembler and what tier 2 reads of its templates.
type (
	hotAsm     = arm64.HotAsm
	hotOperand = arm64.HotOperand
)

const (
	numFP      = arm64.HotFPRegs
	scratchFP  = arm64.HotScratch
	scratchFP2 = arm64.HotScratch2
	gpScratch  = 9
	maxSlot    = arm64.HotMaxSlot
	maxConst   = arm64.HotMaxConst

	edgeToNext   = arm64.EdgeToNext
	edgeToTarget = arm64.EdgeToTarget
	edgeToReturn = arm64.EdgeToReturn
	edgeSite     = arm64.EdgeSite

	hotAdd = arm64.HotAdd
	hotSub = arm64.HotSub
	hotAnd = arm64.HotAnd
	hotOr  = arm64.HotOr
	hotXor = arm64.HotXor
	hotMul = arm64.HotMul
	hotShl = arm64.HotShl
	hotSar = arm64.HotSar
)

var gpRegs = arm64.HotGPRegs

var hotRounds = arm64.HotRounds
