package jitcore

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// DrainState is what DrainJobs leaves for Go when it stops at a job it entered or settled only in
// part: the reaction, the handler's activation (HdrCurrent at its entry: frame | flat id<<32), the
// exit code it left with, the handler stack's word and the realm at its entry, and its result.
type DrainState struct {
	React  uint64
	Entry  uint64
	Code   uint64
	HSP    uint64
	Realm  uint64
	Result [2]uint64
	// An await's resume (value.ReactAsync, drain_await_<arch>.h): the frame that charges the activation
	// to the call stack, and the cell ref of the handler stack running at the entry, which the resume
	// sets aside until its park or return puts it back (zero otherwise), HSP its word.
	Acct   uint64
	HStack uint64
	// An async function's first step instead of the queue's jobs: the reaction Go made for its first
	// await (drain_await_<arch>.h), bit 63 set once the step ran.
	Start uint64
	// The running realm's %Promise.prototype.then% while its promise protector holds (a value: kind,
	// payload), else zero: the then drainAdopt's PromiseResolveThenableJobs call.
	Then [2]uint64
	// The interned "then" key's ref, which drainAdopt looks up.
	ThenKey uint64
	// Promise.prototype.finally's thunks: Finally is the bound arguments' elements (onFinally, C,
	// isCatch) of the thenFinally or catchFinally whose onFinally the loop entered for the job
	// (drainFinallyEnter), 0 for any other job: what the job hands back is then onFinally's
	// activation or result, the rest of the thunk Go's. FinData is the running realm's elements
	// drainFinally reads (a value thunk whose object it copies, the value thunk target, the
	// undefined this box, %Promise%, the thunk target), 0 when finally has none yet.
	Finally uint64
	FinData uint64
	// Nonzero when an await's rejection no handler of the body catches may end the body in machine
	// code (drain_await_<arch>.h): no for-of fast path's elided iterator can need a close
	// (closeFastForOfOnThrow), which only Go does.
	Rejects uint64
}

// What DrainJobs answers in bits 32 and up, the reaction in the low word.
const (
	// DrainEmpty: the job queue is empty.
	DrainEmpty = 0
	// DrainSkipped: the job at the head is one DrainJobs does not run; it is still queued.
	DrainSkipped = 1
	// DrainExited: the job is off the queue, its continuation data current and its handler entered
	// in a frame DrainState names, which left with DrainState.Code (or returned to another
	// activation): the driver runs it to its return, then Go settles the derived promise.
	DrainExited = 2
	// DrainReturned: the job is off the queue, its continuation data current, and DrainState.Result
	// the derived promise's resolution, which Go settles (an object, a tenured cell outside the
	// remembered set, a realm the handler left switched).
	DrainReturned = 3
)

const (
	hkJobHead       = mem.HdrJobHead
	hkReactKind     = mem.CellHeaderSize + value.ReactKindOff
	hkReactSource   = mem.CellHeaderSize + value.ReactSourceOff
	hkReactDerived  = mem.CellHeaderSize + value.ReactDerivedOff
	hkReactCap      = mem.CellHeaderSize + value.ReactCapOff
	hkPromHead      = mem.CellHeaderSize + value.PromReactHeadOff
	hkPromResult    = mem.CellHeaderSize + value.PromResultOff
	hkPromFulfilled = value.PromiseFulfilled
	hkReactNormal   = value.ReactNormal
	hkReactCallback = value.ReactCallback
	hkSentinelRec   = uint64(0xFFFFFFFF) << 32
	hkDrainArgsBad  = hkFnNoDirect | hkFnArgc | hkFnRest
	hkDrainSkipped  = DrainSkipped << 32
	hkDrainExited   = DrainExited << 32
	hkDrainReturned = DrainReturned << 32
	hkDrainReact    = unsafe.Offsetof(DrainState{}.React)
	hkDrainEntry    = unsafe.Offsetof(DrainState{}.Entry)
	hkDrainCode     = unsafe.Offsetof(DrainState{}.Code)
	hkDrainHSP      = unsafe.Offsetof(DrainState{}.HSP)
	hkDrainRealm    = unsafe.Offsetof(DrainState{}.Realm)
	hkDrainResult   = unsafe.Offsetof(DrainState{}.Result)
)
