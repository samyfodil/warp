package runtime

import (
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
)

// nameKeySlot remembers the interned key of a name by the address of the name's bytes. The runtime's
// fixed names and its code units' names live as long as it does, so their keys are found by a
// compare with the key's text instead of a hash and a probe of the intern index. The compare confirms
// every hit, so an address reused for other text only misses.
type nameKeySlot struct {
	p   uintptr
	n   int
	key uint32
}

const nameKeyBits = 9

func (r *Runtime) nameKeySlot(name string) (*nameKeySlot, uintptr) {
	p := uintptr(unsafe.Pointer(unsafe.StringData(name)))
	return &r.nameKeys[(p*0x9E3779B97F4A7C15)>>(64-nameKeyBits)], p
}

// nameKey is the interned key of name, false when name was never interned (then no entry has it).
func (r *Runtime) nameKey(name string) (uint32, bool) {
	e, p := r.nameKeySlot(name)
	if e.key != 0 && e.p == p && e.n == len(name) && r.m.ViewString(mem.Ref(e.key)) == name {
		return e.key, true
	}
	k, ok, err := r.heap.LookupPropKey(name)
	if err != nil || !ok {
		return 0, false
	}
	*e = nameKeySlot{p, len(name), k}
	return k, true
}

// internKey is nameKey interning a name not interned yet.
func (r *Runtime) internKey(name string) (uint32, error) {
	if k, ok := r.nameKey(name); ok {
		return k, nil
	}
	k, err := r.heap.InternPropKey(name)
	if err != nil {
		return 0, err
	}
	e, p := r.nameKeySlot(name)
	*e = nameKeySlot{p, len(name), k}
	return k, nil
}
