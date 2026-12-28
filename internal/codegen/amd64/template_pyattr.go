//go:build amd64

package amd64

import (
	"slices"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// PyAttrTemplate is PyTemplate for attribute instruction pc whose cache entry (value.PyIC*) sits at
// arena offset site: the template answers what the entry answers the interpreter while its guards
// hold, and hands off before it changes anything when one fails; false for an op it does not cover.
// name is the interned key of a load's attribute name, 0 for none, with which a load the entry
// misses calls its receiver's class's __getattribute__ in machine code.
func (b *TemplateBuf) PyAttrTemplate(op bytecode.Op, x, y, z uint16, deaths []uint16, site, pc, name uint32) (Template, bool) {
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	t.pyCalls, t.pyPC, t.pyName = op == bytecode.OpPyGetAttr && name != 0, pc, name
	switch op {
	case bytecode.OpPyGetAttr:
		t.pyGetAttr(x, y, site)
	case bytecode.OpPyLoadMethod:
		t.pyLoadMethod(x, y, site)
	case bytecode.OpPySuperMethod:
		t.pySuperMethod(x, y, site)
	case bytecode.OpPySetAttr:
		t.pySetAttr(x, z, site)
	default:
		t.deaths = nil
		return Template{}, false
	}
	t.deaths = nil
	t.finish()
	return t.t, true
}

// pyArenaMem emits op (its bytes, a 0x0F escape included) of register r and the operand
// [base+index+disp32], 64 bits wide when w.
func (t *tmpl) pyArenaMem(w bool, op []byte, r, base, index byte, disp uint32) {
	rex := 0x40 | r>>3<<2 | index>>3<<1 | base>>3
	if w {
		rex |= 0x08
	}
	if rex != 0x40 {
		t.a.emit(rex)
	}
	t.a.emit(op...)
	t.a.emit(0x84|r&7<<3, index&7<<3|base&7)
	t.a.u32(disp)
}

// The registers of the attribute templates.
const (
	pyaRAX = 0
	pyaRCX = 1
	pyaRSI = 6
	pyaR8  = 8
	pyaR9  = 9
	pyaR10 = 10
	pyaR11 = 11
	pyaR12 = 12
	pyaR13 = 13
)

// pyAttrRecv loads slot b's kind into R9 and its payload into R8, the arena offset of the cache entry
// at site into R10, and the entry's kind word, its kind and the flags in mask, into RAX. A
// megamorphic site's entry, for an instance of a class, is the slot of the megamorphic cache's set
// for the site and the class (value.PyMegaSet) tagged with both (value.PyMegaTag), when one is;
// otherwise RAX keeps the site's PyICMega and R10 is undefined. It uses RCX and R11.
func (t *tmpl) pyAttrRecv(b uint16, site uint32, mask uint32) {
	t.pyLoadReg(pyaR9, slot(b))
	t.pyLoadReg(pyaR8, slot(b)+payloadOff)
	t.a.emit(0x49, 0xBA) // mov r10, the entry
	t.a.u64(uint64(site))
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICKindOff)
	var done []int
	t.a.emit(0x41, 0x89, 0xC3) // mov r11d, eax
	t.a.emit(0x41, 0x81, 0xE3) // and r11d, the kind
	t.a.u32(value.PyICKindMask)
	t.a.emit(0x41, 0x81, 0xFB) // cmp r11d, a megamorphic site
	t.a.u32(value.PyICMega)
	done = append(done, t.a.jLongCond(0x85))
	t.pyRegImm(7, pyaR9, uint32(model.KObj))
	done = append(done, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x8B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstClassOff)
	t.pyRegImm(7, pyaR11, uint32(model.KClass))
	done = append(done, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.emit(0x4C, 0x89, 0xD1)     // mov rcx, r10
	t.a.emit(0x48, 0xC1, 0xE1, 32) // shl rcx, 32
	t.a.emit(0x4C, 0x09, 0xD9)     // or rcx, r11: the class and the site, the slot's tag
	t.a.emit(0x49, 0xBB)           // mov r11, the hash's multiplier
	t.a.u64(value.PyMegaHash)
	t.a.emit(0x4C, 0x0F, 0xAF, 0xD9)                   // imul r11, rcx
	t.a.emit(0x49, 0xC1, 0xEB, 64-value.PyMegaSetBits) // shr r11, the set's bits
	t.a.emit(0x49, 0xC1, 0xE3, value.PyMegaSetShift)   // shl r11, the set's size
	t.a.emit(0x41, 0xBA)                               // mov r10d, the cache's header word
	t.a.u32(mem.HdrPyMegaIC)
	t.pyArenaMem(false, []byte{0x8B}, pyaR10, pyaRSI, pyaR10, 0)
	t.a.emit(0x4D, 0x01, 0xDA) // add r10, r11
	var hits []int
	for way := range value.PyMegaWays {
		if way > 0 {
			t.a.emit(0x49, 0x83, 0xC2, value.PyMegaSlotSize) // add r10, the set's next slot
		}
		t.pyArenaMem(true, []byte{0x39}, pyaRCX, pyaRSI, pyaR10, value.PyMegaTagOff) // cmp [slot's tag], rcx
		if way < value.PyMegaWays-1 {
			hits = append(hits, t.a.jLongCond(0x84))
		}
	}
	done = append(done, t.a.jLongCond(0x85))
	t.patchAll(hits)
	t.a.emit(0x49, 0x83, 0xC2, value.PyMegaEntryOff) // add r10, the slot's entry
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICKindOff)
	t.patchAll(done)
	t.a.emit(0x25) // and eax, mask
	t.a.u32(value.PyICKindMask | mask)
}

// pyShapeGuard joins slow unless the receiver, ref R8 (an instance), is of the shape the cache
// entry at R10 recorded in its shape word (at shapeOff, 0 for none) and its class, its prototype,
// still has the entry's version tag. It uses RAX and R11.
func (t *tmpl) pyShapeGuard(shapeOff uint32, slow *[]int) {
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, shapeOff)
	t.a.emit(0x45, 0x85, 0xDB) // test r11d, r11d: filled from an unshaped receiver
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjShapeOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjProtoOff)
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaRAX, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR10, value.PyICVersionOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
}

