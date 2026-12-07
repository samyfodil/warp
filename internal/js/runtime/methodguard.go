package runtime

// The METHOD-GUARD REGISTRY, VM side: the install pass that records every row's identities, and the
// bytecode tier's oracle for OpMethodGuard. The table (rows, receiver classes, slot layout) lives in
// internal/bytecode/methodguard.go; the emitted probe in internal/compile/lower_methodguard.go.
//
// methodGuardResolve must answer EXACTLY what the lowered probe answers for every receiver it
// accepts, so a wrong inline probe shows up as a tier divergence. Every term below twins a guard in
// the emitter.

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// ZZMethodGuardHook reports, per OpMethodGuard execution, whether the probe PROVED the method (true)
// or fell through to the real GETPROP (false). Probe seam, nil in production.
var ZZMethodGuardHook func(row int, hit bool)

// methodGuardWord is row id's slot i, or 0 before installMethodGuardTable (0 in the ARMING slot
// disarms the row, and every guard then misses to the safe real [[Get]]).
func (vm *VM) methodGuardWord(id, i int) uint32 {
	slot := bytecode.MethodGuardSlot(id, i)
	if slot < 0 || slot >= len(vm.methodGuardRefs) {
		return 0
	}
	return vm.methodGuardRefs[slot]
}

// installMethodGuardTable records every registry row's four identities and publishes them into
// module 0's MethodGuardTableConst cell. Runs late in InstallBuiltins, after every holder and its
// methods exist, like installFoldTable and installForOfGuardTable.
//
// It sets value.ObjWatched on EVERY HOLDER, which makes the probe hoistable: emitGuardedStore refuses
// a watched receiver and takes SvcSetMember, so every writer of a holder's entry words is a service,
// i.e. an excluded block for the hoist pass. A mutation always lands in an iteration the clone does
// not complete, and the clone is re-entered only after a clean original iteration has re-run the
// probe. See internal/compile/hoist.go's memWatchedEntry.
//
// All-or-nothing per row: a row whose holder, key, entry or function cannot be recorded is written
// ZERO in all four slots, because the emitted chain tests ONE word (MGSlotProbe) before
// dereferencing the others.
func (vm *VM) installMethodGuardTable() error {
	// The registry is per realm, like every identity table (realmFields). A receiver from another
	// realm fails the holder compare and takes the real [[Get]], which is correct there. Every realm's
	// holders are marked ObjWatched, so no inline store can reach any of them without a service.
	vm.methodGuardRefs = make([]uint32, bytecode.MethodGuardTableSlots())
	for _, r := range bytecode.MethodGuardRows() {
		holder, herr := vm.methodGuardHolderRef(r.Holder)
		if herr != nil {
			return herr
		}
		if holder == 0 {
			continue
		}
		// Watched from here on, whether or not the row itself arms: the bit is what routes an inline
		// store to the service, and an unarmed row is allowed to arm later only through this table.
		vm.writeU32(holder, value.ObjFlagsOff, vm.readU32(holder, value.ObjFlagsOff)|value.ObjWatched)
		vm.shapeDemote(holder)
		key, err := vm.internPropKey(r.Method)
		if err != nil {
			return err
		}
		cell, off, flags, found := vm.ownEntry(holder, key)
		if key == 0 || !found || flags&(value.PropAccessor|value.PropDeleted|value.PropPrivate) != 0 {
			continue
		}
		fn := vm.entryValue(cell, off)
		if !fn.IsFunction() || vm.entryRaw(cell, off).IsBox() {
			continue
		}
		base := bytecode.MethodGuardSlot(r.ID, 0)
		vm.methodGuardRefs[base+bytecode.MGSlotHolder] = holder
		vm.methodGuardRefs[base+bytecode.MGSlotProbe] = cell + uint32(off)
		vm.methodGuardRefs[base+bytecode.MGSlotKey] = key
		vm.methodGuardRefs[base+bytecode.MGSlotFn] = fn.Ref()
	}
	return vm.publishMethodGuardTable()
}

// methodGuardHolderRef maps a row's holder NAME to the live intrinsic object — the ONE place a
// string in the registry becomes a VM field. An unknown name returns 0, which disarms the row
// rather than crashing, the same fail-safe every other slot has.
func (vm *VM) methodGuardHolderRef(name string) (uint32, error) {
	switch name {
	case "Array.prototype":
		return vm.arrayProto, nil
	case "Object.prototype":
		return vm.objectProto, nil
	case "String.prototype":
		return vm.stringProto, nil
	case "Function.prototype":
		return vm.funcProto, nil
	case "Map.prototype":
		return vm.mapProto, nil
	case "RegExp.prototype":
		return vm.regexpProto, nil
	case "Array":
		return vm.arrayIntrinsicCtor, nil
	case "Number":
		return vm.numberCtorRef, nil
	case "Math":
		// %Math% has no VM field; read it off the global as installPredTable reads %Array%/%Number%.
		// A later reassignment of the global does not matter: the probe compares the RECEIVER against
		// the ref recorded here.
		mv, err := vm.readGlobalResolved("Math")
		if err != nil || !mv.IsObjectLike() {
			return 0, nil
		}
		return mv.Ref(), nil
	}
	return 0, nil
}

