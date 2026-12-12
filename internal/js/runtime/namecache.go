package runtime

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// nameCacheBits sizes the VM's cache of the Go names a host reads and writes properties by
// (GetProperty, SetProperty): 1<<nameCacheBits entries.
const nameCacheBits = 9

// A nameEntry is the name cache's entry for a Go name, picked by where the name's bytes are. A host
// names properties mostly by string constants, each at one address, so a read by one neither hashes
// the name nor probes the intern table. The address proves nothing, as another name may have taken
// it since: the entry holds while its key's text is the name's, and an interned key lives as long as
// the heap. plain is PlainPropKey's answer for the name, ic its inline cache (GetPropertyCached).
type nameEntry struct {
	at    uintptr
	key   uint32
	ic    PropCache
	plain bool
}

// cachedName is name's entry in the name cache, filled on a miss.
func (vm *VM) cachedName(name string) (*nameEntry, error) {
	at := uintptr(unsafe.Pointer(unsafe.StringData(name)))
	e := &vm.names[(at>>3^at>>(3+nameCacheBits))&(1<<nameCacheBits-1)]
	if e.at == at && e.key != 0 && vm.mem.ViewString(mem.Ref(e.key)) == name {
		return e, nil
	}
	key, err := vm.internPropKey(name)
	if err != nil {
		return nil, err
	}
	*e = nameEntry{at: at, key: key, plain: PlainPropKey(name)}
	return e, nil
}

// keyCacheBits sizes the VM's cache of the plain keys a host reads and writes properties by as
// values (GetKeyCached, SetKeyCached): 1<<keyCacheBits entries.
const keyCacheBits = 8

// A keyEntry is the key cache's entry for a plain key, with the key's inline cache.
type keyEntry struct {
	key uint32
	ic  PropCache
}

// isPlainKey reports whether k is a key an object reads as an ordinary property: an interned string
// that is not "length" nor a canonical numeric string (PlainPropKey; interning marks it), or a
// symbol that is not private.
func (vm *VM) isPlainKey(k value.Value) bool {
	if vm.lengthKey == 0 {
		return false
	}
	switch {
	case k.IsString():
		ref := k.Ref()
		c := vm.mem.Cell(mem.Ref(ref))
		return c.Tag == value.TagString && c.Aux&(value.StrInterned|value.StrCanonNumeric) == value.StrInterned && ref != vm.lengthKey
	case k.IsSymbol():
		return vm.mem.Cell(mem.Ref(k.Ref())).Aux&value.SymPrivateAux == 0
	}
	return false
}

// plainKeyEntry is k's entry in the key cache when k is a plain key (isPlainKey), nil for any other
// key.
func (vm *VM) plainKeyEntry(k value.Value) *keyEntry {
	if !vm.isPlainKey(k) {
		return nil
	}
	ref := k.Ref()
	e := &vm.keys[(ref*0x9E3779B1)>>(32-keyCacheBits)]
	if e.key != ref {
		*e = keyEntry{key: ref}
	}
	return e
}

// GetKeyCached is ObjectGet(o, k) for an object o and a plain key k (isPlainKey), read as
// GetPropertyCached reads it, through the key cache, or for a typed array's own length, byteLength,
// byteOffset or buffer while the getter protector holds. ok is false for any other o or k.
func (vm *VM) GetKeyCached(o, k value.Value) (v value.Value, ok bool, err error) {
	if !o.IsObjectLike() {
		return value.Undefined, false, nil
	}
	e := vm.plainKeyEntry(k)
	if e == nil {
		if k.IsString() {
			if f := vm.taOwnGetter(o.Ref(), k.Ref()); f != nil {
				v, err = f(vm, o, nil)
				return v, true, err
			}
		}
		return value.Undefined, false, nil
	}
	v, err = vm.GetPropertyCached(o, e.key, &e.ic)
	return v, true, err
}

// SetKeyCached is ObjectSet(o, k, v) for an object o and a plain key k (isPlainKey), written
// as SetPropertyCached writes it, through the key cache. ok is false for any other o or k.
func (vm *VM) SetKeyCached(o, k, v value.Value) (ok bool, err error) {
	if !o.IsObjectLike() {
		return false, nil
	}
	e := vm.plainKeyEntry(k)
	if e == nil {
		return false, nil
	}
	return true, vm.SetPropertyCached(o, e.key, v, &e.ic)
}
