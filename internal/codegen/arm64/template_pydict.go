//go:build arm64

package arm64

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// pyDictValueAdj is what a dict table entry's value lies past pyElemKind, so the element templates'
// loads and stores reach it.
const pyDictValueAdj = mem.CellHeaderSize + 16 - pyElemKind

// pyElemOrDictSlot is pyElemSlot, or pyDictSlot when X9 holds a dict's kind, for a store of slot val
// or, with val -1, a get (which takes tuples too); a store to a dict also takes pyDictClassFree. A
// dict's key not a str, and a missing one, take missing when it is given; a str with no kept hash
// takes nohash when it is given (pyDictSlot).
func (t *tmpl) pyElemOrDictSlot(s *pySlow, val int, missing, nohash *[]int) {
	t.a.cmpXImm(9, uint32(model.KDict))
	dict := t.a.bCond(condEQ)
	t.pyElemSlot(s, val < 0, val)
	done := t.a.bUncond()
	t.a.patchBCond(dict, len(t.a.buf))
	if val >= 0 {
		t.pyDictClassFree(s)
	}
	if missing != nil {
		t.a.cmpXImm(10, value.KindString)
		*missing = append(*missing, t.a.bCond(condNE))
	}
	t.pyDictSlot(s, missing, nohash, val)
	t.a.patchBUncond(done, len(t.a.buf))
}

// pyOlderKeys walks pyDictSlot's chain on past the entry it found (W9 its index): the older entries,
// which CPython tries first. One under the hash (X13) whose key is not a str joins slow (its __eq__
// decides); a str's compares bytes only. It uses X9, X10 and X11.
func (t *tmpl) pyOlderKeys(s *pySlow) {
	rest := len(t.a.buf)
	t.a.emit32(0x8B000000 | 9<<16 | 2<<10 | 8<<5 | 11) // add x11, x8, x9, lsl #2
	t.a.ldrW(9, 11, mem.CellHeaderSize)
	t.a.emit32(0x3100001F | 1<<10 | 9<<5) // cmn w9, #1: HTEmpty
	done := t.a.bCond(condEQ)
	t.a.emit32(0x9B000000 | 7<<16 | 15<<10 | 9<<5 | 10) // madd x10, x9, x7, x15: the entry
	t.a.ldrX(11, 10, mem.CellHeaderSize+value.HTHashedMapStride-8)
	t.a.emit32(0xEB000000 | 13<<16 | 11<<5 | 31) // cmp x11, x13
	t.a.patchBCond(t.a.bCond(condNE), rest)
	t.a.ldrX(11, 10, mem.CellHeaderSize)
	t.a.cmpXImm(11, value.KindMissing) // a free entry
	t.a.patchBCond(t.a.bCond(condEQ), rest)
	t.a.cmpXImm(11, value.KindString)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.emit32(0x14000000 | uint32((rest-len(t.a.buf))/4)&0x3FFFFFF) // b rest
	t.a.patchBCond(done, len(t.a.buf))
}

// pyDictClassFree joins slow unless the dict of ref X11 is a cell too small to hold an entry, which no
// class's cell is (py/runtime isClassCell): a store to a class's dict moves its version on. It uses X8
// and X15.
func (t *tmpl) pyDictClassFree(s *pySlow) {
	t.a.addX(8, regArena, 11)
	t.a.ldrW(15, 8, cellSizeOff)
	t.a.emit32(0x7100001F | (mem.CellHeaderSize+value.ObjEntriesOff+value.PropEntrySize)<<10 | 15<<5) // cmp w15, one entry's end
	s.conds = append(s.conds, t.a.bCond(condHS))
}