// pyPlainGuard joins slow unless the receiver, ref R8 (an instance), is an instance of the class the
// cache entry at R10 recorded (its owner word), without internal data, whose builtin base, if any,
// is not super's, and the class still has the entry's version tag (py/runtime plainInst). It uses
// RAX and R11.
func (t *tmpl) pyPlainGuard(slow *[]int) {
	t.pyClassGuard(slow)
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.emit(0x85, 0xC0) // test eax, eax
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x8B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstBaseOff)
	t.pyRegImm(7, pyaRAX, uint32(model.KSuper))
	*slow = append(*slow, t.a.jLongCond(0x84))
}

// pyClassGuard joins slow unless the receiver, ref R8 (an instance), is of the class the cache entry
// at R10 recorded (its owner word) and the class still has the entry's version tag. It uses RAX and
// R11.
func (t *tmpl) pyClassGuard(slow *[]int) {
	t.pyArenaMem(true, []byte{0x8B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstClassOff)
	t.pyRegImm(7, pyaR11, uint32(model.KClass))
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICOwnerOff)
	t.pyArenaMem(true, []byte{0x3B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR11, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR10, value.PyICVersionOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
}

// pyDirectEntry leaves in RAX the arena offset of the value of the receiver's (ref R8) entry at the
// index the cache entry at R10 recorded, an entry in the direct block still named by the entry's key
// and neither deleted nor private (py/runtime icEntryAt), or when private is set, private and not
// deleted; any other joins slow. It uses RCX and R11.
func (t *tmpl) pyDirectEntry(slow *[]int, private bool) {
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICIndexOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjCountOff)
	*slow = append(*slow, t.a.jLongCond(0x83))                                             // jae: past the entries
	t.a.emit(0x48, 0x8D, 0x0C, 0x40)                                                       // lea rcx, [rax+rax*2]
	t.a.emit(0x48, 0xC1, 0xE1, 0x03)                                                       // shl rcx, 3: the entry's offset in the block
	t.a.emit(0x4C, 0x8D, 0x59, mem.CellHeaderSize+value.ObjEntriesOff+value.PropEntrySize) // lea r11, [rcx+its end]
	t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaR8, cellSizeOff)
	*slow = append(*slow, t.a.jLongCond(0x87)) // ja: past the direct block
	t.a.emit(0x4C, 0x01, 0xC1)                 // add rcx, r8
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaRCX, mem.CellHeaderSize+value.ObjEntriesOff+value.PropNameOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaR10, value.PyICKeyOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
	if private {
		t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaRCX, mem.CellHeaderSize+value.ObjEntriesOff+value.PropFlagsOff)
		t.a.emit(0x41, 0x81, 0xE3) // and r11d, deleted|private
		t.a.u32(value.PropDeleted | value.PropPrivate)
		t.a.emit(0x41, 0x81, 0xFB) // cmp r11d, private
		t.a.u32(value.PropPrivate)
	} else {
		t.pyArenaMem(false, []byte{0xF7}, 0, pyaRSI, pyaRCX, mem.CellHeaderSize+value.ObjEntriesOff+value.PropFlagsOff)
		t.a.u32(value.PropDeleted | value.PropPrivate) // test dword [entry flags], deleted|private
	}
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.emit(0x48, 0x8D, 0x81) // lea rax, [rcx+the value]
	t.a.u32(mem.CellHeaderSize + value.ObjEntriesOff + value.PropValueOff)
}

// cellSizeOff is the offset of a cell's size word (mem.CellHeader.Size) from its ref.
const cellSizeOff = 4

// pyEntryValue leaves in RAX the arena offset of the value the cache entry at R10 locates
// (PyICLocOff) in the receiver whose ref is in R8: in its direct block or its first extension cell; an
// entry past that joins slow. It uses R8.
func (t *tmpl) pyEntryValue(slow *[]int) {
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICLocOff)
	t.a.emit(0x85, 0xC0)                       // test eax, eax
	*slow = append(*slow, t.a.jLongCond(0x84)) // jz: past the first extension cell
	direct := t.a.jLongCond(0x89)              // jns: in the direct block
	t.a.emit(0x25)                             // and eax, ^PyICLocExt
	t.a.u32(^uint32(value.PyICLocExt))
	t.pyArenaMem(false, []byte{0x8B}, pyaR8, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjNextOff) // the first extension cell
	t.a.emit(0x45, 0x85, 0xC0)                                                                   // test r8d, r8d
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.patchRel32At(direct, t.a.label())
	t.a.emit(0x4C, 0x01, 0xC0) // add rax, r8
}

// pyNoOwnEntry joins slow unless the receiver, ref R8 (an unshaped instance with no extension cell,
// so no hash index, and every entry in its direct block), has no visible entry named by the cache
// entry's (R10) key, as heap.OwnEntry scans for one. It uses RAX, RCX and R11.
func (t *tmpl) pyNoOwnEntry(slow *[]int) {
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjCountOff)
	t.a.emit(0x48, 0x8D, 0x04, 0x49) // lea rax, [rcx+rcx*2]
	t.a.emit(0x48, 0xC1, 0xE0, 0x03) // shl rax, 3
	t.a.emit(0x48, 0x83, 0xC0, mem.CellHeaderSize+value.ObjEntriesOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR8, cellSizeOff)
	*slow = append(*slow, t.a.jLongCond(0x87)) // ja: entries past the direct block
	for _, off := range []uint32{value.ObjNextOff, value.ObjShapeOff} {
		t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+off)
		t.a.emit(0x85, 0xC0) // test eax, eax
		*slow = append(*slow, t.a.jLongCond(0x85))
	}
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICKeyOff)
	t.a.emit(0x4C, 0x89, 0xC0) // mov rax, r8: the entry cursor
	loop := t.a.label()
	t.a.emit(0x85, 0xC9) // test ecx, ecx
	done := t.a.jLongCond(0x84)
	t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaRAX, mem.CellHeaderSize+value.ObjEntriesOff+value.PropNameOff)
	other := t.a.jLongCond(0x85)
	t.pyArenaMem(false, []byte{0xF7}, 0, pyaRSI, pyaRAX, mem.CellHeaderSize+value.ObjEntriesOff+value.PropFlagsOff)
	t.a.u32(value.PropDeleted | value.PropPrivate) // test dword [entry flags], deleted|private
	*slow = append(*slow, t.a.jLongCond(0x84))     // jz: an entry of its own
	t.a.patchRel32At(other, t.a.label())
	t.a.emit(0x48, 0x83, 0xC0, value.PropEntrySize) // add rax, the entry size
	t.a.emit(0xFF, 0xC9)                            // dec ecx
	t.a.emit(0xE9)                                  // jmp loop
	at := t.a.label()
	t.a.u32(0)
	t.a.patchRel32At(at, loop)
	t.a.patchRel32At(done, t.a.label())
}

