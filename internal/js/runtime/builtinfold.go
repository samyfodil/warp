package runtime

// The BUILTIN FOLD TABLE, VM side — the intrinsic-ref registry and the bytecode tier's ONE arm for
// OpBuiltinFold. The table itself (ids, arities, which intrinsics each row guards against, the slot
// layout of the shared ref cell) lives in internal/bytecode/builtinfold.go; the lowering's emitters
// live in internal/compile/lower_builtinfold.go. This file holds the two things only the VM can do:
// capture the live intrinsic refs at InstallBuiltins, and run each row's semantics in the register
// interpreter.
//
// THE BYTECODE ARM IS THE ORACLE. It must keep computing the SAME answer as the Go builtin on
// every input it accepts, and must hand everything else to the real call — so a wrong fast path in
// the lowering shows up as a TIER DIVERGENCE (bytecode vs emulator vs native) rather than as a
// silent miscompile the corpus cannot see. Every guard below is therefore the twin of a guard in
// the emitter, TERM FOR TERM. (The two ORDERINGS differ — the emitter reaches the format gate after
// the header checks, this file before them — which is immaterial: every guard is a side-effect-free
// read and every miss lands on the same real call.) Any relaxation of one has to happen in the other.

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// ZZBuiltinFoldEnteredHook fires on entry to a Go builtin that a fold row is meant to REPLACE: a fold can be emitted at every site and still miss its runtime guard chain forever.
// Zero entries over a warm native loop proves the INLINE arm ran, since every refusal, on every tier, goes through the REAL fn. nil in production.
var ZZBuiltinFoldEnteredHook func(name string)

func zzBuiltinEntered(name string) {
	if ZZBuiltinFoldEnteredHook != nil {
		ZZBuiltinFoldEnteredHook(name)
	}
}

// foldRef is row-table slot i's captured intrinsic ref, or 0 before InstallBuiltins (which never
// matches a live ref, so every guard misses to the safe real call).
func (vm *VM) foldRef(slot int) uint32 {
	if slot < 0 || slot >= len(vm.foldMethodRefs) {
		return 0
	}
	return vm.foldMethodRefs[slot]
}

// installFoldTable captures every fold row's intrinsic refs and publishes them into module 0's
// IntrinsicFoldTableConst cell — the ONE place a new row's identity is wired up. Adding a row adds
// an entry to bytecode's foldRows and nothing here: the loop below reads the table.
//
// Runs late in InstallBuiltins, after every holder prototype and its methods exist. A holder or
// method that is missing simply leaves its slot 0 (guard miss → real call), so this can never fail
// the VM's construction over an intrinsic that was not built.
//
// ALL-OR-NOTHING PER ROW. A row any of whose refs cannot be recorded is written ZERO in every
// slot, including slot 0 — so guard 0 misses and nothing past it ever dereferences a zero ENTRY
// address (FoldRefEntry) or compares against a zero identity.
func (vm *VM) installFoldTable() error {
	vm.foldMethodRefs = make([]uint32, bytecode.FoldTableSlots())
	for _, row := range bytecode.BuiltinFoldRows() {
		complete := true
		for i, r := range row.Refs {
			ref, err := vm.foldRefValue(r)
			if err != nil {
				return err
			}
			vm.foldMethodRefs[bytecode.FoldRefSlot(row.ID, i)] = ref
			complete = complete && ref != 0
		}
		if !complete {
			for i := range row.Refs {
				vm.foldMethodRefs[bytecode.FoldRefSlot(row.ID, i)] = 0
			}
		}
	}
	return vm.publishFoldTable()
}

// foldRefValue resolves one table ref against the live intrinsics, or 0 when it cannot be recorded.
func (vm *VM) foldRefValue(r bytecode.FoldRef) (uint32, error) {
	switch r.Kind {
	case bytecode.FoldRefKey:
		return vm.foldKeyRef(r.Name)
	}
	holder := vm.foldHolderRef(r.Holder)
	if holder == 0 {
		return 0, nil
	}
	switch r.Kind {
	case bytecode.FoldRefObject:
		return holder, nil
	case bytecode.FoldRefMethod:
		mv, err := vm.getMember(holder, r.Name)
		if err != nil {
			return 0, err
		}
		if mv.IsFunction() {
			return mv.Ref(), nil
		}
	case bytecode.FoldRefEntry, bytecode.FoldRefGetter:
		key, err := vm.foldKeyRef(r.Name)
		if err != nil || key == 0 {
			return 0, err
		}
		cell, off, flags, found := vm.ownEntry(holder, key)
		if !found || flags&(value.PropDeleted|value.PropPrivate) != 0 {
			return 0, nil
		}
		if r.Kind == bytecode.FoldRefEntry {
			return cell + uint32(off), nil
		}
		if flags&value.PropAccessor != 0 {
			if g := vm.accessorGetter(vm.entryPayload(cell, off)); g.IsFunction() {
				return g.Ref(), nil
			}
		}
	}
	return 0, nil
}

// foldKeyRef is the canonical key ref for a table Name: "@@species" is the well-known symbol, any
// other name its interned string key.
func (vm *VM) foldKeyRef(name string) (uint32, error) {
	if name == "@@species" {
		return vm.symSpecies, nil
	}
	return vm.internPropKey(name)
}

// foldHolderRef maps a row's holder NAME to the live intrinsic object — the one place a string in
// the table becomes a VM field. An unknown name is a table bug, but returning 0 (which disarms the
// row rather than crashing) is the same fail-safe every other slot has.
func (vm *VM) foldHolderRef(name string) uint32 {
	switch name {
	case "Array.prototype":
		return vm.arrayProto
	case "Object.prototype":
		return vm.objectProto
	case "String.prototype":
		return vm.stringProto
	case "Function.prototype":
		return vm.funcProto
	case "Map.prototype":
		return vm.mapProto
	case "Set.prototype":
		return vm.setProto
	case "Array":
		return vm.arrayIntrinsicCtor
	case "TypedArray.prototype":
		return vm.typedArrayProto
	}
	return 0
}

// ownGetter is the getter function of holder's own accessor prop, or undefined.
func (vm *VM) ownGetter(holder uint32, prop string) value.Value {
	key, err := vm.internPropKey(prop)
	if err != nil {
		return value.Undefined
	}
	cell, off, flags, found := vm.ownEntry(holder, key)
	if !found || flags&value.PropAccessor == 0 {
		return value.Undefined
	}
	return vm.accessorGetter(vm.entryRaw(cell, off).Ref())
}

// globalProtoRef is "C.prototype" read off the global C, or the global C itself for a name without
// ".prototype" (Math), 0 when it is not an object.
func (vm *VM) globalProtoRef(name string) (uint32, error) {
	switch name {
	case "%ArrayIteratorPrototype%":
		return vm.arrayIterProto, nil
	case "%StringIteratorPrototype%":
		return vm.stringIterProto, nil
	case "%MapIteratorPrototype%":
		return vm.mapIterProto, nil
	case "%SetIteratorPrototype%":
		return vm.setIterProto, nil
	case "%RegExpStringIteratorPrototype%":
		return vm.regexpStringIterProto, nil
	case "%GeneratorPrototype%":
		return vm.generatorProto, nil
	case "%AsyncIteratorPrototype%":
		return vm.asyncIteratorProto, nil
	}
	ctor, proto := strings.CutSuffix(name, ".prototype")
	if ctor == "%TypedArray%" {
		if proto {
			return vm.typedArrayProto, nil
		}
		return vm.typedArrayCtor, nil
	}
	c, err := vm.getMember(vm.GlobalThis().Ref(), ctor)
	if err != nil || !c.IsObjectLike() {
		return 0, err
	}
	if !proto {
		return c.Ref(), nil
	}
	p, err := vm.getMember(c.Ref(), "prototype")
	if err != nil || !p.IsObjectLike() {
		return 0, err
	}
	return p.Ref(), nil
}

