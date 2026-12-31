//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A Site is where a recording template (docs/74 §2.2) keeps what its instruction saw. IC, for a
// GETPROP or SETPROP, is the base of the site's own inline cache entry, which its kernel takes (the
// entry's fields past a cell header from there).
// Callee, for a CALL, is the ref of the site's u32 callee word (CalleeMegamorphic past one callee).
// Kinds, for an instruction of two operands B and C, is the ref of two u32 kind masks (KindNotInt32).
// Recv, for a GETPROP, is the ref of a u32 word of what its receivers were (RecvPlain, RecvOther);
// for a GETINDEX or SETINDEX, RecvDense and RecvOther.
type Site struct{ IC, Callee, Kinds, Recv uint32 }

// The bits of a GETPROP site's receiver word (Site.Recv): it read a plain object (an object cell with
// no internal cell), or something else.
const (
	RecvPlain = 1 << iota
	RecvOther
	RecvDense
)

// RecordEvery is how often a call or kind site records: one run in RecordEvery, the first included,
// counted down in the u32 past what it records (Site.Callee+4, Site.Kinds+8). What a site records only
// grows, and a warm function's site runs thousands of times before its compile.
const RecordEvery = 8

// KindNotInt32 is the bit of a kind mask (Site.Kinds) for a Number operand that is not an int32: bit
// k is an operand of value.Kind k.
const KindNotInt32 = 1 << 31

// CalleeMegamorphic is a callee word whose site called more than one function, or one with no flat id.
const CalleeMegamorphic = 0xFFFFFFFF

// CalleeBound marks a callee word of bound functions of one function: their bound argument count, at
// most CalleeMaxArgs (with every flat id, under CalleeMegamorphic), is CalleeArgsShift up.
const (
	CalleeBound     = 1 << 31
	CalleeArgsShift = 24
	CalleeMaxArgs   = 126
)

// CalleeEvery is RecordEvery for a call site, coprime to it: a site alternating callees records
// each.
const CalleeEvery = 7

// SiteTemplate is Template for instruction op recording at site s.
func (b *TemplateBuf) SiteTemplate(op bytecode.Op, x, y, z, w, numRegs uint16, u jitcore.Unit, s Site) (Template, bool) {
	t := b.reset()
	t.site = s
	defer func() { t.site = Site{} }()
	if s.Kinds != 0 {
		t.recordKinds(y, z, s.Kinds)
	}
	if s.Recv != 0 {
		switch op {
		case bytecode.OpGetIndex:
			t.recordElem(y, s.Recv)
		case bytecode.OpSetIndex:
			t.recordElem(x, s.Recv)
		default:
			t.recordRecv(y, s.Recv)
		}
	}
	return t.emit(op, x, y, z, w, numRegs, u)
}

// siteIC is the base of a property instruction's own inline cache entry: the recording site's, else
// its site table's (TemplateBuf.SetIC); 0 for none.
func (t *tmpl) siteIC() uint32 {
	if t.site.IC != 0 {
		return t.site.IC
	}
	return t.ic
}

// icRefR8 loads R8D with the base of the inline cache entry of a property instruction of name const
// name: its own (siteIC), else the name's in the module's per-name cell in constant nameIC.
func (t *tmpl) icRefR8(nameIC uint32, name uint16) {
	if e := t.siteIC(); e != 0 {
		t.a.emit(0x41, 0xB8) // mov r8d, the site's entry
		t.a.u32(e)
		return
	}
	t.a.emit(0x44, 0x8B, 0x82) // mov r8d, [rdx+d]: the per-name cell's ref
	t.a.u32(nameIC*slotSize + payloadOff)
	if off := uint32(name) * value.ICEntrySize; off != 0 {
		t.a.emit(0x41, 0x81, 0xC0) // add r8d, the name's entry's offset
		t.a.u32(off)
	}
}

// recordCallee notes in the u32 callee words at ref fb and fb+8 the functions the call at base
// calls, each the flat function id plus one, or, for a bound function, that of its target with
// CalleeBound and its bound argument count: the first in fb, a second in fb+8, CalleeMegamorphic in
// fb once it calls a third or a function with no flat id; once in CalleeEvery runs, counted down at
// fb+4.
func (t *tmpl) recordCallee(base uint16, fb uint32) {
	t.a.emit(0x83, 0xAE) // sub dword [rsi+fb+4], 1
	t.a.u32(fb + 4)
	t.a.emit(1)
	rec := t.a.jLongCond(0x88) // js: record, in the cold part
	back := t.a.label()
	t.outOfLine([]int{rec}, func() { t.recordCalleeCold(base, fb, back) })
}

