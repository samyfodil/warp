//go:build amd64

package amd64

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// PyGetBoxTemplate is OpGetBox into slot a of the value box slot b holds: the box's value, counted one
// reference more, goes over slot a's old value as the slot write does. An unbound box value, a dead
// one, an old value whose count would reach zero and a death of a hand off.
func (b *TemplateBuf) PyGetBoxTemplate(a, box uint16, deaths []uint16) (Template, bool) {
	if slices.Contains(deaths, a) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pcMem(false, []byte{0x8B}, pcRAX, pcRDI, slot(box)+payloadOff) // mov eax, the box
	t.pyBoxWrite(a, slow)
	t.deaths = nil
	t.t.Code = t.a.buf
	return t.t, true
}

// PyGetUpvalTemplate is OpGetUpval into slot a of upvalue idx of the closure in slot fn: the box the
// function's upvalue array names, read as PyGetBoxTemplate reads one.
func (b *TemplateBuf) PyGetUpvalTemplate(a, fn uint16, idx int, deaths []uint16) (Template, bool) {
	if slices.Contains(deaths, a) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pcMem(false, []byte{0x8B}, pcRAX, pcRDI, slot(fn)+payloadOff)                                 // mov eax, the function
	t.pyArenaMem(false, []byte{0x8B}, pcRAX, pcRSI, pcRAX, mem.CellHeaderSize+value.ObjInternalOff) // its cell
	t.pyArenaMem(false, []byte{0x8B}, pcRAX, pcRSI, pcRAX, mem.CellHeaderSize+value.FuncUpvalsOff)  // its upvalues
	t.pyArenaMem(false, []byte{0x8B}, pcRAX, pcRSI, pcRAX, uint32(mem.CellHeaderSize+4*idx))        // the box
	t.pyBoxWrite(a, slow)
	t.deaths = nil
	t.t.Code = t.a.buf
	return t.t, true
}

// pyBoxWrite writes into slot a the value of the box cell whose ref is RAX, counted as pyWriteCounted
// counts it; an unbound value joins slow.
func (t *tmpl) pyBoxWrite(a uint16, slow []int) {
	t.pyArenaMem(true, []byte{0x8B}, pcR12, pcRSI, pcRAX, mem.CellHeaderSize)
	t.pyArenaMem(true, []byte{0x8B}, pcR13, pcRSI, pcRAX, mem.CellHeaderSize+payloadOff)
	t.a.emit(0x4D, 0x85, 0xE4) // test r12, r12: unbound
	slow = append(slow, t.a.jLongCond(0x84))
	t.pyWriteCounted(a, slow)
}

// pySetBox is a Python function's OpSetBox: box slot a's value takes slot b's, counted one reference
// more (a dying slot b then lets go of its own as any death does), and lets go of the old one, as boxSet does through
// heap.WriteBox. A dead value and an old box (which takes heap.WriteBox's barrier) hand off; an old
// value whose count would reach zero is freed in jitcore's PyDrop or left to Go.
func (t *tmpl) pySetBox(a, b uint16) {
	var slow []int
	t.pyDeathsCheck(&slow)
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+a kind], KindBox
	t.a.u32(slot(a))
	t.a.emit(value.KindBox)
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+a payload]: the box
	t.a.u32(slot(a) + payloadOff)
	t.a.emit(0x41, 0x89, 0xC2)                   // mov r10d, eax
	t.a.emit(0xF6, 0x44, sibRAX, 1, mem.FlagOld) // test byte [rsi+rax+1], old: Go stores through the barrier
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyLoadReg(12, slot(b))
	t.pyLoadReg(13, slot(b)+payloadOff)
	t.pyIncRef(12, 13, 11, &slow)
	t.pyArenaMem(true, []byte{0x8B}, pcRBX, pcRSI, pcR10, mem.CellHeaderSize)
	t.pyArenaMem(true, []byte{0x8B}, pcR8, pcRSI, pcR10, mem.CellHeaderSize+payloadOff)
	t.pyArenaMem(true, []byte{0x89}, pcR12, pcRSI, pcR10, mem.CellHeaderSize)
	t.pyArenaMem(true, []byte{0x89}, pcR13, pcRSI, pcR10, mem.CellHeaderSize+payloadOff)
	var last []int
	t.pyAliveDecRef(3, 8, 11, 2, &last)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(last)
	t.pyStoreArena(3, mem.HdrPyOwed)
	t.pyStoreArena(8, mem.HdrPyOwed+payloadOff)
	t.pyDropOwed(nil)
	t.owed()
	t.patchAll(slow)
	t.handoff()
}