// publishFoldTable copies vm.foldMethodRefs into module 0's const-pool cell, where the LOWERED
// arms read them (native code cannot reach a Go field). Mirrors publishForOfTable.
func (vm *VM) publishFoldTable() error {
	cellRef := vm.installTableCell((*bytecode.Artifact).IntrinsicFoldTableConst)
	if cellRef == 0 {
		return nil
	}
	for i := 0; i < bytecode.FoldTableSlots(); i++ {
		vm.mem.WriteU32(cellRef, i*4, vm.foldRef(i))
	}
	return nil
}

// builtinFold backs OpBuiltinFold in the register VM — the generic arm, one for the whole table.
// Over the ordinary method-call frame [this, fn, args…]: `fn` is the resolved method R[base+1] (read
// the normal inline-IC way), `this` the receiver, `args` the row's fixed argument list.
//
// Guard 0, shared by every row: fn is STILL the intrinsic the row registered. Past that each row's
// own predicate decides; ANY refusal runs the REAL call fn(args…) with this=receiver, which is what
// makes a monkeypatched method, a subclass/proxy receiver, a frozen object and an exotic argument
// all behave exactly as they do without the fold.
//
// A site whose row has a Next arm (bytecode.FoldArms) tries each arm's guard 0 in chain order; at
// most one can match, since each compares against a different intrinsic.
func (vm *VM) builtinFold(this, fn value.Value, args []value.Value, id int) (value.Value, error) {
	for _, arm := range bytecode.FoldArms(id) {
		if v, ok := vm.builtinFoldArm(this, fn, args, arm); ok {
			return v, nil
		}
	}
	return vm.Call(fn, this, args)
}

// builtinFoldArm runs ONE row's guard 0 and fast path: (result, true) when the row answers, and
// (_, false) — refuse — otherwise.
func (vm *VM) builtinFoldArm(this, fn value.Value, args []value.Value, id int) (value.Value, bool) {
	if ref := vm.foldRef(bytecode.FoldRefSlot(id, 0)); ref != 0 && fn.IsFunction() && fn.Ref() == ref {
		switch id {
		case bytecode.FoldArrayPop:
			if v, ok := vm.arrayPopFold(this); ok {
				return v, true
			}
		case bytecode.FoldObjectHasOwn:
			if v, ok := vm.hasOwnFold(this, args[0]); ok {
				return v, true
			}
		case bytecode.FoldStringSlice:
			if v, ok := vm.stringSliceFold(this, args[0], args[1]); ok {
				return v, true
			}
		case bytecode.FoldStringIndexOf:
			if v, ok := vm.stringIndexOfFold(this, args[0]); ok {
				return v, true
			}
		case bytecode.FoldStringIndexOf2:
			if v, ok := vm.stringIndexOf2Fold(this, args[0], args[1]); ok {
				return v, true
			}
		case bytecode.FoldArrayShift:
			if v, ok := vm.arrayShiftFold(this); ok {
				return v, true
			}
		case bytecode.FoldMapGet:
			if v, ok := vm.mapGetFold(this, args[0]); ok {
				return v, true
			}
		case bytecode.FoldMapHas:
			if v, ok := vm.mapHasFold(this, args[0]); ok {
				return v, true
			}
		case bytecode.FoldMapSet:
			if v, ok := vm.mapSetFold(this, args[0], args[1]); ok {
				return v, true
			}
		case bytecode.FoldArraySlice:
			if v, ok := vm.arraySliceFold(this, args[0], args[1]); ok {
				return v, true
			}
		case bytecode.FoldArrayIndexOf:
			if v, ok := vm.arrayIndexOfFold(this, args[0]); ok {
				return v, true
			}
		}
	}
	return value.Undefined, false
}

// ── row: Array.prototype.pop() ───────────────────────────────────────────────────────────────────