// pyShadowGuard joins slow unless the class attribute the cache entry at R10 shadows (PyICShadow) is
// still an instance of the class it recorded, at that class's recorded version tag (py/runtime
// icDescHolds): whether the attribute became a data descriptor, which would come first, is its
// class's to say. It uses RAX and R11.
func (t *tmpl) pyShadowGuard(slow *[]int) {
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICDescOff)
	t.pyArenaMem(true, []byte{0x8B}, pyaRAX, pyaRSI, pyaR11, mem.CellHeaderSize+value.PyInstClassOff)
	t.pyRegImm(7, pyaRAX, uint32(model.KClass))
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICDescClsOff)
	t.pyArenaMem(true, []byte{0x3B}, pyaRAX, pyaRSI, pyaR11, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaRAX, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR10, value.PyICDescVerOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
}

// pyKindIs leaves a jump taken when EAX is k, a kind word pyAttrRecv masked.
func (t *tmpl) pyKindIs(k uint32) int {
	t.a.emit(0x3D) // cmp eax, k
	t.a.u32(k)
	return t.a.jLongCond(0x84)
}

// pyMegaMethod is the method a megamorphic site's receiver (an instance of kind R9, ref R8, the cache
// entry at R10) finds in the method plan table (py/runtime attrplans.go): the class function of the
// entry for the receiver's shape, its class and the site's name, while the class has the entry's
// version tag; R12 and R13 take its kind and payload. An unshaped receiver or an unseen shape joins
// slow. It uses RAX, RCX, RBX and R11.
func (t *tmpl) pyMegaMethod(slow *[]int) {
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjShapeOff)
	t.a.emit(0x85, 0xC0) // test eax, eax
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyArenaMem(true, []byte{0x8B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstClassOff)
	t.pyRegImm(7, pyaR11, uint32(model.KClass))
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x8B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyInstClassOff+payloadOff)
	t.a.emit(0x48, 0xC1, 0xE0, 32) // shl rax, 32
	t.a.emit(0x4C, 0x09, 0xD8)     // or rax, r11
	t.a.emit(0x48, 0x89, 0xC1)     // mov rcx, rax: the key
	t.pyArenaMem(false, []byte{0x8B}, pyaR12, pyaRSI, pyaR10, value.PyICKeyOff)
	t.a.emit(0x4C, 0x01, 0xE0) // add rax, r12
	t.a.emit(0x48, 0xBB)       // mov rbx, the hash multiplier
	t.a.u64(jitcore.PyPlanHash)
	t.a.emit(0x48, 0x0F, 0xAF, 0xC3)                                    // imul rax, rbx
	t.a.emit(0x48, 0xC1, 0xE8, 64-jitcore.PyPlanBits)                   // shr rax, 64-bits
	t.a.emit(0x48, 0xC1, 0xE0, jitcore.PyMethodPlanShift)               // shl rax, the entry's size
	t.pcMem(false, []byte{0x8B}, pcRBX, pcRSI, mem.HdrPyBuiltinKernels) // mov ebx, the kernel table
	t.pyArenaMem(false, []byte{0x8B}, pcRBX, pcRSI, pcRBX, 0xFFFFFFE8)  // mov ebx, its method plans
	t.a.emit(0x85, 0xDB)                                                // test ebx, ebx
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.emit(0x48, 0x01, 0xD8) // add rax, rbx: the entry
	t.pyArenaMem(true, []byte{0x3B}, pyaRCX, pyaRSI, pyaRAX, 0)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x3B}, pyaR12, pyaRSI, pyaRAX, 8)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pcRBX, pcRSI, pyaR11, mem.CellHeaderSize+value.PyClsVersionOff+payloadOff)
	t.pyArenaMem(false, []byte{0x3B}, pcRBX, pcRSI, pyaRAX, 12)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaRAX, 16)
	t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaRAX, 16+payloadOff)
}

