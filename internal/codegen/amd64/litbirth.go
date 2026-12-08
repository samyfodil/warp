//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A LitBirth is a planned object literal's birth (bytecode.LitPlan): the object cell is a copy of the
// site's image in its function's template cell, which the module's template directory names.
type LitBirth struct {
	Dir   uint32 // the constant of the module's template directory (bytecode.Artifact.LitTemplateConst)
	Fn    uint32 // the function's index in its module: its template cell is the directory's word Fn
	Off   uint32 // the site's image in the template cell's body (LitPlan.Off)
	N     uint32 // the image's bytes, a multiple of 8 (LitPlan.N)
	Total uint32 // the object cell's bytes (LitPlan.CellTotal)
	Keys  int    // the range's keys
	Cap   int    // the cell's direct capacity (LitPlan.Cap)
}

// LitBirth is the template of the planned OpNewObject of literal lb into slot a: a cell of the
// allocation buffer holding a copy of the site's image, its shape with it, the name words of the
// entries past the image zeroed, its prototype the realm's Object.prototype. A template cell not built
// yet or a full buffer hands off. False when the birth is past what it encodes.
func (b *TemplateBuf) LitBirth(a uint16, lb LitBirth) (Template, bool) {
	return b.reset().litBirth(a, lb)
}

func (t *tmpl) litBirth(a uint16, lb LitBirth) (Template, bool) {
	if lb.N%8 != 0 || lb.N > lb.Total || lb.Total > 0xFFFF {
		return Template{}, false
	}
	// ECX: the template cell.
	t.a.emit(0x8B, 0x8A) // mov ecx, [rdx+Dir payload]: the directory
	t.a.u32(lb.Dir*slotSize + payloadOff)
	t.a.emit(0x8B, 0x8C, 0x0E) // mov ecx, [rsi+rcx+the function's word]
	t.a.u32(mem.CellHeaderSize + 4*lb.Fn)
	t.a.emit(0x85, 0xC9) // test ecx, ecx: not built
	miss := []int{t.a.jLongCond(0x84)}
	// RAX: the birth.
	rebump := len(t.a.buf)
	t.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+the buffer's next]
	t.a.u32(uint32(mem.HdrHeapNext))
	t.a.emit(0x4C, 0x8D, 0x80) // lea r8, [rax+Total]
	t.a.u32(lb.Total)
	t.a.emit(0x4C, 0x3B, 0x86) // cmp r8, [rsi+the buffer's limit]
	t.a.u32(uint32(mem.HdrHeapLimit))
	full := t.a.jLongCond(0x87)
	t.a.emit(0x4C, 0x89, 0x86) // mov [rsi+the buffer's next], r8
	t.a.u32(uint32(mem.HdrHeapNext))
	img := mem.CellHeaderSize + lb.Off
	o := uint32(0)
	for ; o+16 <= lb.N; o += 16 {
		t.a.emit(0x0F, 0x10, 0x84, 0x0E) // movups xmm0, [rsi+rcx+the image's o]
		t.a.u32(img + o)
		t.a.emit(0x0F, 0x11, 0x84, 0x06) // movups [rsi+rax+o], xmm0
		t.a.u32(o)
	}
	if o < lb.N {
		t.a.emit(0x4C, 0x8B, 0x84, 0x0E) // mov r8, [rsi+rcx+the image's o]
		t.a.u32(img + o)
		t.a.emit(0x4C, 0x89, 0x84, 0x06) // mov [rsi+rax+o], r8
		t.a.u32(o)
	}
	if lb.Cap <= value.DirectProps {
		for i := lb.Keys; i < lb.Cap; i++ {
			if d := uint32(bytecode.LitEntryDisp(i)); d >= lb.N {
				t.a.emit(0x48, 0xC7, 0x84, 0x06) // mov qword [rsi+rax+d], 0: the name and flags words
				t.a.u32(d)
				t.a.u32(0)
			}
		}
	}
	t.a.emit(0x8B, 0x8E) // mov ecx, [rsi+the realm's Object.prototype]
	t.a.u32(uint32(mem.HdrObjectProto))
	t.a.emit(0x89, 0x4C, 0x06, mem.CellHeaderSize+value.ObjProtoOff) // mov [rsi+rax+proto], ecx
	t.storeKind(slot(a), value.KindObject)
	t.a.emit(0x48, 0x89, 0x87) // mov [rdi+a payload], rax
	t.a.u32(slot(a) + payloadOff)
	t.a.emit(0xE9) // jmp past the refill and the handoff
	done := len(t.a.buf)
	t.a.u32(0)
	// A full buffer moves on to its refill batch's next block and bumps again (jitcore labRefill).
	t.a.patchRel32At(full, len(t.a.buf))
	t.a.emit(0xFF, 0x96) // call [rsi+labRefill's address]
	t.a.u32(uint32(mem.HdrLabCall))
	t.a.patchRel32At(t.a.jLongCond(0x84), rebump)
	t.patchAll(miss)
	t.handoff()
	t.a.patchRel32At(done, len(t.a.buf))
	t.t.Code = t.a.buf
	return t.t, true
}

// LitStore is the template of a planned literal's OpDefineProp of a value not in its image, range key
// i of the literal in slot a, name const name, the value in slot c: the value written in entry i's
// place, the image having put the key there, when the entry is the name's and the value needs no
// barrier (no reference, or a young or remembered literal, as mem.Barrier). Anything else is
// handDefineProp's. False when the store is past what it encodes.
func (b *TemplateBuf) LitStore(a, name, c uint16, i int) (Template, bool) {
	return b.reset().litStore(a, name, c, i)
}

func (t *tmpl) litStore(a, name, c uint16, i int) (Template, bool) {
	if i > 0x7F {
		return Template{}, false
	}
	d := uint32(bytecode.LitEntryDisp(i))
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+a payload]: the literal
	t.a.u32(slot(a) + payloadOff)
	var miss []int
	if i >= value.DirectProps {
		// A literal born otherwise (a handoff's) may hold fewer entries than its cell would need.
		t.a.emit(0x83, 0x7C, 0x06, mem.CellHeaderSize+value.ObjCountOff, byte(i)) // cmp dword [rsi+rax+count], i
		miss = append(miss, t.a.jLongCond(0x86))
	}
	t.a.emit(0x8B, 0x8A) // mov ecx, [rdx+name payload]: the key
	t.a.u32(uint32(name)*slotSize + payloadOff)
	t.a.emit(0x39, 0x8C, 0x06) // cmp [rsi+rax+entry i's name], ecx
	t.a.u32(d + value.PropNameOff)
	miss = append(miss, t.a.jLongCond(0x85))
	t.barrierFree(c, &miss)
	t.a.emit(0x0F, 0x10, 0x87) // movups xmm0, [rdi+c]
	t.a.u32(slot(c))
	t.a.emit(0x0F, 0x11, 0x84, 0x06) // movups [rsi+rax+entry i's value], xmm0
	t.a.u32(d + value.PropValueOff)
	t.a.emit(0xE9) // jmp rel32: past the kernel's call
	done := len(t.a.buf)
	t.a.u32(0)
	t.patchAll(miss)
	t.call(jitcore.HandDefineProp, jitcore.Ops(a, name, c, 0))
	t.a.patchRel32At(done, len(t.a.buf))
	t.t.Code = t.a.buf
	return t.t, true
}
