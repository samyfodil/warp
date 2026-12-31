//go:build amd64

package hot

import "github.com/samyfodil/warp/internal/codegen/amd64"

// The backend's assembler and what tier 2 reads of its templates.
type (
	hotAsm     = amd64.HotAsm
	hotOperand = amd64.HotOperand
)

const (
	numFP      = amd64.HotFPRegs
	scratchFP  = amd64.HotScratch
	scratchFP2 = amd64.HotScratch2
	gpScratch  = 0
	maxSlot    = amd64.HotMaxSlot
	maxConst   = amd64.HotMaxConst

	edgeToNext   = amd64.EdgeToNext
	edgeToTarget = amd64.EdgeToTarget
	edgeToReturn = amd64.EdgeToReturn
	edgeSite     = amd64.EdgeSite

	hotAdd = amd64.HotAdd
	hotSub = amd64.HotSub
	hotAnd = amd64.HotAnd
	hotOr  = amd64.HotOr
	hotXor = amd64.HotXor
	hotMul = amd64.HotMul
	hotShl = amd64.HotShl
	hotSar = amd64.HotSar
)

var gpRegs = amd64.HotGPRegs

var hotRounds = amd64.HotRounds