// pyLoadMethod is OpPyLoadMethod from the entries methodFast takes: a PyICTypeMethod entry, a builtin
// type's method for a receiver of the entry's kind, a shaped PyICInstValue entry, an instance's own
// attribute (no self, as a module's), and a PyICClassValue entry of a class attribute
// that is a function or a builtin method (PyICSelfMethod), for a receiver with no entry of its own under the name: filled from a shaped
// instance, a receiver of a shape known to have none (the entry's index word) whose class still has
// the entry's version tag; filled from an unshaped one, a plain unshaped instance of the entry's class
// at its version tag whose direct entries have none (pyNoOwnEntry). Each
// gives the method and the receiver as self, no bound method. Slots a and a+1 take the method and the
// receiver, each counted one more; they must hold uncounted values, as the interpreter's slot writes
// let go of a counted one, except a+1 when it is the receiver's slot b, which keeps its value and count,
// or for a module's attribute lets go of the module and takes KUnbound.
func (t *tmpl) pyLoadMethod(a, b uint16, site uint32) {
	if slices.Contains(t.deaths, a) || slices.Contains(t.deaths, a+1) {
		t.handoff()
		return
	}
	self := b != a+1
	var slow []int
	t.pyDeathsCheck(&slow, a, a+1)
	t.pyAttrRecv(b, site, value.PyICShaped|value.PyICShadow)
	typeMethod := t.pyKindIs(value.PyICTypeMethod)
	module := t.pyKindIs(value.PyICModule)
	t.pyRegImm(7, pyaR9, uint32(model.KObj))
	slow = append(slow, t.a.jLongCond(0x85))
	inst := t.pyKindIs(value.PyICInstValue | value.PyICShaped)
	mega := t.pyKindIs(value.PyICMega)
	plain := t.pyKindIs(value.PyICClassValue)
	t.a.emit(0x3D) // cmp eax, a shaped class value
	t.a.u32(value.PyICClassValue | value.PyICShaped)
	slow = append(slow, t.a.jLongCond(0x85))
	// A shaped class's function runs inline; the entry's other kinds, in the cold part, come back to
	// classValue (the class entry at R10), found (R12 the value's kind), loaded (R12 and R13 the
	// value, R9 and R8 the receiver) or released (the slots written), their misses to handoff.
	var handoff, classValue, found, loaded, released int
	cold := func(sites []int, emit func(*[]int)) {
		t.outOfLine(sites, func() {
			var s []int
			emit(&s)
			t.patchTo(s, handoff)
		})
	}
	t.pyShapeGuard(value.PyICIndexOff, &slow)
	classValue = t.a.label()
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICAuxOff)
	t.a.emit(0x85, 0xC0) // test eax, eax: a class attribute that is an instance, a descriptor maybe
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaR10, value.PyICValueOff)
	t.pyRegImm(7, pyaR12, uint32(value.KindFunction))
	builtin := t.a.jLongCond(0x85)
	found = t.a.label()
	t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaR10, value.PyICValueOff+payloadOff)
	loaded = t.a.label()
	t.pyLoadReg(pyaRAX, slot(a))
	t.pyUncounted(&slow)
	if self {
		t.pyLoadReg(pyaRAX, slot(a+1))
		t.pyUncounted(&slow)
	}
	t.pyIncRefCheck(pyaR12, pyaR13, pyaR11, &slow)
	if self {
		t.pyIncRefCheck(pyaR9, pyaR8, pyaR11, &slow)
	}
	// Every check before the first write.
	t.pyIncRef(pyaR12, pyaR13, pyaR11, &slow)
	t.pyStoreReg(pyaR12, slot(a))
	t.pyStoreReg(pyaR13, slot(a)+payloadOff)
	if self {
		t.pyIncRef(pyaR9, pyaR8, pyaR11, &slow)
		t.pyStoreReg(pyaR9, slot(a+1))
		t.pyStoreReg(pyaR8, slot(a+1)+payloadOff)
	}
	released = t.a.label()
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom(slow)
	handoff = t.a.label()
	t.handoff()

	cold([]int{plain}, func(s *[]int) {
		t.pyPlainGuard(s)
		t.pyNoOwnEntry(s)
		t.jmpTo(classValue)
	})
	cold([]int{builtin}, func(s *[]int) {
		t.pyRegImm(7, pyaR12, uint32(model.KBuiltin))
		*s = append(*s, t.a.jLongCond(0x85))
		t.pyArenaMem(false, []byte{0xF7}, 0, pyaRSI, pyaR10, value.PyICKindOff)
		t.a.u32(value.PyICSelfMethod) // test dword [kind word], a builtin method
		*s = append(*s, t.a.jLongCond(0x84))
		t.jmpTo(found)
	})
	cold([]int{mega}, func(s *[]int) {
		t.pyMegaMethod(s)
		t.jmpTo(loaded)
	})
	cold([]int{typeMethod}, func(s *[]int) {
		t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICOwnerOff)
		t.a.emit(0x4D, 0x39, 0xD9) // cmp r9, r11: the receiver's kind
		*s = append(*s, t.a.jLongCond(0x85))
		t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaR10, value.PyICValueOff)
		t.jmpTo(found)
	})
	// A module's attribute or an instance's own (the value its shaped entry locates, unbound:
	// loadMethod's): no self.
	cold([]int{module, inst}, func(s *[]int) {
		t.a.emit(0x3D) // cmp eax, a module's entry
		t.a.u32(value.PyICModule)
		own := t.a.jLongCond(0x85)
		t.pyModuleValue(s)
		got := t.pyJmp()
		t.a.patchRel32At(own, t.a.label())
		t.pyShapeGuard(value.PyICAuxOff, s)
		t.pyEntryValue(s)
		t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaRAX, 0)
		t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaRAX, payloadOff)
		t.pyLoadReg(pyaR8, slot(b)+payloadOff)
		t.a.patchRel32At(got, t.a.label())
		if self {
			// Slot a+1 takes KUnbound.
			t.a.emit(0x45, 0x31, 0xC9) // xor r9d, r9d
			t.a.emit(0x45, 0x31, 0xC0) // xor r8d, r8d
			t.jmpTo(loaded)
			return
		}
		// The receiver in slot a+1: the slot lets go of it and takes KUnbound.
		t.pyLoadReg(pyaRAX, slot(a))
		t.pyUncounted(s)
		t.pyIncRefCheck(pyaR12, pyaR13, pyaR11, s)
		t.pyDecRefCheck(pyaR9, pyaR8, pyaR11, s)
		t.pyIncRef(pyaR12, pyaR13, pyaR11, s)
		t.pyStoreReg(pyaR12, slot(a))
		t.pyStoreReg(pyaR13, slot(a)+payloadOff)
		t.pyDecRef(pyaR9, pyaR8, pyaR11)
		t.a.emit(0x31, 0xC0) // xor eax, eax
		t.pyStoreReg(pyaRAX, slot(a+1))
		t.pyStoreReg(pyaRAX, slot(a+1)+payloadOff)
		t.jmpTo(released)
	})
}

