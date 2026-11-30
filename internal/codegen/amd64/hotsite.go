//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A HotSite is what a tier-2 relink knows of an instruction's site from its feedback (docs/74 §3).
// For a property read or write: the direct-block entry a plain receiver held the name in, and, for a
// read, the prototype a plain receiver lacking it inherited it from, with its direct-block entry there.
type HotSite struct {
	// Own is 1 + the receiver's direct-block entry, 0 for none.
	Own uint32
	// Own2 is a second such entry, 0 for none.
	Own2 uint32
	// Proto is the prototype's ref, 0 for none, and ProtoIdx the name's entry in its direct block;
	// Proto2 and ProtoIdx2 a second prototype's.
	Proto, ProtoIdx, Proto2, ProtoIdx2 uint32
	// For a call: Callee is 1 + the flat function it called, 0 for none, a JavaScript function a call
	// enters directly with none of the arguments register's forms, and CallEntry its frame; Self is
	// the caller's flat function.
	Callee    uint32
	CallEntry HotCallee
	Self      uint32
}

// A HotCallee is a callee's frame as its native table entry gives it (mem.FnTab*): the frame's bytes,
// its metadata's displacement in the window, its parameters, the window bytes a call zeroes, and
// whether it is strict.
type HotCallee struct {
	Frame, Meta, Params, Zero uint32
	Strict                    bool
}

// hotEntries is a direct block's first entry's offset in an object cell.
const hotEntries = mem.CellHeaderSize + value.ObjEntriesOff

// The SIB bytes of [rsi+rax] and [rsi+rcx]: an object cell the arena-relative ref in RAX or RCX names.
const (
	sibRAX = 0x06
	sibRCX = 0x0E
)

// Hot is op's template specialized to site s, in b's buffers: every guard of it falls off its end,
// into the instruction's baseline template, which the linker places right after it. False for an op
// or a site it does not specialize.
func (b *TemplateBuf) Hot(op bytecode.Op, x, y, z uint16, s HotSite) (Template, bool) {
	t := b.reset()
	switch {
	case op == bytecode.OpGetProp && (s.Own != 0 || s.Proto != 0) && s.Own <= value.DirectProps && s.Own2 <= value.DirectProps &&
		s.ProtoIdx < value.DirectProps && s.ProtoIdx2 < value.DirectProps:
		t.hotGetProp(x, y, z, s)
	case op == bytecode.OpSetProp && s.Own != 0 && s.Own <= value.DirectProps:
		t.hotSetProp(x, y, z, s)
	case op == bytecode.OpCall && s.Callee != 0:
		t.hotCall(x, y, z, s)
	default:
		return Template{}, false
	}
	t.t.Code = t.a.buf
	return t.t, true
}

