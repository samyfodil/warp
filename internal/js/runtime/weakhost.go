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
}
