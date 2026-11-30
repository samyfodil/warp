package runtime

import (
	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// Cons strings make `a + b` an O(1) node (left ++ right) instead of an eager byte copy, so building a
// long string by repeated concatenation is O(n) rather than O(n²). A KindString value's ref may point at
// a flat TagString cell or a TagConsString node; every path that reads a JS string value's *bytes* goes
// through strContent / strContentBE (which flatten first), while length-only checks use strLen (no copy).
// Interned property names, the const pool, and regex sources are always flat, so those readers stay on
// mem.ReadString directly.

// consThreshold is the minimum total length at which `a + b` builds a lazy cons instead of copying. Below
// it the cons cell + later flatten cost more than one copy, so the bulk of small `+` stays flat; only the
// large builders (the O(n²) case) become ropes. Shared with the lowering (value.ConsThreshold).
const consThreshold = value.ConsThreshold

// strLen returns a string cell's byte length without flattening — a flat cell's header len, or a cons
// node's recorded total. Used by ToBoolean, .length, and the concat-threshold check.
func (vm *VM) strLen(ref uint32) uint32 { return arenastr.Len(vm.mem, ref) }

// makeCons builds left ++ right as an O(1) cons node. A zero-length side is elided (the rope never grows
// with empties), and the children are the operand cells themselves — no bytes are copied here.
func (vm *VM) makeCons(leftRef, rightRef uint32) (uint32, error) {
	if vm.strLen(leftRef) == 0 {
		return rightRef, nil
	}
	if vm.strLen(rightRef) == 0 {
		return leftRef, nil
	}
	total := vm.strLen(leftRef) + vm.strLen(rightRef)
	cell, err := vm.mem.Alloc(value.TagConsString, value.ConsBodySize)
	if err != nil {
		return 0, err
	}
	ref := uint32(cell)
	vm.writeU32(ref, value.ConsLenOff, total)
	vm.writeU32(ref, value.ConsLeftOff, leftRef)
	vm.writeU32(ref, value.ConsRightOff, rightRef)
	if vm.strAsciiKnown(leftRef) && vm.strAsciiKnown(rightRef) {
		h := vm.mem.Cell(cell) // fetched after the Alloc, so the header pointer is current
		h.Aux = (h.Aux &^ value.StrAsciiMask) | value.StrAsciiYes
	}
	return ref, nil
}

// strAsciiKnown reports whether a string cell (flat or cons) ALREADY carries StrAsciiYes — the
// no-scan read a cons birth combines (see value.ConsThreshold's neighbour for the cons contract).
// An Unknown flat cell answers false rather than being scanned: a concat must stay O(1).
func (vm *VM) strAsciiKnown(ref uint32) bool {
	return vm.mem.Cell(mem.Ref(ref)).Aux&value.StrAsciiMask == value.StrAsciiYes
}

// strUnitLen is a string cell's UTF-16 length (arenastr.UnitLen): 0 when a rope cannot flatten.
func (vm *VM) strUnitLen(ref uint32) int {
	n, err := arenastr.UnitLen(vm.mem, ref)
	if err != nil {
		return 0
	}
	return n
}

// flattenStr returns a flat (TagString) ref for a string cell (arenastr.Flatten): a cons node's bytes
// are materialised the first time it is read and cached in the node, so repeat reads are O(1).
func (vm *VM) flattenStr(ref uint32) (uint32, error) { return arenastr.Flatten(vm.mem, ref) }

// stringAsciiState reads (and lazily computes) the tri-state ASCII flag cached in a flat string
// cell's Aux header field (value.StrAscii*). On StrAsciiUnknown (the birth default) it runs one
// zero-alloc wtf8.IsASCII scan and memoises Yes/No in place. The Aux write is a non-ref metadata
// store (never traced): no write barrier. flatRef must be a flat TagString cell (a cons node's Aux is
// only ever Yes or Unknown); callers flatten first. Only StrAsciiYes makes byte index == UTF-16 unit
// index, which the inline `s.charCodeAt(i)` fold's guard 4 reads.
func (vm *VM) stringAsciiState(flatRef uint32) uint16 { return vm.heap.StrASCIIState(flatRef) }

// strContent flattens (if needed) and returns a string cell's bytes; the error is an alloc failure during
// flatten. Error-aware callers (host methods, comparisons, jsAdd) use this.
func (vm *VM) strContent(ref uint32) (string, error) {
	flat, err := vm.flattenStr(ref)
	if err != nil {
		return "", err
	}
	return vm.mem.ReadString(flat), nil
}

// strContentBE is the best-effort reader for the coercion/display paths that have no error channel
// (toString, StringContent, …): on the rare flatten alloc failure (OOM — already terminal) it returns the
// empty string rather than thread an error through every such site.
func (vm *VM) strContentBE(ref uint32) string {
	flat, err := vm.flattenStr(ref)
	if err != nil {
		return ""
	}
	return vm.mem.ReadString(flat)
}

// strViewBE is strContentBE without the copy: the returned string aliases the heap and is
// invalidated by any Alloc or Sweep — use only for an immediate, allocation-free scan (a length
// count or unit walk that finishes before the next allocation).
func (vm *VM) strViewBE(ref uint32) string {
	flat, err := vm.flattenStr(ref)
	if err != nil {
		return ""
	}
	return vm.mem.ViewString(flat)
}

// sameStringContent reports whether two string cells hold the same bytes (arenastr.Equal); false
// when a rope cannot flatten (OOM, already terminal).
func (vm *VM) sameStringContent(aRef, bRef uint32) bool {
	eq, err := arenastr.Equal(vm.mem, aRef, bRef)
	return eq && err == nil
}

// toStringRef yields a string cell ref for a primitive operand of `+`: a string value contributes its own
// cell (flat or cons — not flattened, so a chain a+b+c stays lazy), any other primitive is ToString'd to a
// fresh flat cell. The operand must already be primitive (jsAdd ToPrimitives first).
func (vm *VM) toStringRef(prim value.Value) (uint32, error) {
	if prim.IsString() {
		return prim.Ref(), nil
	}
	if prim.IsNumber() {
		if ref, ok := vm.smallIntStrRef(prim.Number()); ok {
			return ref, nil
		}
	}
	s, err := vm.toStringErr(prim)
	if err != nil {
		return 0, err
	}
	r, err := vm.mem.AllocString(tagString, s, uint32(len(s)))
	if err != nil {
		return 0, err
	}
	vm.heap.SetStrASCII(uint32(r), wtf8.IsASCII(s))
	return uint32(r), nil
}

const (
	internSlots  = 1024
	internMaxLen = 32
)

// internedString is the Go string of the flat string cell at ref. Short contents are shared through a
// direct-mapped table keyed by content, so a name Go reads over and over (an event, a property key, an
// environment variable) costs no allocation after the first read.
func (vm *VM) internedString(ref uint32) string {
	view := vm.mem.ViewString(ref)
	if len(view) == 0 || len(view) > internMaxLen {
		return vm.mem.ReadString(ref)
	}
	h := uint32(2166136261)
	for i := 0; i < len(view); i++ {
		h = (h ^ uint32(view[i])) * 16777619
	}
	slot := &vm.interned[(h^h>>15)%internSlots]
	if *slot == view {
		return *slot
	}
	*slot = vm.mem.ReadString(ref)
	return *slot
}
