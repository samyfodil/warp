package mem

import "unsafe"

// frameHeader is the 8-byte prefix of every stack frame.
//
//	prevSP   — value of stackSP before this frame was pushed (restored by PopFrame)
//	numSlots — number of SlotSize-byte register slots in the window that follows
type frameHeader struct {
	prevSP   uint32
	numSlots uint32
}

const frameHeaderSize = 8 // == unsafe.Sizeof(frameHeader{})

// OutReserve is the stack kept free past the top frame: native code writes an exit's operands there
// and Go its result (docs/66 §3), so no frame push may take it. A frame header and visa.OutSlots slots.
const OutReserve = frameHeaderSize + 62*SlotSize

// OutSlot is slot i past the top frame, where an exit passes its operands and result (docs/66 §3):
// laid out as the window of a frame pushed there, inside the OutReserve no push takes.
func (m *Memory) OutSlot(i int) Ref { return Ref(m.sp()) + frameHeaderSize + Ref(i)*SlotSize }

// stackLimit is the highest stack address a frame may end at.
func stackLimit(base, max uintptr) uintptr { return base + max - min(OutReserve, max) }

// PushFrame allocates a call frame on the stack with numSlots register slots (each
// SlotSize bytes) in its window. Returns the frame's Ref (the offset of its header).
//
// Returns ErrStackOverflow if the stack sub-limit would be exceeded.
// The window bytes are zeroed on allocation.
func (m *Memory) PushFrame(numSlots uint32) (Ref, error) {
	ref, err := m.PushFrameNoZero(numSlots)
	if err != nil {
		return 0, err
	}
	// Zero the window so callers never see stale values.
	clear(m.mem[int(ref)+frameHeaderSize : int(ref)+frameHeaderSize+int(numSlots)*SlotSize])
	return ref, nil
}

// PushFrameNoZero is PushFrame without the window clear, for a frame whose code never reads a slot
// it has not written. The window holds whatever the stack held before.
func (m *Memory) PushFrameNoZero(numSlots uint32) (Ref, error) {
	frameBytes := uintptr(frameHeaderSize) + uintptr(numSlots)*SlotSize
	sp := m.sp()
	if sp+frameBytes > stackLimit(m.stackBase, m.stackMax) {
		return 0, ErrStackOverflow
	}
	ref := Ref(sp)
	fh := m.frameAt(sp)
	fh.prevSP = uint32(sp)
	fh.numSlots = numSlots
	m.setSP(sp + frameBytes)
	return ref, nil
}

// PopFrame restores the stack pointer to immediately before frameRef, reclaiming that
// frame and everything above it. The caller must pass a Ref obtained from PushFrame.
func (m *Memory) PopFrame(frameRef Ref) {
	m.setSP(uintptr(m.frameAt(uintptr(frameRef)).prevSP))
}

// WindowSlots returns the register-window bytes for a frame at frameRef with a CALLER-KNOWN slot
// count, without reading the frame header. This is what makes a HEAP frame cell drivable by the
// native tier: a TagFrame cell's 8-byte prefix is a CellHeader (Size in BYTES at offset 4), not a
// frameHeader (numSlots at offset 4) — Window would misread it. The two headers are the same size,
// so slot addressing is identical; only the count must come from the caller (the native driver
// knows it as prog.NumRegs+3).
func (m *Memory) WindowSlots(frameRef Ref, numSlots int) []byte {
	start := int(frameRef) + frameHeaderSize
	return m.mem[start : start+numSlots*SlotSize]
}

// Window returns the raw bytes of the register window for the frame at frameRef.
// len(result) == numSlots*SlotSize. The slice is backed by the Memory; it is stable as
// long as no PushFrame triggers a grow (the stack region is pre-allocated, so grows are
// only triggered by heap Alloc).
func (m *Memory) Window(frameRef Ref) []byte {
	fh := m.frameAt(uintptr(frameRef))
	start := int(frameRef) + frameHeaderSize
	end := start + int(fh.numSlots)*SlotSize
	return m.mem[start:end]
}

// StackUsed returns the number of stack bytes currently occupied.
func (m *Memory) StackUsed() uintptr { return m.sp() - m.stackBase }

// StackBase is the stack's base, the stack pointer of an empty stack (StackUsed's origin).
func (m *Memory) StackBase() uintptr { return m.stackBase }