// pySuperMethod is OpPySuperMethod from a PyICSuperMethod entry (py/runtime superHit): slot b the
// builtin super (the entry's key its type id), b+1 an instance of the entry's class at its version tag,
// b+2 the entry's __class__; slots a and a+1, which must hold uncounted values, take the entry's
// function and the instance, each counted one more.
func (t *tmpl) pySuperMethod(a, b uint16, site uint32) {
	if slices.Contains(t.deaths, a) || slices.Contains(t.deaths, a+1) {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow, a, a+1)
	t.pyAttrRecv(b+1, site, 0)
	t.a.emit(0x3D) // cmp eax, a super method entry
	t.a.u32(value.PyICSuperMethod)
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyRegImm(7, pyaR9, uint32(model.KObj))
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyClassGuard(&slow)
	for _, g := range []struct {
		reg  uint16
		kind uint64
		word uint32
	}{{b, model.KType, value.PyICKeyOff}, {b + 2, model.KClass, value.PyICAuxOff}} {
		t.pyLoadReg(pyaRAX, slot(g.reg))
		t.pyRegImm(7, pyaRAX, uint32(g.kind))
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyLoadReg(pyaRAX, slot(g.reg)+payloadOff)
		t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, g.word)
		t.a.emit(0x4C, 0x39, 0xD8) // cmp rax, r11
		slow = append(slow, t.a.jLongCond(0x85))
	}
	t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaR10, value.PyICValueOff)
	t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaR10, value.PyICValueOff+payloadOff)
	t.pyLoadReg(pyaRAX, slot(a))
	t.pyUncounted(&slow)
	t.pyLoadReg(pyaRAX, slot(a+1))
	t.pyUncounted(&slow)
	t.pyIncRefCheck(pyaR12, pyaR13, pyaR11, &slow)
	t.pyIncRefCheck(pyaR9, pyaR8, pyaR11, &slow)
	// Every check before the first write.
	t.pyIncRef(pyaR12, pyaR13, pyaR11, &slow)
	t.pyStoreReg(pyaR12, slot(a))
	t.pyStoreReg(pyaR13, slot(a)+payloadOff)
	t.pyIncRef(pyaR9, pyaR8, pyaR11, &slow)
	t.pyStoreReg(pyaR9, slot(a+1))
	t.pyStoreReg(pyaR8, slot(a+1)+payloadOff)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(slow)
	t.handoff()
}

// pyGetAttr is OpPyGetAttr from the hits attrHit takes: a PyICInstValue entry, one that shadows a
// class attribute while that attribute's class says it is no data descriptor (pyShadowGuard), filled
// from a shaped instance, for a receiver of the entry's shape whose class, its
// prototype, still has the entry's version tag and an entry in the direct block or the first extension
// cell; or filled from an unshaped instance, for a plain instance of the entry's class at its version
// tag whose direct entry at the entry's index still has the name (attrFast). Or a PyICClassValue entry
// whose class attribute is a plain uncounted value (pyClassConstKinds), which binds to nothing, for a
// receiver with no entry of its own under the name, as the method template finds one. Or a
// PyICDataDesc entry of a slot member, read from the instance's slot values (pyMemberValue). The value,
// counted one more, goes over slot a's old value as the slot write does. An entry of another kind
// calls the receiver's __getattribute__ when its class's plan names one (pySpecialCall). It uses RAX,
// RCX, R8 to R13.
func (t *tmpl) pyGetAttr(a, b uint16, site uint32) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow, a)
	t.pyAttrRecv(b, site, value.PyICShaped|value.PyICShadow)
	module := t.pyKindIs(value.PyICModule)
	t.pyRegImm(7, pyaR9, uint32(model.KObj))
	slow = append(slow, t.a.jLongCond(0x85))
	plain := t.pyKindIs(value.PyICInstValue)
	plainShadow := t.pyKindIs(value.PyICInstValue | value.PyICShadow)
	shapedShadow := t.pyKindIs(value.PyICInstValue | value.PyICShaped | value.PyICShadow)
	classPlain := t.pyKindIs(value.PyICClassValue)
	classShaped := t.pyKindIs(value.PyICClassValue | value.PyICShaped)
	member := t.pyKindIs(value.PyICDataDesc)
	t.a.emit(0x3D) // cmp eax, a shaped instance value
	t.a.u32(value.PyICInstValue | value.PyICShaped)
	miss := t.a.jLongCond(0x85)
	// A shaped instance's value runs inline; the entry's other kinds, in the cold part, come back to
	// found (the entry's value at RAX) or done (the value in R12 and R13), their misses to handoff.
	var handoff, found, done, direct, class int
	t.pyShapeGuard(value.PyICAuxOff, &slow)
	entry := t.a.label()
	t.pyEntryValue(&slow)
	found = t.a.label()
	t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaRAX, 0)
	t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaRAX, payloadOff)
	done = t.a.label()
	t.pyWriteCountedNext(a, &slow)
	t.coldFrom(nil)
	cold := func(sites []int, emit func(*[]int)) {
		t.outOfLine(sites, func() {
			var s []int
			emit(&s)
			t.patchTo(s, handoff)
		})
	}
	cold([]int{shapedShadow}, func(s *[]int) {
		t.pyShapeGuard(value.PyICAuxOff, s)
		t.pyShadowGuard(s)
		t.jmpTo(entry)
	})
	cold([]int{plain}, func(s *[]int) {
		t.pyPlainGuard(s)
		direct = t.a.label()
		t.pyDirectEntry(s, false)
		t.jmpTo(found)
	})
	cold([]int{plainShadow}, func(s *[]int) {
		t.pyPlainGuard(s)
		t.pyShadowGuard(s)
		t.jmpTo(direct)
	})
	cold([]int{classPlain}, func(s *[]int) {
		t.pyPlainGuard(s)
		t.pyNoOwnEntry(s)
		class = t.a.label()
		t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICAuxOff)
		t.a.emit(0x85, 0xC0) // test eax, eax: a class attribute that is an instance
		*s = append(*s, t.a.jLongCond(0x85))
		t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaR10, value.PyICValueOff)
		t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaR10, value.PyICValueOff+payloadOff)
		t.pyRegImm(7, pyaR12, 63)
		*s = append(*s, t.a.jLongCond(0x87)) // ja
		t.a.emit(0x48, 0xB9)                 // mov rcx, the kinds
		t.a.u64(pyClassConstKinds)
		t.a.emit(0x4C, 0x0F, 0xA3, 0xE1) // bt rcx, r12
		*s = append(*s, t.a.jLongCond(0x83))
		t.jmpTo(done)
	})
	cold([]int{classShaped}, func(s *[]int) {
		t.pyShapeGuard(value.PyICIndexOff, s)
		t.jmpTo(class)
	})
	cold([]int{member}, func(s *[]int) {
		t.pyPlainGuard(s)
		t.pyMemberValue(s)
		t.jmpTo(done)
	})
	cold([]int{module}, func(s *[]int) {
		t.pyModuleValue(s)
		t.jmpTo(done)
	})
	t.a.patchRel32At(miss, t.a.label())
	cont := -1
	if t.pyCalls {
		// An entry of no kind the template reads: an instance whose class's plan names a Python
		// __getattribute__ calls it with the name (getAttr's), the result going over slot a as the
		// slot write does; py/runtime's getattrFallback takes an AttributeError to __getattr__.
		t.a.emit(0x4C, 0x89, 0xC8) // mov rax, r9: the receiver's kind
		t.pySpecialName = t.pyName
		cont = t.pySpecialCall(mem.PyCtorGetAttrOff, &slow, b)
		t.pySpecialName = 0
	}
	t.patchAll(slow)
	handoff = t.a.label()
	t.handoff()
	if cont >= 0 {
		t.t.Resume = t.a.label()
		t.done = true
		t.a.patchRel32At(cont, t.t.Resume)
		t.pyLoadReg(11, slot(a))
		t.pyLoadReg(8, slot(a)+payloadOff)
		t.a.emit(0x48, 0x8B, 0x4E, byte(mem.HdrStackSP)) // mov rcx, [rsi+HdrStackSP]
		t.pyArenaMem(true, []byte{0x8B}, pcR12, pcRSI, pcRCX, mem.FrameHeaderSize)
		t.pyArenaMem(true, []byte{0x8B}, pcR10, pcRSI, pcRCX, mem.FrameHeaderSize+payloadOff)
		t.pyWriteOver(a)
	}
}

