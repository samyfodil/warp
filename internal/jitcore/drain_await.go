package jitcore

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// An await's resume in DrainJobs (drain_await_<arch>.h): the reaction's generator, the generator's
// words, the park's exit code, and the DrainState words it keeps.
const (
	hkReactAsync      = value.ReactAsync
	hkReactGen        = mem.CellHeaderSize + value.ReactGenOff
	hkGenState        = mem.CellHeaderSize + value.GenStateOff
	hkGenYield        = mem.CellHeaderSize + value.GenYieldOff
	hkGenFunc         = mem.CellHeaderSize + value.GenFuncOff
	hkGenFrame        = mem.CellHeaderSize + value.GenFrameOff
	hkGenHandlers     = mem.CellHeaderSize + value.GenHandlersOff
	hkGenHandlerSP    = mem.CellHeaderSize + value.GenHandlerSPOff
	hkGenNative       = mem.CellHeaderSize + value.GenNativeOff
	hkGenSuspended    = value.GenSuspended
	hkGenRunning      = value.GenRunning
	hkGenCompleted    = value.GenCompleted
	hkParkAwait       = ParkExitFlag | 1
	hkHandlerRecShift = 4 // log2(value.HandlerRecSize)
	hkCellHeader      = mem.CellHeaderSize
	hkDrainAcct       = unsafe.Offsetof(DrainState{}.Acct)
	hkDrainHStack     = unsafe.Offsetof(DrainState{}.HStack)
	hkDrainStart      = unsafe.Offsetof(DrainState{}.Start)
	hkDrainRejects    = unsafe.Offsetof(DrainState{}.Rejects)
)

var (
	_ [value.HandlerRecSize - 1<<hkHandlerRecShift]struct{}
	_ [1<<hkHandlerRecShift - value.HandlerRecSize]struct{}
)
