//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Shape-guarded property access (docs/45), emitted only for a VM with shapes (TemplateBuf.SetShapes).
// A receiver whose shape word is nonzero and equals one of its site's shape ways holds the name in the
// direct entry the way names, a non-shared data entry: the shape proves the layout, so the access needs
// no name, flags or bounds check.

const shapeWordOff = mem.CellHeaderSize + value.ObjShapeOff

// shapeRead is GETPROP's shaped read of name const c into slot a, EAX the object read: a way's hit
// copies the value at the way's displacement in the cell to slot a (and XMM0) and goes on to the next
// instruction; an unshaped receiver or one no way names falls past it with EAX kept. R8 and ECX are
// scratch.
func (t *tmpl) shapeRead(a, c uint16, nameIC uint32) {
	t.a.emit(0x83, 0x7C, 0x06, shapeWordOff, 0) // cmp dword [rsi+rax+shape], 0: unshaped
	miss := []int{t.a.jLongCond(0x84)}
	t.a.emit(0x8B, 0x4C, 0x06, shapeWordOff) // mov ecx, [rsi+rax+shape]
	t.icRefR8(nameIC, c)
	var hit int
	for w := range 2 {
		way := mem.CellHeaderSize + uint32(value.ICShape0Off+8*w)
		t.a.emit(0x42, 0x3B, 0x4C, 0x06, byte(way)) // cmp ecx, [rsi+r8+way's shape]
		next := t.a.jLongCond(0x85)
		t.a.emit(0x42, 0x8B, 0x4C, 0x06, byte(way+4)) // mov ecx, [rsi+r8+way's slot]
		if w == 0 {
			hit = t.a.label()
			t.a.emit(0x48, 0x01, 0xC1)       // add rcx, rax: the value
			t.a.emit(0x0F, 0x10, 0x04, 0x0E) // movups xmm0, [rsi+rcx]
			t.a.emit(0x0F, 0x11, 0x87)       // movups [rdi+a], xmm0
			t.a.u32(slot(a))
			t.fwdOut = true
			t.a.emit(0xE9) // jmp rel32: the next instruction
			t.edge(EdgeToNext)
		} else {
			t.a.emit(0xE9) // jmp rel32: way 0's load
			t.a.u32(uint32(hit - (t.a.label() + 4)))
		}
		t.a.patchRel32At(next, t.a.label())
	}
	t.patchAll(miss)
}

// shapeWrite is SETPROP's shaped write of slot c into the object in slot a, name const b: when the
// receiver's shape is one of its site's shape ways and the way's entry is writable, slot c's value goes
// to the way's displacement in the cell, when it needs no barrier (no reference, or a young or
// remembered receiver, as mem.Barrier), and the code goes on to the next instruction; anything else
// falls past it. A shaped object carries no flag a write must stop at (value.ShapedObjFlags: setting
// any other demotes it). EAX, ECX and R8 are scratch.
func (t *tmpl) shapeWrite(a, b, c uint16, nameIC uint32) {
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+a kind], KindObject
	t.a.u32(slot(a))
	t.a.emit(value.KindObject)
	miss := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+a payload]: the receiver
	t.a.u32(slot(a) + payloadOff)
	t.a.emit(0x83, 0x7C, 0x06, shapeWordOff, 0) // cmp dword [rsi+rax+shape], 0: unshaped
	miss = append(miss, t.a.jLongCond(0x84))
	t.a.emit(0x8B, 0x4C, 0x06, shapeWordOff) // mov ecx, [rsi+rax+shape]
	t.icRefR8(nameIC, b)
	var hit int
	for w := range 2 {
		way := mem.CellHeaderSize + uint32(value.ICShape0Off+8*w)
		t.a.emit(0x42, 0x3B, 0x4C, 0x06, byte(way)) // cmp ecx, [rsi+r8+way's shape]
		next := t.a.jLongCond(0x85)
		t.a.emit(0x42, 0x8B, 0x4C, 0x06, byte(way+4)) // mov ecx, [rsi+r8+way's displacement]
		if w == 0 {
			hit = t.a.label()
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
		} else {
			t.a.emit(0xE9) // jmp rel32: way 0's write
			t.a.u32(uint32(hit - (t.a.label() + 4)))
		}
		t.a.patchRel32At(next, t.a.label())
	}
	t.patchAll(miss)
}
