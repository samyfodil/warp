package runtime

import "github.com/samyfodil/warp/internal/value"

// Weak host references, V8's Global made weak with SetWeak: the embedder keeps an object without
// keeping it alive. The collector does not mark through them; its weak pass clears each one whose
// object it found dead, before the sweep reuses the cell.

// SetWeakHostRoot keeps v, an object or a symbol, weakly in slot i.
func (vm *VM) SetWeakHostRoot(i int, v value.Value) {
	for len(vm.weakHostRoots) <= i {
		vm.weakHostRoots = append(vm.weakHostRoots, value.Undefined)
	}
	vm.weakHostRoots[i] = v
}

// WeakHostRoot is slot i's object, undefined once it was collected.
func (vm *VM) WeakHostRoot(i int) value.Value {
	if i < len(vm.weakHostRoots) {
		return vm.weakHostRoots[i]
	}
	return value.Undefined
}

// ClearWeakHostRoot releases slot i.
func (vm *VM) ClearWeakHostRoot(i int) {
	if i < len(vm.weakHostRoots) {
		vm.weakHostRoots[i] = value.Undefined
	}
}

// pruneWeakHostRoots clears the weak references whose object the mark left dead.
func (vm *VM) pruneWeakHostRoots() {
	for i, v := range vm.weakHostRoots {
		if ref, ok := weakTargetRef(v); ok && !vm.finRegLive(ref) {
			vm.weakHostRoots[i] = value.Undefined
		}
	}
	for s, ref := range vm.hostDataRefs {
		if ref != 0 && !vm.finRegLive(ref) {
			vm.hostDataRefs[s] = 0
			vm.hostDataDead = append(vm.hostDataDead, uint32(s))
		}
	}
}

// Embedder data: Go data the embedder keeps for an object in a slot the object names, released once
// the object dies as V8 releases an embedder's object through a weak handle's callback (node's
// BaseObject MakeWeak). The weak pass frees the slot of an object it found dead; the embedder drops
// the data of those slots (DeadHostData) before they are handed out again (FreeDeadHostData).

// NewHostDataSlot is a slot for obj's embedder data, held until the collector finds obj dead.
func (vm *VM) NewHostDataSlot(obj value.Value) uint32 {
	if n := len(vm.hostDataFree); n > 0 {
		s := vm.hostDataFree[n-1]
		vm.hostDataFree = vm.hostDataFree[:n-1]
		vm.hostDataRefs[s] = obj.Ref()
		return s
	}
	vm.hostDataRefs = append(vm.hostDataRefs, obj.Ref())
	return uint32(len(vm.hostDataRefs) - 1)
}

// ReleaseHostDataSlot frees slot s while its object lives, as when attaching the data failed.
func (vm *VM) ReleaseHostDataSlot(s uint32) {
	vm.hostDataRefs[s] = 0
	vm.hostDataFree = append(vm.hostDataFree, s)
}

// DeadHostData is the slots whose object a collection found dead since FreeDeadHostData last ran.
func (vm *VM) DeadHostData() []uint32 { return vm.hostDataDead }

// FreeDeadHostData hands the slots DeadHostData named out again.
func (vm *VM) FreeDeadHostData() {
	vm.hostDataFree = append(vm.hostDataFree, vm.hostDataDead...)
	vm.hostDataDead = vm.hostDataDead[:0]
}
