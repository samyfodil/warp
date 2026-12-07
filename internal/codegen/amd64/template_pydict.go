//go:build amd64

package amd64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// pyDictValueAdj is what a dict table entry's value lies past pyElemKind, so the element templates'
// loads and stores reach it.
const pyDictValueAdj = mem.CellHeaderSize + 16 - pyElemKind

// pyDictClassFree joins slow unless the dict of ref R8 is a cell too small to hold an entry, which no
// class's cell is (py/runtime isClassCell): a store to a class's dict moves its version on.
func (t *tmpl) pyDictClassFree(slow *[]int) {
	t.pyArenaMem(false, []byte{0x81}, 7, pyaRSI, pyaR8, cellSizeOff) // cmp dword [cell size], one entry's end
	t.a.u32(mem.CellHeaderSize + value.ObjEntriesOff + value.PropEntrySize)
	*slow = append(*slow, t.a.jLongCond(0x83)) // jae
}

// pyKeyText compares the text of the str key of entry R13 with the key's of ref R9, as unicode_eq
// does once the cells differ: the same length and bytes fall through, anything else takes the jumps
// it returns. The null ref joins slow. RAX and R9 keep their values, parked in the arena's scratch
// words while the bytes are compared; it uses RCX and R8.
func (t *tmpl) pyKeyText(slow *[]int) (unequal []int) {
	t.pyArenaMem(true, []byte{0x8B}, pyaR8, pyaRSI, pyaR13, mem.CellHeaderSize+payloadOff)
	t.a.emit(0x45, 0x85, 0xC0) // test r8d, r8d
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR8, mem.CellHeaderSize) // mov ecx, the length
	t.pyArenaMem(false, []byte{0x3B}, pyaRCX, pyaRSI, pyaR9, mem.CellHeaderSize)
	unequal = append(unequal, t.a.jLongCond(0x85))
	t.a.emit(0x48, 0x89, 0x86) // mov [rsi+HdrScratch2], rax
	t.a.u32(mem.HdrScratch2)
	t.a.emit(0x4C, 0x89, 0x8E) // mov [rsi+HdrScratch3], r9
	t.a.u32(mem.HdrScratch3)
	t.pyArenaMem(true, []byte{0x8D}, pyaR8, pyaRSI, pyaR8, mem.CellHeaderSize+mem.StringHeaderSize)
	t.pyArenaMem(true, []byte{0x8D}, pyaR9, pyaRSI, pyaR9, mem.CellHeaderSize+mem.StringHeaderSize)
	var ne, eq []int
	words := t.a.label()
	t.a.emit(0x48, 0x83, 0xF9, 8) // cmp rcx, 8
	tail := t.a.jLongCond(0x82)
	t.a.emit(0x49, 0x8B, 0x00) // mov rax, [r8]
	t.a.emit(0x49, 0x3B, 0x01) // cmp rax, [r9]
	ne = append(ne, t.a.jLongCond(0x85))
	t.a.emit(0x49, 0x83, 0xC0, 8) // add r8, 8
	t.a.emit(0x49, 0x83, 0xC1, 8) // add r9, 8
	t.a.emit(0x48, 0x83, 0xE9, 8) // sub rcx, 8
	t.a.patchRel32At(t.pyJmp(), words)
	t.a.patchRel32At(tail, t.a.label())
	bytes := t.a.label()
	t.a.emit(0x48, 0x85, 0xC9) // test rcx, rcx
	eq = append(eq, t.a.jLongCond(0x84))
	t.a.emit(0x41, 0x0F, 0xB6, 0x00) // movzx eax, byte [r8]
	t.a.emit(0x41, 0x3A, 0x01)       // cmp al, [r9]
	ne = append(ne, t.a.jLongCond(0x85))
	t.a.emit(0x49, 0xFF, 0xC0) // inc r8
	t.a.emit(0x49, 0xFF, 0xC1) // inc r9
	t.a.emit(0x48, 0xFF, 0xC9) // dec rcx
	t.a.patchRel32At(t.pyJmp(), bytes)
	restore := func() {
		t.a.emit(0x48, 0x8B, 0x86) // mov rax, [rsi+HdrScratch2]
		t.a.u32(mem.HdrScratch2)
		t.a.emit(0x4C, 0x8B, 0x8E) // mov r9, [rsi+HdrScratch3]
		t.a.u32(mem.HdrScratch3)
	}
	t.patchAll(ne)
	restore()
	unequal = append(unequal, t.pyJmp())
	t.patchAll(eq)
	restore()
	return unequal
}