// publishMethodGuardTable copies vm.methodGuardRefs into module 0's const-pool cell, where the
// LOWERED probe reads them (native code cannot reach a Go field). Mirrors publishFoldTable.
func (vm *VM) publishMethodGuardTable() error {
	cellRef := vm.installTableCell((*bytecode.Artifact).MethodGuardTableConst)
	if cellRef == 0 {
		return nil
	}
	for i := 0; i < bytecode.MethodGuardTableSlots(); i++ {
		vm.mem.WriteU32(cellRef, i*4, vm.methodGuardWord(i/bytecode.MGSlotsPerRow, i%bytecode.MGSlotsPerRow))
	}
	return nil
}

// methodGuardResolve backs OpMethodGuard: the registered intrinsic when `recv.<method>` provably
// resolves to it with NO observable effect, and value.Undefined otherwise. Read live every time —
// no memo — so an overwrite, an accessor conversion, a delete, a compaction that slides another
// entry into place, a proto swap, an own shadow and a realm switch all read as not pristine.
// Non-invoking: it cannot throw.
//
// ACCEPTS — the HOLDER half, shared by every receiver class:
//
//	H1. the row is ARMED (MGSlotProbe != 0): installMethodGuardTable recorded this method's entry.
//	H2. the recorded entry's name ref is STILL the method's key. A delete shifts or tombstones
//	    entries and a hash-indexed delete can trigger compactEntries, which rewrites every survivor
//	    densely — either can put a DIFFERENT entry at the recorded address, and both are caught
//	    here. (Entry storage never leaves stale bytes behind: deleteProp's shift zeroes the vacated
//	    tail slot and compactEntries zeroes every slot up to the old cursor.)
//	H3. its flags have PropAccessor, PropDeleted and PropPrivate all CLEAR — a live data property.
//	    An accessor conversion (Object.defineProperty with a get) lands here, and so does a
//	    tombstone.
//	H4. its value is a KindFunction whose ref is STILL the registered intrinsic. A plain
//	    reassignment (`Math.round = f`) lands here; so does a shared-box slot, whose kind word is
//	    KindBox and therefore not KindFunction.
//
// and the RECEIVER half, by class:
//
//	MGRecvSelf        recv is the holder itself, under the row's expected kind. A mem cell ref
//	                  identifies a cell uniquely, so `payload == holder` IS identity.
//	MGRecvProto       recv is a KindObject with NO own named property (ObjCountOff == 0 — so no own
//	                  entry can shadow the method), whose [[Prototype]] is EXACTLY the holder (one
//	                  hop, so no intermediate object can shadow it either), and whose [[internal]]
//	                  cell matches the row's requirement. That last term is what excludes a Proxy,
//	                  whose [[Get]] runs a user trap, along with a dict array, a typed array and a
//	                  wrapper.
//	MGRecvProtoScan   recv is a PLAIN KindObject (no internal cell at all — Proxy, array, typed
//	                  array, function and wrapper all excluded in one load), not a Module Namespace
//	                  exotic (whose own-property guard can THROW a TDZ ReferenceError or EVALUATE a
//	                  deferred module), with ObjCountOff <= its direct capacity so every own entry
//	                  lives in the direct block and none can hide in an extension cell, and with NO
//	                  direct-block entry named the method — INCLUDING a tombstone, which is refused
//	                  conservatively rather than reasoned about. Its [[Prototype]] is the holder.
//	MGRecvFuncScan    recv is a KindFunction whose [[internal]] is a TagFuncCell (no Proxy, no bound
//	                  function), whose cell is the ordinary function-object size (direct capacity
//	                  value.FuncDirectProps) or a lazy function's (value.LazyFuncDirectProps), with
//	                  ObjCountOff <= that capacity and no direct-block entry named the method, and
//	                  whose [[Prototype]] is the holder.
//	MGRecvPrimitive   recv's kind is the row's kind and the CURRENT realm's wrapper prototype for
//	                  that kind is the recorded holder. A primitive has no own non-exotic property,
//	                  so there is nothing to scan; the realm term is what makes a string seen while
//	                  another realm runs refuse rather than resolve through this table's holder.
//
// REFUSES (→ the real MOV+GETPROP pair, unchanged): a monkeypatched or shadowed method; a subclass
// or two-hop-prototype receiver; a Proxy; an array-like; a frozen holder whose method was replaced
// before freezing; a receiver of the wrong kind; another realm's receiver (its holder is not this
// realm's); and any row the install pass could not arm.
func (vm *VM) methodGuardResolve(recv value.Value, id int) value.Value {
	v := vm.methodGuardResolveRow(recv, id)
	if ZZMethodGuardHook != nil {
		ZZMethodGuardHook(id, v.IsFunction())
	}
	return v
}

