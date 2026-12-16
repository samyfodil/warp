package runtime

// Array method-chain fusion: the `a.map(f).reduce(h, init)` deforestation fold (OpMapReduce).
//
// The unfused chain runs two host-service exits (map, then reduce), an ArraySpeciesCreate, one
// intermediate array allocation, n result stores + n re-reads, and a per-element 4-value argument
// slice inside reduce. The fold never builds the intermediate array OBJECT while preserving the exact
// observable behavior of the unfused chain.
//
// Soundness: TWO PASSES, NOT ONE LOOP. The unfused order is f(0),f(1),…,f(n-1) THEN h over the mapped
// results; a single fused loop would interleave them, an observable reorder if the callbacks have any
// mutually observable effect. mapReduceFused therefore runs pass 1 (every f left-to-right into a RAW
// Go scratch buffer, holes marked value.Missing) and pass 2 (reduce's h over the scratch exactly as
// hostArrayReduce does), preserving call order, call count, and the throw element/phase for arbitrary
// impure callbacks.
//
// The whole fold (both passes and every nested callback) runs under vm.hostCallDepth++ so GC is
// suppressed: the scratch buffer's Go-local refs are not GC roots, as in hostArrayMap.

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// captureMapReduceRefs pins the intrinsic identities the fusion guards against. Called at the tail of
// InstallBuiltins (after Array, its methods, and Symbol.species are all built). All four are plain VM
// fields — OpMapReduce is bytecode-tier only, so no const-pool table cell is needed.
func (vm *VM) captureMapReduceRefs() {
	if m, err := vm.getMember(vm.arrayProto, "map"); err == nil && m.IsFunction() {
		vm.arrayMapRef = m.Ref()
	}
	if r, err := vm.getMember(vm.arrayProto, "reduce"); err == nil && r.IsFunction() {
		vm.arrayReduceRef = r.Ref()
	}
	// The pristine species witnesses: %Array% (Array.prototype.constructor's current value) and its own
	// @@species built-in getter. The fold elides ArraySpeciesCreate only when both are unchanged.
	if c, err := vm.getMember(vm.arrayProto, "constructor"); err == nil && c.IsFunction() {
		vm.arrayCtorFold = c.Ref()
		if vm.symSpecies != 0 {
			if cell, off, flags, found := vm.ownEntry(c.Ref(), vm.symSpecies); found && flags&value.PropAccessor != 0 {
				if g := vm.accessorGetter(vm.entryPayload(cell, off)); g.IsFunction() {
					vm.arraySpeciesGetter = g.Ref()
				}
			}
		}
	}
}

// mapReduceFold backs OpMapReduce — the `a.map(f).reduce(h,init)` fold. Over the frame [a, fnMap, f, h,
// init]: `a` is the receiver, `fnMap` is the resolved a.map (R[base+1]), and f/h/init are the two callbacks
// and the reduce seed. When every guard holds it runs the two-pass deforestation (mapReduceFused) and
// reports folded; on ANY guard miss it does nothing, and the real chain the compiler emits after the op
// runs instead (a monkeypatched map/reduce, a species override, a non-array receiver, a non-foldable
// callback). The compiler emits OpMapReduce only when h AND init are syntactically effect-free-and-value-
// stable, so the up-front evaluation of all five operands cannot reorder relative to the spec's
// evaluate-h/init-after-map.
//
// frame runs the op, and mapAt and reduceAt are the chain's map and reduce calls: a pass's callbacks
// see their caller stand at the call it stands for.
func (vm *VM) mapReduceFold(frame mem.Ref, mapAt, reduceAt int32, a, fnMap, f, h, init value.Value) (v value.Value, folded bool, err error) {
	if !vm.mapReduceEligible(a, fnMap, f, h) {
		return value.Undefined, false, nil
	}
	internal := vm.objInternal(a.Ref())
	length := int64(vm.readU32(internal, value.ElemLengthOff)) // one length snapshot, like hostArrayMap's seqLen
	// Decline when the logical length outruns the dense storage. mapReduceFused sizes a scratch buffer
	// by `length` on the Go heap, where the arena cap does not reach, and `length` can vastly exceed what
	// the array holds (a 3-element array with `.length = 20000000` would allocate 20e6 x 16 B). The unfused
	// chain already clamps (`physCap := min(n, maxDenseElems)`).
	//
	// Declining rather than shrinking the buffer: both passes index scratch[i] for i in [0, length), and
	// clamping the loops to the dense cap would skip present sparse elements, which live in the named
	// entries and which iterGetPresent does find. The real chain runs on a decline, so it costs only the
	// deforestation.
	if cap := int64(vm.readU32(internal, value.ElemCapOff)); length > cap {
		return value.Undefined, false, nil
	}
	ipFrame, ip := vm.callIPFrame, vm.callIP
	v, err = vm.mapReduceFused(frame, mapAt, reduceAt, a.Ref(), length, f, h, init)
	vm.callIPFrame, vm.callIP = ipFrame, ip
	return v, true, err
}