// arrayPopFold is the `arr.pop()` row's fast path: it returns (last element, true) when the call is
// exactly "read slot[length-1], remove it, set length to length-1" with no host dispatch, no
// prototype walk and no property delete, and (_, false) when anything about the receiver makes that
// untrue — in which case the caller runs the real hostArrayPop.
//
// ACCEPTS, and the proof for each term (the emitter's guard chain is these, in this order):
//
//	a. `this` is a KindObject whose [[internal]] cell exists and is a value.TagElements cell whose
//	   FORMAT is either 16-byte tagged (ElemFmtPacked/Holey) or 8-byte packed DOUBLE
//	   (ElemFmtDouble/DoubleHoley) — the mask is value.ElemTagMaskStride, so a dict (TagArrayDict)
//	   array, a typed array, a Proxy, a mapped `arguments`, a plain object and an ElemFmtInt32 cell
//	   all fail it. That makes the receiver a genuine dense array, which is what lets `length` be the
//	   elements header rather than an ordinary property and makes idxGet/idxDelete dense operations.
//	b. NO own named entry at all (ObjCountOff == 0). hostArrayPop ends in Set(O,"length",len-1,true),
//	   which for an array is ArraySetLength → vm.arrayShrinkTo, and arrayShrinkTo does two things
//	   this fast path does not: it scans the object's named entries for a non-configurable canonical
//	   INDEX in [newLen, oldLen) that would BLOCK the shrink, and it then deletes every named index
//	   property >= the achieved length. count==0 makes both provably empty.
//
//	   THIS ONE IS A CONSERVATISM, NOT A PROVEN NECESSITY, and the ablation says so: deleting it
//	   turns NO row of the tier battery red. The argument that it cannot bite is that index len-1 was
//	   already proved a PRESENT DENSE slot (term e), so it cannot simultaneously be a named entry, and
//	   a named index entry at idx >= length cannot exist because every producer of one extends length
//	   past it (setArrayElem, defineOwnProperty) and every truncation deletes it. That argument rests
//	   on an enumeration of producers rather than on a local invariant, so the guard stays until the
//	   enumeration is audited — one load, one compare, and it makes the rest of this proof local.
//	   It is deliberately stronger than value.ObjHasIndexedEntry: that bit's only producer is the VM's
//	   named-entry choke point, and trusting it on an ARBITRARY receiver is unsound. Relaxing to the bit
//	   would let an array carrying an ordinary `a.foo` keep the fold, and needs its own audit.
//	c. The array's "length" is WRITABLE (value.ArrayLengthNonWritable clear). A frozen array fails
//	   here, and its real pop throws the TypeError setSeqLengthThrow raises.
//	d. length > 0. A length-0 array's real pop returns undefined AND re-Sets length to 0 (observable
//	   on a non-writable length), so it is refused rather than short-circuited.
//	e. 16-byte only: length <= cap, so slot[length-1] is inside the dense region, and that slot's
//	   kind is neither KindMissing (a hole — the real pop would consult the prototype chain) nor
//	   KindElemDesc (an attributed/accessor element — its delete can be REFUSED, which is how a
//	   SEALED array presents: Object.seal promotes every present slot via defineElem). A packed cell
//	   needs neither test: it has no hole encoding and no attributed slots, and its invariant is
//	   length <= cap already (see lowerGetIndex's PACKED bound note).
//
// REFUSES (→ the real hostArrayPop, with the same receiver, which is bit-identical in every case):
// a monkeypatched or subclass-shadowed `pop`; a non-object receiver; an array-LIKE (`{length:2,…}`);
// a sparse/dict array; a typed array; a Proxy; `arguments`; an ElemFmtInt32 cell; an array carrying
// ANY named own property; a non-writable length (frozen); an empty array; a hole or an attributed
// (sealed/accessor) top slot; a length past cap.
//
// NOT REFUSED, deliberately: a SUBCLASS receiver (`class L extends Array`). pop performs no
// prototype walk — the element read is an own dense read, the delete is an own dense delete, and
// `length` is the array exotic's own header — so an inherited indexed property cannot intervene. It
// is exactly the opposite of `arr.push(x)`, whose store runs OrdinarySet and therefore needs
// lowerArrayPush's whole pristine-chain guard 7. The fold's guard 0 still requires the RESOLVED
// method to be %Array.prototype.pop%, so a subclass that overrides pop refuses.
//
// THE TAIL IS ABANDONED BY STAMPING A HOLE, NOT BY SHRINKING CAP. arrayShrinkTo writes cap down
// to the new length in the same operation, because INV-READ says a dense slot in
// [0,cap) whose kind is neither Hole nor ElemDesc always sits below length — the lowered
// GetIndex/SetIndex fast paths emit NO length check. Stamping slot[length-1] Hole satisfies exactly
// the same invariant and leaves the capacity in place, which is the state an array is already in
// after any push with slack — and it is what lets a pop/push refill loop reuse the slot instead of
// paying a growth service exit per push. A packed cell has no kind lane and no hole representation,
// so there the LENGTH alone is the presence rule (vm.densePresent) and nothing needs stamping.
//
// A CONSEQUENCE: because the fold never routes through vm.setElemAt(value.Hole), `a.pop()` is not a PRODUCER of value.ElemFmtHoleyBit and does not UNPACK an 8-byte cell. That is accurate: the bit means "may hold a non-plain-number in [0, length)", and after a fold-pop the length excludes the vacated slot. All three tiers agree (this arm skips setElemAt too); a length EXTENSION back over the slack still unpacks and marks, and every later writer still marks. TestBuiltinFoldArrayPopTiers' pop_then_*_hot rows are the packed-collapse teeth.
func (vm *VM) arrayPopFold(this value.Value) (value.Value, bool) {
	if this.Kind != value.KindObject {
		return value.Undefined, false
	}
	objRef := this.Ref()
	elems := vm.objInternal(objRef)
	if elems == 0 || vm.mem.Cell(mem.Ref(elems)).Tag != value.TagElements {
		return value.Undefined, false
	}
	fmtCode := vm.elemFmt(elems)
	packed := false
	switch fmtCode &^ value.ElemFmtHoleyBit {
	case value.ElemFmtPacked: // 16-byte tagged (packed or holey)
	case value.ElemFmtDouble: // 8-byte raw f64 payloads
		packed = true
	default: // ElemFmtInt32 and anything unrecognized
		return value.Undefined, false
	}
	if vm.readU32(objRef, value.ObjCountOff) != 0 {
		return value.Undefined, false
	}
	if vm.readU32(elems, value.ElemFlagsOff)&value.ArrayLengthNonWritable != 0 {
		return value.Undefined, false
	}
	length := vm.readU32(elems, value.ElemLengthOff)
	if length == 0 {
		return value.Undefined, false
	}
	idx := length - 1
	if packed {
		v := value.Value{Kind: value.KindNumber, Payload: vm.elem8(elems, idx)} // exactly rawSlot's packed-double read
		vm.writeElemLenRaw(elems, idx)
		return v, true
	}
	if length > vm.readU32(elems, value.ElemCapOff) {
		return value.Undefined, false
	}
	slot := value.FromPair(vm.mem.ReadSlot(elemAddr(elems, idx)))
	if slot.IsMissing() || slot.IsElemDesc() {
		return value.Undefined, false
	}
	vm.mem.WriteSlot(elemAddr(elems, idx), value.Hole.Pair()) // INV-READ: the abandoned slot is a hole
	vm.writeElemLenRaw(elems, idx)
	return slot, true
}

// writeElemLenRaw sets an elements cell's live length with no other bookkeeping — the one write the
// pop row performs on the header. Plain WriteU32 rather than vm.writeU32: the length is a COUNT, not
// a ref, so there is nothing for mem.Barrier to re-trace (growElemLength writes it the same way).
func (vm *VM) writeElemLenRaw(elemsRef, n uint32) {
	vm.mem.WriteU32(mem.Ref(elemsRef), value.ElemLengthOff, n)
}

// ── row: Object.prototype.hasOwnProperty(k) ──────────────────────────────────────────────────────

// hasOwnFold is the `o.hasOwnProperty(k)` row's fast path. It returns (true, true) when k is
// provably an own property of o, and (_, false) otherwise — INCLUDING when k is provably absent.
//
// ONLY THE POSITIVE ANSWER IS CONCLUSIVE, and that is the whole design. Property names compare by
// CANONICAL INTERNED REF (vm.internPropKey: the same text always yields the same pinned cell, which
// is what makes the property ICs a u32 compare). A runtime-built string — `"k"+i` — is a DIFFERENT
// cell with the same bytes, so a ref scan that misses cannot distinguish "absent" from "present
// under a non-canonical ref". A ref MATCH, on the other hand, means literally the same cell, hence
// the same key, hence a genuine own property. So a hit answers `true` and every miss refuses to the
// real hostHasOwnProperty, which interns and answers properly. String LITERALS are interned at
// buildConsts, so the common `o.hasOwnProperty("a")` hits.
//
// ACCEPTS:
//
//	a. `this` is a KindObject with NO internal cell (ObjInternalOff == 0). That is the plain-object
//	   test, and it is what excludes — in one load — a Proxy (TagProxy internal, whose
//	   getOwnPropertyDescriptor trap can answer anything and whose revoked form throws), an array
//	   (dense/dict: `length` and canonical indices are exotic own keys), a typed array, a boxed
//	   String wrapper (indexed chars + length), a function (whose lazy prototype/caller/arguments
//	   tail does not exist until vm.ownEntry materializes it — and whose cell has only
//	   value.FuncDirectProps inline slots, so the scan below would read past it), and every other
//	   exotic hostHasOwnProperty special-cases before it reaches the entry chain.
//	b. `this` is not a Module Namespace (value.ObjModuleNamespace clear). A namespace's
//	   nsOwnPropertyGuard can THROW a ReferenceError for an export still in TDZ, and a DEFERRED one
//	   evaluates its module on the first non-symbol-like key — neither is a property scan.
//	c. the argument is a KindString. A Symbol, a Number (ToPropertyKey stringifies: `o[1]`), an
//	   object with a toString/@@toPrimitive (user code, observable) all refuse.
//	d. a direct-block entry in [0, min(count, the cell's direct capacity)) whose name ref == the
//	   argument's ref, with value.PropDeleted and value.PropPrivate both clear. The bound is
//	   forEachEntry's own: count is the live entry count across the whole chain, so when it is below
//	   the capacity the direct block holds every live entry densely, and when it is at or above, all
//	   direct slots are live. PropPrivate is skipped because a private element is not a property and
//	   an ordinary entry under the same key ref may follow it (vm.ownEntryOf's skip-and-continue);
//	   refusing is the sound answer for both flags.
//
// An ACCESSOR own property is a hit, unlike a property READ: HasOwnProperty is
// `[[GetOwnProperty]] is not undefined` and never invokes the getter.
//
// REFUSES: any non-object receiver (a primitive that ToObject would box), an array/typed
// array/Proxy/function/wrapper/namespace receiver, a non-string key, a key not found in the direct
// block (absent, past the direct block, non-canonical, or symbol-keyed), and a matching entry that
// is a tombstone or a private element.
func (vm *VM) hasOwnFold(this, k value.Value) (value.Value, bool) {
	if this.Kind != value.KindObject || k.Kind != value.KindString {
		return value.Undefined, false
	}
	objRef := this.Ref()
	if vm.objInternal(objRef) != 0 {
		return value.Undefined, false
	}
	if vm.readU32(objRef, value.ObjFlagsOff)&value.ObjModuleNamespace != 0 {
		return value.Undefined, false
	}
	keyRef := k.Ref()
	n := min(vm.readU32(objRef, value.ObjCountOff), uint32(vm.directCap(objRef)))
	for j := uint32(0); j < n; j++ {
		eOff := value.ObjEntriesOff + int(j)*value.PropEntrySize
		if vm.readU32(objRef, eOff+value.PropNameOff) != keyRef {
			continue
		}
		if vm.readU32(objRef, eOff+value.PropFlagsOff)&(value.PropDeleted|value.PropPrivate) != 0 {
			return value.Undefined, false // a tombstone / a private element: let the real call decide
		}
		return value.True, true
	}
	return value.Undefined, false
}