func (vm *VM) methodGuardResolveRow(recv value.Value, id int) value.Value {
	if id < 0 || id >= bytecode.NumMethodGuards {
		return value.Undefined
	}
	probe := vm.methodGuardWord(id, bytecode.MGSlotProbe) // H1
	if probe == 0 {
		return value.Undefined
	}
	r := bytecode.MethodGuardRowOf(id)
	holder := vm.methodGuardWord(id, bytecode.MGSlotHolder)
	key := vm.methodGuardWord(id, bytecode.MGSlotKey)
	fnRef := vm.methodGuardWord(id, bytecode.MGSlotFn)

	switch r.Recv {
	case bytecode.MGRecvSelf:
		if uint8(recv.Kind) != r.Kind || recv.Ref() != holder {
			return value.Undefined
		}
	case bytecode.MGRecvProto:
		if recv.Kind != value.KindObject {
			return value.Undefined
		}
		o := recv.Ref()
		internal := vm.objInternal(o)
		switch r.Internal {
		case bytecode.MGInternalNone:
			if internal != 0 {
				return value.Undefined
			}
		case bytecode.MGInternalElements:
			if internal == 0 || vm.mem.Cell(mem.Ref(internal)).Tag != value.TagElements {
				return value.Undefined
			}
		case bytecode.MGInternalMapTable:
			if internal == 0 || vm.mem.Cell(mem.Ref(internal)).Tag != value.TagMapTable {
				return value.Undefined
			}
		}
		if vm.readU32(o, value.ObjCountOff) != 0 || vm.readU32(o, value.ObjProtoOff) != holder {
			return value.Undefined
		}
	case bytecode.MGRecvProtoScan:
		if recv.Kind != value.KindObject {
			return value.Undefined
		}
		o := recv.Ref()
		if vm.objInternal(o) != 0 ||
			vm.readU32(o, value.ObjFlagsOff)&value.ObjModuleNamespace != 0 ||
			vm.readU32(o, value.ObjProtoOff) != holder {
			return value.Undefined
		}
		// Own-absence scan over the WHOLE direct block: slots at or past the cursor are zero (cells
		// are born zeroed; deleteProp and compactEntries zero vacated slots) and a zero name never
		// equals a live key, so the block's capacity bounds it.
		n := vm.directCap(o)
		if vm.readU32(o, value.ObjCountOff) > uint32(n) {
			return value.Undefined
		}
		for j := 0; j < n; j++ {
			if vm.readU32(o, value.ObjEntriesOff+j*value.PropEntrySize+value.PropNameOff) == key {
				return value.Undefined
			}
		}
	case bytecode.MGRecvPrimitive:
		if uint8(recv.Kind) != r.Kind || vm.realmProtoFor(r.Kind) != holder {
			return value.Undefined
		}
	case bytecode.MGRecvRegExpLit:
		// The literal is not materialized: the object it stands for (fresh, [[Prototype]] this table's
		// holder, own property `lastIndex` only) can shadow nothing, so the holder half is the proof.
		if recv.Kind != value.KindUndefined {
			return value.Undefined
		}
	case bytecode.MGRecvFuncScan:
		if recv.Kind != value.KindFunction {
			return value.Undefined
		}
		o := recv.Ref()
		internal := vm.objInternal(o)
		direct := value.FuncDirectProps
		if vm.mem.Cell(mem.Ref(o)).Size == lazyFuncObjCellTotal {
			direct = value.LazyFuncDirectProps
		}
		if internal == 0 || vm.mem.Cell(mem.Ref(internal)).Tag != value.TagFuncCell ||
			direct == value.FuncDirectProps && vm.mem.Cell(mem.Ref(o)).Size != funcObjCellTotal ||
			vm.readU32(o, value.ObjCountOff) > uint32(direct) ||
			vm.readU32(o, value.ObjProtoOff) != holder {
			return value.Undefined
		}
		// The same unrolled own-absence scan as MGRecvProtoScan, over a function object's smaller
		// direct block.
		for j := 0; j < direct; j++ {
			if vm.readU32(o, value.ObjEntriesOff+j*value.PropEntrySize+value.PropNameOff) == key {
				return value.Undefined
			}
		}
	default:
		return value.Undefined
	}

	// The holder half (H2-H4), read live.
	eCell, eOff := probe, 0
	if vm.readU32(eCell, eOff+value.PropNameOff) != key { // H2
		return value.Undefined
	}
	if vm.readU32(eCell, eOff+value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted|value.PropPrivate) != 0 { // H3
		return value.Undefined
	}
	slot := value.FromPair(vm.mem.ReadSlot(mem.Ref(eCell) + mem.CellHeaderSize + value.PropValueOff))
	if slot.Kind != value.KindFunction || slot.Ref() != fnRef { // H4
		return value.Undefined
	}
	return slot
}

// realmProtoFor is the ACTIVE realm's wrapper prototype for a primitive kind — the Go twin of the
// value.TagRealmProtos mirror the lowered probe reads, so the two tiers cannot disagree about which
// realm is running.
func (vm *VM) realmProtoFor(kind uint8) uint32 {
	switch kind {
	case value.KindString:
		return vm.stringProto
	case value.KindNumber, value.KindSmi:
		return vm.numberProto
	case value.KindBool:
		return vm.boolProto
	case value.KindSymbol:
		return vm.symbolProto
	case value.KindBigInt:
		return vm.bigintProto
	}
	return 0
}