// mapReduceEligible reports whether the exact deforestation fast path applies. The guard chain:
//
//  1. fnMap is a Function whose ref == %Array.prototype.map% (a monkeypatched / shadowed map → false).
//  2. a is a dense fast-elements array (TagElements) with a PRISTINE prototype chain
//     [a → %Array.prototype% → %Object.prototype% → null] and no inherited indexed property (pushChainClean).
//     This excludes a plain object, a sparse/dict array, a Proxy, a TypedArray, and a subclass instance.
//  3. The intermediate array's inherited .reduce is still %Array.prototype.reduce% (a monkeypatched
//     Array.prototype.reduce → false; the elided array would inherit the patched one).
//  4. SPECIES PRISTINE: a.constructor is still %Array% AND %Array%[@@species] is still its side-effect-free
//     built-in getter — otherwise ArraySpeciesCreate (which the fold elides) is observable.
//  5. f and h are plain strict-or-arrow JS functions that provably cannot observe the elided intermediate
//     array (callbackFoldable — see there).
func (vm *VM) mapReduceEligible(a, fnMap, f, h value.Value) bool {
	if vm.arrayMapRef == 0 || vm.arrayReduceRef == 0 {
		return false // builtins not installed
	}
	if !fnMap.IsFunction() || fnMap.Ref() != vm.arrayMapRef || !a.IsObject() {
		return false
	}
	aRef := a.Ref()
	internal := vm.objInternal(aRef)
	if internal == 0 || vm.mem.Cell(mem.Ref(internal)).Tag != value.TagElements || !vm.pushChainClean(aRef) {
		return false
	}
	// The intermediate array (a plain Array with %Array.prototype% as proto) would resolve .reduce to
	// %Array.prototype.reduce%; verify that intrinsic is unpatched. getMember on the proto reads a data
	// property (no getter runs).
	if rv, err := vm.getMember(vm.arrayProto, "reduce"); err != nil || !rv.IsFunction() || rv.Ref() != vm.arrayReduceRef {
		return false
	}
	if !vm.mapReduceSpeciesPristine(aRef) {
		return false
	}
	// map passes f exactly (element, index, a) — 3 args over the ORIGINAL a; reduce passes h exactly
	// (acc, mappedValue, index, INTERMEDIATE) — so h must not be able to observe its 4th arg (the elided
	// array). Both are held to ≤ 3 declared params + no arguments/rest/legacy-arguments channel.
	return vm.callbackFoldable(f, 3) && vm.callbackFoldable(h, 3)
}

// mapReduceSpeciesPristine reports whether ArraySpeciesCreate(a, len) would take its side-effect-free
// default-%Array% branch: a.constructor is still %Array% (read via the pristine proto chain — a data
// property, no getter) AND %Array%'s own @@species is still its built-in getter (checked WITHOUT invoking
// it, so a side-effecting override is detected without running user code). Any deviation → false → the
// fold defers to the real chain, whose ArraySpeciesCreate honours the override.
func (vm *VM) mapReduceSpeciesPristine(aRef uint32) bool {
	if vm.arrayCtorFold == 0 || vm.arraySpeciesGetter == 0 || vm.symSpecies == 0 {
		return false
	}
	c, err := vm.getMember(aRef, "constructor")
	if err != nil || !c.IsFunction() || c.Ref() != vm.arrayCtorFold {
		return false
	}
	cell, off, flags, found := vm.ownEntry(vm.arrayCtorFold, vm.symSpecies)
	if !found || flags&value.PropAccessor == 0 {
		return false
	}
	g := vm.accessorGetter(vm.entryPayload(cell, off))
	return g.IsFunction() && g.Ref() == vm.arraySpeciesGetter
}

