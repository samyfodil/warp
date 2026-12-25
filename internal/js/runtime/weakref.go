package runtime

// WeakRef and FinalizationRegistry. Both hold their targets WEAKLY in TagFinRegistry cells, which the
// collector's weak pass settles (docs/56 §7.45): a WeakRef's internal cell is a one-record registry
// with no callback, on a weak list of its own, and a target is kept alive until the end of the job
// that created or dereferenced the WeakRef (AddToKeptObjects / ClearKeptObjects). A registry's
// callback runs for each target the program dropped, from the job drain.

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

const weakRefTargetSlot = "\x00WeakRefTarget"

// ── WeakRef ───────────────────────────────────────────────────────────────────────

func hostWeakRefCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("WeakRef"); err != nil { // 26.1.1.1 step 1
		return value.Undefined, err
	}
	target := arg(args, 0)
	if !vm.canBeHeldWeakly(target) {
		return value.Undefined, vm.throwType("WeakRef: invalid target")
	}
	k, err := vm.internPropKey(weakRefTargetSlot)
	if err != nil {
		return value.Undefined, err
	}
	cell, err := vm.mem.Alloc(value.TagFinRegistry, uint32(finRegRec(1)))
	if err != nil {
		return value.Undefined, err
	}
	c := uint32(cell)
	vm.writeCellValue(c, value.FRCallbackOff, value.Undefined)
	vm.writeU32(c, value.FRCountOff, 1)
	vm.writeU32(c, value.FRCapOff, 1)
	vm.writeCellValue(c, finRegRec(0)+value.FRTargetOff, target)
	vm.writeCellValue(c, finRegRec(0)+value.FRHeldOff, value.Undefined)
	vm.writeCellValue(c, finRegRec(0)+value.FRTokenOff, value.Undefined)
	vm.writeU32(c, value.FRNextOff, vm.weakRefHead)
	vm.weakRefHead = c
	vm.setObjInternal(this.Ref(), c)
	vm.keptObjects = append(vm.keptObjects, target)                       // AddToKeptObjects (26.1.1.1 step 4)
	return value.Undefined, vm.addPrivate(this.Ref(), k, value.Undefined) // the [[WeakRefTarget]] brand
}

func hostWeakRefDeref(vm *VM, this value.Value, _ []value.Value) (value.Value, error) {
	c, ok := vm.weakRefCell(this)
	if !ok {
		return value.Undefined, vm.incompatibleReceiver("WeakRef.prototype.deref", this)
	}
	target := vm.readCellValue(c, finRegRec(0)+value.FRTargetOff)
	if target != value.Undefined {
		vm.keptObjects = append(vm.keptObjects, target) // WeakRefDeref step 3
	}
	return target, nil
}

// weakRefCell is a WeakRef's one-record registry cell, ok false for any other value.
func (vm *VM) weakRefCell(v value.Value) (uint32, bool) {
	if !v.IsObjectLike() {
		return 0, false
	}
	k, err := vm.internPropKey(weakRefTargetSlot)
	if err != nil {
		return 0, false
	}
	if _, ok := vm.privateEntry(v.Ref(), k); !ok {
		return 0, false
	}
	return vm.objInternal(v.Ref()), true
}

// clearKeptObjects is ClearKeptObjects: run when a job (or the main script) finishes, it lets the
// targets of the WeakRefs that job created or dereferenced be collected.
func (vm *VM) clearKeptObjects() { vm.keptObjects = vm.keptObjects[:0] }

// ClearKeptObjects is clearKeptObjects for an embedder whose job ends with no job queued: V8's
// Isolate::ClearKeptObjects, which its microtask checkpoint calls.
func (vm *VM) ClearKeptObjects() { vm.clearKeptObjects() }

// ── FinalizationRegistry ────────────────────────────────────────────────────────────
//
// The registry's [[CleanupCallback]] and [[Cells]] live in its TagFinRegistry internal cell (see the
// layout in value): targets and unregister tokens are weak, so a registered object the program drops
// is collected, and the collector's weak pass (finRegWeakPass) marks its record collected. The cleanup
// job runs those records' callbacks later, from the job drain (drainAfterMain → runFinRegCleanups) —
// HostEnqueueFinalizationRegistryCleanupJob, never inside the collection.

