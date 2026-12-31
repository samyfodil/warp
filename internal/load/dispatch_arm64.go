//go:build arm64

package load

import "github.com/samyfodil/warp/internal/codegen/arm64"

// CompiledFn is a baseline function's machine code (the arm64 backend's type).
type CompiledFn = arm64.CompiledFn

// Errors mirror the backend's, so callers can errors.Is against load.Err* on any platform.
var (
	ErrUnsupported = arm64.ErrUnsupported
	ErrEmptyCode   = arm64.ErrEmptyCode
)

// Supported reports whether this host runs baseline code.
const Supported = true

// RunAt enters c's code at byte offset off and runs to a ret, returning the exit code: 0 for a
// return, a handoff's (HandoffPC, HandoffNext), a yield or an interrupt.
func RunAt(c *CompiledFn, off int, window, arena []byte, constsOff int) uint64 {
	return arm64.RunAt(c, off, window, arena, constsOff)
}

// RunAtNoted is RunAt for a caller that recorded the goroutine itself (NoteGoroutine) once for the
// entries it makes.
func RunAtNoted(c *CompiledFn, off int, window, arena []byte, constsOff int) uint64 {
	return arm64.RunAtNoted(c, off, window, arena, constsOff)
}

// Enter is RunAtNoted for a driver that keeps the window, arena and constant pool pointers, the
// arena at least a header long.
func Enter(c *CompiledFn, off int, window *uint64, arena *byte, consts *uint64) uint64 {
	return arm64.Enter(c, off, window, arena, consts)
}

// HostHook is the Go call code entered by EnterHooked makes at a host call's exit.
type HostHook = arm64.HostHook

type HostHandler = arm64.HostHandler

// EnterHooked is Enter that runs h at the code's host call exits.
func EnterHooked(c *CompiledFn, off int, window *uint64, arena *byte, consts *uint64, h *HostHook) uint64 {
	return arm64.EnterHooked(c, off, window, arena, consts, h)
}

// CallIn enters c's call entry from Go with what h's In fields hold (the callee's frame pushed, the
// operand region staged); h runs at the code's host call exits.
func CallIn(c *CompiledFn, membase *byte, h *HostHook) uint64 { return arm64.CallIn(c, membase, h) }

// PyGoEntryDone and PyGoEntryDeclined are the exits of the code Go enters to call a Python function
// (NewPyGoEntry).
const (
	PyGoEntryDone     = arm64.PyGoEntryDone
	PyGoEntryDeclined = arm64.PyGoEntryDeclined
)

// NewPyGoEntry is the code Go enters to call a Python function in machine code, the way of n
// positional arguments at offs[n].
func NewPyGoEntry() (*CompiledFn, []int, error) { return arm64.NewPyGoEntry() }

// Goroutine names the running goroutine while it lives.
func Goroutine() uintptr { return arm64.Goroutine() }

// NoteGoroutine records the running goroutine for mem.RequestInterrupt, as RunAt does: for code
// entered other than through RunAt (jitcore.DrainJobs).
func NoteGoroutine(arena []byte) { arm64.NoteGoroutine(arena) }

// IsInterruptExit reports whether an exit code is an interrupt abort.
func IsInterruptExit(code uint64) bool { return code == arm64.InterruptExitFlag }

// IsYieldExit reports whether an exit code is a loop's yield to Go.
func IsYieldExit(code uint64) bool { return code&^0xFFFFFFF == arm64.YieldExitFlag }

// YieldExitIndex is the yield site a yield exit code names.
func YieldExitIndex(code uint64) int { return int(code &^ arm64.YieldExitFlag) }

// IsDeoptExit reports whether an exit code is a guard of an inlined body leaving Go to push its
// frames. IsYieldExit holds of it too: ask this first.
func IsDeoptExit(code uint64) bool { return code&^0x7FFFFFF == arm64.DeoptExitFlag }

// DeoptExitID is the deoptimization a deopt exit code names.
func DeoptExitID(code uint64) int { return int(code & 0x7FFFFFF) }

// IsBirthExit reports whether an exit code is an inline birth leaving Go to make its object.
// IsYieldExit holds of it too: ask this before taking it for a yield.
func IsBirthExit(code uint64) bool { return code&^0x3FFFFFF == arm64.BirthExitFlag }

// BirthExitID is the birth a birth exit code names.
func BirthExitID(code uint64) int { return int(code & 0x3FFFFFF) }

// IsParkExit reports whether an exit code is a generator's or async function's park.
func IsParkExit(code uint64) bool { return code&^1 == arm64.ParkExitFlag }

// IsAwaitPark reports whether a park's exit code is an await's.
func IsAwaitPark(code uint64) bool { return code&1 != 0 }

// HandoffPC is the instruction a handoff's exit code (arm64.HandoffExit) has the bytecode tier step.
func HandoffPC(code uint64) uint32 {
	return uint32((code &^ (arm64.HandoffExitFlag | arm64.HandoffCallFlag | arm64.HandoffOwedFlag | arm64.HandoffReturnFlag)) >> 32)
}

// IsOwedHandoff reports whether a handoff's exit code is an owed exit (arm64.HandoffOwedFlag).
func IsOwedHandoff(code uint64) bool { return code&arm64.HandoffOwedFlag != 0 }

// IsCallHandoff reports whether a handoff's exit code is a call instruction's (OpCall).
func IsCallHandoff(code uint64) bool { return code&arm64.HandoffCallFlag != 0 }

// IsReturnHandoff reports whether a handoff's exit code is a return's from a frame Go entered
// (arm64.HandoffReturnFlag).
func IsReturnHandoff(code uint64) bool { return code&arm64.HandoffReturnFlag != 0 }

// HandoffNext is the code offset a handoff's exit code names, where the code continues after a
// step that falls through.
func HandoffNext(code uint64) int { return int(uint32(code)) }
