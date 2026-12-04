package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// NewHostInstance makes a function calling the Go function of host function proto, as V8's
// Function::New(context, callback, data) makes one: it takes no host-table entry of its own, and
// holds data, an object, at value.FuncFastDataOff for the Go function to read with HostData. It is
// a copy of proto, whose own properties must all be direct (its length and name), so it shares
// proto's shape, flags, length and name. proto must stay alive while its instances can be called.
func (vm *VM) NewHostInstance(proto, data value.Value) (value.Value, error) {
	if !data.IsObjectLike() {
		return value.Undefined, vm.throwType("host function data must be an object")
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
	vm.mem.WriteU32(cell, value.FuncFastDataOff, data.Ref())
	return value.NewFunction(uint32(obj)), nil
}

// HostData is the data of the running host function (NewHostInstance), undefined when it has none.
func (vm *VM) HostData() value.Value {
	if ref := vm.readU32(vm.runningHostCell(), value.FuncFastDataOff); ref != 0 {
		return vm.refValue(ref)
	}
	return value.Undefined
}
