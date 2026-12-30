//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Shape-guarded property access (docs/45, docs/91, docs/96), emitted only for a VM with shapes
// (TemplateBuf.SetShapes). A receiver whose shape word equals the shape of its site's way 0, a field
// way (value.ICLoadField, no flags), holds the name in the direct entry the way's handler gives the
// value's displacement of, a non-shared data entry: the shape proves the layout, so the access needs
// no name, flags or bounds check. An unshaped receiver's shape word, 0, is no way's (an empty way's is
// value.ICWayEmpty). The other ways, and way 0 when it is not a field way, are the IC kernels'
// (jitcore.HandGetIC, HandSetIC).

const (
	shapeWordOff = mem.CellHeaderSize + value.ObjShapeOff
	way0Shape    = mem.CellHeaderSize + value.ICWayShapeOff
	way0Handler  = mem.CellHeaderSize + value.ICWayHandlerOff
)

// way0 compares ECX, a receiver's shape, with way 0 of the entry R8 names and leaves in ECX the
// displacement of the field way 0 is, its handler; it returns the jumps taken when way 0 is of
// another shape and when it is not a field way.
func (t *tmpl) way0() (other, past int) {
	t.a.emit(0x42, 0x3B, 0x4C, 0x06, way0Shape) // cmp ecx, [rsi+r8+way 0's shape]
	other = t.a.jLongCond(0x85)
	t.a.emit(0x42, 0x8B, 0x4C, 0x06, way0Handler) // mov ecx, [rsi+r8+way 0's handler]
	t.a.emit(0x81, 0xF9)                          // cmp ecx, ICHandlerIndex: a field way, no flags
	t.a.u32(value.ICHandlerIndex)
	return other, t.a.jLongCond(0x87) // ja
}

// shapeRead is GETPROP's shaped read of name const c into slot a, EAX the object read: way 0's hit
// copies the value at its displacement in the cell to slot a (and XMM0) and goes on to the next
// instruction. A receiver of another shape than way 0's goes to the code after it, the cold part,
// with EAX kept; it returns the jump taken when way 0 is the receiver's and past the receiver, which
// only the IC kernel reads. R8 is the site's entry after it.
func (t *tmpl) shapeRead(a, c uint16, nameIC uint32) int {
	t.a.emit(0x8B, 0x4C, 0x06, shapeWordOff) // mov ecx, [rsi+rax+shape]
	t.icRefR8(nameIC, c)
	other, past := t.way0()
	t.a.emit(0x48, 0x01, 0xC1)       // add rcx, rax: the value
	t.a.emit(0x0F, 0x10, 0x04, 0x0E) // movups xmm0, [rsi+rcx]
	t.a.emit(0x0F, 0x11, 0x87)       // movups [rdi+a], xmm0
	t.a.u32(slot(a))
	t.fwdOut = true
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom([]int{other}) // the own probe, for another way or an unshaped receiver
	return past
}

// getIC is GETPROP's read through the IC kernel, of the ways the template does not probe: the jumps at
// sites its way in, R8 the site's entry. It reloads the receiver from slot b; name const c is the key.
// A hit stores X0 to slot a and goes on to the next instruction; a miss falls past it.
func (t *tmpl) getIC(a, b, c uint16, sites []int) {
	t.patchAll(sites)
	t.a.emit(0x44, 0x8B, 0xA7) // mov r12d, [rdi+b payload]: the receiver
	t.a.disp(slot(b) + payloadOff)
	t.a.emit(0x8B, 0x9A) // mov ebx, [rdx+c payload]: the key
	t.a.disp(uint32(c)*slotSize + payloadOff)
	miss := t.icStub(jitcore.HandGetIC)
	t.a.emit(0x0F, 0x11, 0x87) // movups [rdi+a], xmm0
	t.a.disp(slot(a))
	t.fwdOut = true
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.a.buf[miss] = byte(len(t.a.buf) - miss - 1)
}

// icStub jumps to IC kernel k, R11 its return: a jmp rel8, whose displacement's offset it returns,
// for the miss, and jitcore.ICReturn bytes past it, the hit's code the caller emits next.
func (t *tmpl) icStub(k jitcore.HandKernel) int {
	ret := t.jumpKernel(k)
	t.a.patchRel32At(ret, len(t.a.buf))
	t.a.emit(0xEB, 0) // jmp the miss
	return len(t.a.buf) - 1
}

// shapeWrite is SETPROP's shaped write of slot c into the object in slot a, name const b: when the
// receiver's shape is way 0's and the way's entry is writable, slot c's value goes to the way's
// displacement in the cell, when it needs no barrier (no reference, or a young or remembered
// receiver, as mem.Barrier), and the code goes on to the next instruction. A receiver of another
// shape than way 0's tries the other ways in the IC kernel; anything else falls past it. A shaped
// object carries no flag a write must stop at (value.ShapedObjFlags: setting any other demotes it).
// EAX, ECX and R8 are scratch.
func (t *tmpl) shapeWrite(a, b, c uint16, nameIC uint32) {
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+a kind], KindObject
	t.a.u32(slot(a))
	t.a.emit(value.KindObject)
	miss := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+a payload]: the receiver
	t.a.u32(slot(a) + payloadOff)
	t.a.emit(0x8B, 0x4C, 0x06, shapeWordOff) // mov ecx, [rsi+rax+shape]
	t.icRefR8(nameIC, b)
	other, past := t.way0()
	miss = append(miss, past)
	t.a.emit(0x4C, 0x8D, 0x04, 0x01) // lea r8, [rcx+rax]: the value
	// test byte [rsi+r8+the entry's flags], writable
	t.a.emit(0x42, 0xF6, 0x44, 0x06, byte(256+value.PropFlagsOff-value.PropValueOff), value.PropWritable)
	miss = append(miss, t.a.jLongCond(0x84))
	t.barrierFree(c, &miss)
	t.a.emit(0x0F, 0x10, 0x87) // movups xmm0, [rdi+c]
	t.a.u32(slot(c))
	t.a.emit(0x42, 0x0F, 0x11, 0x04, 0x06) // movups [rsi+r8], xmm0
	t.a.emit(0xE9)                         // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom([]int{other})
	t.a.emit(0x41, 0x89, 0xC4) // mov r12d, eax: the receiver
	t.a.emit(0xBB)             // mov ebx, the value's slot offset
	t.a.u32(slot(c))
	stubMiss := t.icStub(jitcore.HandSetIC)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.a.buf[stubMiss] = byte(len(t.a.buf) - stubMiss - 1)
	t.patchAll(miss)
}