// ── row: String.prototype.slice(a, b) ────────────────────────────────────────────────────────────

// stringSliceFold is the `s.slice(a,b)` row's fast path: it returns (a fresh flat string of the
// receiver's bytes [a,b), true) when the call equals a byte-range copy, and (_, false) when anything
// about the receiver or the indices makes that untrue — in which case the caller runs the real
// hostStringSlice, which performs the full spec clamp.
//
// THE WHOLE ROW RESTS ON ONE EQUIVALENCE: for an ALL-ASCII flat cell, a WTF-8 BYTE offset IS a
// UTF-16 code-unit offset (value.StrAsciiYes is exactly that claim, memoised per cell by
// stringAsciiState). Without it `slice` has to decode the receiver to units to find where unit a
// starts, which is the whole-string walk this row exists to delete. A non-ASCII receiver therefore
// refuses — it does not "clamp differently", it is a different index space.
//
// ACCEPTS, and the proof for each term (the emitter's guard chain is these, in this order):
//
//	a. `this` is a KindString — a PRIMITIVE string. A boxed `new String("x")` is a KindObject, whose
//	   real slice runs ToString(this) through the wrapper; it refuses here.
//	b. the string cell resolves to a FLAT (value.TagString) cell. flattenStr materialises a rope
//	   in this arm (the bytecode tier may allocate); the EMITTER instead refuses a never-flattened
//	   cons, because a lowered arm cannot run the rope walk — and that refusal reaches this same
//	   hostStringSlice, which flattens and ARMS the cell, so the loop's next iteration folds.
//	c. the flat cell's Aux ASCII state == value.StrAsciiYes (see the equivalence above).
//	d. BOTH arguments are KindNumber holding a CANONICAL u32 — the uint32/float64 round trip rejects
//	   a negative, a fractional, a >=2^32 and a NaN index. Those are precisely the inputs whose spec
//	   answer is a CLAMP (relativeIndex: a negative index counts from the end, +-Inf saturates, NaN
//	   is 0), so they go to the real call rather than being re-derived here.
//	e. a <= b <= len. Everything outside that is again a clamp (`start > end` collapses to an empty
//	   result, `b > len` saturates) and is the real call's job. a == b IS accepted: the result is a
//	   fresh zero-length flat cell, which is what hostStringSlice's own AllocString("") produces —
//	   string identity is by CONTENT everywhere in the engine (OpStrEq / strictEquals compare bytes;
//	   only PROPERTY KEYS are canonical refs, and a key is interned at the point of use), so a
//	   non-canonical empty cell is indistinguishable.
//
// REFUSES (→ the real hostStringSlice, with the same receiver and arguments, which is bit-identical
// in every case): a monkeypatched or own-shadowed `slice`; a non-string receiver (a boxed String, a
// number, an array — `arr.slice(a,b)` matches this row's NAME and ARITY at the call site and is
// caught by guard 0's intrinsic-identity compare, then again here); a non-ASCII receiver; an
// unflattened rope (emitter only); a non-Number, negative, fractional, huge or NaN index; a start
// past the end; an end past the length; a heap with no room for the result cell (emitter only).
//
// THE RESULT IS BORN value.StrAsciiYes, not Unknown. A byte range of an all-ASCII cell is
// all-ASCII, so the tri-state's answer is already PROVED here and memoising it costs one store —
// which is what lets `s.slice(a,b).charCodeAt(0)` and a second slice of the result fold on their
// FIRST call instead of paying an arming scan. The emitter writes the same Aux in the same word as
// the cell tag, so both tiers produce byte-identical cells.
func (vm *VM) stringSliceFold(this, a, b value.Value) (value.Value, bool) {
	if this.Kind != value.KindString || a.Kind != value.KindNumber || b.Kind != value.KindNumber {
		return value.Undefined, false
	}
	flat, err := vm.flattenStr(this.Ref())
	if err != nil || vm.stringAsciiState(flat) != value.StrAsciiYes {
		return value.Undefined, false
	}
	af, bf := a.Number(), b.Number()
	ua, ub := uint32(af), uint32(bf)
	if float64(ua) != af || float64(ub) != bf {
		return value.Undefined, false
	}
	if ua > ub || ub > vm.readU32(flat, 0) { // ASCII byte-len == UTF-16 unit-len
		return value.Undefined, false
	}
	n := ub - ua
	out, aerr := vm.mem.AllocStringN(tagString, n, n)
	if aerr != nil {
		return value.Undefined, false // no room: the real call allocates properly (and may collect)
	}
	// Both Body views are taken AFTER the allocation: AllocStringN may grow the arena, which
	// invalidates any slice taken before it.
	copy(vm.mem.Body(out)[mem.StringHeaderSize:],
		vm.mem.Body(mem.Ref(flat))[mem.StringHeaderSize+int(ua):mem.StringHeaderSize+int(ub)])
	h := vm.mem.Cell(out)
	h.Aux = (h.Aux &^ value.StrAsciiMask) | value.StrAsciiYes
	return value.NewString(uint32(out)), true
}

// ── row: String.prototype.indexOf(needle) ────────────────────────────────────────────────────────