// pyMemberValue loads into R12 and R13 the slot member's value a PyICDataDesc cache entry at R10
// locates (its aux the member's index plus one) in the slot values of the receiver, ref R8, a plain
// instance of the entry's class (py/runtime memberGet); an entry of another descriptor, slot values
// at another entry or too short, or a member with no value joins slow. It uses RAX, RCX and R11.
func (t *tmpl) pyMemberValue(slow *[]int) {
	t.pyMemberSlot(slow)
	t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaRAX, mem.CellHeaderSize+value.ElemSlotsOff)
	t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaRAX, mem.CellHeaderSize+value.ElemSlotsOff+payloadOff)
	t.pyRegImm(7, pyaR12, uint32(value.KindMissing))
	*slow = append(*slow, t.a.jLongCond(0x84))
}

// pyMemberSlot leaves in RAX the slot member's slot of a PyICDataDesc cache entry at R10 (its aux the
// member's index plus one) less the elements' header and slots offset, in the slot values of the receiver
// (ref R8), whose ref it leaves in R11; an entry of another descriptor or slot values at another
// entry or too short join slow. It uses RCX.
func (t *tmpl) pyMemberSlot(slow *[]int) {
	t.pyArenaMem(false, []byte{0x83}, 7, pyaRSI, pyaR10, value.PyICAuxOff) // cmp dword [aux], 0
	t.a.emit(0)
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyDirectEntry(slow, true)
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaRAX, payloadOff) // the slot values
	t.a.emit(0x85, 0xC0)                                                  // test eax, eax
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR10, value.PyICAuxOff)
	t.a.emit(0xFF, 0xC9) // dec ecx: the member's index
	t.pyArenaMem(false, []byte{0x3B}, pyaRCX, pyaRSI, pyaRAX, mem.CellHeaderSize+value.ElemLengthOff)
	*slow = append(*slow, t.a.jLongCond(0x83)) // jae
	t.a.emit(0x49, 0x89, 0xC3)                 // mov r11, rax
	t.a.emit(0x48, 0xC1, 0xE1, 0x04)           // shl rcx, 4
	t.a.emit(0x48, 0x01, 0xC8)                 // add rax, rcx
}

// pyClassConstKinds are the kinds of a class attribute an instance's attribute load gives as it is:
// uncounted values that are no descriptor and bind to nothing (bindAttr).
const pyClassConstKinds = model.UncountedKinds &^ (1<<model.KUnbound | 1<<value.KindMissing)

