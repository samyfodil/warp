package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// chainCacheBits sizes readMember's chain cache: 1<<chainCacheBits sets of two entries. A set holds
// two pairs so that two hot lookups hashing alike do not evict each other on every request, as they
// did in a direct-mapped cache; the newest fill takes way 0 and pushes the older pair to way 1.
const chainCacheBits = 11

// A chainEntry is readMember's cache of a lookup past the receiver, the Go side of the kernels' deep
// and absent ways (value.ICLoadProtoDeep), which no name const indexes here: from the prototype
// start, key is first found in holder's entry at logical index idx, or nowhere for holder 0, while
// epoch is the chain epoch (bumpChainEpoch). The fill marks every link value.ObjAppendProto, as the
// kernels' does.
type chainEntry struct{ start, key, holder, idx, epoch uint32 }

// chainSet is the set (start, key) maps to.
func (vm *VM) chainSet(start, key uint32) *[2]chainEntry {
	return &vm.chainCache[(start*0x9E3779B1^key*0x85EBCA6B)>>(32-chainCacheBits)]
}

// chainSlot is the entry holding (start, key) under the current chain epoch, nil for none.
func (vm *VM) chainSlot(start, key uint32) *chainEntry {
	s := vm.chainSet(start, key)
	for i := range s {
		if e := &s[i]; e.start == start && e.key == key && e.epoch == vm.chainEpoch {
			return e
		}
	}
	return nil
}

// chainProbe answers readMember's walk from start, the receiver's prototype, for key from the chain
// cache: ok false when the cache holds nothing current for them or the holder's entry is no longer
// key's.
func (vm *VM) chainProbe(recv value.Value, start, key uint32) (v value.Value, ok bool, err error) {
	e := vm.chainSlot(start, key)
	if e == nil || vm.anyDeferredNs {
		return value.Undefined, false, nil
	}
	if e.holder == 0 {
		return value.Undefined, true, nil
	}
	if e.idx >= vm.readU32(e.holder, value.ObjCountOff) {
		return value.Undefined, false, nil
	}
	cell, off := vm.heap.EntryAt(e.holder, e.idx)
	flags := vm.readU32(cell, off+value.PropFlagsOff)
	if vm.readU32(cell, off+value.PropNameOff) != key || flags&(value.PropDeleted|value.PropPrivate) != 0 {
		return value.Undefined, false, nil
	}
	if flags&value.PropAccessor != 0 {
		getter := vm.accessorGetter(vm.entryPayload(cell, off))
		if !getter.IsFunction() {
			return value.Undefined, true, nil
		}
		v, err := vm.callGetter(getter, recv)
		return v, true, err
	}
	v = vm.entryValue(cell, off)
	if v.IsMissing() {
		return value.Undefined, false, nil
	}
	return v, true, nil
}

// chainHolder is the object the chain cache holds key first found on from start, 0 for none: ok false
// when it holds nothing current for them or the holder's entry is no longer key's.
func (vm *VM) chainHolder(start, key uint32) (holder uint32, ok bool) {
	e := vm.chainSlot(start, key)
	if e == nil || vm.anyDeferredNs {
		return 0, false
	}
	if e.holder == 0 {
		return 0, true
	}
	if e.idx >= vm.readU32(e.holder, value.ObjCountOff) {
		return 0, false
	}
	cell, off := vm.heap.EntryAt(e.holder, e.idx)
	if vm.readU32(cell, off+value.PropNameOff) != key || vm.readU32(cell, off+value.PropFlagsOff)&(value.PropDeleted|value.PropPrivate) != 0 {
		return 0, false
	}
	return e.holder, true
}

// chainAbsent reports whether the chain cache holds key absent from the whole chain from start on.
func (vm *VM) chainAbsent(start, key uint32) bool {
	if start == 0 || vm.anyDeferredNs {
		return false
	}
	e := vm.chainSlot(start, key)
	return e != nil && e.holder == 0
}

// chainFill records in the chain cache that readMember's walk from start found key in holder's
// entry (cell, off), or nowhere for holder 0, when every link from start to there answers key from
// its entries alone: no proxy, typed array, namespace or other exotic level, and for an array or a
// boxed primitive a key that is neither "length" nor an index.
func (vm *VM) chainFill(start, holder, key, cell uint32, off int) {
	if vm.anyDeferredNs || vm.isPrivateSymRef(key) {
		return
	}
	for o := start; ; o = vm.readU32(o, value.ObjProtoOff) {
		if o == 0 {
			if holder != 0 {
				return
			}
			break
		}
		if vm.readU32(o, value.ObjFlagsOff)&value.ObjModuleNamespace != 0 {
			return
		}
		if in := vm.objInternal(o); in != 0 {
			switch vm.mem.Cell(mem.Ref(in)).Tag {
			case value.TagFuncCell:
			case value.TagElements, value.TagArrayDict, value.TagPrimitive:
				if vm.keyIndexView(key) != "" {
					return
				}
			default:
				return
			}
		}
		if o == holder {
			break
		}
	}
	for o := start; o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if f := vm.readU32(o, value.ObjFlagsOff); f&value.ObjAppendProto == 0 {
			vm.writeU32(o, value.ObjFlagsOff, f|value.ObjAppendProto)
		}
		if o == holder {
			break
		}
	}
	s := vm.chainSet(start, key)
	e := &s[0]
	switch {
	case s[1].start == start && s[1].key == key:
		e = &s[1]
	case s[0].epoch == vm.chainEpoch && (s[0].start != start || s[0].key != key):
		s[1] = s[0]
	}
	e.start, e.key, e.holder, e.idx, e.epoch = start, key, holder, 0, vm.chainEpoch
	if holder != 0 {
		e.idx = vm.heap.EntryIndex(holder, cell, off)
	}
}
