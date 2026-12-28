//go:build amd64

package amd64

import (
	"slices"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// pyMove is a Python function's OpMov (pool false: from slot b) or OpLoadConst (pool true: from
// constant pool slot b): slot a takes the value counted one reference more and lets go of the old one,
// as the interpreter's set does; a source that dies after the move lets go of its reference after it,
// so the value's count ends where it was. A dead value (which the interpreter revives) hands off, an
// old value whose count would reach zero is left to Go at an owed exit, and a dying a is only cleared
// (pyClear). A def's constant, whose function each run makes, has no template (LinkPy).
func (t *tmpl) pyMove(a, b uint16, pool bool) bool {
	if slices.Contains(t.deaths, a) {
		return t.pyClear(a)
	}
	moved := !pool && slices.Contains(t.deaths, b)
	if !pool && a == b {
		return false
	}
	var slow []int
	if pool {
		t.pyDeathsCheck(&slow)
		t.pyLoadPool(12, slot(b))
		t.pyLoadPool(13, slot(b)+payloadOff)
	} else {
		t.pyDeathsCheck(&slow, b)
		t.pyLoadReg(12, slot(b))
		t.pyLoadReg(13, slot(b)+payloadOff)
	}
	t.pyLoadReg(11, slot(a))
	t.pyLoadReg(8, slot(a)+payloadOff)
	t.pyIncRef(12, 13, 9, &slow)
	t.pyStoreReg(12, slot(a))
	t.pyStoreReg(13, slot(a)+payloadOff)
	// An old value this write would leave at zero goes to Go, which lets go of it and then of the
	// deaths, as the interpreter's slot write and loop do.
	var last []int
	t.pyAliveDecRef(11, 8, 9, 2, &last)
	// The moved source is unbound with its reference let go of: pyRelease may still leave the deaths
	// to Go at an owed exit, which would let go of it again.
	if moved {
		t.pyDecRef(12, 13, 9)
		t.storeImm(slot(b), 0)
		t.storeImm(slot(b)+payloadOff, 0)
	}
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(last)
	t.a.emit(0x4C, 0x89, 0xDB) // mov rbx, r11
	t.pyStoreArena(3, mem.HdrPyOwed)
	t.pyStoreArena(8, mem.HdrPyOwed+payloadOff)
	var then func()
	if moved {
		then = func() {
			t.pyLoadReg(12, slot(b))
			t.pyLoadReg(13, slot(b)+payloadOff)
			t.pyDecRef(12, 13, 9)
			t.storeImm(slot(b), 0)
			t.storeImm(slot(b)+payloadOff, 0)
		}
	}
	t.pyDropOwed(then)
	t.owed()
	t.patchAll(slow)
	t.handoff()
	return true
}

// pyClear is a move into slot a that dies at its instruction, as a deleted name's: the value would be
// counted one more and one fewer again, so the slot is only emptied, letting go of its old value as
// the write does and then of the other deaths.
func (t *tmpl) pyClear(a uint16) bool {
	deaths := t.deaths
	t.pyRest = t.pyRest[:0]
	for _, r := range deaths {
		if r != a {
			t.pyRest = append(t.pyRest, r)
		}
	}
	t.deaths = t.pyRest
	defer func() { t.deaths = deaths }()
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pyLoadReg(11, slot(a))
	t.pyLoadReg(8, slot(a)+payloadOff)
	t.storeImm(slot(a), 0)
	t.storeImm(slot(a)+payloadOff, 0)
	var last []int
	t.pyAliveDecRef(11, 8, 9, 2, &last)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(last)
	t.a.emit(0x4C, 0x89, 0xDB) // mov rbx, r11
	t.pyStoreArena(3, mem.HdrPyOwed)
	t.pyStoreArena(8, mem.HdrPyOwed+payloadOff)
	t.pyDropOwed(nil)
	t.owed()
	if len(slow) != 0 {
		t.patchAll(slow)
		t.handoff()
	}
	return true
}

// pyStoreArena stores register r at arena offset d.
func (t *tmpl) pyStoreArena(r byte, d uint32) {
	t.a.emit(0x48|r>>3<<2, 0x89, 0x86|r&7<<3) // mov [rsi+d], r
	t.a.u32(d)
}

// pyLoadPool loads the word at [rdx+d], in the constant pool, into register r.
func (t *tmpl) pyLoadPool(r byte, d uint32) {
	t.a.emit(0x48|r>>3<<2, 0x8B, 0x82|r&7<<3) // mov r, [rdx+d]
	t.a.u32(d)
}

// PyProgGlobalTemplate is OpPyGetGlobal into slot x of a program global, the name's slot of the
// program's globals at arena offset at: its value, counted one reference more, goes over slot x's old
// value as the slot write does. For a name the program has not bound, the PyICBuiltin entry at arena
// offset site (0 for none) of builtins bi answers as py/runtime globalFast does; any other hands off.
func (b *TemplateBuf) PyProgGlobalTemplate(x uint16, deaths []uint16, at, site, bi uint32) (Template, bool) {
	if slices.Contains(deaths, x) {
		return Template{}, false
	}
	t := b.reset()
	t.deaths = deaths
	t.owe = true
	var slow []int
	t.pyDeathsCheck(&slow)
	t.pcMem(true, []byte{0x8B}, pcR12, pcRSI, at)            // mov r12, the global's kind
	t.pcMem(true, []byte{0x8B}, pcR13, pcRSI, at+payloadOff) // mov r13, its payload
	t.a.emit(0x4D, 0x85, 0xE4)                               // test r12, r12: unbound
	if site == 0 || bi == 0 {
		slow = append(slow, t.a.jLongCond(0x84))
		t.a.emit(0x49, 0x83, 0xFC, value.KindMissing) // cmp r12, KindMissing: a hole, the program's unbound
		slow = append(slow, t.a.jLongCond(0x84))
	} else {
		unbound := t.a.jLongCond(0x84)
		t.a.emit(0x49, 0x83, 0xFC, value.KindMissing) // cmp r12, KindMissing: a hole, the program's unbound
		bound := t.a.jLongCond(0x85)
		t.a.patchRel32At(unbound, t.a.label())
		t.a.emit(0x49, 0xBA) // mov r10, the entry
		t.a.u64(uint64(site))
		t.pyArenaMem(false, []byte{0x81}, 7, pyaRSI, pyaR10, value.PyICOwnerOff) // cmp dword [entry owner], the program's 0
		t.a.u32(0)
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR10, value.PyICKindOff)
		t.a.emit(0x25) // and eax, the kind
		t.a.u32(value.PyICKindMask)
		t.a.emit(0x3D) // cmp eax, a builtin
		t.a.u32(value.PyICBuiltin)
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyArenaMem(false, []byte{0x81}, 7, pyaRSI, pyaR10, value.PyICAuxOff) // cmp dword [entry aux], bi
		t.a.u32(bi)
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, value.PyICTableOff)
		t.a.emit(0xB9) // mov ecx, bi
		t.a.u32(bi)
		t.pyArenaMem(false, []byte{0x3B}, pyaR11, pyaRSI, pyaRCX, mem.CellHeaderSize+value.ObjInternalOff)
		slow = append(slow, t.a.jLongCond(0x85))
		t.pyTableValue(&slow)
		t.a.patchRel32At(bound, t.a.label())
	}
	t.pyLoadReg(pcR11, slot(x))
	t.pyLoadReg(pcR8, slot(x)+payloadOff)
	t.pyDecRefCheck(pcR11, pcR8, pcR9, &slow)
	t.pyIncRef(pcR12, pcR13, pcR9, &slow)
	t.pyStoreReg(pcR12, slot(x))
	t.pyStoreReg(pcR13, slot(x)+payloadOff)
	t.pyDecRef(pcR11, pcR8, pcR9)
	t.pyRelease()
	t.a.emit(0xE9) // jmp rel32: the next instruction
	t.edge(EdgeToNext)
	t.patchAll(slow)
	t.handoff()
	t.deaths = nil
	t.t.Code = t.a.buf
	return t.t, true
}