// hotGetProp reads name const c of the plain object in slot b into slot a: from the receiver's entry
// s.Own or s.Own2 names, else, the receiver's names summary proving the key is not its own, from
// prototype s.Proto's entry s.ProtoIdx or s.Proto2's s.ProtoIdx2, each entry checked by name and as a
// plain data property. Anything else falls past.
func (t *tmpl) hotGetProp(a, b, c uint16, s HotSite) {
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+b kind], KindObject
	t.a.u32(slot(b))
	t.a.emit(value.KindObject)
	slow := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+b payload]: the receiver
	t.a.u32(slot(b) + payloadOff)
	t.a.emit(0x83, 0xBC, sibRAX) // cmp dword [rsi+rax+internal], 0
	t.a.u32(mem.CellHeaderSize + value.ObjInternalOff)
	t.a.emit(0)
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x44, 0x8B, 0x92) // mov r10d, [rdx+c payload]: the key
	t.a.u32(uint32(c)*slotSize + payloadOff)
	// The receiver's own entries the site saw, then the prototypes'.
	for _, own := range []uint32{s.Own, s.Own2} {
		if own == 0 {
			continue
		}
		e := hotEntries + (own-1)*value.PropEntrySize
		t.hotInCell(sibRAX, e, &slow)
		t.a.emit(0x44, 0x39, 0x94, sibRAX) // cmp [rsi+rax+name], r10d
		t.a.u32(e + value.PropNameOff)
		miss := t.a.jLongCond(0x85)
		t.hotDataEntry(a, sibRAX, e, &slow)
		t.patchAll([]int{miss})
	}
	if s.Proto != 0 {
		// The receiver's names summary, taken at its count, lacks the key's bit: not its own.
		t.a.emit(0x8B, 0x8C, sibRAX) // mov ecx, [rsi+rax+count]
		t.a.u32(mem.CellHeaderSize + value.ObjCountOff)
		t.a.emit(0x83, 0xF9, value.ObjNamesMax) // cmp ecx, ObjNamesMax
		slow = append(slow, t.a.jLongCond(0x83))
		t.a.emit(0x44, 0x8B, 0x84, sibRAX) // mov r8d, [rsi+rax+flags]
		t.a.u32(mem.CellHeaderSize + value.ObjFlagsOff)
		t.a.emit(0x45, 0x89, 0xC1)                      // mov r9d, r8d
		t.a.emit(0x41, 0xC1, 0xE9, value.ObjNamesShift) // shr r9d, ObjNamesShift
		t.a.emit(0x41, 0x83, 0xE1, value.ObjNamesMax-1) // and r9d, the stamp's mask
		t.a.emit(0x41, 0x39, 0xC9)                      // cmp r9d, ecx
		slow = append(slow, t.a.jLongCond(0x85))
		// The key's bit (value.ObjNamesBit) and the namespace flag.
		t.a.emit(0x44, 0x89, 0xD1)                    // mov ecx, r10d
		t.a.emit(0xC1, 0xE9, 0x03)                    // shr ecx, 3
		t.a.emit(0x83, 0xE1, 0x0F)                    // and ecx, 15
		t.a.emit(0x83, 0xC1, value.ObjNamesBitsShift) // add ecx, ObjNamesBitsShift
		t.a.emit(0x41, 0x0F, 0xA3, 0xC8)              // bt r8d, ecx
		slow = append(slow, t.a.jLongCond(0x82))
		t.a.emit(0x41, 0xF7, 0xC0) // test r8d, namespace
		t.a.u32(value.ObjModuleNamespace)
		slow = append(slow, t.a.jLongCond(0x85))
		t.a.emit(0x8B, 0x8C, sibRAX) // mov ecx, [rsi+rax+proto]
		t.a.u32(mem.CellHeaderSize + value.ObjProtoOff)
		for _, arm := range [][2]uint32{{s.Proto, s.ProtoIdx}, {s.Proto2, s.ProtoIdx2}} {
			if arm[0] == 0 {
				continue
			}
			t.a.emit(0x81, 0xF9) // cmp ecx, the prototype
			t.a.u32(arm[0])
			miss := t.a.jLongCond(0x85)
			t.a.emit(0xF7, 0x84, sibRCX) // test dword [rsi+rcx+flags], namespace
			t.a.u32(mem.CellHeaderSize + value.ObjFlagsOff)
			t.a.u32(value.ObjModuleNamespace)
			slow = append(slow, t.a.jLongCond(0x85))
			t.a.emit(0x83, 0xBC, sibRCX) // cmp dword [rsi+rcx+internal], 0
			t.a.u32(mem.CellHeaderSize + value.ObjInternalOff)
			t.a.emit(0)
			slow = append(slow, t.a.jLongCond(0x85))
			e := hotEntries + arm[1]*value.PropEntrySize
			t.hotInCell(sibRCX, e, &slow)
			t.a.emit(0x44, 0x39, 0x94, sibRCX) // cmp [rsi+rcx+name], r10d
			t.a.u32(e + value.PropNameOff)
			slow = append(slow, t.a.jLongCond(0x85))
			t.hotDataEntry(a, sibRCX, e, &slow)
			t.patchAll([]int{miss})
		}
	}
	t.patchAll(slow)
}

// hotInCell jumps to slow unless the object cell at [rsi+reg] (sib names reg) holds the entry at
// offset e: an object's direct capacity is its cell's, and a smaller cell's entries past it are
// another cell's bytes.
func (t *tmpl) hotInCell(sib byte, e uint32, slow *[]int) {
	t.a.emit(0x81, 0x7C, sib, 0x04) // cmp dword [rsi+reg+size], e
	t.a.u32(e)
	*slow = append(*slow, t.a.jLongCond(0x86))
}