const finRegInitCap = 4

func hostFinRegCtor(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	if err := vm.requireNewTarget("FinalizationRegistry"); err != nil { // 26.2.1.1 step 1
		return value.Undefined, err
	}
	cb := arg(args, 0)
	if !cb.IsFunction() {
		return value.Undefined, vm.throwType("FinalizationRegistry: cleanup must be callable")
	}
	return value.Undefined, vm.initFinRegistry(this.Ref(), cb)
}

// initFinRegistry makes objRef a FinalizationRegistry whose cleanup callback is cb.
func (vm *VM) initFinRegistry(objRef uint32, cb value.Value) error {
	cell, err := vm.mem.Alloc(value.TagFinRegistry, uint32(value.FRRecordsOff+finRegInitCap*value.FRRecordSize))
	if err != nil {
		return err
	}
	c := uint32(cell)
	vm.writeCellValue(c, value.FRCallbackOff, cb)
	vm.writeU32(c, value.FRCapOff, finRegInitCap)
	vm.writeU32(c, value.FRNextOff, vm.finRegHead) // onto the VM's weak list
	vm.finRegHead = c
	vm.setObjInternal(objRef, c)
	return nil
}

// finRegCell returns the registry's TagFinRegistry cell, validating the [[Cells]] brand.
func (vm *VM) finRegCell(this value.Value, method string) (uint32, error) {
	if this.IsObjectLike() {
		if c := vm.objInternal(this.Ref()); c != 0 && vm.mem.Cell(mem.Ref(c)).Tag == value.TagFinRegistry {
			if _, isWeakRef := vm.weakRefCell(this); !isWeakRef {
				return c, nil
			}
		}
	}
	return 0, vm.incompatibleReceiver("FinalizationRegistry.prototype."+method, this)
}

// invalidUnregisterToken is V8's kInvalidWeakRefsUnregisterToken.
func (vm *VM) invalidUnregisterToken(token value.Value) error {
	return vm.throwType("Invalid unregisterToken ('" + vm.NoSideEffectsToString(token) + "')")
}

func hostFinRegRegister(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	c, err := vm.finRegCell(this, "register")
	if err != nil {
		return value.Undefined, err
	}
	target, heldValue, token := arg(args, 0), arg(args, 1), arg(args, 2)
	if !vm.canBeHeldWeakly(target) {
		return value.Undefined, vm.throwType("FinalizationRegistry.prototype.register: invalid target")
	}
	if vm.sameValue(target, heldValue) {
		return value.Undefined, vm.throwType("FinalizationRegistry.prototype.register: target and holdings must not be same")
	}
	if token != value.Undefined && !vm.canBeHeldWeakly(token) {
		return value.Undefined, vm.invalidUnregisterToken(token)
	}
	n := vm.readU32(c, value.FRCountOff)
	if n == vm.readU32(c, value.FRCapOff) {
		if c, err = vm.growFinReg(this.Ref(), c); err != nil {
			return value.Undefined, err
		}
	}
	vm.writeCellValue(c, finRegRec(n)+value.FRTargetOff, target)
	vm.writeCellValue(c, finRegRec(n)+value.FRHeldOff, heldValue)
	vm.writeCellValue(c, finRegRec(n)+value.FRTokenOff, token)
	vm.writeU32(c, value.FRCountOff, n+1)
	return value.Undefined, nil
}

// growFinReg moves registry obj's full record cell c into one twice the capacity, relinking the weak
// list, and returns the new cell. The old cell is left unreferenced for the collector.
func (vm *VM) growFinReg(obj, c uint32) (uint32, error) {
	capn := vm.readU32(c, value.FRCapOff)
	nc, err := vm.mem.Alloc(value.TagFinRegistry, uint32(value.FRRecordsOff)+2*capn*value.FRRecordSize)
	if err != nil {
		return 0, err
	}
	n := uint32(nc)
	copy(vm.mem.Body(nc), vm.mem.Body(mem.Ref(c))) // header + every record; a fresh cell needs no barrier
	vm.writeU32(n, value.FRCapOff, 2*capn)
	if vm.finRegHead == c {
		vm.finRegHead = n
	} else {
		for p := vm.finRegHead; p != 0; p = vm.readU32(p, value.FRNextOff) {
			if vm.readU32(p, value.FRNextOff) == c {
				vm.writeU32(p, value.FRNextOff, n)
				break
			}
		}
	}
	for i := vm.finRegDueAt; i < len(vm.finRegDue); i++ {
		if vm.finRegDue[i].cell == c {
			vm.finRegDue[i].cell = n
		}
	}
	vm.setObjInternal(obj, n)
	return n, nil
}

