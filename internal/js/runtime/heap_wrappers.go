package runtime

import (
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The shared arena code (internal/heap) under the names the VM calls it by: layout reads and the
// tracer (docs/56 §7.44).

func (vm *VM) markReachable(v value.Value) { vm.tracer.MarkReachable(v) }

func (vm *VM) markPush(v value.Value) { vm.tracer.MarkPush(v) }

func (vm *VM) markOne(v value.Value) { vm.tracer.MarkOne(v) }

func (vm *VM) markObjectBody(ref uint32) { vm.tracer.MarkObjectBody(ref) }

func (vm *VM) markEntrySlot(cellRef uint32, eOff int, nameRef uint32) {
	vm.tracer.MarkEntrySlot(cellRef, eOff, nameRef)
}

func (vm *VM) markInternalCell(internal uint32) { vm.tracer.MarkInternalCell(internal) }

func (vm *VM) markReaction(react uint32) { vm.tracer.MarkReaction(react) }

func (vm *VM) markPromiseCell(promCell uint32) { vm.tracer.MarkPromiseCell(promCell) }

func (vm *VM) accessorGetter(cellRef uint32) value.Value { return vm.heap.AccessorGetter(cellRef) }

func (vm *VM) accessorSetter(cellRef uint32) value.Value { return vm.heap.AccessorSetter(cellRef) }

func (vm *VM) isSymbolKey(nameRef uint32) bool { return vm.heap.IsSymbolKey(nameRef) }

func (vm *VM) markEnv(ref uint32) { vm.tracer.MarkEnv(ref) }

func (vm *VM) markEnvBody(ref uint32) { vm.tracer.MarkEnvBody(ref) }

func (vm *VM) markEnvOne(ref uint32) { vm.tracer.MarkEnvOne(ref) }

func (vm *VM) markSymbolRef(ref uint32) { vm.tracer.MarkSymbolRef(ref) }

func (vm *VM) markObjRef(ref uint32) { vm.tracer.MarkObjRef(ref) }

func (vm *VM) markWrappedFunc(cell uint32) { vm.tracer.MarkWrappedFunc(cell) }

func (vm *VM) markStringCell(ref uint32) { vm.tracer.MarkStringCell(ref) }

func (vm *VM) isCons(ref uint32) bool { return vm.heap.IsCons(ref) }

func (vm *VM) adState(dictRef, i uint32) uint32 { return vm.heap.AdState(dictRef, i) }

func (vm *VM) adValue(dictRef, i uint32) value.Value { return vm.heap.AdValue(dictRef, i) }

func adBucketOff(i uint32) int { return heap.AdBucketOff(i) }

func (vm *VM) descValue(descRef uint32) value.Value { return vm.heap.DescValue(descRef) }

func (vm *VM) elem8(elemsRef, i uint32) uint64 { return vm.heap.Elem8(elemsRef, i) }

func (vm *VM) elemFmt(elemsRef uint32) uint16 { return vm.heap.ElemFmt(elemsRef) }

func (vm *VM) payloadIsDouble(elemsRef uint32) bool { return vm.heap.PayloadIsDouble(elemsRef) }

func (vm *VM) rawSlot(elemsRef, i uint32) value.Value { return vm.heap.RawSlot(elemsRef, i) }

func (vm *VM) stride8(elemsRef uint32) bool { return vm.heap.Stride8(elemsRef) }

func elemAddr(elemsRef, i uint32) mem.Ref { return heap.ElemAddr(elemsRef, i) }

func elemOff8(i uint32) int { return heap.ElemOff8(i) }

func (vm *VM) htKey(table, dataBase, stride, i uint32) value.Value {
	return vm.heap.HtKey(table, dataBase, stride, i)
}

func (vm *VM) htValue(table, dataBase, stride, i uint32) value.Value {
	return vm.heap.HtValue(table, dataBase, stride, i)
}

func htAlign8(n uint32) uint32 { return heap.HtAlign8(n) }

func htDataBase(bucketCount uint32) uint32 { return heap.HtDataBase(bucketCount) }

func (vm *VM) promiseObj(promCell uint32) value.Value { return vm.heap.PromiseObj(promCell) }

func finRegRec(i uint32) int { return heap.FinRegRec(i) }