// hotDataEntry copies the value of the entry at [rsi+reg+e] (sib names reg) to slot a and goes on to
// the next instruction when it is a plain data property: no accessor, private name or deleted entry,
// no shared slot and no hole; else it jumps to slow.
func (t *tmpl) hotDataEntry(a uint16, sib byte, e uint32, slow *[]int) {
	t.a.emit(0xF7, 0x84, sib) // test dword [rsi+reg+flags], accessor|private|deleted
	t.a.u32(e + value.PropFlagsOff)
	t.a.u32(value.PropAccessor | value.PropPrivate | value.PropDeleted)
	*slow = append(*slow, t.a.jLongCond(0x85))
	for _, k := range []byte{value.KindBox, value.KindMissing} {
		t.a.emit(0x48, 0x83, 0xBC, sib) // cmp qword [rsi+reg+value kind], k
		t.a.u32(e + value.PropValueOff)
		t.a.emit(k)
		*slow = append(*slow, t.a.jLongCond(0x84))
	}
	t.a.emit(0x0F, 0x10, 0x84, sib) // movups xmm0, [rsi+reg+value]
	t.a.u32(e + value.PropValueOff)
	t.a.emit(0x0F, 0x11, 0x87) // movups [rdi+a], xmm0
	t.a.u32(slot(a))
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
}

// hotSetProp writes slot c to name const b of the plain object in slot a when the receiver's entry
// s.Own names holds it as a writable data property in place, the collector's barrier needing nothing:
// a value that is no reference, or a young or remembered receiver. Anything else falls past.
func (t *tmpl) hotSetProp(a, b, c uint16, s HotSite) {
	e := hotEntries + (s.Own-1)*value.PropEntrySize
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+a kind], KindObject
	t.a.u32(slot(a))
	t.a.emit(value.KindObject)
	slow := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+a payload]: the receiver
	t.a.u32(slot(a) + payloadOff)
	t.a.emit(0xF7, 0x84, sibRAX) // test dword [rsi+rax+flags], namespace|watched
	t.a.u32(mem.CellHeaderSize + value.ObjFlagsOff)
	t.a.u32(value.ObjModuleNamespace | value.ObjWatched)
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x83, 0xBC, sibRAX) // cmp dword [rsi+rax+internal], 0
	t.a.u32(mem.CellHeaderSize + value.ObjInternalOff)
	t.a.emit(0)
	slow = append(slow, t.a.jLongCond(0x85))
	t.hotInCell(sibRAX, e, &slow)
	t.a.emit(0x44, 0x8B, 0x8A) // mov r9d, [rdx+b payload]: the key
	t.a.u32(uint32(b)*slotSize + payloadOff)
	t.a.emit(0x44, 0x39, 0x8C, sibRAX) // cmp [rsi+rax+name], r9d
	t.a.u32(e + value.PropNameOff)
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x8B, 0x8C, sibRAX) // mov ecx, [rsi+rax+flags]
	t.a.u32(e + value.PropFlagsOff)
	t.a.emit(0x81, 0xE1) // and ecx, accessor|deleted|writable
	t.a.u32(value.PropAccessor | value.PropDeleted | value.PropWritable)
	t.a.emit(0x83, 0xF9, value.PropWritable) // cmp ecx, writable
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x48, 0x83, 0xBC, sibRAX) // cmp qword [rsi+rax+value kind], KindBox
	t.a.u32(e + value.PropValueOff)
	t.a.emit(value.KindBox)
	slow = append(slow, t.a.jLongCond(0x84))
	// The barrier: a reference goes only into a young or remembered cell (mem.Barrier).
	t.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+c kind]
	t.a.u32(slot(c))
	t.a.emit(0x48, 0x83, 0xF9, value.KindNull) // cmp rcx, KindNull
	ref := t.a.jLongCond(0x87)
	t.a.emit(0x48, 0x83, 0xF9, value.KindString) // cmp rcx, KindString
	plain := t.a.jLongCond(0x85)
	t.a.patchRel32At(ref, t.a.label())
	t.a.emit(0x8B, 0x8E) // mov ecx, [rsi+the sweep mirror's ref]
	t.a.u32(mem.HdrSweepMirror)
	t.a.emit(0x85, 0xC9) // test ecx, ecx
	slow = append(slow, t.a.jLongCond(0x84))
	t.a.emit(0x3B, 0x84, sibRCX) // cmp eax, [rsi+rcx+the tenure boundary]
	t.a.u32(mem.CellHeaderSize + 8)
	young := t.a.jLongCond(0x83)
	t.a.emit(0xF6, 0x44, sibRAX, 1, mem.FlagRemembered) // test byte [rsi+rax+1], remembered
	slow = append(slow, t.a.jLongCond(0x84))
	t.a.patchRel32At(plain, t.a.label())
	t.a.patchRel32At(young, t.a.label())
	// Two words, as the slot was written: a 16-byte load of two 8-byte stores would not forward.
	t.a.emit(0x48, 0x8B, 0x8F) // mov rcx, [rdi+c kind]
	t.a.u32(slot(c))
	t.a.emit(0x4C, 0x8B, 0x87) // mov r8, [rdi+c payload]
	t.a.u32(slot(c) + payloadOff)
	t.a.emit(0x48, 0x89, 0x8C, sibRAX) // mov [rsi+rax+value kind], rcx
	t.a.u32(e + value.PropValueOff)
	t.a.emit(0x4C, 0x89, 0x84, sibRAX) // mov [rsi+rax+value payload], r8
	t.a.u32(e + value.PropValueOff + payloadOff)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(slow)
}