func (t *tmpl) recordCalleeCold(base uint16, fb uint32, back int) {
	t.a.emit(0xC7, 0x86) // mov dword [rsi+fb+4], CalleeEvery-1
	t.a.u32(fb + 4)
	t.a.u32(CalleeEvery - 1)
	t.a.emit(0x31, 0xC9)       // xor ecx, ecx
	t.a.emit(0x48, 0x83, 0xBF) // cmp qword [rdi+callee kind], KindFunction
	t.a.u32(slot(base + 1))
	t.a.emit(value.KindFunction)
	have := []int{t.a.jLongCond(0x85)}
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+callee payload]
	t.a.u32(slot(base+1) + payloadOff)
	t.a.emit(0x8B, 0x8C, 0x06) // mov ecx, [rsi+rax+flags]
	t.a.u32(mem.CellHeaderSize + value.ObjFlagsOff)
	t.a.emit(0xC1, 0xE9, value.ObjFuncIDShift) // shr ecx, FuncIDShift
	have = append(have, t.a.jLongCond(0x85))
	t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+internal]
	t.a.u32(mem.CellHeaderSize + value.ObjInternalOff)
	t.a.emit(0x85, 0xC0) // test eax, eax
	have = append(have, t.a.jLongCond(0x84))
	t.a.emit(0x80, 0x3C, 0x06, value.TagBound) // cmp byte [rsi+rax], TagBound
	have = append(have, t.a.jLongCond(0x85))
	t.a.emit(0x44, 0x8B, 0x8C, 0x06) // mov r9d, [rsi+rax+args]
	t.a.u32(mem.CellHeaderSize + value.BoundArgsOff)
	t.a.emit(0x46, 0x8B, 0x8C, 0x0E) // mov r9d, [rsi+r9+length]
	t.a.u32(mem.CellHeaderSize + value.ElemLengthOff)
	t.a.emit(0x41, 0x83, 0xF9, CalleeMaxArgs) // cmp r9d, CalleeMaxArgs
	have = append(have, t.a.jLongCond(0x87))
	t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+target]
	t.a.u32(mem.CellHeaderSize + value.BoundTargetOff)
	t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+flags]
	t.a.u32(mem.CellHeaderSize + value.ObjFlagsOff)
	t.a.emit(0xC1, 0xE8, value.ObjFuncIDShift) // shr eax, FuncIDShift: 20 bits, under CalleeArgsShift
	have = append(have, t.a.jLongCond(0x84))
	t.a.emit(0x41, 0xC1, 0xE1, CalleeArgsShift) // shl r9d, CalleeArgsShift
	t.a.emit(0x44, 0x09, 0xC8)                  // or eax, r9d
	t.a.emit(0x0D)                              // or eax, CalleeBound
	t.a.u32(CalleeBound)
	t.a.emit(0x89, 0xC1) // mov ecx, eax
	for _, s := range have {
		t.a.patchRel32At(s, len(t.a.buf))
	}
	t.a.emit(0x85, 0xC9) // test ecx, ecx
	mega := []int{t.a.jLongCond(0x84)}
	t.a.emit(0x8B, 0x86) // mov eax, [rsi+fb]
	t.a.u32(fb)
	t.a.emit(0x39, 0xC8) // cmp eax, ecx
	done := []int{t.a.jLongCond(0x84)}
	t.a.emit(0x85, 0xC0) // test eax, eax
	first := t.a.jLongCond(0x84)
	t.a.emit(0x83, 0xF8, 0xFF) // cmp eax, CalleeMegamorphic
	done = append(done, t.a.jLongCond(0x84))
	t.a.emit(0x8B, 0x86) // mov eax, [rsi+fb+8]
	t.a.u32(fb + 8)
	t.a.emit(0x39, 0xC8) // cmp eax, ecx
	done = append(done, t.a.jLongCond(0x84))
	t.a.emit(0x85, 0xC0) // test eax, eax
	mega = append(mega, t.a.jLongCond(0x85))
	t.a.emit(0x89, 0x8E) // mov [rsi+fb+8], ecx
	t.a.u32(fb + 8)
	t.jmpTo(back)
	for _, s := range mega {
		t.a.patchRel32At(s, len(t.a.buf))
	}
	t.a.emit(0xB9) // mov ecx, CalleeMegamorphic
	t.a.u32(CalleeMegamorphic)
	t.a.patchRel32At(first, len(t.a.buf))
	t.a.emit(0x89, 0x8E) // .store: mov [rsi+fb], ecx
	t.a.u32(fb)
	for _, s := range done {
		t.a.patchRel32At(s, len(t.a.buf))
	}
	t.jmpTo(back)
}

// recordKinds ors the kinds of slots b and c into the u32 masks at ref fb and fb+4 (Site.Kinds), once
// in RecordEvery runs, counted down at fb+8.
func (t *tmpl) recordKinds(b, c uint16, fb uint32) {
	t.a.emit(0x83, 0xAE) // sub dword [rsi+fb+8], 1
	t.a.u32(fb + 8)
	t.a.emit(1)
	rec := t.a.jLongCond(0x88) // js: record, in the cold part
	back := t.a.label()
	t.outOfLine([]int{rec}, func() { t.recordKindsCold(b, c, fb, back) })
}