// pyKeyText compares the text of the str key of ref X11 with the key's of ref X12, as unicode_eq
// does once the cells differ: the same length and bytes fall through, anything else takes the
// branches it returns. The null ref joins slow. It uses X11, X14, X16 and X17, and X7, which it leaves
// holding the hashed stride again.
func (t *tmpl) pyKeyText(s *pySlow) (unequal []int) {
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | 11) // cbz x11
	t.a.addX(14, regArena, 11)
	t.a.addX(16, regArena, 12)
	t.a.ldrW(11, 14, mem.CellHeaderSize)
	t.a.ldrW(17, 16, mem.CellHeaderSize)
	t.a.emit32(0xEB00001F | 17<<16 | 11<<5) // cmp x11, x17
	lengths := t.a.bCond(condNE)
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+mem.StringHeaderSize)<<10 | 14<<5 | 14) // add x14, x14, #bytes
	t.a.emit32(0x91000000 | (mem.CellHeaderSize+mem.StringHeaderSize)<<10 | 16<<5 | 16) // add x16, x16, #bytes
	var ne []int
	words := len(t.a.buf)
	t.a.cmpXImm(11, 8)
	tail := t.a.bCond(condLO)
	t.a.emit32(0xF8408400 | 14<<5 | 17)    // ldr x17, [x14], #8
	t.a.emit32(0xF8408400 | 16<<5 | 7)     // ldr x7, [x16], #8
	t.a.emit32(0xEB00001F | 7<<16 | 17<<5) // cmp x17, x7
	ne = append(ne, t.a.bCond(condNE))
	t.a.emit32(0xD1000000 | 8<<10 | 11<<5 | 11) // sub x11, x11, #8
	t.a.patchBUncond(t.a.bUncond(), words)
	t.a.patchBCond(tail, len(t.a.buf))
	bytes := len(t.a.buf)
	t.a.cmpXImm(11, 0)
	eq := t.a.bCond(condEQ)
	t.a.emit32(0x38401400 | 14<<5 | 17)    // ldrb w17, [x14], #1
	t.a.emit32(0x38401400 | 16<<5 | 7)     // ldrb w7, [x16], #1
	t.a.emit32(0xEB00001F | 7<<16 | 17<<5) // cmp x17, x7
	ne = append(ne, t.a.bCond(condNE))
	t.a.emit32(0xD1000000 | 1<<10 | 11<<5 | 11) // sub x11, x11, #1
	t.a.patchBUncond(t.a.bUncond(), bytes)
	t.patchAll(ne)
	t.a.movz(7, uint16(value.HTHashedMapStride), 0)
	t.a.patchBCond(lengths, len(t.a.buf))
	unequal = append(unequal, t.a.bUncond())
	t.a.patchBCond(eq, len(t.a.buf))
	t.a.movz(7, uint16(value.HTHashedMapStride), 0)
	return unequal
}