// pySetAttr is OpPySetAttr from a PyICInstStore entry (setAttrAt): one filled from a shaped instance,
// for a receiver of the entry's shape whose class still has the entry's version tag and an entry in
// the direct block or the first extension cell; or one filled from an unshaped instance, for a plain
// instance of the entry's class at its version tag whose direct entry at the entry's index still has
// the name (storeFast). The entry takes slot c's value, counted one more, and lets go of its old one,
// as the store's WriteCellValue does; an old value whose count would reach zero hands off. A shaped
// entry's receiver of the shape before the entry's append gets the entry appended (pyAppendEntry).
func (t *tmpl) pySetAttr(a, c uint16, site uint32) {
	var slow []int
	t.pyDeathsCheckKept(&slow, c)
	t.pyAttrRecv(a, site, value.PyICShaped)
	t.pyRegImm(7, pyaR9, uint32(model.KObj))
	slow = append(slow, t.a.jLongCond(0x85))
	plain := t.pyKindIs(value.PyICInstStore)
	member := t.pyKindIs(value.PyICDataDesc)
	t.a.emit(0x3D) // cmp eax, a shaped instance store
	t.a.u32(value.PyICInstStore | value.PyICShaped)
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICAuxOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjShapeOff)
	appended := t.a.jLongCond(0x85) // jne: of another shape, the shape before the append maybe
	// A shaped instance's store to an entry it has runs inline; a plain instance's and an append, in
	// the cold part, come back to found (the entry's value at RAX) or stored, their misses to handoff.
	var handoff, found, stored int
	cold := func(sites []int, emit func(*[]int)) {
		t.outOfLine(sites, func() {
			var s []int
			emit(&s)
			t.patchTo(s, handoff)
		})
	}
	t.pyShapeGuard(value.PyICAuxOff, &slow)
	t.pyEntryValue(&slow)
	found = t.a.label()
	t.pyLoadReg(pyaR12, slot(c))
	t.pyLoadReg(pyaR13, slot(c)+payloadOff)
	t.pyStoreBarrier(pyaR8, pyaR12, pyaR13, pyaR9, &slow)
	t.a.emit(0x49, 0x89, 0xC2) // mov r10, rax: the entry's value
	t.pyMem(0x8B, pyaR11, pyaR10, 0)
	t.pyMem(0x8B, pyaR8, pyaR10, payloadOff)
	t.pySwapCounts(pyaR11, pyaR8, pyaR9, &slow, func() {
		t.pyMem(0x89, pyaR12, pyaR10, 0)
		t.pyMem(0x89, pyaR13, pyaR10, payloadOff)
	})
	stored = t.a.label()
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.coldFrom(slow)
	handoff = t.a.label()
	t.handoff()
	cold([]int{plain}, func(s *[]int) {
		t.pyPlainGuard(s)
		t.pyDirectEntry(s, false)
		t.jmpTo(found)
	})
	cold([]int{member}, func(s *[]int) {
		// A slot member's: its slot in the slot values, the cell the barrier sees.
		t.pyPlainGuard(s)
		t.pyMemberSlot(s)
		t.a.emit(0x48, 0x8D, 0x80) // lea rax, [rax+the slots]
		t.a.u32(mem.CellHeaderSize + value.ElemSlotsOff)
		t.a.emit(0x4D, 0x89, 0xD8) // mov r8, r11
		t.jmpTo(found)
	})
	cold([]int{appended}, func(s *[]int) {
		t.pyShapeGuard(value.PyICPrevOff, s)
		var ext []int
		t.pyAppendEntry(a, c, s, &ext)
		t.jmpTo(stored)
		t.patchAll(ext)
		t.a.emit(0xB8) // mov eax, KInt
		t.a.u32(uint32(model.KInt))
		t.a.emit(0x4C, 0x89, 0xD1) // mov rcx, r10: the entry
		t.pyRunKernelFrom(jitcore.GenPyAttrAppend, s, [][2]byte{{pcRAX, pcRCX}}, a, c)
		t.jmpTo(stored)
	})
}

// pyEntryFlags are the flags of an instance's entry a store appends (py/runtime dictEntryFlags).
const pyEntryFlags = value.PropWritable | value.PropEnumerable | value.PropConfigurable

// pyAppendEntry appends the cache entry's (R10) name to the receiver in slot a, ref R8, of the shape
// before the entry's append (pyShapeGuard of PyICPrevOff), with slot c's value counted one more, and
// gives the receiver the entry's shape, as heap.AppendShaped does: for a new entry at the location
// the entry recorded (PyICLocOff, which the shape fixes) in the direct block or an extension cell
// the instance has, with no property index and too few entries to build one; past the first
// extension cell or in one to come takes ext, R10 the entry, before any write. Any other, or a box,
// joins slow. It uses RAX, RCX, R8, R9, R11 to R13.
func (t *tmpl) pyAppendEntry(a, c uint16, slow, ext *[]int) {
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjCountOff)
	t.a.emit(0x83, 0xF9, heap.PropHashThreshold-1) // cmp ecx, the count an index is built at, less one
	*slow = append(*slow, t.a.jLongCond(0x83))     // jae
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjNextOff)
	t.a.emit(0x85, 0xC0) // test eax, eax: an extension cell
	none := t.a.jLongCond(0x84)
	t.pyArenaMem(false, []byte{0x83}, 7, pyaRSI, pyaRAX, mem.CellHeaderSize+value.ExtHashOff) // cmp dword [its index], 0
	t.a.emit(0)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.patchRel32At(none, t.a.label())
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICLocOff)
	t.a.emit(0x45, 0x85, 0xDB)               // test r11d, r11d
	*ext = append(*ext, t.a.jLongCond(0x84)) // jz: past the first extension cell
	direct := t.a.jLongCond(0x89)            // jns: in the direct block
	t.a.emit(0x85, 0xC0)                     // test eax, eax: the extension cell to come
	*ext = append(*ext, t.a.jLongCond(0x84))
	t.a.patchRel32At(direct, t.a.label())
	t.pyLoadReg(pyaR12, slot(c))
	t.pyLoadReg(pyaR13, slot(c)+payloadOff)
	t.pyStoreBarrier(pyaR8, pyaR12, pyaR13, pyaR9, slow)
	t.a.emit(0x85, 0xC0) // test eax, eax: an extension cell
	noExt := t.a.jLongCond(0x84)
	t.pyStoreBarrier(pyaRAX, pyaR12, pyaR13, pyaR9, slow)
	t.a.patchRel32At(noExt, t.a.label())
	t.pyRegImm(7, pyaR12, uint32(value.KindBox))
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyIncRef(pyaR12, pyaR13, pyaR9, slow)
	// Every check before the first write: pyEntryValue's hold now.
	t.pyEntryValue(slow)
	name, flags := value.PropNameOff-value.PropValueOff, value.PropFlagsOff-value.PropValueOff
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICKeyOff)
	t.pyArenaMem(false, []byte{0x89}, pyaR11, pyaRSI, pyaRAX, uint32(name))
	t.pyArenaMem(false, []byte{0xC7}, 0, pyaRSI, pyaRAX, uint32(flags))
	t.a.u32(pyEntryFlags)
	t.pyArenaMem(true, []byte{0x89}, pyaR12, pyaRSI, pyaRAX, 0)
	t.pyArenaMem(true, []byte{0x89}, pyaR13, pyaRSI, pyaRAX, payloadOff)
	t.pyLoadReg(pyaR8, slot(a)+payloadOff)
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjCountOff)
	t.a.emit(0xFF, 0xC1) // inc ecx
	t.pyArenaMem(false, []byte{0x89}, pyaRCX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjCountOff)
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICAuxOff)
	t.pyArenaMem(false, []byte{0x89}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjShapeOff)
}

// PyGlobalTemplate is OpPyGetGlobal into slot x for a frame whose globals are dict g and whose
// builtins are dict bi (the driver enters the code only for such frames), its cache entry at arena
// offset site and the watched-dict epoch's mirror at arena offset epoch: the template answers the hits
// globalFast takes and hands off before it changes anything on any other.
func (b *TemplateBuf) PyGlobalTemplate(x uint16, deaths []uint16, site, g, bi, epoch uint32) (Template, bool) {
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	t.pyGetGlobal(x, site, g, bi, epoch)
	t.deaths = nil
	t.finish()
	return t.t, true
}