// stringIndexOfFold is the `s.indexOf(n)` row's fast path: it returns (the first code-unit index at
// which n occurs in s, or -1, true) when the call equals a BYTE scan, and (_, false) otherwise — in
// which case the caller runs the real hostStringIndexOf.
//
// It rests on the same equivalence as the slice row and needs it on BOTH operands: for an all-ASCII
// flat cell a WTF-8 byte offset is a UTF-16 code-unit offset, so a byte-for-byte match at byte i is
// a code-unit match at unit i, and the returned index needs no translation. An ASCII haystack with a
// NON-ASCII needle has a known answer (-1: a non-ASCII needle contains a byte >= 0x80 which an ASCII
// haystack does not have — strView.indexOf says exactly that), but it is left to the real call
// anyway, because the emitter's byte loop would have to special-case it and a wrong needle is not
// the hot shape.
//
// ACCEPTS (the emitter's guard chain is these, in this order):
//
//	a. `this` is a KindString whose cell resolves to a FLAT value.TagString cell with
//	   value.StrAsciiYes. (This arm flattens a rope; the emitter refuses one and the refusal ARMS it
//	   — see resolveFlat's note.)
//	b. the argument is a KindString that resolves the same way. A Number, `undefined`, `null` or an
//	   object all take the real call, whose ToString is observable for the last of them.
//	c. the needle is NON-EMPTY. An empty needle's answer is min(position, length) = 0, which is a
//	   different computation, not a scan; the real call has it.
//	d. needle length <= haystack length. Above it the answer is -1, but the scan's loop bound
//	   `hlen - nlen` would underflow, so it is a guard rather than a branch.
//
// REFUSES (→ the real hostStringIndexOf, same receiver and argument): a monkeypatched or
// own-shadowed `indexOf`; a non-string receiver (a boxed String, a number, an ARRAY — `a.indexOf(x)`
// matches this row's name and arity at the call site and is caught by guard 0's intrinsic compare);
// a non-string needle; a non-ASCII receiver or needle; an unflattened rope on either side (emitter
// only); an empty needle; a needle longer than the receiver.
//
// THE TWO TIERS RUN DIFFERENT ALGORITHMS ON PURPOSE. This arm calls strings.Index (Rabin-Karp with
// an architecture-tuned prefilter); the emitter runs the naive nested byte loop, because a lowered
// arm has no such library and the shapes this row targets have short needles. They are twins in
// their GUARDS, which is what the accept set is, and they are required to agree in their ANSWER,
// which "the first index at which needle occurs" pins exactly — not in how they find it.
func (vm *VM) stringIndexOfFold(this, needle value.Value) (value.Value, bool) {
	if this.Kind != value.KindString || needle.Kind != value.KindString {
		return value.Undefined, false
	}
	hay, herr := vm.flattenStr(this.Ref())
	if herr != nil || vm.stringAsciiState(hay) != value.StrAsciiYes {
		return value.Undefined, false
	}
	ndl, nerr := vm.flattenStr(needle.Ref())
	if nerr != nil || vm.stringAsciiState(ndl) != value.StrAsciiYes {
		return value.Undefined, false
	}
	nlen := vm.readU32(ndl, 0)
	if nlen == 0 || nlen > vm.readU32(hay, 0) {
		return value.Undefined, false
	}
	// Both views are taken after the last possible allocation (the two flattens), so neither can be
	// invalidated by an arena grow; strings.Index itself allocates nothing.
	return value.Number(float64(strings.Index(vm.mem.ViewString(mem.Ref(hay)), vm.mem.ViewString(mem.Ref(ndl))))), true
}

// stringIndexOf2Fold is `s.indexOf(n, from)`: stringIndexOfFold's accept set plus a Number `from`
// that is a canonical u32 (no clamping case: negative, fractional, NaN and >= 2^32 refuse). A `from`
// past the last viable offset answers -1, exactly as the scan's bound does in the lowered arm.
func (vm *VM) stringIndexOf2Fold(this, needle, from value.Value) (value.Value, bool) {
	if from.Kind != value.KindNumber {
		return value.Undefined, false
	}
	f := from.Number()
	if f < 0 || f >= 4294967296 || f != float64(uint32(f)) {
		return value.Undefined, false
	}
	if this.Kind != value.KindString || needle.Kind != value.KindString {
		return value.Undefined, false
	}
	hay, herr := vm.flattenStr(this.Ref())
	if herr != nil || vm.stringAsciiState(hay) != value.StrAsciiYes {
		return value.Undefined, false
	}
	ndl, nerr := vm.flattenStr(needle.Ref())
	if nerr != nil || vm.stringAsciiState(ndl) != value.StrAsciiYes {
		return value.Undefined, false
	}
	hlen, nlen := vm.readU32(hay, 0), vm.readU32(ndl, 0)
	if nlen == 0 || nlen > hlen {
		return value.Undefined, false
	}
	start := uint32(f)
	if start > hlen-nlen {
		return value.Number(-1), true
	}
	i := strings.Index(vm.mem.ViewString(mem.Ref(hay))[start:], vm.mem.ViewString(mem.Ref(ndl)))
	if i < 0 {
		return value.Number(-1), true
	}
	return value.Number(float64(int(start) + i)), true
}

// ── row: Array.prototype.shift() ─────────────────────────────────────────────────────────────────

// arrayShiftFold is the `arr.shift()` row's fast path — pop's sibling at the OTHER end, and the
// table's first BULK operation: it returns (the first element, true) when the call is exactly "read
// slot[0], move slots [1,len) down one, set length to len-1", and (_, false) otherwise, in which case
// the caller runs the real hostArrayShift.
//
// ITS FORMAT GATE IS STRICTLY STRONGER THAN pop's, and the reason is the word BULK. hostArrayShift
// is a LOOP of observable steps — per index i in [1,len) it does HasProperty(O,i), Get(O,i),
// Set(O,i-1,v) or Delete(O,i-1) — so replacing it with a memory move is only sound if EVERY one of
// those steps is provably the trivial one for EVERY index, not just for the one slot pop touches.
// Two things break it, and neither is visible from the stride gate pop uses (value.ElemTagMaskStride,
// which admits the HOLEY tagged code):
//
//   - A HOLE anywhere in [0,len). HasProperty is a PROTOTYPE-CHAIN question, so `Array.prototype[1]`
//     makes a hole at index 1 read back as "P" and the shift writes "P" to index 0, where a memory
//     move writes the hole. (The battery's `shift_proto_index` row is exactly this, and node agrees
//     with the spec, not with the move.) A hole at index 0 is worse: `first` itself comes from the
//     prototype.
//   - A value.KindElemDesc (attributed/accessor) slot anywhere in [0,len). Its Get INVOKES a getter
//     — user code, in the middle of the move — and its Delete can be REFUSED, which is how a SEALED
//     array presents and why hostArrayShift THROWS there.
//
// value.ElemFmtPacked (code 0) and value.ElemFmtDouble (code 2) each mean "every slot in [0, length)
// is a plain KindNumber", which rules out both by definition; value.ElemTagMaskCode is the mask that
// keeps the HOLEY BIT so those two codes can be demanded EXACTLY. Widening to the holey tagged code
// is a real increment — it needs a separate SCAN pass over [0,len) before the move, because a
// refusal discovered mid-move has already mutated the array — and it is deliberately not taken here.
//
// AND THAT IS ALSO WHY NO WRITE BARRIER IS NEEDED. Every moved word is a plain number, so the move
// stores no ref, so it cannot create the tenured→young edge mem.Barrier exists for. (Even for a
// hypothetical ref-moving version the argument would hold — an intra-cell move leaves the cell's
// outgoing ref SET a subset of what it already was — but this row does not have to rely on that.)
//
// ACCEPTS, term by term (the emitter's guard chain is these, in this order):
//
//	a. `this` is a KindObject whose [[internal]] is a value.TagElements cell — a genuine dense array,
//	   not a dict/sparse array, a typed array, a Proxy, a mapped `arguments` or a plain object.
//	b. that cell's format code is EXACTLY value.ElemFmtPacked or value.ElemFmtDouble (see above).
//	c. NO own named entry (ObjCountOff == 0) — pop's term (b) verbatim: it makes arrayShrinkTo's
//	   blocking-index scan and its index-property deletion provably empty.
//	d. the array's "length" is WRITABLE — a frozen array's real shift THROWS.
//	e. length != 0. An empty array's real shift returns undefined AND re-Sets length to 0.
//	f. length <= cap, so slots [0,length) are all inside the dense region. pop takes this only on its
//	   16-byte arm; a BULK WRITE takes it on both, because a bad bound here corrupts the heap rather
//	   than returning one wrong element.
//
// REFUSES (→ the real hostArrayShift, same receiver): a monkeypatched or subclass-shadowed `shift`;
// a non-object receiver; an array-LIKE; a sparse/dict array; a typed array; a Proxy; `arguments`; an
// value.ElemFmtInt32 or value.ElemFmtHoley cell — which is what an array holding a STRING, an
// OBJECT, a hole or a sealed/accessor slot is; an array carrying any named own property; a frozen
// array; an empty array; a length past cap.
//
// NOT REFUSED, deliberately: a SUBCLASS receiver, for pop's reason — the element read, the moves
// and the length write are all own dense operations, so no inherited indexed property can intervene,
// and guard 0 still requires the RESOLVED method to be %Array.prototype.shift%.
//
// THE VACATED TOP SLOT IS STAMPED A HOLE on the 16-byte arm, exactly as pop does and for the same
// INV-READ reason: after the move slot[len-1] holds a DUPLICATE of the last element and
// would read back through a lowered GetIndex, which emits no length check. Stamping it Hole restores
// "a dense slot in [0,cap) that is neither Hole nor ElemDesc sits below length" without shrinking
// cap, so a shift/push refill loop keeps its capacity. The 8-byte arm needs no stamp: a packed cell's
// presence rule is `idx < length` (vm.densePresent) and there is no kind lane to stamp. Neither arm
// changes the format code — after the move every slot in [0, len-1) is still a plain number.
func (vm *VM) arrayShiftFold(this value.Value) (value.Value, bool) {
	if this.Kind != value.KindObject {
		return value.Undefined, false
	}
	objRef := this.Ref()
	elems := vm.objInternal(objRef)
	if elems == 0 || vm.mem.Cell(mem.Ref(elems)).Tag != value.TagElements {
		return value.Undefined, false
	}
	packed8 := false
	switch vm.elemFmt(elems) { // EXACT codes — the holey tagged code is NOT admitted (see above)
	case value.ElemFmtPacked: // 16-byte tagged, every live slot a plain KindNumber
	case value.ElemFmtDouble: // 8-byte raw f64 payloads
		packed8 = true
	default:
		return value.Undefined, false
	}
	if vm.readU32(objRef, value.ObjCountOff) != 0 {
		return value.Undefined, false
	}
	if vm.readU32(elems, value.ElemFlagsOff)&value.ArrayLengthNonWritable != 0 {
		return value.Undefined, false
	}
	length := vm.readU32(elems, value.ElemLengthOff)
	if length == 0 || length > vm.readU32(elems, value.ElemCapOff) {
		return value.Undefined, false
	}
	if packed8 {
		first := value.Value{Kind: value.KindNumber, Payload: vm.elem8(elems, 0)} // exactly rawSlot's packed-double read
		for i := uint32(1); i < length; i++ {
			vm.setElem8(elems, i-1, vm.elem8(elems, i))
		}
		vm.writeElemLenRaw(elems, length-1)
		return first, true
	}
	first := value.FromPair(vm.mem.ReadSlot(elemAddr(elems, 0)))
	for i := uint32(1); i < length; i++ {
		vm.mem.WriteSlot(elemAddr(elems, i-1), vm.mem.ReadSlot(elemAddr(elems, i)))
	}
	vm.mem.WriteSlot(elemAddr(elems, length-1), value.Hole.Pair()) // INV-READ: the abandoned slot is a hole
	vm.writeElemLenRaw(elems, length-1)
	return first, true
}