// callbackFoldable reports whether fn is a plain JS callback the fold may invoke WITHOUT the intermediate
// array becoming observable through it. It must be an ordinary (non-bound, non-proxy, non-wrapped, non-host)
// JS function that is neither a generator, async, nor a class constructor, is STRICT-or-ARROW-or-METHOD
// (so it carries NO legacy `fn.arguments` accessor — that accessor exists ONLY on sloppy ordinary functions
// and would reflect the elided array as a hidden argument), references no `arguments` object and no rest
// parameter, and declares at most maxParams positional parameters (so it cannot NAME the argument slot that
// carries the elided array). Under all of these, the only channels to an argument are the named params
// 0..maxParams-1, none of which is the elided-array slot. Any miss → false → the fold defers to the real
// chain. Being conservative here only folds less; it never miscompiles.
func (vm *VM) callbackFoldable(fn value.Value, maxParams uint16) bool {
	if !fn.IsFunction() {
		return false
	}
	cell := vm.objInternal(fn.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell {
		return false // bound / proxy / wrapped callable
	}
	if vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return false // host builtin
	}
	callee := vm.protoRef(vm.readU32(cell, value.FuncTargetOff))
	if callee.IsGenerator || callee.IsAsync || callee.IsClassCtor {
		return false
	}
	// Strict || NoPrototype covers strict / arrow / concise-method / accessor — exactly the functions that
	// keep the inherited %ThrowTypeError% poison for `fn.arguments` (no own legacy accessor). A sloppy
	// ordinary function (Strict==false && NoPrototype==false) is the ONLY kind with the leaking accessor.
	if !callee.Strict && !callee.NoPrototype {
		return false
	}
	if callee.UsesArguments || callee.HasRest || callee.NumParams > maxParams {
		return false
	}
	return true
}

// mapReduceFused is the two-pass deforestation (see the file comment). length is the one snapshot taken
// before either pass; scratch mirrors the intermediate array index-for-index (a hole = value.Missing).
func (vm *VM) mapReduceFused(frame mem.Ref, mapAt, reduceAt int32, aRef uint32, length int64, f, h, init value.Value) (value.Value, error) {
	vm.hostCallDepth++ // suppress GC for the whole fold + nested callbacks — scratch refs are not roots
	acts := len(vm.hostActs)
	defer func() {
		vm.hostCallDepth--
		vm.hostActs = vm.hostActs[:acts]
	}()

	aVal := vm.refValue(aRef)
	scratch := make([]value.Value, length)

	// PASS 1 — every f(a[i], i, a) left-to-right into scratch (a hole in a → a hole in scratch). This is
	// hostArrayMap's loop verbatim (iterGetPresent + iterStepEl's mem-stack call window), storing into a
	// raw Go buffer instead of CreateDataProperty into a JS array. f runs under the Array.map frame the
	// real call would show, its caller at the map call.
	vm.pushHostAct(vm.objInternal(vm.arrayMapRef), aVal, false)
	for i := int64(0); i < length; i++ {
		el, present, err := vm.iterGetPresent(aRef, i)
		if err != nil {
			return value.Undefined, err
		}
		if !present {
			scratch[i] = value.Missing(0)
			continue
		}
		vm.callIPFrame, vm.callIP = frame, mapAt
		r, err := vm.iterStepEl(f, value.Undefined, aRef, i, el)
		if err != nil {
			return value.Undefined, err
		}
		scratch[i] = r
	}
	vm.hostActs = vm.hostActs[:acts]

	// PASS 2 — reduce's h over scratch (init is always present: the fold only fires for the 2-arg reduce),
	// skipping holes, exactly hostArrayReduce — but the 4 callback args (acc, mappedValue, index, array)
	// travel on the mem stack (like iterStepEl) rather than a fresh Go slice, so the fold ALSO elides the
	// per-element 4-value argument allocation the unfused reduce pays. The 4th arg is the ORIGINAL a's ref,
	// unobservable to h (its param-count guard proved h cannot read arg index 3), standing in for the
	// elided intermediate array. h runs under the Array.reduce frame, its caller at the reduce call.
	vm.pushHostAct(vm.objInternal(vm.arrayReduceRef), aVal, false)
	acc := init
	for i := int64(0); i < length; i++ {
		v := scratch[i]
		if v.IsMissing() {
			continue
		}
		vm.callIPFrame, vm.callIP = frame, reduceAt
		argFrame, ferr := vm.pushFrame(4)
		if ferr != nil {
			return value.Undefined, ferr
		}
		vm.setReg(argFrame, 0, acc)
		vm.setReg(argFrame, 1, v)
		vm.setReg(argFrame, 2, value.Number(float64(i)))
		vm.setReg(argFrame, 3, aVal)
		r, err := vm.callWindow(h, value.Undefined, argFrame, 4)
		vm.mem.PopFrame(argFrame)
		if err != nil {
			return value.Undefined, err
		}
		acc = r
	}
	return acc, nil
}