// pyGetGlobal is OpPyGetGlobal from a PyICGlobal entry of globals g, which still reads through the
// entry's table, or a PyICBuiltin entry of g at the watched-dict epoch (g watched) whose builtins bi
// still read through the entry's table; the table's entry at the entry's index must still have the
// entry's key (icTableValue). Its value, counted one more, goes over slot a's old value as the slot
// write does. It uses RAX, RCX, R8 to R13.
func (t *tmpl) pyGetGlobal(a uint16, site, g, bi, epoch uint32) {
	if slices.Contains(t.deaths, a) {
		t.handoff()
		return
	}
	var slow []int
	t.pyDeathsCheck(&slow, a)
	t.a.emit(0x49, 0xBA) // mov r10, the entry
	t.a.u64(uint64(site))
	t.pyArenaMem(false, []byte{0x81}, 7, pyaRSI, pyaR10, value.PyICOwnerOff) // cmp dword [entry owner], g
	t.a.u32(g)
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICKindOff)
	t.a.emit(0x25) // and eax, the kind
	t.a.u32(value.PyICKindMask)
	builtin := t.pyKindIs(value.PyICBuiltin)
	t.a.emit(0x3D) // cmp eax, a global
	t.a.u32(value.PyICGlobal)
	slow = append(slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICAuxOff)
	t.a.emit(0xB9) // mov ecx, g
	t.a.u32(g)
	t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaRCX, mem.CellHeaderSize+value.ObjInternalOff)
	slow = append(slow, t.a.jLongCond(0x85))
	// A builtin's entry, in the cold part, comes back to table; its misses go to pyWriteCounted's
	// handoff, where the cold part starts.
	table := t.a.label()
	t.outOfLine([]int{builtin}, func() {
		var s []int
		t.a.emit(0xB9) // mov ecx, the epoch's word
		t.a.u32(epoch)
		t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaRCX, 0)
		t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR10, value.PyICVersionOff)
		s = append(s, t.a.jLongCond(0x85))
		t.a.emit(0xB9) // mov ecx, g
		t.a.u32(g)
		t.pyArenaMem(false, []byte{0xF7}, 0, pyaRSI, pyaRCX, mem.CellHeaderSize+value.ObjFlagsOff)
		t.a.u32(value.ObjAppendProto) // test dword [g's flags], watched
		s = append(s, t.a.jLongCond(0x84))
		t.pyArenaMem(false, []byte{0x81}, 7, pyaRSI, pyaR10, value.PyICAuxOff) // cmp dword [entry aux], bi
		t.a.u32(bi)
		s = append(s, t.a.jLongCond(0x85))
		t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICTableOff)
		t.a.emit(0xB9) // mov ecx, bi
		t.a.u32(bi)
		t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaRCX, mem.CellHeaderSize+value.ObjInternalOff)
		s = append(s, t.a.jLongCond(0x85))
		t.jmpTo(table)
		t.patchTo(s, t.cold)
	})
	t.pyTableValue(&slow)
	t.pyWriteCounted(a, slow)
}

// pyModuleValue loads into R12 and R13 the value a PyICModule cache entry at R10 locates for the
// receiver, kind R9 and payload R8: the entry's module at the entry's entry count, whose dict still
// reads through the entry's table (py/runtime moduleHit); any other joins slow. It uses RAX, RCX and
// R11.
func (t *tmpl) pyModuleValue(slow *[]int) {
	t.pyRegImm(7, pyaR9, uint32(model.KModule))
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICOwnerOff)
	t.a.emit(0x4D, 0x39, 0xD8) // cmp r8, r11: the entry's module
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjCountOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR10, value.PyICVersionOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x81}, 7, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyModDictOff) // cmp qword [its dict's kind], a dict
	t.a.u32(uint32(model.KDict))
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR8, mem.CellHeaderSize+value.PyModDictOff+payloadOff)
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR11, mem.CellHeaderSize+value.ObjInternalOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaR10, value.PyICAuxOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyTableValue(slow)
}

// pyTableValue loads into R12 and R13 the value of the entry of the hash table whose ref is in R11 at
// the index the cache entry at R10 recorded, an entry below the table's used count whose key is still
// the cache entry's key, a str (py/runtime icTableValue); any other joins slow. It uses RAX and RCX.
func (t *tmpl) pyTableValue(slow *[]int) {
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICIndexOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRAX, pyaRSI, pyaR11, mem.CellHeaderSize+value.HTUsedOff)
	*slow = append(*slow, t.a.jLongCond(0x83)) // jae
	t.pyArenaMem(false, []byte{0x0F, 0xAF}, pyaRAX, pyaRSI, pyaR11, mem.CellHeaderSize+value.HTStrideOff)
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR11, mem.CellHeaderSize+value.HTBucketCntOff)
	t.a.emit(0x8D, 0x0C, 0x8D) // lea ecx, [rcx*4+the header, rounded up]
	t.a.u32(value.HTHeaderSize + 7)
	t.a.emit(0x83, 0xE1, 0xF8)                                              // and ecx, -8: the data's base (heap.HtDataBase)
	t.a.emit(0x01, 0xC8)                                                    // add eax, ecx
	t.a.emit(0x4C, 0x01, 0xD8)                                              // add rax, r11
	t.pyArenaMem(true, []byte{0x81}, 7, pyaRSI, pyaRAX, mem.CellHeaderSize) // cmp qword [key kind], a string
	t.a.u32(value.KindString)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR10, value.PyICKeyOff)
	t.pyArenaMem(false, []byte{0x3B}, pyaRCX, pyaRSI, pyaRAX, mem.CellHeaderSize+payloadOff)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaRAX, mem.CellHeaderSize+2*payloadOff)
	t.pyArenaMem(true, []byte{0x8B}, pyaR13, pyaRSI, pyaRAX, mem.CellHeaderSize+3*payloadOff)
}
