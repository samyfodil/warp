package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// NewHostInstance makes a function calling the Go function of host function proto, as V8's
// Function::New(context, callback, data) makes one: it takes no host-table entry of its own, and
// holds data, an object (or none, undefined, as V8's default data is), at value.FuncFastDataOff for
// the Go function to read with HostData. It is a copy of proto, whose own properties must all be
// direct (its length and name), so it shares proto's shape, flags, length and name, and proto's
// host-table entry, which it keeps for good, as V8 keeps a template's callback: the collector freed
// it with proto's cell, and a function an embedder's template made, called after the embedder had
// dropped the template, had no Go function.
func (vm *VM) NewHostInstance(proto, data value.Value) (value.Value, error) {
	var ref uint32
	if data.Kind != value.KindUndefined {
		if !data.IsObjectLike() {
			return value.Undefined, vm.throwType("host function data must be an object")
		}
		ref = data.Ref()
	}
	pobj := proto.Ref()
	n := vm.readU32(pobj, value.ObjCountOff)
	if vm.readU32(pobj, value.ObjNextOff) != 0 || n > value.FuncDirectProps {
		return value.Undefined, vm.throwType("host function template has properties beyond its length and name")
	}
	obj, err := vm.mem.Alloc(value.TagObject, value.FuncObjBodySize)
	if err != nil {
		return value.Undefined, err
	}
	cell, err := vm.mem.Alloc(value.TagFuncCell, value.FuncBodySize)
	if err != nil {
		return value.Undefined, err
	}
	pcell := mem.Ref(vm.objInternal(pobj))
	copy(vm.mem.Body(obj), vm.mem.Body(mem.Ref(pobj))[:value.ObjEntriesOff+int(n)*value.PropEntrySize])
	copy(vm.mem.Body(cell), vm.mem.Body(pcell)[:value.FuncBodySize])
	vm.mem.Barrier(obj)
	vm.mem.Barrier(cell)
	vm.mem.WriteU32(obj, value.ObjInternalOff, uint32(cell))
	vm.mem.WriteU32(cell, value.FuncFastDataOff, ref)
	if vm.readU32(uint32(pcell), value.FuncKindOff) == value.FuncKindHost {
		vm.keepHostID(vm.readU32(uint32(pcell), value.FuncTargetOff))
	}
	return value.NewFunction(uint32(obj)), nil
}

// HostData is the data of the running host function (NewHostInstance), undefined when it has none.
func (vm *VM) HostData() value.Value {
	if ref := vm.readU32(vm.runningHostCell(), value.FuncFastDataOff); ref != 0 {
		return vm.refValue(ref)
	}
	return value.Undefined
}