// ── row: Map.prototype.get(k) / Map.prototype.has(k) ────────────────────────────────────────────────

// mapLookupFold is the `m.get(k)`/`m.has(k)` rows' shared guard + lookup — NUMBER KEYS ONLY. It
// returns the found data index (or value.HTEmpty, a CONCLUSIVE absence — Map.prototype.get/has never
// consult a prototype chain) and the table's geometry when the receiver is a genuine Map and key is a
// JS number, and ok=false — REFUSE to the real call — for anything else: a non-object receiver, a
// Map.prototype.get/has.call(x, k) whose x is not a genuine Map (a plain object, or a Set/WeakMap/
// WeakSet, each a distinct internal tag — value.TagMapTable's own doc), or a non-Number key. String
// keys are refused here too — they are out of scope for both rows; see the emitter's doc for why.
//
// Hashing/lookup are byte-for-byte vm.hashValue / vm.htFind / vm.sameValueZero — the SAME functions the
// non-folded path uses — so the fold does not special-case NaN or -0/+0 itself: a NaN key hashes to the
// fixed 0x7ff80000 bucket and matches any stored NaN (any bit pattern, by vm.sameValueZero's `x != x &&
// y != y`), and -0/+0 hash and compare equal. Reusing them, rather than re-deriving matching logic, is
// what guarantees the fold and the non-fold path read IDENTICAL tables.
func (vm *VM) mapLookupFold(this, key value.Value) (idx uint32, g htGeom, ok bool) {
	if this.Kind != value.KindObject || !key.IsNumber() {
		return 0, htGeom{}, false
	}
	internal := vm.objInternal(this.Ref())
	if internal == 0 || vm.mem.Cell(mem.Ref(internal)).Tag != value.TagMapTable {
		return 0, htGeom{}, false
	}
	g = vm.geometry(internal)
	return vm.htFind(g, normalizeKey(key)), g, true
}

// mapSetFold is `m.set(k, v)`'s fast path, compile.emitMapLookup(mapModeSet)'s twin: a Number k and
// a Number v over a genuine Map. A present key's value is overwritten; an absent key is appended by
// htInsert while the table has room (used < dataCap). A full table refuses, so growth (htGrow, which
// allocates) is the real call's, exactly as in the lowered arm. Answers the receiver.
func (vm *VM) mapSetFold(this, key, val value.Value) (value.Value, bool) {
	if !val.IsNumber() {
		return value.Undefined, false
	}
	i, g, ok := vm.mapLookupFold(this, key)
	if !ok {
		return value.Undefined, false
	}
	if i == value.HTEmpty && vm.readU32(g.Ref, value.HTUsedOff) == g.DataCap {
		return value.Undefined, false
	}
	if err := vm.htInsert(this.Ref(), normalizeKey(key), val); err != nil {
		return value.Undefined, false
	}
	return this, true
}

// mapGetFold is `m.get(k)`'s fast path: (the stored value, true) on a hit, (undefined, true) on a
// CONCLUSIVE miss (the key is genuinely absent), and (_, false) — refuse — when mapLookupFold refuses.
func (vm *VM) mapGetFold(this, key value.Value) (value.Value, bool) {
	i, g, ok := vm.mapLookupFold(this, key)
	if !ok {
		return value.Undefined, false
	}
	if i == value.HTEmpty {
		return value.Undefined, true
	}
	return vm.htValue(g.Ref, g.DataBase, g.Stride, i), true
}

// mapHasFold is `m.has(k)`'s fast path: (Boolean presence, true) whenever mapLookupFold can answer at
// all — a miss is presence=false, not a refusal — and (_, false) only when mapLookupFold refuses.
func (vm *VM) mapHasFold(this, key value.Value) (value.Value, bool) {
	i, _, ok := vm.mapLookupFold(this, key)
	if !ok {
		return value.Undefined, false
	}
	return boolVal(i != value.HTEmpty), true
}

// ── row: Array.prototype.slice(a, b) — the Array ARM of the `x.slice(a,b)` site ──────────────────────