// pyDictSlot finds the entry of the str key of kind RCX and payload R9 in the dict of ref R8, as
// py/runtime dictFind does for a str key: a table (its internal cell, of hashed entries) is probed by
// the hash the str keeps in its StringSlot, and an entry of that hash whose key is a str of the same
// text (the same cell, or pyKeyText) is the one. R10 is then its value slot's arena offset less
// pyElemKind. A key of any other kind, a str with no kept hash, a dict with entry storage, an entry
// of that hash holding a key not a str (equality decides) and a missing key join slow, or missing
// when it is given; a str with no kept hash takes nohash when it is given, RCX, R8 and R9 as they
// came. A store of slot val (val -1: no store) that takes the table's barrier in Go (pyStoreBarrier)
// joins slow too. It uses RAX, RCX, RBX, R8, R11, R12 and R13.
func (t *tmpl) pyDictSlot(slow, missing, nohash *[]int, val int) {
	t.pyCmpImm(pyKindC, value.KindString)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.emit(0x45, 0x85, 0xC9) // test r9d, r9d
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.a.emit(0x66) // test word [rsi+r9+aux], StrSlot
	t.pyArenaMem(false, []byte{0xF7}, 0, pyaRSI, pyaR9, 2)
	t.a.emit(byte(value.StrSlot), byte(value.StrSlot>>8))
	*slow = append(*slow, t.a.jLongCond(0x84))
	// The slot word follows the str's bytes, its capacity rounded up to 8.
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaR9, mem.CellHeaderSize+4)
	t.a.emit(0x48, 0x83, 0xC0, 0x07) // add rax, 7
	t.a.emit(0x48, 0x83, 0xE0, 0xF8) // and rax, -8
	t.a.emit(0x4C, 0x01, 0xC8)       // add rax, r9
	t.pyArenaMem(true, []byte{0x8B}, pyaR12, pyaRSI, pyaRAX, mem.CellHeaderSize+8)
	t.a.emit(0x4D, 0x85, 0xE4) // test r12, r12: not yet hashed
	if nohash == nil {
		nohash = slow
	}
	*nohash = append(*nohash, t.a.jLongCond(0x84))
	t.a.emit(0x49, 0x83, 0xFC, 0xFF) // cmp r12, -1: a dict looks it up as -2
	*slow = append(*slow, t.a.jLongCond(0x84))

	t.pyArenaMem(false, []byte{0x8B}, pyaR10, pyaRSI, pyaR8, mem.CellHeaderSize+value.ObjInternalOff)
	t.a.emit(0x45, 0x85, 0xD2) // test r10d, r10d
	*slow = append(*slow, t.a.jLongCond(0x84))
	t.pyArenaMem(false, []byte{0x80}, 7, pyaRSI, pyaR10, 0) // cmp byte [rsi+r10], TagMapTable
	t.a.emit(value.TagMapTable)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(false, []byte{0x81}, 7, pyaRSI, pyaR10, mem.CellHeaderSize+value.HTStrideOff)
	t.a.u32(value.HTHashedMapStride)
	*slow = append(*slow, t.a.jLongCond(0x85))
	if val >= 0 {
		t.pyLoadReg(0, slot(uint16(val)))
		t.pyLoadReg(11, slot(uint16(val))+payloadOff)
		t.pyStoreBarrier(10, 0, 11, 1, slow)
	}
	t.pyArenaMem(false, []byte{0x8B}, pyaRCX, pyaRSI, pyaR10, mem.CellHeaderSize+value.HTBucketCntOff)
	t.a.emit(0x8D, 0x41, 0xFF) // lea eax, [rcx-1]
	t.a.emit(0x44, 0x21, 0xE0) // and eax, r12d: the bucket
	// RBX: the data entries' arena offset, past the buckets rounded up to 8 (heap.HtDataBase).
	t.a.emit(0x48, 0x8D, 0x1C, 0x8D) // lea rbx, [rcx*4+header+7]
	t.a.u32(value.HTHeaderSize + 7)
	t.a.emit(0x48, 0x83, 0xE3, 0xF8) // and rbx, -8
	t.a.emit(0x4C, 0x01, 0xD3)       // add rbx, r10
	// R11: the chains', past the data entries.
	t.pyArenaMem(false, []byte{0x8B}, pyaR11, pyaRSI, pyaR10, mem.CellHeaderSize+value.HTDataCapOff)
	t.a.emit(0x4D, 0x6B, 0xDB, byte(value.HTHashedMapStride)) // imul r11, r11, stride
	t.a.emit(0x49, 0x01, 0xDB)                                // add r11, rbx
	t.a.emit(0x49, 0x8D, 0x04, 0x82)                          // lea rax, [r10+rax*4]
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaRAX, mem.CellHeaderSize+value.HTHeaderSize)
	loop := t.a.label()
	t.a.emit(0x83, 0xF8, 0xFF) // cmp eax, HTEmpty
	if missing == nil {
		missing = slow
	}
	*missing = append(*missing, t.a.jLongCond(0x84))
	t.a.emit(0x4C, 0x6B, 0xE8, byte(value.HTHashedMapStride)) // imul r13, rax, stride
	t.a.emit(0x49, 0x01, 0xDD)                                // add r13, rbx: the entry
	t.pyArenaMem(true, []byte{0x3B}, pyaR12, pyaRSI, pyaR13, mem.CellHeaderSize+value.HTHashedMapStride-8)
	next := t.a.jLongCond(0x85)
	t.pyArenaMem(true, []byte{0x8B}, pyaRCX, pyaRSI, pyaR13, mem.CellHeaderSize)
	t.a.emit(0x48, 0x83, 0xF9, value.KindMissing) // cmp rcx, KindMissing: a free entry
	free := t.a.jLongCond(0x84)
	t.pyCmpImm(pyKindC, value.KindString)
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.pyArenaMem(true, []byte{0x3B}, pyaR9, pyaRSI, pyaR13, mem.CellHeaderSize+payloadOff)
	same := t.a.jLongCond(0x84)
	unequal := t.pyKeyText(slow)
	t.a.patchRel32At(same, t.a.label())
	t.a.emit(0x4D, 0x8D, 0x95) // lea r10, [r13+the value]
	t.a.u32(pyDictValueAdj)
	t.pyOlderKeys(slow)
	found := t.pyJmp()
	t.a.patchRel32At(next, t.a.label())
	t.a.patchRel32At(free, t.a.label())
	t.patchAll(unequal)
	t.a.emit(0x49, 0x8D, 0x04, 0x83) // lea rax, [r11+rax*4]
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaRAX, mem.CellHeaderSize)
	t.a.emit(0xE9) // jmp loop
	at := t.a.label()
	t.a.u32(0)
	t.a.patchRel32At(at, loop)
	t.a.patchRel32At(found, t.a.label())
}