// IsTopFrame reports whether frameRef is the topmost live frame — the stack pointer sits exactly
// past its window, so nothing was pushed above it.
func (m *Memory) IsTopFrame(frameRef Ref) bool {
	fh := m.frameAt(uintptr(frameRef))
	end := uintptr(frameRef) + frameHeaderSize + uintptr(fh.numSlots)*SlotSize
	return end == m.sp()
}

// GrowTopFrame widens the topmost frame, frameRef, to at least numSlots slots in place, zeroing the
// slots it adds. It reports false, changing nothing, when frameRef is not the top frame or the stack
// has no room.
func (m *Memory) GrowTopFrame(frameRef Ref, numSlots uint32) bool {
	if !m.IsTopFrame(frameRef) {
		return false
	}
	fh := m.frameAt(uintptr(frameRef))
	if numSlots <= fh.numSlots {
		return true
	}
	end := uintptr(frameRef) + frameHeaderSize + uintptr(numSlots)*SlotSize
	if end > stackLimit(m.stackBase, m.stackMax) {
		return false
	}
	clear(m.mem[uintptr(frameRef)+frameHeaderSize+uintptr(fh.numSlots)*SlotSize : end])
	fh.numSlots = numSlots
	m.setSP(end)
	return true
}

// StackMax returns the stack sub-limit in bytes — the budget PushFrame enforces. A tier that
// builds larger frames than the bytecode compiler (the lowered tiers' fresh-register model)
// checks a candidate frame against this before selecting itself.
func (m *Memory) StackMax() uintptr { return m.stackMax }

// A Stack is one frame stack: its region and its stack pointer. The arena's own region is the first;
// another lives in a heap cell its owner keeps alive (CellStack), so a runtime that runs several
// threads over one arena gives each a stack of its own and switches between them (docs/56 §7.46).
type Stack struct{ base, max, sp uintptr }

// CellStack is an empty stack over the body of the cell at ref.
func (m *Memory) CellStack(ref Ref) Stack {
	base := uintptr(ref) + CellHeaderSize
	return Stack{base: base, max: uintptr(m.Cell(ref).Size) - CellHeaderSize, sp: base}
}

// SwitchStack makes s the stack frames push to and pop from, in Go and in native code, and returns
// the stack it replaces.
func (m *Memory) SwitchStack(s Stack) Stack {
	old := Stack{m.stackBase, m.stackMax, m.sp()}
	if old.base == nullZone {
		m.arenaSP = old.sp
	}
	m.stackBase, m.stackMax = s.base, s.max
	m.setSP(s.sp)
	*m.hdrU64(HdrStackLimit) = uint64(stackLimit(s.base, s.max))
	return old
}

// WalkStackSlots calls fn with the address of every register slot of every live stack frame in
// [stackBase, stackSP). The GC reads each as a value and marks the cell it references; non-ref slots
// (numbers, the packed call record) are left to the marker to ignore. Frame layout stays inside mem.
func (m *Memory) WalkStackSlots(fn func(addr Ref)) {
	for off, sp := m.stackBase, m.sp(); off < sp; {
		n := uintptr(m.frameAt(off).numSlots)
		base := off + frameHeaderSize
		for i := uintptr(0); i < n; i++ {
			fn(Ref(base + i*SlotSize))
		}
		off += frameHeaderSize + n*SlotSize
	}
}

// WalkFrames calls fn with each live stack frame's base ref and slot count — the per-frame
// variant of WalkStackSlots, for a caller (the precise lowered-frame GC walk) that treats some
// frames' slots specially. Frame layout stays inside mem.
func (m *Memory) WalkFrames(fn func(frame Ref, numSlots uint32)) {
	for off, sp := m.stackBase, m.sp(); off < sp; {
		n := m.frameAt(off).numSlots
		fn(Ref(off), n)
		off += frameHeaderSize + uintptr(n)*SlotSize
	}
}

func (m *Memory) frameAt(off uintptr) *frameHeader {
	return (*frameHeader)(unsafe.Pointer(&m.mem[off]))
}

// Compile-time layout check for frameHeader.
var (
	_ [frameHeaderSize - unsafe.Sizeof(frameHeader{})]struct{}
	_ [unsafe.Sizeof(frameHeader{}) - frameHeaderSize]struct{}
)