// arraySliceFold is the `arr.slice(a,b)` arm's fast path: it returns (a fresh Array holding the
// receiver's elements [a,b), true) when the call is provably a plain copy of those slots, and
// (_, false) when anything makes that untrue — in which case the caller runs the real hostArraySlice.
//
// SPEC SLICE IS A LOOP OF OBSERVABLE STEPS, and every one of them has to be proved TRIVIAL, not
// merely likely (shift's lesson). hostArraySlice does, in order: LengthOfArrayLike(O);
// ToIntegerOrInfinity on both indices; ArraySpeciesCreate(O, count), which reads O.constructor and
// then C[@@species] — both user-patchable, both potentially getters; then per k in [start,end)
// HasProperty(O,k) (a PROTOTYPE question for a hole), Get(O,k) (a GETTER for an accessor element),
// CreateDataPropertyOrThrow(A,n,v); and finally Set(A,"length",n,true). The accept set below is
// exactly the set of receivers for which every one of those is a plain read or a fresh-object write:
//
//	a. `this` is a KindObject whose [[internal]] is a value.TagElements cell — a genuine dense array
//	   (IsArray is true, `length` is the elements header, index reads are dense reads), not a dict/
//	   sparse array, a typed array, a Proxy (IsArray looks THROUGH a proxy and every step is a trap),
//	   `arguments` or an array-like.
//	b. its format code is EXACTLY value.ElemFmtPacked, value.ElemFmtHoley or value.ElemFmtDouble
//	   (ElemFmtInt32 and anything unassigned refuse). Packed and Double mean every slot in [0,length)
//	   is a plain Number, so HasProperty/Get are trivially own data reads; Holey admits anything, so
//	   term (g) scans the copied range.
//	c. NO own named property (ObjCountOff == 0). That excludes an own "constructor" (which would
//	   decide the species) and any index held as a NAMED entry (an accessor/attributed index lives
//	   there with a holed dense slot).
//	d. [[Prototype]] is EXACTLY the recorded %Array.prototype% AND the CURRENT realm's
//	   (vm.arrayProto — HdrArrayProto on the lowered side). A subclass instance (`class A extends
//	   Array`) fails here, which is required: its species is A. The realm half makes the default
//	   species branch the one hostArraySlice itself takes (arraySpeciesCreate's `C == %Array%` →
//	   newArrayLen under vm.arrayProto) rather than the cross-realm one.
//	e. SPECIES IS THE DEFAULT, proved by reading, never by invoking — arraySpeciesDefaultFold:
//	   %Array.prototype%'s own "constructor" entry is still a data property holding %Array%, and
//	   %Array%'s own @@species entry is still an accessor whose getter is the built-in one (which
//	   returns its receiver, %Array%). With (c)+(d) that fixes O.constructor = %Array% and
//	   C[@@species] = %Array%, so ArraySpeciesCreate is ArrayCreate(count) and no user code runs.
//	f. BOTH indices are KindNumber holding a canonical u32 (the String slice row's canonU32 test —
//	   negative, fractional, >=2^32, NaN and every non-Number refuse), a <= b <= length <= cap. Every
//	   input outside that is a spec CLAMP, and clamping is the real call's job. a == b is accepted: an
//	   empty result.
//	g. 16-byte codes: no slot in [a,b) is KindMissing (a hole — HasProperty would walk the
//	   prototype, `Array.prototype[3]` shows through) or KindElemDesc (an attributed/accessor element —
//	   Get could run a getter; a frozen or sealed array presents this way, so it refuses here). Only
//	   the Holey code can fail it; the Packed code is scanned too because the emitter fuses the scan
//	   into its one 16-byte copy loop, and the twins run the same terms.
//
// The source's length being non-writable (a frozen array) is irrelevant on its own — slice never
// writes its receiver — but every element of a frozen array is a KindElemDesc and (g) refuses it.
//
// The RESULT is exactly what ArrayCreate(n) + n CreateDataProperty writes + Set(length) yields: an
// object cell with [[Prototype]] %Array.prototype% (the receiver's, proved = the current realm's by
// (d)), no named entries, and a fresh elements cell with length == cap == n. Each Value is copied
// VERBATIM — the source slot already holds exactly what Get would return — so a string/object result
// element is the SAME ref, not a copy. Set(A,"length",n) on a fresh array whose length is already n
// is a no-op.
//
// THE RESULT'S FORMAT CODE IS THE SOURCE'S, not hostArraySlice's. The real call builds its result
// through newArray's hole prefill, which marks every non-empty result ElemFmtHoley even when it holds
// nothing but numbers. The fold instead births Packed from Packed, Double from Double and Holey from
// Holey — each ACCURATE for the copied range (a sub-range of an all-number range is all-number),
// which is the direction a format code may always err in (value.ElemFmtHoley: a missed SET is
// unsound, a precise clear is not), and the same trade the pop row made and documented. Both tiers
// run this arm, so they agree on the code.
//
// REFUSES (→ the real hostArraySlice, same receiver and arguments): a monkeypatched or own-shadowed
// `slice`; a non-object receiver; a string (the String arm's); an array-like, `arguments`, a
// Proxy, a typed array, a dict/sparse array, an ElemFmtInt32 cell; an array carrying any named own
// property; a subclass instance or any receiver whose prototype is not the current realm's
// %Array.prototype%; a patched Array.prototype.constructor or Array[@@species] (value, accessor
// conversion, delete); a hole or attributed/accessor element in the copied range; a non-Number,
// negative, fractional, NaN, huge or out-of-range index; start > end; a length past cap; and an
// arena with no room for the two cells.
func (vm *VM) arraySliceFold(this, a, b value.Value) (value.Value, bool) {
	if this.Kind != value.KindObject || a.Kind != value.KindNumber || b.Kind != value.KindNumber {
		return value.Undefined, false
	}
	objRef := this.Ref()
	src := vm.objInternal(objRef) // a
	if src == 0 || vm.mem.Cell(mem.Ref(src)).Tag != value.TagElements {
		return value.Undefined, false
	}
	code := vm.elemFmt(src) // b
	switch code {
	case value.ElemFmtPacked, value.ElemFmtHoley, value.ElemFmtDouble:
	default:
		return value.Undefined, false
	}
	if vm.readU32(objRef, value.ObjCountOff) != 0 { // c
		return value.Undefined, false
	}
	proto := vm.readU32(objRef, value.ObjProtoOff) // d
	if proto == 0 || proto != vm.arrayProto ||
		proto != vm.foldRef(bytecode.FoldRefSlot(bytecode.FoldArraySlice, bytecode.SliceRefArrayProto)) {
		return value.Undefined, false
	}
	if !vm.arraySpeciesDefaultFold() { // e
		return value.Undefined, false
	}
	af, bf := a.Number(), b.Number() // f
	ua, ub := uint32(af), uint32(bf)
	if float64(ua) != af || float64(ub) != bf {
		return value.Undefined, false
	}
	length := vm.readU32(src, value.ElemLengthOff)
	if ua > ub || ub > length || length > vm.readU32(src, value.ElemCapOff) {
		return value.Undefined, false
	}
	if code != value.ElemFmtDouble { // g — both tagged codes, as the emitter's fused copy-scan does
		for i := ua; i < ub; i++ {
			if vm.foldInterrupted(i - ua) {
				return value.Undefined, false
			}
			if k := value.FromPair(vm.mem.ReadSlot(elemAddr(src, i))); k.IsMissing() || k.IsElemDesc() {
				return value.Undefined, false
			}
		}
	}
	n := ub - ua
	// Two cells, object then elements, exactly as newArrayCell allocates them; no room refuses (the
	// real call allocates properly and may collect). Neither Alloc collects, so `src` stays valid, and
	// a failed second Alloc leaves the first cell unreferenced, i.e. garbage for the next sweep.
	obj, err := vm.mem.Alloc(value.TagObject, value.ExoObjBodySize)
	if err != nil {
		return value.Undefined, false
	}
	dst, err := vm.mem.Alloc(value.TagElements, value.ElemBodySize(n))
	if err != nil {
		return value.Undefined, false
	}
	vm.writeU32(uint32(obj), value.ObjProtoOff, proto)
	vm.writeU32(uint32(dst), value.ElemLengthOff, n)
	vm.writeU32(uint32(dst), value.ElemCapOff, n)
	vm.setElemFmt(uint32(dst), code)
	if code == value.ElemFmtDouble {
		for i := uint32(0); i < n; i++ {
			if vm.foldInterrupted(i) {
				return value.Undefined, false
			}
			vm.setElem8(uint32(dst), i, vm.elem8(src, ua+i))
		}
	} else {
		// A free-list block can sit inside the tenured prefix, and the copied slots may hold young
		// refs: one Barrier covers the whole cell, as setElemAt's per-store one would.
		vm.mem.Barrier(dst)
		for i := uint32(0); i < n; i++ {
			if vm.foldInterrupted(i) {
				return value.Undefined, false
			}
			vm.mem.WriteSlot(elemAddr(uint32(dst), i), vm.mem.ReadSlot(elemAddr(src, ua+i)))
		}
	}
	vm.setObjInternal(uint32(obj), uint32(dst))
	return value.NewObject(uint32(obj)), true
}