// pyOlderKeys walks pyDictSlot's chain on past the entry it found (RAX its index): the older entries,
// which CPython tries first. One under the hash (R12) whose key is not a str joins slow (its __eq__
// decides); a str's compares bytes only. It uses RAX, RCX and R13.
func (t *tmpl) pyOlderKeys(slow *[]int) {
	rest := t.a.label()
	t.a.emit(0x49, 0x8D, 0x04, 0x83) // lea rax, [r11+rax*4]
	t.pyArenaMem(false, []byte{0x8B}, pyaRAX, pyaRSI, pyaRAX, mem.CellHeaderSize)
	t.a.emit(0x83, 0xF8, 0xFF) // cmp eax, HTEmpty
	done := t.a.jLongCond(0x84)
	t.a.emit(0x4C, 0x6B, 0xE8, byte(value.HTHashedMapStride)) // imul r13, rax, stride
	t.a.emit(0x49, 0x01, 0xDD)                                // add r13, rbx: the entry
	t.pyArenaMem(true, []byte{0x3B}, pyaR12, pyaRSI, pyaR13, mem.CellHeaderSize+value.HTHashedMapStride-8)
	t.a.patchRel32At(t.a.jLongCond(0x85), rest)
	t.pyArenaMem(true, []byte{0x8B}, pyaRCX, pyaRSI, pyaR13, mem.CellHeaderSize)
	t.a.emit(0x48, 0x83, 0xF9, value.KindMissing) // cmp rcx, KindMissing: a free entry
	t.a.patchRel32At(t.a.jLongCond(0x84), rest)
	t.a.emit(0x48, 0x83, 0xF9, value.KindString) // cmp rcx, KindString
	*slow = append(*slow, t.a.jLongCond(0x85))
	t.a.emit(0xE9) // jmp rest
	at := t.a.label()
	t.a.u32(0)
	t.a.patchRel32At(at, rest)
	t.a.patchRel32At(done, t.a.label())
}
