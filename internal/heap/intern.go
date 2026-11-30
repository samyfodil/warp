package heap

import (
	"strconv"
	"unsafe"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Property-name intern table layout (a TagInternTable cell body): a count, a capacity, then cap
// 4-byte string refs. internPropKey scans it linearly; the hot property-access path bypasses it
// entirely by addressing a const's string ref directly (propKeyRef), so only cold paths (host
// DefineGlobal, computed/dynamic keys, spread) pay the scan.
const (
	internCountOff = 0
	internCapOff   = 4
	internRefsOff  = 8
	internInitCap  = 64
)

// InternPropKey returns the one canonical, pinned heap-string ref for a property name — the key a
// property lookup compares by u32 ref-equality. It scans the in-mem intern table for a content
// match; on a miss it allocates and pins the name and appends it. Every name source — const
// strings (buildConsts), host DefineGlobal, computed/dynamic keys — funnels through here, so the
// same text always yields the same ref across the whole VM. Pinned: a name outlives the objects
// using it, and many objects share it.
func (h *Heap) InternPropKey(name string) (uint32, error) {
	if ref, ok, err := h.LookupPropKey(name); ok || err != nil {
		return ref, err
	}
	ref, err := h.Mem.AllocStringSlot(value.TagString, name)
	if err != nil {
		return 0, err
	}
	return h.addIntern(uint32(ref))
}

// InternedKeys is the number of keys InternPropKey has interned, none of which is ever freed.
func (h *Heap) InternedKeys() uint32 { return h.ReadU32(h.InternRef, internCountOff) }

// InternIndexKey is InternPropKey of the decimal text of i, an array index's key, formatted on the
// stack: no Go string is made.
func (h *Heap) InternIndexKey(i uint32) (uint32, error) {
	var b [10]byte
	d := strconv.AppendUint(b[:0], uint64(i), 10)
	return h.InternPropKey(unsafe.String(&d[0], len(d)))
}

// InternPropKeyRef is InternPropKey of the text of the string cell ref (flat or cons), read in place:
// ref itself when it is interned, else the interned key with its text, made from a copy of it when
// there is none.
func (h *Heap) InternPropKeyRef(ref uint32) (uint32, error) {
	if c := h.Mem.Cell(mem.Ref(ref)); c.Tag == value.TagString && c.Aux&value.StrInterned != 0 {
		return ref, nil
	}
	flat, err := arenastr.Flatten(h.Mem, ref)
	if err != nil {
		return 0, err
	}
	if key, ok, err := h.LookupPropKey(h.Mem.ViewString(mem.Ref(flat))); ok || err != nil {
		return key, err
	}
	n := h.Mem.ReadU32(mem.Ref(flat), 0)
	key, err := h.Mem.AllocStringSlotN(value.TagString, n)
	if err != nil {
		return 0, err
	}
	copy(h.Mem.Body(key)[mem.StringHeaderSize:], h.Mem.ViewString(mem.Ref(flat)))
	return h.addIntern(uint32(key))
}

// addIntern makes the new cell ref, holding a name no key has and made with a StringSlot, the name's
// interned key.
func (h *Heap) addIntern(ref uint32) (uint32, error) {
	name := h.Mem.ViewString(mem.Ref(ref))
	// Settle the ASCII tri-state NOW: every string LITERAL is interned here, and the inline `.length`
	// reads the flag (StrAsciiYes means the byte length IS the UTF-16 length, an O(1) load, where
	// Unknown sends it through a byte loop).
	st := value.StrAsciiNo
	if wtf8.IsASCII(name) {
		st = value.StrAsciiYes
	}
	st |= value.StrInterned | value.StrSlot
	if value.IsCanonicalNumericString(name) {
		st |= value.StrCanonNumeric
	}
	hash := arenastr.HashString(name)
	h.Mem.Pin(mem.Ref(ref))
	c := h.Mem.Cell(mem.Ref(ref))
	c.Aux = (c.Aux &^ value.StrAsciiMask) | st
	if err := h.appendIntern(ref); err != nil {
		return 0, err
	}
	if h.InternHashRef != 0 {
		h.internHashInsert(hash, ref) // keep the index in sync; drops itself to 0 on OOM (next call rebuilds)
	}
	return ref, nil
}

// LookupPropKey is InternPropKey without the insertion: the canonical ref of a name already
// interned, ok false when it is not (then no property has that name). name may be a view of the
// arena.
func (h *Heap) LookupPropKey(name string) (uint32, bool, error) {
	hash := arenastr.HashString(name)
	if h.InternHashRef == 0 && h.InternRef != 0 {
		h.internHashBuild() // (re)build the O(1) index; best-effort, may leave it 0 on OOM
	}
	if h.InternHashRef != 0 {
		if ref, ok := h.internHashLookup(hash, name); ok { // definitive: the index mirrors the ref-list
			return ref, true, nil
		}
	} else if h.InternRef != 0 {
		// Degraded (index absent after an allocation failure): a linear scan keeps lookups correct.
		// But it must stay SMALL: once the table is big enough to have wanted an index, a scan is
		// O(count) with a Go string materialized per entry, and interning is on the path of every new
		// property name, so a program that keeps interning while the arena is too full for the index
		// degrades to O(count^2) without ever failing. Refusing with a catchable ErrOutOfMemory is
		// strictly better than a hang.
		count := h.ReadU32(h.InternRef, internCountOff)
		if count >= ihInitCap {
			return 0, false, mem.ErrOutOfMemory
		}
		for i := range count {
			ref := h.ReadU32(h.InternRef, internRefsOff+int(i)*4)
			if h.Mem.ViewString(mem.Ref(ref)) == name {
				return ref, true, nil
			}
		}
	}
	return 0, false, nil
}

// appendIntern adds a string ref to the intern table, allocating the table on first use and
// doubling it (a fresh cell, refs copied, the old one unpinned to be collected) when full.
func (h *Heap) appendIntern(ref uint32) error {
	if h.InternRef == 0 {
		cell, err := h.Mem.Alloc(value.TagInternTable, internRefsOff+internInitCap*4)
		if err != nil {
			return err
		}
		h.Mem.Pin(cell)
		h.WriteU32(uint32(cell), internCapOff, internInitCap)
		h.InternRef = uint32(cell)
	}
	count := h.ReadU32(h.InternRef, internCountOff)
	if cap := h.ReadU32(h.InternRef, internCapOff); count == cap {
		newCap := cap * 2
		cell, err := h.Mem.Alloc(value.TagInternTable, internRefsOff+newCap*4)
		if err != nil {
			return err
		}
		h.Mem.Pin(cell)
		h.WriteU32(uint32(cell), internCountOff, count)
		h.WriteU32(uint32(cell), internCapOff, newCap)
		for i := range count {
			h.WriteU32(uint32(cell), internRefsOff+int(i)*4, h.ReadU32(h.InternRef, internRefsOff+int(i)*4))
		}
		h.Mem.Unpin(mem.Ref(h.InternRef)) // the old table is now collectable
		h.InternRef = uint32(cell)
	}
	h.WriteU32(h.InternRef, internRefsOff+int(count)*4, ref)
	h.WriteU32(h.InternRef, internCountOff, count+1)
	return nil
}

// Intern-table content-hash index (TagInternHash) — an open-addressing (linear-probe) table mapping a
// property name's content hash to its canonical interned ref, so internPropKey is O(1) instead of an
// O(intern-count) scan that ReadString+strcmp's every entry (the const pool + builtins seed the table
// with hundreds of names). Each bucket caches the content hash (like a Go map's tophash): a probe
// rejects on an int compare and only confirms a hash HIT with one strcmp — two distinct texts can hash
// alike, so the confirm is required for soundness, but it fires ~once per lookup, not per entry.
//
// The intern ref-list (TagInternTable) stays authoritative — it is the GC-root pin set and the rebuild
// source. The index is a pure accelerator with a strict invariant: when internHashRef != 0 it mirrors
// the ref-list EXACTLY, so an empty-bucket miss is a definitive "absent". Any allocation failure drops
// internHashRef to 0 (unpinning the stale cell); the next internPropKey rebuilds it, and until then a
// linear scan keeps lookups correct. Interned names are never removed, so buckets are only ever empty
// (ref == 0, the null ref, never a valid interned string) or live — no tombstones.

const ihInitCap = 256 // initial bucket count (power of two); the const pool + builtins fill hundreds

// setInternHash points the heap and the arena root (mem.HdrInternHash, where native code probes the
// index) at the index cell ref, or at none.
func (h *Heap) setInternHash(ref uint32) {
	h.InternHashRef = ref
	h.Mem.WriteUint32(mem.HdrInternHash, ref)
}

func ihBucketOff(i uint32) int { return value.IHBucketsOff + int(i)*value.IHBucketSize }

// internHashLookup probes internHashRef for a name with content hash h, confirming a hash hit with one
// strcmp. Only ever called with a non-zero internHashRef.
func (h *Heap) internHashLookup(hash uint32, name string) (ref uint32, found bool) {
	capn := h.ReadU32(h.InternHashRef, value.IHCapOff)
	start := hash & (capn - 1)
	for i := uint32(0); i < capn; i++ {
		bOff := ihBucketOff((start + i) & (capn - 1))
		r := h.ReadU32(h.InternHashRef, bOff+value.IHRefOff)
		if r == 0 {
			return 0, false // empty bucket terminates the probe: absent
		}
		if h.ReadU32(h.InternHashRef, bOff+value.IHHashOff) == hash && h.Mem.ViewString(r) == name {
			return r, true
		}
	}
	return 0, false // table full of live entries (rehash keeps load < 3/4, so unreached in practice)
}

// ihPut writes (h, ref) into the first empty bucket of hashRef, assuming ref is not already present and
// a free bucket exists (the caller grows before it fills). It does not touch IHUsedOff.
func (h *Heap) ihPut(hashRef, hash, ref uint32) {
	capn := h.ReadU32(hashRef, value.IHCapOff)
	start := hash & (capn - 1)
	for i := uint32(0); i < capn; i++ {
		bOff := ihBucketOff((start + i) & (capn - 1))
		if h.ReadU32(hashRef, bOff+value.IHRefOff) == 0 {
			h.WriteU32(hashRef, bOff+value.IHHashOff, hash)
			h.WriteU32(hashRef, bOff+value.IHRefOff, ref)
			return
		}
	}
}

// internHashBuild allocates a fresh index sized for the current intern count and populates it from the
// authoritative ref-list, then pins it and points internHashRef at it. On OOM it leaves internHashRef
// as 0 (the caller falls back to a linear scan). Used lazily whenever the index is absent but the
// ref-list is non-empty (first build, or a rebuild after a prior allocation failure dropped it).
func (h *Heap) internHashBuild() {
	count := h.ReadU32(h.InternRef, internCountOff)
	capn := uint32(ihInitCap)
	for capn*3 <= (count+1)*4 { // keep load < 3/4 for the full population
		capn *= 2
	}
	cell, err := h.Mem.Alloc(value.TagInternHash, value.IHBodySize(capn))
	if err != nil {
		return // stays absent; internPropKey uses the linear-scan fallback
	}
	hashRef := uint32(cell)
	h.Mem.Pin(cell)
	h.WriteU32(hashRef, value.IHCapOff, capn)
	for i := uint32(0); i < count; i++ {
		ref := h.ReadU32(h.InternRef, internRefsOff+int(i)*4)
		h.ihPut(hashRef, arenastr.HashString(h.Mem.ViewString(mem.Ref(ref))), ref)
	}
	h.WriteU32(hashRef, value.IHUsedOff, count)
	h.setInternHash(hashRef)
}

// internHashInsert records a newly interned (h, ref) in the existing index, growing it (×2 rehash) past
// a 3/4 load. Only called when internHashRef != 0. On an allocation failure it drops the index (unpins
// and zeroes internHashRef) so the next internPropKey rebuilds from the ref-list — the ref is already
// in the authoritative list, so correctness holds.
func (h *Heap) internHashInsert(hash, ref uint32) {
	used, capn := h.ReadU32(h.InternHashRef, value.IHUsedOff), h.ReadU32(h.InternHashRef, value.IHCapOff)
	if (used+1)*4 >= capn*3 {
		if !h.ihRehash(capn * 2) {
			return // dropped to 0 inside ihRehash; a later call rebuilds
		}
	}
	h.ihPut(h.InternHashRef, hash, ref)
	h.WriteU32(h.InternHashRef, value.IHUsedOff, h.ReadU32(h.InternHashRef, value.IHUsedOff)+1)
}

// ihRehash grows the index to newCap, reinserting every live entry by its cached hash (no ReadString).
// Returns false and drops the index (unpin + zero) on an allocation failure.
func (h *Heap) ihRehash(newCap uint32) bool {
	cell, err := h.Mem.Alloc(value.TagInternHash, value.IHBodySize(newCap))
	if err != nil {
		h.Mem.Unpin(mem.Ref(h.InternHashRef))
		h.setInternHash(0)
		return false
	}
	nc := uint32(cell)
	h.Mem.Pin(cell)
	h.WriteU32(nc, value.IHCapOff, newCap)
	oldCap := h.ReadU32(h.InternHashRef, value.IHCapOff)
	var live uint32
	for i := uint32(0); i < oldCap; i++ {
		bOff := ihBucketOff(i)
		if r := h.ReadU32(h.InternHashRef, bOff+value.IHRefOff); r != 0 {
			h.ihPut(nc, h.ReadU32(h.InternHashRef, bOff+value.IHHashOff), r)
			live++
		}
	}
	h.WriteU32(nc, value.IHUsedOff, live)
	h.Mem.Unpin(mem.Ref(h.InternHashRef)) // the old index is now collectable
	h.setInternHash(nc)
	return true
}

// SetStrASCII records a fresh string cell's ASCII state from the bytes its maker wrote, as a V8 string
// knows its encoding at birth: what StrASCIIState would otherwise compute at the first need, which
// compiled code cannot do.
func (h *Heap) SetStrASCII(ref uint32, ascii bool) { arenastr.SetASCII(h.Mem, ref, ascii) }

// StrASCIIState is flat string cell ref's ASCII tri-state (value.StrAscii*), settled on first use:
// value.StrAsciiYes when every byte is ASCII, so that byte i is code point i (and UTF-16 unit i).
func (h *Heap) StrASCIIState(ref uint32) uint16 { return arenastr.ASCIIState(h.Mem, ref) }