// finRegRemove deletes record i of registry cell c, keeping the rest in order.
func (vm *VM) finRegRemove(c, i uint32) {
	n := vm.readU32(c, value.FRCountOff)
	if vm.readCellValue(c, finRegRec(i)+value.FRTargetOff) == value.Undefined {
		vm.writeU32(c, value.FRPendingOff, vm.readU32(c, value.FRPendingOff)-1)
	}
	b := vm.mem.Body(mem.Ref(c))
	copy(b[finRegRec(i):finRegRec(n-1)], b[finRegRec(i+1):finRegRec(n)])
	clear(b[finRegRec(n-1):finRegRec(n)])
	vm.writeU32(c, value.FRCountOff, n-1)
}

func hostFinRegUnregister(vm *VM, this value.Value, args []value.Value) (value.Value, error) {
	c, err := vm.finRegCell(this, "unregister")
	if err != nil {
		return value.Undefined, err
	}
	token := arg(args, 0)
	if !vm.canBeHeldWeakly(token) {
		return value.Undefined, vm.invalidUnregisterToken(token)
	}
	removed := false
	for i := vm.finRegDueAt; i < len(vm.finRegDue); i++ { // collected, its cleanup queued: it never runs
		if d := &vm.finRegDue[i]; d.cell == c && !d.canceled && d.token != value.Undefined && vm.sameValue(d.token, token) {
			d.canceled = true
			removed = true
		}
	}
	for i := uint32(0); i < vm.readU32(c, value.FRCountOff); {
		if t := vm.readCellValue(c, finRegRec(i)+value.FRTokenOff); t != value.Undefined && vm.sameValue(t, token) {
			vm.finRegRemove(c, i) // a collected record not yet cleaned up is removed too: its callback never runs
			removed = true
			continue
		}
		i++
	}
	return value.Bool(removed), nil
}

// finRegLive reports whether the collector's mark reached ref this cycle (or never sweeps it).
func (vm *VM) finRegLive(ref uint32) bool {
	r := mem.Ref(ref)
	return vm.mem.IsMarked(r) || vm.mem.IsTenured(r) || vm.mem.IsPinned(r)
}

// finRegWeakPass is the collector's weak step (heap.FinRegWeakPass), run after marking and before the
// sweep: records whose target died become due, and the cleanup job is enqueued when any did; a heap
// profile's samples of the cells that died go.
func (vm *VM) finRegWeakPass() {
	if vm.heap.FinRegWeakPass(&vm.finRegHead, vm.finRegLive, weakTargetRef) {
		vm.finRegPending = true
	}
	vm.heap.FinRegWeakPass(&vm.weakRefHead, vm.finRegLive, weakTargetRef) // a WeakRef has no cleanup
	vm.pruneInterceptors()
	vm.pruneWeakHostRoots()
	vm.heapProfWeakPass()
}

// weakTargetRef is the cell a weakly held JS value refers to: an object's or a symbol's.
func weakTargetRef(v value.Value) (uint32, bool) {
	return v.Ref(), v.IsObjectLike() || v.IsSymbol()
}

// finRegDueRec is a collected record the cleanup job took out of registry cell (canceled once
// unregister removes it).
type finRegDueRec struct {
	cell            uint32
	cb, held, token value.Value
	canceled        bool
}

