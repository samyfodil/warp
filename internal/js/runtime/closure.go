package runtime

// Closures, flat-closure (upvalue) model. A local variable an inner function captures lives in a
// TagBox cell (so the box can be shared); its register holds a KindBox value and the body reads/writes
// it through OpGetBox/OpSetBox. When a closure is built (OpMakeClosure), its free variables are
// gathered into an upvalue array (TagUpvals) of box refs — each box sourced from the building frame:
// a captured local (the parent's R[i], a KindBox) or, for capture through an intermediate function,
// the parent's own upvalue[i]. The running closure reaches its upvalue array via the funcObj metadata
// slot (filled for any function with upvalues, like UsesSuper). OpGetUpval/OpSetUpval index it.

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// allocUpvals allocates a closure environment — a TagUpvals cell holding the given box refs in order.
func (vm *VM) allocUpvals(refs []uint32) (uint32, error) {
	cell, err := vm.mem.Alloc(value.TagUpvals, uint32(len(refs))*4)
	if err != nil {
		return 0, err
	}
	vm.mem.Cell(cell).Aux = uint16(len(refs))
	for i, r := range refs {
		vm.writeU32(cell, i*4, r)
	}
	return cell, nil
}

// upvalBoxAt returns the i-th box ref in an upvalue array cell.
func (vm *VM) upvalBoxAt(upvalsRef uint32, i uint16) uint32 {
	return vm.readU32(upvalsRef, int(i)*4)
}

// closureUpvals is the upvalue array of fv when it is a JavaScript closure, 0 otherwise. The array's
// cell counts its boxes in its header's Aux.
func (vm *VM) closureUpvals(fv value.Value) uint32 {
	if !fv.IsFunction() {
		return 0
	}
	cell := vm.objInternal(fv.Ref())
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return 0
	}
	return vm.readU32(cell, value.FuncUpvalsOff)
}

// setHome stamps function fn's [[HomeObject]] home, so super.x resolves from home's [[Prototype]]; a
// value that is no function, or a home that is no object, leaves it.
func (vm *VM) setHome(fn, home value.Value) {
	if !fn.IsObjectLike() || !home.IsObjectLike() {
		return
	}
	if cell := vm.objInternal(fn.Ref()); cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell {
		vm.writeU32(cell, value.FuncHomeOff, home.Ref())
	}
}

// currentUpvals returns the running function's upvalue array (its FuncCell's FuncUpvalsOff), read via
// the frame's funcObj metadata slot. Only valid in a function that has upvalues (the slot is then
// reserved + filled — see frameSlots/hasUpvalues).
func (vm *VM) currentUpvals(frame mem.Ref, numRegs uint16) uint32 {
	fn := vm.readFuncObj(frame, numRegs)
	if !fn.IsFunction() {
		return 0
	}
	return vm.readU32(vm.objInternal(fn.Ref()), value.FuncUpvalsOff)
}

// contextRef is the context ref v holds, 0 when v is not a context (a scope with no enclosing one).
func (vm *VM) contextRef(v value.Value) uint32 {
	if v.IsContext() {
		return v.Ref()
	}
	return 0
}

// contextValue is the register value of context ref: undefined for 0.
func contextValue(ref uint32) value.Value {
	if ref == 0 {
		return value.Undefined
	}
	return value.NewContext(ref)
}

// closureContext is the running closure's context (docs/72), undefined when it has none.
func (vm *VM) closureContext(frame mem.Ref, numRegs uint16) value.Value {
	fn := vm.readFuncObj(frame, numRegs)
	if !fn.IsFunction() {
		return value.Undefined
	}
	ctx := vm.readU32(vm.objInternal(fn.Ref()), value.FuncUpvalsOff)
	if ctx == 0 || vm.mem.Cell(mem.Ref(ctx)).Tag != value.TagContext {
		return value.Undefined
	}
	return value.NewContext(ctx)
}

// makeClosure builds the closure for FuncProto[target] from the building frame: it gathers each
// upvalue's box (a captured local in the parent's register, or the parent's own upvalue for transitive
// capture) and stores the resulting environment on the new function's FuncCell; a closure that
// UsesContext stores the context in register ctx-1 there instead (docs/72). When the BUILDING
// function is env-mode (direct-eval subsystem) it also captures the building frame's LexEnv as the new
// function's FuncEnvOff — the defining environment a direct eval inside the closure resolves through —
// even when the closure has no upvalues. building is the building function's proto.
func (vm *VM) makeClosure(target uint32, frame mem.Ref, building *bytecode.FuncProto, ctx uint16) (value.Value, error) {
	proto := vm.protoRef(target) // target is a packed (module, index) ref
	var upvalsRef uint32
	if ctx != 0 {
		upvalsRef = vm.contextRef(vm.getReg(frame, ctx-1))
	} else if len(proto.Upvalues) > 0 {
		refs := make([]uint32, len(proto.Upvalues))
		for i, src := range proto.Upvalues {
			if src.ByValue {
				// A by-value capture: the register holds the binding's value, which nothing writes
				// after this birth, so the closure gets a box of its own holding a copy. Until the
				// upvalue array holds them the new boxes are rooted only by refs[]; that is enough
				// because mem.Alloc never collects (the VM collects at its safe points, and none lies
				// between here and the function's birth), the same reason the upvalue array itself
				// survives newFunction's allocation below.
				box, err := vm.mem.Alloc(value.TagValueBox, value.BoxBodySize)
				if err != nil {
					return value.Undefined, err
				}
				vm.writeBox(uint32(box), vm.getReg(frame, src.Index))
				refs[i] = uint32(box)
			} else if src.FromParentLocal {
				refs[i] = vm.getReg(frame, src.Index).Ref() // a KindBox in the parent's register
			} else {
				refs[i] = vm.upvalBoxAt(vm.currentUpvals(frame, building.NumRegs), src.Index) // transitive
			}
		}
		ref, err := vm.allocUpvals(refs)
		if err != nil {
			return value.Undefined, err
		}
		upvalsRef = ref
	}
	fnv, err := vm.newFunction(value.FuncKindJS, target)
	if err != nil {
		return value.Undefined, err
	}
	internal := vm.objInternal(fnv.Ref())
	if upvalsRef != 0 {
		vm.writeU32(internal, value.FuncUpvalsOff, upvalsRef)
	}
	if building.EnvRole != bytecode.EnvNone || building.TopLevelEval { // a top-level-eval <main> also has a lexEnv (with record / globals)
		if lex := vm.readLexEnv(frame, building.NumRegs); lex.IsEnv() {
			vm.writeU32(internal, value.FuncEnvOff, lex.Ref())
		}
	}
	return fnv, nil
}