// arraySpeciesDefaultFold is arraySliceFold's term (e): ArraySpeciesCreate(O, n) for a receiver that
// already passed (c)+(d) is provably ArrayCreate(n), decided by READING the two recorded entries and
// never by invoking anything. It is vm.mapReduceSpeciesPristine's question answered the way
// methodGuardResolveRow answers its own — at a RECORDED ADDRESS whose name, flags and value are all
// re-read, so a delete, a compaction that slides another entry into place, a reassignment and an
// accessor conversion all read as not-default:
//
//	S1. the entry recorded for %Array.prototype%.constructor still carries the "constructor" key,
//	S2. is a live DATA property (PropAccessor, PropDeleted, PropPrivate all clear),
//	S3. and holds exactly {KindFunction, %Array%};
//	S4. the entry recorded for %Array%[@@species] still carries the @@species key,
//	S5. is a live ACCESSOR (PropAccessor set; PropDeleted, PropPrivate clear),
//	S6. and its accessor cell's getter is exactly {KindFunction, the built-in species getter}.
//
// The built-in getter returns its receiver, so S4-S6 make C[@@species] === C === %Array%, the
// intrinsic of the realm (d) proved current: arraySpeciesCreate's shortcut branch. A zero row (the
// install could not record it) fails S1 here and guard 0 on the lowered side.
func (vm *VM) arraySpeciesDefaultFold() bool {
	ref := func(i int) uint32 { return vm.foldRef(bytecode.FoldRefSlot(bytecode.FoldArraySlice, i)) }
	ce := ref(bytecode.SliceRefCtorEntry)
	if ce == 0 || vm.readU32(ce, value.PropNameOff) != ref(bytecode.SliceRefCtorKey) { // S1
		return false
	}
	if vm.readU32(ce, value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted|value.PropPrivate) != 0 { // S2
		return false
	}
	cv := value.FromPair(vm.mem.ReadSlot(mem.Ref(ce) + mem.CellHeaderSize + value.PropValueOff))
	if cv.Kind != value.KindFunction || cv.Ref() != ref(bytecode.SliceRefArrayCtor) { // S3
		return false
	}
	se := ref(bytecode.SliceRefSpecEntry)
	if se == 0 || vm.readU32(se, value.PropNameOff) != ref(bytecode.SliceRefSpecKey) { // S4
		return false
	}
	if vm.readU32(se, value.PropFlagsOff)&(value.PropAccessor|value.PropDeleted|value.PropPrivate) != value.PropAccessor { // S5
		return false
	}
	acc := uint32(value.FromPair(vm.mem.ReadSlot(mem.Ref(se) + mem.CellHeaderSize + value.PropValueOff)).Payload)
	g := vm.accessorGetter(acc)
	return g.Kind == value.KindFunction && g.Ref() == ref(bytecode.SliceRefSpecGetter) // S6
}

// foldInterrupted is whether a row's loop, at step k of it, finds an interrupt requested: it reads
// the word every pollBlock steps. The row then refuses, and the real builtin, which polls, ends the
// call.
func (vm *VM) foldInterrupted(k uint32) bool {
	return k%pollBlock == 0 && k != 0 && vm.mem.InterruptRequested()
}

// ── row: Array.prototype.indexOf(x) ──────────────────────────────────────────────────────────────

// arrayIndexOfFold is the `a.indexOf(x)` row's fast path: (the first index k with a[k] === x, or -1,
// true) when every step of the spec loop is provably the trivial one, and (_, false) otherwise, in
// which case the caller runs the real hostArrayIndexOf.
//
// Spec indexOf with one argument is: O = ToObject(this); len = LengthOfArrayLike(O); for k in
// [0, len): if HasProperty(O, k) and IsStrictlyEqual(x, Get(O, k)) return k; return -1. Each of those
// steps is observable only through a proxy trap, a getter, a prototype lookup or a coercion, and the
// terms below rule every one out for the indices the scan visits:
//
//	a. `this` is a KindObject whose [[internal]] is a value.TagElements cell: a genuine dense array,
//	   so `length` is the elements header (no getter, no coercion) and there is no trap to run.
//	b. its format code is exactly value.ElemFmtPacked, value.ElemFmtHoley or value.ElemFmtDouble. An
//	   unrecognized code (value.ElemFmtInt32 today) refuses rather than being read at a guessed stride.
//	c. length <= cap, so every index below length is a dense slot; a sparse tail held as named
//	   properties is never skipped silently.
//	d. x is a KindNumber. IsStrictlyEqual(Number x, v) is then false for every non-Number v and the
//	   f64 `==` for a Number v — NaN matches nothing and +0 matches -0, exactly the IEEE compare. A
//	   string, object, BigInt or other x refuses (a string would need a content compare).
//	e. per slot visited on the 16-byte arm, in index order: a HOLE (KindMissing) or an attributed /
//	   accessor slot (KindElemDesc) REFUSES the whole call. A hole's HasProperty consults the
//	   prototype chain (`Array.prototype[3] = 8` makes index 3 match) and an ElemDesc's Get can run a
//	   getter. Slots AFTER the first match are never visited, by the spec or by this loop, so a hole
//	   there is irrelevant. The 8-byte arm has neither: a packed cell holds only plain Numbers below
//	   length (value.ElemFmtDouble).
//
// NOT required, deliberately: no own named property (ObjCountOff == 0). pop and shift keep it for
// the length WRITE they perform; indexOf writes nothing, and with (c) every index below length is a
// dense slot, which is where [[Get]] of an own index lands. Nor a %Array.prototype% [[Prototype]]: a
// subclass receiver reads its own elements the same way, and guard 0 still demands the RESOLVED
// method be %Array.prototype.indexOf%.
func (vm *VM) arrayIndexOfFold(this, x value.Value) (value.Value, bool) {
	if this.Kind != value.KindObject || x.Kind != value.KindNumber {
		return value.Undefined, false
	}
	src := vm.objInternal(this.Ref()) // a
	if src == 0 || vm.mem.Cell(mem.Ref(src)).Tag != value.TagElements {
		return value.Undefined, false
	}
	code := vm.elemFmt(src) // b
	switch code {
	case value.ElemFmtPacked, value.ElemFmtHoley, value.ElemFmtDouble:
	default:
		return value.Undefined, false
	}
	length := vm.readU32(src, value.ElemLengthOff)
	if length > vm.readU32(src, value.ElemCapOff) { // c
		return value.Undefined, false
	}
	want := x.Number() // d
	for k := uint32(0); k < length; k++ {
		if vm.foldInterrupted(k) {
			return value.Undefined, false
		}
		if code == value.ElemFmtDouble {
			if math.Float64frombits(vm.elem8(src, k)) == want {
				return value.Number(float64(k)), true
			}
			continue
		}
		v := value.FromPair(vm.mem.ReadSlot(elemAddr(src, k)))
		switch {
		case v.IsMissing() || v.IsElemDesc(): // e
			return value.Undefined, false
		case v.Kind == value.KindNumber && v.Number() == want:
			return value.Number(float64(k)), true
		}
	}
	return value.Number(-1), true
}