// runFinRegCleanups is the cleanup job (CleanupFinalizationRegistry, 26.2.1.1's host hook): every
// record the collector found collected is taken out of its registry, each registry compacted in one
// pass, into the job's queue; then each queued record's callback is called with its held value. A
// callback runs JS, which may register (moving a registry's cell: growFinReg repoints the queue) or
// unregister (canceling a queued record). A throwing callback ends the job with that error; the
// records still queued run at the next drain.
func (vm *VM) runFinRegCleanups() error {
	vm.finRegPending = false
	if vm.finRegDueAt == len(vm.finRegDue) {
		vm.finRegDue, vm.finRegDueAt = vm.finRegDue[:0], 0
		vm.finRegTakeDue()
	}
	for vm.finRegDueAt < len(vm.finRegDue) {
		d := vm.finRegDue[vm.finRegDueAt]
		vm.finRegDue[vm.finRegDueAt] = finRegDueRec{}
		vm.finRegDueAt++
		if d.canceled {
			continue
		}
		_, err := vm.call1(d.cb, value.Undefined, d.held)
		vm.clearKeptObjects() // each cleanup callback is a job of its own
		if err != nil {
			if vm.finRegDueAt < len(vm.finRegDue) {
				vm.finRegPending = true
			}
			return err
		}
	}
	vm.finRegDue, vm.finRegDueAt = vm.finRegDue[:0], 0
	return nil
}

// finRegTakeDue moves every collected record out of its registry into the job's queue.
func (vm *VM) finRegTakeDue() {
	for r := vm.finRegHead; r != 0; r = vm.readU32(r, value.FRNextOff) {
		if vm.readU32(r, value.FRPendingOff) == 0 {
			continue
		}
		cb := vm.readCellValue(r, value.FRCallbackOff)
		n := vm.readU32(r, value.FRCountOff)
		b := vm.mem.Body(mem.Ref(r))
		w := uint32(0)
		for j := uint32(0); j < n; j++ {
			if vm.readCellValue(r, finRegRec(j)+value.FRTargetOff) == value.Undefined {
				vm.finRegDue = append(vm.finRegDue, finRegDueRec{
					cell: r, cb: cb,
					held:  vm.readCellValue(r, finRegRec(j)+value.FRHeldOff),
					token: vm.readCellValue(r, finRegRec(j)+value.FRTokenOff),
				})
				continue
			}
			if w != j {
				copy(b[finRegRec(w):finRegRec(w+1)], b[finRegRec(j):finRegRec(j+1)])
			}
			w++
		}
		clear(b[finRegRec(w):finRegRec(n)])
		vm.writeU32(r, value.FRCountOff, w)
		vm.writeU32(r, value.FRPendingOff, 0)
	}
}

// mustGet reads obj.key, swallowing errors to Undefined (used for internal arrays we own, where the
// read cannot fail).
func mustGet(vm *VM, obj value.Value, key string) value.Value {
	v, err := vm.getMember(obj.Ref(), key)
	if err != nil {
		return value.Undefined
	}
	return v
}

// ── install ─────────────────────────────────────────────────────────────────────

func (vm *VM) installWeakRefFinReg() error {
	// WeakRef
	wrProto, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(wrProto, map[string]HostFunc{"deref": hostWeakRefDeref}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(wrProto.Ref(), map[string]int{"deref": 0}); err != nil {
		return err
	}
	if err := vm.setToStringTag(wrProto.Ref(), "WeakRef"); err != nil {
		return err
	}
	wrCtor, err := vm.installCtor("WeakRef", wrProto, hostWeakRefCtor, nil)
	if err != nil {
		return err
	}
	if err := vm.setFuncLength(wrCtor.Ref(), 1); err != nil {
		return err
	}

	// FinalizationRegistry
	frProto, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.defineMethods(frProto, map[string]HostFunc{
		"register": hostFinRegRegister, "unregister": hostFinRegUnregister,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(frProto.Ref(), map[string]int{"register": 2, "unregister": 1}); err != nil {
		return err
	}
	if err := vm.setToStringTag(frProto.Ref(), "FinalizationRegistry"); err != nil {
		return err
	}
	frCtor, err := vm.installCtor("FinalizationRegistry", frProto, hostFinRegCtor, nil)
	if err != nil {
		return err
	}
	return vm.setFuncLength(frCtor.Ref(), 1)
}