// pyDictSlot finds the entry of the str key of kind X10 and payload X12 in the dict of ref X11, as
// py/runtime dictFind does for a str key: a table (its internal cell, of hashed entries) is probed by
// the hash the str keeps in its StringSlot, and an entry of that hash whose key is a str of the same
// text (the same cell, or pyKeyText) is the one. X14 is then its value slot's address less
// pyElemKind. A key of any other kind, a str with no kept hash, a dict with entry storage, an entry of
// that hash holding a key not a str (equality decides) and a missing key join slow, or missing when
// it is given; a str with no kept hash takes nohash when it is given, X9 to X12 as they came. A store
// of slot val (val -1: no store) that takes the table's barrier in Go (pyStoreBarrier) joins slow too.
// It uses X7 to X17.
func (t *tmpl) pyDictSlot(s *pySlow, missing, nohash *[]int, val int) {
	t.a.cmpXImm(10, value.KindString)
	s.conds = append(s.conds, t.a.bCond(condNE))
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0xB4000000 | 12) // cbz x12
	t.a.addX(7, regArena, 12)
	t.a.emit32(0x79400000 | 1<<10 | 7<<5 | 8)   // ldrh w8, [x7, #aux]
	t.a.emit32(0x72000000 | 28<<16 | 8<<5 | 31) // tst w8, #StrSlot (1<<4)
	s.conds = append(s.conds, t.a.bCond(condEQ))
	// The slot word follows the str's bytes, its capacity rounded up to 8.
	t.a.ldrW(8, 7, mem.CellHeaderSize+4)
	t.a.emit32(0x91000000 | 7<<10 | 8<<5 | 8)           // add x8, x8, #7
	t.a.emit32(0x92400000 | 61<<16 | 60<<10 | 8<<5 | 8) // and x8, x8, #-8
	t.a.addX(8, 8, 7)
	t.a.ldrX(13, 8, mem.CellHeaderSize+8)
	if nohash != nil {
		*nohash = append(*nohash, len(t.a.buf))
	} else {
		s.cbs = append(s.cbs, len(t.a.buf))
	}
	t.a.emit32(0xB4000000 | 13)            // cbz x13: not yet hashed
	t.a.emit32(0xB100001F | 1<<10 | 13<<5) // cmn x13, #1: a dict looks it up as -2
	s.conds = append(s.conds, t.a.bCond(condEQ))

	t.a.addX(8, regArena, 11)
	t.a.ldrW(11, 8, mem.CellHeaderSize+value.ObjInternalOff)
	s.cbs = append(s.cbs, len(t.a.buf))
	t.a.emit32(0x34000000 | 11) // cbz w11
	t.a.addX(14, regArena, 11)
	t.a.emit32(0x39400000 | 14<<5 | 9)                            // ldrb w9, [x14]: the tag
	t.a.emit32(0x7100001F | uint32(value.TagMapTable)<<10 | 9<<5) // cmp w9, TagMapTable
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrW(9, 14, mem.CellHeaderSize+value.HTStrideOff)
	t.a.emit32(0x7100001F | value.HTHashedMapStride<<10 | 9<<5) // cmp w9, the hashed stride
	s.conds = append(s.conds, t.a.bCond(condNE))
	if val >= 0 {
		t.ldrAbs(7, regWindow, t.slot(uint16(val)))
		t.ldrAbs(8, regWindow, t.slot(uint16(val))+payloadOff)
		t.pyStoreBarrier(14, 7, 8, 9, s)
	}
	t.a.ldrW(10, 14, mem.CellHeaderSize+value.HTBucketCntOff)
	t.a.emit32(0x51000000 | 1<<10 | 10<<5 | 9) // sub w9, w10, #1
	t.a.emit32(0x0A000000 | 13<<16 | 9<<5 | 9) // and w9, w9, w13: the bucket
	// X15: the data entries' address, past the buckets rounded up to 8 (heap.HtDataBase).
	t.a.emit32(0xD3400000 | 62<<16 | 61<<10 | 10<<5 | 15)            // lsl x15, x10, #2
	t.a.emit32(0x91000000 | (value.HTHeaderSize+7)<<10 | 15<<5 | 15) // add x15, x15, #header+7
	t.a.emit32(0x92400000 | 61<<16 | 60<<10 | 15<<5 | 15)            // and x15, x15, #-8
	t.a.addX(15, 15, 14)
	// X8: the chains', past the data entries; X7 the stride.
	t.a.ldrW(8, 14, mem.CellHeaderSize+value.HTDataCapOff)
	t.a.movz(7, uint16(value.HTHashedMapStride), 0)
	t.a.emit32(0x9B000000 | 7<<16 | 15<<10 | 8<<5 | 8)  // madd x8, x8, x7, x15
	t.a.emit32(0x8B000000 | 9<<16 | 2<<10 | 14<<5 | 10) // add x10, x14, x9, lsl #2
	t.a.ldrW(9, 10, mem.CellHeaderSize+value.HTHeaderSize)
	loop := len(t.a.buf)
	t.a.emit32(0x3100001F | 1<<10 | 9<<5) // cmn w9, #1: HTEmpty
	if missing == nil {
		missing = &s.conds
	}
	*missing = append(*missing, t.a.bCond(condEQ))
	t.a.emit32(0x9B000000 | 7<<16 | 15<<10 | 9<<5 | 10) // madd x10, x9, x7, x15: the entry
	t.a.ldrX(11, 10, mem.CellHeaderSize+value.HTHashedMapStride-8)
	t.a.emit32(0xEB000000 | 13<<16 | 11<<5 | 31) // cmp x11, x13
	next := t.a.bCond(condNE)
	t.a.ldrX(11, 10, mem.CellHeaderSize)
	t.a.cmpXImm(11, value.KindMissing) // a free entry
	free := t.a.bCond(condEQ)
	t.a.cmpXImm(11, value.KindString)
	s.conds = append(s.conds, t.a.bCond(condNE))
	t.a.ldrX(11, 10, mem.CellHeaderSize+payloadOff)
	t.a.emit32(0xEB000000 | 12<<16 | 11<<5 | 31) // cmp x11, x12
	same := t.a.bCond(condEQ)
	unequal := t.pyKeyText(s)
	t.a.patchBCond(same, len(t.a.buf))
	t.a.emit32(0x91000000 | pyDictValueAdj<<10 | 10<<5 | 14) // add x14, x10, #the value
	t.pyOlderKeys(s)
	found := t.a.bUncond()
	t.a.patchBCond(next, len(t.a.buf))
	t.a.patchBCond(free, len(t.a.buf))
	for _, at := range unequal {
		t.a.patchBUncond(at, len(t.a.buf))
	}
	t.a.emit32(0x8B000000 | 9<<16 | 2<<10 | 8<<5 | 11) // add x11, x8, x9, lsl #2
	t.a.ldrW(9, 11, mem.CellHeaderSize)
	t.a.emit32(0x14000000 | uint32((loop-len(t.a.buf))/4)&0x3FFFFFF) // b loop
	t.a.patchBUncond(found, len(t.a.buf))
}
