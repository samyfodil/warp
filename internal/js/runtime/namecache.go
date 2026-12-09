package runtime

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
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
	at      uintptr
	key, ic uint32
	plain   bool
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
