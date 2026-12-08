package runtime

// ArrayBuffers over an embedder's bytes (V8's ArrayBuffer over an external BackingStore). The bytes
// stay where the embedder keeps them, outside the arena (a WebAssembly memory's); the cell carries a
// handle into this VM's store table, laid out as a shared buffer's (value.ABSharedSize), its
// byteLength in the cell. JS cannot detach such a buffer, as it cannot detach one V8 gave a detach
// key; the embedder detaches it (a memory that grew). A store goes once its last cell is collected,
// by the census the shared stores use.

import (
	"math"
	"unsafe"

	"github.com/samyfodil/warp/internal/value"
)

const errNotDetachable = "ArrayBuffer is not detachable and could not be cloned."

// NewExternalArrayBuffer is an ArrayBuffer whose bytes are data, which the embedder keeps valid
// until it detaches the buffer.
func (vm *VM) NewExternalArrayBuffer(data []byte) (value.Value, error) {
	obj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, vm.arrayBufferProto)
	cell, err := vm.mem.Alloc(value.TagArrayBuffer, value.ABSharedSize)
	if err != nil {
		return value.Undefined, err
	}
	c := uint32(cell)
	if vm.extStores == nil {
		vm.extStores = map[uint32][]byte{}
	}
	for vm.extNext == 0 || vm.extStores[vm.extNext] != nil {
		vm.extNext++
	}
	h := vm.extNext
	vm.extNext++
	vm.extStores[h] = data
	vm.mem.AddExternal(uintptr(len(data)))
	vm.writeU32(c, value.ABFlagsOff, value.ABExternal)
	vm.writeU32(c, value.ABMaxByteLenOff, uint32(len(data)))
	vm.writeU32(c, value.ABHandleOff, h)
	vm.abSetByteLen(c, uint32(len(data)))
	vm.setObjInternal(obj.Ref(), c)
	return obj, nil
}

// NewExternalSharedArrayBuffer is a SharedArrayBuffer over data, an embedder's bytes that never move
// and stay valid while a buffer over them lives (V8's SharedArrayBuffer over a shared BackingStore: a
// shared WebAssembly memory's), 8-aligned for Atomics. length() is how many are in use: the byteLength
// of this buffer and of each one CloneSharedArrayBuffer makes over it, which each keeps. It may be
// called from any agent's goroutine.
func (vm *VM) NewExternalSharedArrayBuffer(data []byte, length func() uint32) (value.Value, error) {
	if len(data) > math.MaxUint32 {
		return value.Undefined, vm.throwRange("Array buffer allocation failed")
	}
	if uintptr(unsafe.Pointer(unsafe.SliceData(data)))%8 != 0 {
		return value.Undefined, vm.throwType("external SharedArrayBuffer bytes are not 8-aligned")
	}
	h, s := sabAllocExternal(data, length)
	vm.sabAdoptCreated(h, s)
	return vm.sharedArrayBufferOver(h, s)
}

// DetachExternalArrayBuffer detaches an external buffer: its views see no bytes from now on, and its
// store is dropped.
func (vm *VM) DetachExternalArrayBuffer(buf value.Value) error {
	if !buf.IsObjectLike() {
		return vm.throwType("not an ArrayBuffer")
	}
	ab := vm.arrayBufferParts(buf.Ref())
	if ab == 0 || vm.readU32(ab, value.ABFlagsOff)&(value.ABExternal|value.ABShared) != value.ABExternal {
		return vm.throwType("not an external ArrayBuffer")
	}
	vm.writeU32(ab, value.ABFlagsOff, vm.readU32(ab, value.ABFlagsOff)|value.ABDetached)
	vm.abSetByteLen(ab, 0)
	h := vm.readU32(ab, value.ABHandleOff)
	vm.mem.SubExternal(uintptr(len(vm.extStores[h])))
	delete(vm.extStores, h)
	return nil
}

// extBytes is an external buffer cell's bytes: nil once detached.
func (vm *VM) extBytes(abCell uint32) []byte {
	return vm.extStores[vm.readU32(abCell, value.ABHandleOff)]
}

// extCensusAdd records a live external buffer cell during marking (traceHook).
func (vm *VM) extCensusAdd(abCell uint32) {
	if len(vm.extStores) == 0 || vm.readU32(abCell, value.ABFlagsOff)&(value.ABExternal|value.ABShared) != value.ABExternal {
		return
	}
	if vm.extCensus == nil {
		vm.extCensus = map[uint32]struct{}{}
	}
	vm.extCensus[vm.readU32(abCell, value.ABHandleOff)] = struct{}{}
}

// extReconcile drops every store no live cell named this cycle. Run after Sweep, with sabReconcile.
func (vm *VM) extReconcile() {
	for h, b := range vm.extStores {
		if _, live := vm.extCensus[h]; !live {
			delete(vm.extStores, h)
			vm.mem.SubExternal(uintptr(len(b)))
		}
	}
	clear(vm.extCensus)
}

// isExternal reports whether an ArrayBuffer cell's bytes are an embedder's.
func (vm *VM) isExternal(abCell uint32) bool {
	return vm.readU32(abCell, value.ABFlagsOff)&value.ABExternal != 0
}
