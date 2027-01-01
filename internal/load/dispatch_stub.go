//go:build !amd64 && !arm64

package load

import (
	"errors"
	"runtime"
)

// CompiledFn is a baseline function's machine code: none on this host.
type CompiledFn struct{}

// Errors of the backends, which this host has none of.
var (
	ErrUnsupported = errors.New("load: native code unsupported on this platform")
	ErrEmptyCode   = errors.New("load: no code to map")
)

// Supported reports whether this host runs baseline code.
const Supported = false

func (c *CompiledFn) Free()                 {}
func (c *CompiledFn) MappedBytes() int      { return 0 }
func (c *CompiledFn) EntryAddr() uint64     { return 0 }
func (c *CompiledFn) CallEntryAddr() uint64 { return 0 }
func (c *CompiledFn) SiteEntryAddr() uint64 { return 0 }
func (c *CompiledFn) HasCallEntry() bool    { return false }
func (c *CompiledFn) FrameSlots() uint32    { return 0 }
func (c *CompiledFn) YieldResume(int) int   { return 0 }
func (c *CompiledFn) Code() []byte          { return nil }
func (c *CompiledFn) At(int) *byte          { return nil }

// RunAt is never reached on this host: no function has baseline code.
func RunAt(c *CompiledFn, off int, window, arena []byte, constsOff int) uint64 {
	panic("load: RunAt on a host with no baseline backend")
}

// RunAtNoted is never reached on this host either.
func RunAtNoted(c *CompiledFn, off int, window, arena []byte, constsOff int) uint64 {
	panic("load: RunAtNoted on a host with no baseline backend")
}

// Enter is never reached on this host either.
func Enter(c *CompiledFn, off int, window *uint64, arena *byte, consts *uint64) uint64 {
	panic("load: Enter on a host with no baseline backend")
}

// HostHook is the backends' host call hook, which no code on this host makes.
type HostHook struct {
	Handler HostHandler
	Code    uint64
	Back    uint64
	Resume  uint64
	// Arena, Window and Consts are arena addresses, which the Go collector does not trace.
	Arena, Window, Consts uintptr
	// What callIn enters a call entry with: the callee's frame, the arena offset of the call's operand
	// region (the function at 16, the arguments from 32), the argument count, the callee's flat id and
	// this.
	InFrame, InOps, InArgc, InID uint64
	InThis                       [2]uint64
}

// HostHandler steps the host call of a HostHook.
type HostHandler interface{ HostExit(*HostHook) }

// EnterHooked is never reached on this host either.
func EnterHooked(c *CompiledFn, off int, window *uint64, arena *byte, consts *uint64, h *HostHook) uint64 {
	panic("load: EnterHooked on a host with no baseline backend")
}

// CallIn is never reached on this host either.
func CallIn(c *CompiledFn, membase *byte, h *HostHook) uint64 {
	panic("load: CallIn on a host with no baseline backend")
}

// PyGoEntryDone and PyGoEntryDeclined are never an exit on this host.
const (
	PyGoEntryDone     = 0x40000000
	PyGoEntryDeclined = 0x40000001
)

// NewPyGoEntry is no code on this host: nil.
func NewPyGoEntry() (*CompiledFn, []int, error) { return nil, nil, nil }

// Goroutine names the running goroutine while it lives: its id, read off the head of its stack
// trace, as this host has no backend to read its g.
func Goroutine() uintptr {
	var buf [32]byte
	n := runtime.Stack(buf[:], false)
	var id uintptr
	for _, c := range buf[len("goroutine "):n] {
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + uintptr(c-'0')
	}
	return id
}

func NoteGoroutine(arena []byte)       {}
func IsInterruptExit(code uint64) bool { return false }
func IsYieldExit(code uint64) bool     { return false }
func IsParkExit(code uint64) bool      { return false }
func IsAwaitPark(code uint64) bool     { return false }
func YieldExitIndex(code uint64) int   { return 0 }
func IsDeoptExit(code uint64) bool     { return false }
func DeoptExitID(code uint64) int      { return 0 }
func IsBirthExit(code uint64) bool     { return false }
func BirthExitID(code uint64) int      { return 0 }
func HandoffPC(code uint64) uint32     { return 0 }
func HandoffNext(code uint64) int      { return 0 }
func IsOwedHandoff(code uint64) bool   { return false }
func IsCallHandoff(code uint64) bool   { return false }
func IsReturnHandoff(code uint64) bool { return false }