// hotCall calls the function in slot base+1 with this in slot base and the argc slots after it, its
// result into slot dst, when it is s.Callee, as the call kernel does (handCall) with the callee's frame
// known: the function's id checked, its native table entry's code, flags and realm too (a direct call
// of the running realm, with none of the arguments register's forms), a sloppy callee's undefined or
// null this the global object, the frame pushed, the arguments and the missing ones' undefined copied,
// the window zeroed, the call record, this and the function written, and the callee entered at its code.
// Its return stub comes back to the copy of the out slot. A primitive this of a sloppy callee, any
// other callee and a stack that cannot take the frame fall past.
func (t *tmpl) hotCall(dst, base, argc uint16, s HotSite) {
	e := s.CallEntry
	fnSlot := slot(base + 1)
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+fn kind], KindFunction
	t.a.u32(fnSlot)
	t.a.emit(value.KindFunction)
	slow := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+fn payload]
	t.a.u32(fnSlot + payloadOff)
	t.a.emit(0x8B, 0x84, sibRAX) // mov eax, [rsi+rax+flags]
	t.a.u32(mem.CellHeaderSize + value.ObjFlagsOff)
	t.a.emit(0xC1, 0xE8, value.ObjFuncIDShift) // shr eax, ObjFuncIDShift
	t.a.emit(0x3D)                             // cmp eax, the callee's id + 1
	t.a.u32(s.Callee)
	slow = append(slow, t.a.jLongCond(0x85))
	// The callee's table entry: code, flags and realm.
	calleeEntry := (s.Callee - 1) << mem.FnTabEntryShift
	t.a.emit(0x44, 0x8B, 0x9E) // mov r11d, [rsi+the native function table]
	t.a.u32(mem.HdrFnTable)
	t.a.emit(0x49, 0x01, 0xF3) // add r11, rsi
	t.a.emit(0x49, 0x83, 0xBB) // cmp qword [r11+the callee's code], 0
	t.a.u32(calleeEntry + mem.FnTabAddrOff)
	t.a.emit(0)
	slow = append(slow, t.a.jLongCond(0x84))
	t.a.emit(0x41, 0xF7, 0x83) // test dword [r11+the callee's flags], no direct|python|argc|rest
	t.a.u32(calleeEntry + mem.FnTabFlagsOff)
	t.a.u32(mem.FnTabFlagNoDirect | mem.FnTabFlagPy | mem.FnTabFlagArgc | mem.FnTabFlagRest)
	slow = append(slow, t.a.jLongCond(0x85))
	t.a.emit(0x41, 0x0F, 0xB6, 0x8B) // movzx ecx, byte [r11+the callee's realm]
	t.a.u32(calleeEntry + mem.FnTabFlagsOff + mem.FnTabRealmShift/8)
	t.a.emit(0x3A, 0x8E) // cmp cl, [rsi+realm]
	t.a.u32(mem.HdrRealmID)
	slow = append(slow, t.a.jLongCond(0x85))
	// This, in R8 and R9.
	t.a.emit(0x4C, 0x8B, 0x87) // mov r8, [rdi+this kind]
	t.a.u32(slot(base))
	t.a.emit(0x4C, 0x8B, 0x8F) // mov r9, [rdi+this payload]
	t.a.u32(slot(base) + payloadOff)
	if !e.Strict {
		var raw []int
		for _, k := range []byte{value.KindObject, value.KindFunction} {
			t.a.emit(0x49, 0x83, 0xF8, k) // cmp r8, k
			raw = append(raw, t.a.jLongCond(0x84))
		}
		t.a.emit(0x49, 0x83, 0xF8, value.KindUndefined) // cmp r8, KindUndefined
		global := t.a.jLongCond(0x84)
		t.a.emit(0x49, 0x83, 0xF8, value.KindNull) // cmp r8, KindNull
		slow = append(slow, t.a.jLongCond(0x85))
		t.a.patchRel32At(global, t.a.label())
		t.a.emit(0x41, 0xB8) // mov r8d, KindObject
		t.a.u32(value.KindObject)
		t.a.emit(0x4C, 0x8B, 0x8E) // mov r9, [rsi+the global object]
		t.a.u32(mem.HdrGlobalThisPayload)
		t.patchAll(raw)
	}
	// The frame past the top one, as mem.PushFrame writes it: RCX the old top, R10 the callee's window.
	t.a.emit(0x48, 0x8B, 0x8E) // mov rcx, [rsi+stack top]
	t.a.u32(mem.HdrStackSP)
	t.a.emit(0x48, 0x8D, 0x81) // lea rax, [rcx+frame]
	t.a.u32(e.Frame)
	t.a.emit(0x48, 0x3B, 0x86) // cmp rax, [rsi+stack limit]
	t.a.u32(mem.HdrStackLimit)
	slow = append(slow, t.a.jLongCond(0x87))
	t.a.emit(0x48, 0x89, 0x86) // mov [rsi+stack top], rax
	t.a.u32(mem.HdrStackSP)
	t.a.emit(0x89, 0x0C, sibRCX)       // mov [rsi+rcx], ecx
	t.a.emit(0xC7, 0x44, sibRCX, 0x04) // mov dword [rsi+rcx+4], the frame's slots
	t.a.u32((e.Frame - mem.FrameHeaderSize) / 16)
	t.a.emit(0x4C, 0x8D, 0x94, sibRCX) // lea r10, [rsi+rcx+frameHeaderSize]
	t.a.u32(mem.FrameHeaderSize)
	n := min(uint32(argc), e.Params)
	for i := range n {
		for _, w := range []uint32{0, payloadOff} {
			t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+argument]
			t.a.u32(slot(base+2+uint16(i)) + w)
			t.a.emit(0x49, 0x89, 0x82) // mov [r10+parameter], rax
			t.a.u32(16*i + w)
		}
	}
	for i := n; i < e.Params; i++ {
		t.a.emit(0x49, 0xC7, 0x82) // mov qword [r10+parameter kind], KindUndefined
		t.a.u32(16 * i)
		t.a.u32(value.KindUndefined)
		t.a.emit(0x49, 0xC7, 0x82) // mov qword [r10+parameter payload], 0
		t.a.u32(16*i + payloadOff)
		t.a.u32(0)
	}
	if e.Zero > 16*e.Params {
		t.a.emit(0x0F, 0x57, 0xC0) // xorps xmm0, xmm0
		t.a.emit(0x49, 0x8D, 0x82) // lea rax, [r10+past the parameters]
		t.a.u32(16 * e.Params)
		t.a.emit(0x41, 0xBB) // mov r11d, the slots to zero
		t.a.u32((e.Zero - 16*e.Params) / 16)
		loop := t.a.label()
		t.a.emit(0x0F, 0x11, 0x00)       // movups [rax], xmm0
		t.a.emit(0x48, 0x83, 0xC0, 0x10) // add rax, 16
		t.a.emit(0x41, 0xFF, 0xCB)       // dec r11d
		t.a.emit(0x75, byte(int8(loop-(t.a.label()+2))))
	}
	// This and the function after the record.
	t.a.emit(0x4D, 0x89, 0x82) // mov [r10+meta+16], r8
	t.a.u32(e.Meta + 16)
	t.a.emit(0x4D, 0x89, 0x8A) // mov [r10+meta+24], r9
	t.a.u32(e.Meta + 24)
	for _, w := range []uint32{0, payloadOff} {
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+function]
		t.a.u32(fnSlot + w)
		t.a.emit(0x49, 0x89, 0x82) // mov [r10+meta+32], rax
		t.a.u32(e.Meta + 32 + w)
	}
	// The record: the caller's frame and function, the resume's offset in the caller's code and dst.
	t.a.emit(0x48, 0x89, 0xF8)                      // mov rax, rdi
	t.a.emit(0x48, 0x29, 0xF0)                      // sub rax, rsi
	t.a.emit(0x48, 0x83, 0xE8, mem.FrameHeaderSize) // sub rax, frameHeaderSize
	t.a.emit(0x49, 0xBB)                            // mov r11, the caller's function << 32
	t.a.u64(uint64(s.Self) << 32)
	t.a.emit(0x4C, 0x09, 0xD8) // or rax, r11
	t.a.emit(0x49, 0x89, 0x82) // mov [r10+meta], rax
	t.a.u32(e.Meta)
	t.a.emit(0x44, 0x8B, 0x9E) // mov r11d, [rsi+the native function table]
	t.a.u32(mem.HdrFnTable)
	t.a.emit(0x49, 0x01, 0xF3) // add r11, rsi
	t.a.emit(0x4C, 0x8D, 0x05) // lea r8, [rip+the resume]
	resume := t.a.label()
	t.a.u32(0)
	t.a.emit(0x4D, 0x8B, 0x8B) // mov r9, [r11+the caller's entry]
	t.a.u32(s.Self<<mem.FnTabEntryShift + mem.FnTabAddrOff)
	t.a.emit(0x4D, 0x29, 0xC8) // sub r8, r9
	t.a.emit(0x49, 0xB9)       // mov r9, dst << 32
	t.a.u64(uint64(dst) << 32)
	t.a.emit(0x4D, 0x09, 0xC8) // or r8, r9
	t.a.emit(0x4D, 0x89, 0x82) // mov [r10+meta+8], r8
	t.a.u32(e.Meta + 8)
	// Enter: HdrCurrent the callee's frame and function, the window and the constant pool its own.
	t.a.emit(0x48, 0xB8) // mov rax, the callee << 32
	t.a.u64(uint64(s.Callee-1) << 32)
	t.a.emit(0x48, 0x09, 0xC8) // or rax, rcx
	t.a.emit(0x48, 0x89, 0x86) // mov [rsi+current], rax
	t.a.u32(mem.HdrCurrent)
	t.a.emit(0x4D, 0x8D, 0x9B) // lea r11, [r11+the callee's entry]
	t.a.u32((s.Callee - 1) << mem.FnTabEntryShift)
	t.a.emit(0x41, 0x8B, 0x93) // mov edx, [r11+consts]
	t.a.u32(mem.FnTabConstsOff)
	t.a.emit(0x48, 0x01, 0xF2) // add rdx, rsi
	t.a.emit(0x4C, 0x89, 0xD7) // mov rdi, r10
	t.a.emit(0x41, 0xFF, 0x23) // jmp [r11]
	t.a.patchRel32At(resume, t.a.label())
	t.outSlotTo(dst)
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(slow)
}