func (t *tmpl) recordKindsCold(b, c uint16, fb uint32, back int) {
	t.a.emit(0xC7, 0x86) // mov dword [rsi+fb+8], RecordEvery-1
	t.a.u32(fb + 8)
	t.a.u32(RecordEvery - 1)
	for i, r := range [2]uint16{b, c} {
		t.a.emit(0x48, 0x8B, 0x87) // mov rax, [rdi+r kind]
		t.a.u32(slot(r))
		t.a.emit(0x89, 0xC1)             // mov ecx, eax
		t.a.emit(0x41, 0xB9, 1, 0, 0, 0) // mov r9d, 1
		t.a.emit(0x41, 0xD3, 0xE1)       // shl r9d, cl
		t.a.emit(0x85, 0xC0)             // test eax, eax
		number := t.a.jLongCond(0x85)    // jnz .mask: not a Number (KindNumber is 0)
		t.a.emit(0xF2, 0x0F, 0x10, 0x87) // movsd xmm0, [rdi+r payload]
		t.a.u32(slot(r) + payloadOff)
		t.a.emit(0xF2, 0x44, 0x0F, 0x2C, 0xD0) // cvttsd2si r10d, xmm0
		t.a.emit(0xF2, 0x41, 0x0F, 0x2A, 0xCA) // cvtsi2sd xmm1, r10d
		t.a.emit(0x66, 0x0F, 0x2E, 0xC1)       // ucomisd xmm0, xmm1
		nan := t.a.jLongCond(0x8A)             // jp .not (NaN)
		integral := t.a.jLongCond(0x84)        // je .mask
		t.a.patchRel32At(nan, len(t.a.buf))
		t.a.emit(0x41, 0x81, 0xC9) // .not: or r9d, KindNotInt32
		t.a.u32(KindNotInt32)
		t.a.patchRel32At(number, len(t.a.buf))
		t.a.patchRel32At(integral, len(t.a.buf))
		t.a.emit(0x44, 0x09, 0x8E) // .mask: or [rsi+fb+4i], r9d
		t.a.u32(fb + uint32(4*i))
	}
	t.jmpTo(back)
}

// recordRecv ors into the u32 word at ref fb what the receiver in slot b is (Site.Recv).
func (t *tmpl) recordRecv(b uint16, fb uint32) {
	t.a.emit(0x41, 0xB9, RecvOther, 0, 0, 0) // mov r9d, RecvOther
	t.a.emit(0x48, 0x83, 0xBF)               // cmp qword [rdi+b kind], KindObject
	t.a.u32(slot(b))
	t.a.emit(value.KindObject)
	other := t.a.jLongCond(0x85)
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+b payload]
	t.a.u32(slot(b) + payloadOff)
	t.a.emit(0x83, 0xBC, 0x06) // cmp dword [rsi+rax+internal], 0
	t.a.u32(mem.CellHeaderSize + value.ObjInternalOff)
	t.a.emit(0)
	exotic := t.a.jLongCond(0x85)
	t.a.emit(0x41, 0xB9, RecvPlain, 0, 0, 0) // mov r9d, RecvPlain
	t.a.patchRel32At(other, len(t.a.buf))
	t.a.patchRel32At(exotic, len(t.a.buf))
	t.a.emit(0x44, 0x09, 0x8E) // or [rsi+fb], r9d
	t.a.u32(fb)
}

// recordElem ors into the u32 word at ref fb whether the receiver in slot b of an element access is
// a dense array (RecvDense) or not.
func (t *tmpl) recordElem(b uint16, fb uint32) {
	t.a.emit(0x41, 0xB9, RecvOther, 0, 0, 0) // mov r9d, RecvOther
	t.a.emit(0x48, 0x83, 0xBF)               // cmp qword [rdi+b kind], KindObject
	t.a.u32(slot(b))
	t.a.emit(value.KindObject)
	other := t.a.jLongCond(0x85)
	t.a.emit(0x8B, 0x87) // mov eax, [rdi+b payload]
	t.a.u32(slot(b) + payloadOff)
	t.a.emit(0x8B, 0x84, 0x06) // mov eax, [rsi+rax+internal]
	t.a.u32(mem.CellHeaderSize + value.ObjInternalOff)
	t.a.emit(0x85, 0xC0) // test eax, eax
	plain := t.a.jLongCond(0x84)
	t.a.emit(0x80, 0x3C, 0x06, value.TagElements) // cmp byte [rsi+rax], TagElements
	exotic := t.a.jLongCond(0x85)
	t.a.emit(0x41, 0xB9, RecvDense, 0, 0, 0) // mov r9d, RecvDense
	for _, j := range []int{other, plain, exotic} {
		t.a.patchRel32At(j, len(t.a.buf))
	}
	t.a.emit(0x44, 0x09, 0x8E) // or [rsi+fb], r9d
	t.a.u32(fb)
}
