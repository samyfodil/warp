package runtime

// Environment Records (TagEnv) — the substrate for direct eval. These primitives allocate and access
// env-record cells; the GC traces them (see markEnv in gc.go).
//
// An env is a per-activation declarative or object record: a fixed header (parent EnvRef, shape id,
// backing object, lazy dict, kind, slot count) followed by nSlots box refs. A static binding lives in
// its slot's box (a TagValueBox, so a closure can capture the same box); a slot box holding the
// Missing sentinel is in its temporal dead zone. Object/Global kinds back name ops with EnvObjOff.

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// allocEnv allocates an Environment Record with nSlots empty static slots, linked to parent (0 = none),
// tagged with kind (value.EnvDeclarative/Function/Object/Global). shapeID is the per-VM resolved
// EnvShape id (0 = none yet); obj is the backing object for Object/Global kinds (else 0). Slots start
// at ref 0 (uninitialized); a caller fills them with allocBox'd boxes via envSetSlot.
func (vm *VM) allocEnv(parent, shapeID, kind, obj, nSlots uint32) (uint32, error) {
	ref, err := vm.mem.Alloc(value.TagEnv, uint32(value.EnvHeaderSize)+nSlots*4)
	if err != nil {
		return 0, err
	}
	vm.writeU32(ref, value.EnvParentOff, parent)
	vm.writeU32(ref, value.EnvShapeOff, shapeID)
	vm.writeU32(ref, value.EnvObjOff, obj)
	vm.writeU32(ref, value.EnvKindOff, kind)
	vm.writeU32(ref, value.EnvNSlotsOff, nSlots)
	return ref, nil
}

func (vm *VM) envParent(ref uint32) uint32 { return vm.readU32(ref, value.EnvParentOff) }
func (vm *VM) envKind(ref uint32) uint32   { return vm.readU32(ref, value.EnvKindOff) }
func (vm *VM) envNSlots(ref uint32) uint32 { return vm.readU32(ref, value.EnvNSlotsOff) }
func (vm *VM) envObj(ref uint32) uint32    { return vm.readU32(ref, value.EnvObjOff) }

// envSlotBox / envSetSlotBox get and set the box ref backing static slot i (i < nSlots).
func (vm *VM) envSlotBox(ref uint32, i uint32) uint32 {
	return vm.readU32(ref, value.EnvSlotsOff+int(i)*4)
}

func (vm *VM) envSetSlotBox(ref uint32, i, boxRef uint32) {
	vm.writeU32(ref, value.EnvSlotsOff+int(i)*4, boxRef)
}

// envGet / envSet read and write the VALUE of static slot i, going through its box (allocating the
// box lazily on first write). A read of a slot with no box yet, or whose box holds Missing, returns
// Missing (the TDZ sentinel).
func (vm *VM) envGet(ref uint32, i uint32) value.Value {
	box := vm.envSlotBox(ref, i)
	if box == 0 {
		return value.Missing(0) // no box yet → temporal dead zone
	}
	return vm.readBox(box)
}

func (vm *VM) envSet(ref uint32, i uint32, v value.Value) error {
	box := vm.envSlotBox(ref, i)
	if box == 0 {
		b, err := vm.allocBox(v)
		if err != nil {
			return err
		}
		vm.envSetSlotBox(ref, i, b)
		return nil
	}
	vm.writeBox(box, v)
	return nil
}

// nearestFunctionEnv walks from a lexical env value up the parent chain to the nearest variable
// environment — the target a sloppy direct eval's var/function declarations hoist into. That is a
// function env, or the Global Environment Record at the chain terminus (a top-level direct eval, whose
// var/function declarations become global bindings). 0 if none.
func (vm *VM) nearestFunctionEnv(lex value.Value) uint32 {
	env := uint32(0)
	if lex.IsEnv() {
		env = lex.Ref()
	}
	for ; env != 0; env = vm.envParent(env) {
		if k := vm.envKind(env); k == value.EnvFunction || k == value.EnvGlobal {
			return env
		}
	}
	return 0
}

// envDict returns env's eval-introduced-name dict — a null-proto object mapping name → value — allocating
// it on first use. Null-proto so a free-name walk over the dict finds only eval-introduced names, never an
// inherited Object.prototype property.
func (vm *VM) envDict(env uint32) (uint32, error) {
	if dict := vm.readU32(env, value.EnvDictOff); dict != 0 {
		return dict, nil
	}
	obj, err := vm.newObject()
	if err != nil {
		return 0, err
	}
	vm.writeU32(obj.Ref(), value.ObjProtoOff, 0) // own-property lookups only
	vm.writeU32(env, value.EnvDictOff, obj.Ref())
	return obj.Ref(), nil
}

// funcEnvRef returns a function cell's captured defining-LexEnv ref (FuncEnvOff; 0 = none).
func (vm *VM) funcEnvRef(fnRef uint32) uint32 {
	return vm.readU32(vm.objInternal(fnRef), value.FuncEnvOff)
}

// installFrameEnv allocates an env-mode callee's activation Environment Record and writes it into the
// frame's lexEnv/varEnv metadata slots, linked (parent) to the defining LexEnv captured in the callee's
// FuncCell. A no-op for EnvNone functions (every function outside a direct-eval region). The record is
// sized by the callee's EnvShape (one slot per function-scope binding) and tagged EnvFunction — both
// ordinary functions and arrows own a variable environment (the sloppy-eval var-hoist target). The slots
// are filled by OpEnvPublish at the top of the body — here they start empty.
func (vm *VM) installFrameEnv(frame mem.Ref, callee *bytecode.FuncProto, numRegs uint16, fn value.Value) error {
	if callee.EnvRole == bytecode.EnvNone {
		return nil
	}
	var parent, mid uint32
	var shapes []resolvedEnvShape
	if fn.IsFunction() {
		internal := vm.objInternal(fn.Ref())
		if vm.readU32(internal, value.FuncKindOff) == value.FuncKindJS {
			mid = vm.fnRefMid(vm.readU32(internal, value.FuncTargetOff))
			shapes = vm.modules[mid].envShapes
		}
		parent = vm.funcEnvRef(fn.Ref())
	}
	kind, nSlots := value.EnvFunction, uint32(0)
	if int(callee.EnvShapeIdx) < len(shapes) {
		sh := shapes[callee.EnvShapeIdx]
		kind, nSlots = uint32(sh.kind), uint32(len(sh.names))
	}
	// The shape id packs the module so a cross-module env walk (an eval'd unit resolving the caller's
	// envs) finds the right module's resolved shape — like a function ref's packed (module, index).
	env, err := vm.allocEnv(parent, packShapeRef(mid, callee.EnvShapeIdx), kind, 0, nSlots)
	if err != nil {
		return err
	}
	ev := value.NewEnv(env)
	vm.writeVarEnv(frame, numRegs, ev)
	// lexEnv starts as the function env. A split-parameter-environment function pushes its Declarative
	// parameter env on top from its own PROLOGUE (an OpEnterLexEnv over the parameter + `arguments`
	// bindings) rather than here, because the env's slots alias those bindings' BOXES and the boxes do
	// not exist until the prologue has created them. OpExitParamScope drops back to this env for the body.
	vm.writeLexEnv(frame, numRegs, ev)
	return nil
}

// installModuleFrameEnv allocates a module <main>'s Module Environment Record (sized by its EnvShape)
// and writes it into the frame's lexEnv/varEnv slots, storing it on module.envRef so the namespace
// builder (buildModuleNamespace) and a circular re-entry read the module's live binding boxes.
// OpEnvPublish, emitted at the prologue end, aliases each top-level binding's box into the env's slots.
// A no-op for a non-env module main (no top-level bindings). mid is the module being entered, passed
// explicitly because the dispatch loop has not yet switched vm.curMid to it.
func (vm *VM) installModuleFrameEnv(frame mem.Ref, callee *bytecode.FuncProto, numRegs uint16, mid int) error {
	if callee.EnvRole == bytecode.EnvNone {
		return nil
	}
	env, err := vm.allocModuleEnv(mid, callee)
	if err != nil {
		return err
	}
	ev := value.NewEnv(env)
	vm.writeLexEnv(frame, numRegs, ev)
	vm.writeVarEnv(frame, numRegs, ev)
	return nil
}

// allocModuleEnv allocates module mid's Module Environment Record, sized by its main's EnvShape,
// and stores it on module.envRef.
func (vm *VM) allocModuleEnv(mid int, callee *bytecode.FuncProto) (uint32, error) {
	shapes := vm.modules[mid].envShapes
	var nSlots uint32
	if int(callee.EnvShapeIdx) < len(shapes) {
		nSlots = uint32(len(shapes[callee.EnvShapeIdx].names))
	}
	env, err := vm.allocEnv(0, packShapeRef(uint32(mid), callee.EnvShapeIdx), value.EnvFunction, 0, nSlots)
	if err != nil {
		return 0, err
	}
	vm.modules[mid].envRef = env
	return env, nil
}

// ensureModuleEnv returns module mid's Module Environment Record, allocating it when the module's
// main was not entered through installModuleFrameEnv: a main run natively from Run() has no
// bytecode frame slots to carry the record and publishes its bindings through SvcEnvPublishSlot,
// whose first slot lands here.
func (vm *VM) ensureModuleEnv(mid int) (uint32, error) {
	if m := vm.modules[mid]; m.envRef != 0 {
		return m.envRef, nil
	}
	return vm.allocModuleEnv(mid, &vm.modules[mid].art.Funcs[0])
}

// installGlobalEnv writes the realm's Global Environment Record into a TopLevelEval program <main>'s
// lexEnv/varEnv frame slots, so a top-level direct eval borrows it (its variable environment for a sloppy
// var hoist, and the chain terminus for free-name resolution). The record is a thin EnvGlobal cell over
// the global object — its name ops delegate to the global object + global lexical record (see the EnvGlobal
// branch in the env walks). Allocated fresh per program activation; referenced by the live frame slots, so
// the GC traces it without a separate root. A no-op for a <main> that owns no top-level eval.
func (vm *VM) installGlobalEnv(frame mem.Ref, callee *bytecode.FuncProto, numRegs uint16) error {
	if !callee.TopLevelEval {
		return nil
	}
	env, err := vm.allocEnv(0, 0, value.EnvGlobal, vm.globalObj, 0)
	if err != nil {
		return err
	}
	ev := value.NewEnv(env)
	vm.writeLexEnv(frame, numRegs, ev)
	vm.writeVarEnv(frame, numRegs, ev)
	return nil
}

// opPushBlockEnv (OpPushBlockEnv) pushes a block/catch Declarative Environment Record onto the frame's
// lexEnv chain: it allocates an env sized by the block's EnvShape (parent = the current lexEnv), aliases
// each block-lexical binding's box (shape.regs[i] — env mode boxes block lexicals) into the env slot, and
// sets lexEnv to it. A direct eval inside the block then resolves the block's let/const/class by name (and
// the EDI conflict walk sees them). The boxes start as the TDZ sentinel; a `let x = v` writes the box,
// which the aliased env slot sees.
func (vm *VM) opPushBlockEnv(frame mem.Ref, numRegs, shapeIdx uint16) error {
	shapes := vm.modules[vm.curMid].envShapes
	if int(shapeIdx) >= len(shapes) {
		return nil
	}
	sh := shapes[shapeIdx]
	parent := uint32(0)
	if lex := vm.readLexEnv(frame, numRegs); lex.IsEnv() {
		parent = lex.Ref()
	}
	env, err := vm.allocEnv(parent, packShapeRef(uint32(vm.curMid), uint32(shapeIdx)), value.EnvDeclarative, 0, uint32(len(sh.names)))
	if err != nil {
		return err
	}
	for i, reg := range sh.regs {
		if box := vm.getReg(frame, reg); box.IsBox() {
			vm.envSetSlotBox(env, uint32(i), box.Ref())
		}
	}
	vm.writeLexEnv(frame, numRegs, value.NewEnv(env))
	return nil
}

// opPopBlockEnv (OpPopBlockEnv) pops the innermost block/with env: lexEnv = its [[OuterEnv]].
func (vm *VM) opPopBlockEnv(frame mem.Ref, numRegs uint16) {
	if lex := vm.readLexEnv(frame, numRegs); lex.IsEnv() {
		vm.writeLexEnv(frame, numRegs, value.NewEnv(vm.envParent(lex.Ref())))
	}
}

// opPushWithEnv (OpPushWithEnv) pushes an Object Environment Record for `with (obj)` onto the lexEnv
// chain (obj = R[objReg], already ToObject'd), so a direct eval in the with body resolves bare names
// against the with object. parent = the current lexEnv.
func (vm *VM) opPushWithEnv(frame mem.Ref, numRegs, objReg uint16) error {
	obj := vm.getReg(frame, objReg)
	objRef := uint32(0)
	if obj.IsObjectLike() {
		objRef = obj.Ref()
	}
	parent := uint32(0)
	if lex := vm.readLexEnv(frame, numRegs); lex.IsEnv() {
		parent = lex.Ref()
	}
	env, err := vm.allocEnv(parent, 0, value.EnvObject, objRef, 0)
	if err != nil {
		return err
	}
	vm.writeLexEnv(frame, numRegs, value.NewEnv(env))
	return nil
}

// opEnterBodyEnv (OpEnterBodyEnv) enters a split-parameter function's body variable environment (FDI
// bodyVarEnv): it allocates a Function Environment Record sized by EnvShapes[shapeIdx] (the body's var/
// function names), parent = the current lexEnv (the function env, after OpExitParamScope), aliases each
// body-var binding's box into it, and sets BOTH lexEnv and varEnv to it. So the body's `var x` is a
// binding distinct from a same-named one a parameter-default eval bound in the function env (which a
// nested arrow created in a parameter default still resolves through the param env → function env).
func (vm *VM) opEnterBodyEnv(frame mem.Ref, numRegs, shapeIdx uint16) error {
	shapes := vm.modules[vm.curMid].envShapes
	if int(shapeIdx) >= len(shapes) {
		return nil
	}
	sh := shapes[shapeIdx]
	parent := uint32(0)
	if lex := vm.readLexEnv(frame, numRegs); lex.IsEnv() {
		parent = lex.Ref()
	}
	env, err := vm.allocEnv(parent, packShapeRef(uint32(vm.curMid), uint32(shapeIdx)), value.EnvFunction, 0, uint32(len(sh.names)))
	if err != nil {
		return err
	}
	for i, reg := range sh.regs {
		if box := vm.getReg(frame, reg); box.IsBox() {
			vm.envSetSlotBox(env, uint32(i), box.Ref())
		}
	}
	ev := value.NewEnv(env)
	vm.writeLexEnv(frame, numRegs, ev)
	vm.writeVarEnv(frame, numRegs, ev)
	return nil
}

// opEnterLexEnv (OpEnterLexEnv) pushes the function body's LEXICAL Environment Record — a Declarative env
// holding the body's let/const — onto the lexEnv chain only (the varEnv is unchanged, so a sloppy eval
// `var` still hoists past it). The slots alias the let/const boxes, so an eval-created nested function
// resolves them and observes TDZ, and EvalDeclarationInstantiation's conflict walk sees them.
func (vm *VM) opEnterLexEnv(frame mem.Ref, numRegs, shapeIdx uint16) error {
	shapes := vm.modules[vm.curMid].envShapes
	if int(shapeIdx) >= len(shapes) {
		return nil
	}
	sh := shapes[shapeIdx]
	parent := uint32(0)
	if lex := vm.readLexEnv(frame, numRegs); lex.IsEnv() {
		parent = lex.Ref()
	}
	env, err := vm.allocEnv(parent, packShapeRef(uint32(vm.curMid), uint32(shapeIdx)), value.EnvDeclarative, 0, uint32(len(sh.names)))
	if err != nil {
		return err
	}
	for i, reg := range sh.regs {
		if reg == bytecode.ArgUnmapped { // a shape name with no register: bound for the conflict walk only
			continue
		}
		if box := vm.getReg(frame, reg); box.IsBox() {
			vm.envSetSlotBox(env, uint32(i), box.Ref())
		}
	}
	vm.writeLexEnv(frame, numRegs, value.NewEnv(env)) // lexEnv only — the var env (where `var` hoists) is unchanged
	return nil
}

// opExitParamScope (OpExitParamScope) ends a split-parameter-environment function's parameter scope by
// moving the frame's lexEnv to its varEnv (the body/function env), so the body and any direct eval in it
// no longer see the parameter environment.
func (vm *VM) opExitParamScope(frame mem.Ref, numRegs uint16) {
	vm.writeLexEnv(frame, numRegs, vm.readVarEnv(frame, numRegs))
}

// envHasBinding reports whether env binds name (keyRef) — a static EnvShape slot or an eval-introduced
// dict entry. Used by the EvalDeclarationInstantiation conflict walk.
func (vm *VM) envHasBinding(env, keyRef uint32) bool {
	if sh, ok := vm.envResolvedShape(env); ok {
		for _, nm := range sh.names {
			if nm == keyRef {
				return true
			}
		}
	}
	if dict := vm.readU32(env, value.EnvDictOff); dict != 0 {
		if _, bound := vm.getProp(dict, keyRef); bound {
			return true
		}
	}
	return false
}

// evalDeclConflict is EvalDeclarationInstantiation's sloppy early-error walk (spec step 3): from the
// caller's lexEnv outward to varEnv (exclusive), if an intervening (non-Object) env already binds a name
// the eval var-declares, throw a SyntaxError. This is what makes `eval("var arguments")` in a parameter
// default throw — the parameter env between lexEnv and varEnv binds `arguments`.
func (vm *VM) evalDeclConflict(callerLex value.Value, varRef uint32, names []string) error {
	if !callerLex.IsEnv() || len(names) == 0 {
		return nil
	}
	for env := callerLex.Ref(); env != 0 && env != varRef; env = vm.envParent(env) {
		if vm.envKind(env) == value.EnvObject { // a `with` env holds no lexical declarations — skip
			continue
		}
		for _, name := range names {
			keyRef, err := vm.internPropKey(name)
			if err != nil {
				return err
			}
			if vm.envHasBinding(env, keyRef) {
				thrown, terr := vm.newError("SyntaxError", "Identifier '"+name+"' has already been declared")
				if terr != nil {
					return terr
				}
				return &ThrownError{Value: thrown}
			}
		}
	}
	return nil
}

// envResolvedShape returns the per-VM resolved EnvShape an env was allocated with. The env's shape field
// packs (module, shapeIndex) so a cross-module walk reaches the right module's table. Returns false for
// the sentinel/empty shape or an out-of-range id (a pure object/declarative env with no static slots).
func (vm *VM) envResolvedShape(env uint32) (resolvedEnvShape, bool) {
	packed := vm.readU32(env, value.EnvShapeOff)
	mid, idx := shapeRefMid(packed), shapeRefIdx(packed)
	if int(mid) >= len(vm.modules) {
		return resolvedEnvShape{}, false
	}
	shapes := vm.modules[mid].envShapes
	if idx == 0 || int(idx) >= len(shapes) {
		return resolvedEnvShape{}, false
	}
	return shapes[idx], true
}

// opGetEnvName (OpGetEnvName) resolves a free name through the Environment Record chain, then falls back
// to the ordinary global resolution. Each env is checked for a static binding (an EnvShape slot whose
// name matches — a Missing box is the temporal dead zone) then for an eval-introduced dict binding. With
// no eval in play the chain holds only statically-resolved bindings (which the compiler already resolved
// as locals/upvalues, never as free names), so the walk finds nothing and this is exactly OpGetGlobal.
// typeof: an unresolvable name yields undefined rather than a ReferenceError.
func (vm *VM) opGetEnvName(frame mem.Ref, numRegs uint16, nameConst uint16, typeof, strict bool) (value.Value, error) {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return value.Undefined, badNameIndex(nameConst)
	}
	return vm.envResolveName(frame, numRegs, keyRef, typeof, strict)
}

// withGetBindingValue is ObjectEnvRec.GetBindingValue on a `with` object whose HasBinding already said
// yes: it re-runs HasProperty (step 2) before the Get (step 4). The re-check is NOT redundant — the
// @@unscopables getter HasBinding ran can have deleted the property in between, and then strict code
// throws a ReferenceError instead of reading undefined. It is also observable in its own right: a
// proxy env logs `has` TWICE per read, which is exactly what the with/*-with-proxy-env tests assert.
func (vm *VM) withGetBindingValue(obj, keyRef uint32, strict bool) (value.Value, error) {
	still, err := vm.hasPropertyRef(obj, keyRef, vm.mem.ReadString(keyRef))
	if err != nil {
		return value.Undefined, err
	}
	if !still {
		if strict {
			return value.Undefined, vm.throwRef(vm.mem.ReadString(keyRef) + " is not defined")
		}
		return value.Undefined, nil
	}
	return vm.readMember(value.NewObject(obj), obj, keyRef)
}

// withSetBindingValue is ObjectEnvRec.SetMutableBinding on a `with` object whose HasBinding already
// said yes: HasProperty again (step 2), a ReferenceError for STRICT code if the property has since
// vanished (step 3), then the Set REGARDLESS (step 4) — so sloppy code recreates a property the
// @@unscopables getter or a read's getter deleted, rather than falling through to the global.
func (vm *VM) withSetBindingValue(obj, keyRef uint32, val value.Value, strict bool) error {
	// Step 2 runs in BOTH modes — a proxy env must see the `has` trap either way; only the throw in
	// step 3 is strict-only. hasPropertyRef (not the lazy form) so a throwing trap propagates.
	still, err := vm.hasPropertyRef(obj, keyRef, vm.mem.ReadString(keyRef))
	if err != nil {
		return err
	}
	if !still && strict {
		return vm.throwRef(vm.mem.ReadString(keyRef) + " is not defined")
	}
	_, serr := vm.setPropResult(obj, keyRef, val)
	return serr
}

// envResolveName is opGetEnvName's walk + global fallback, taking the interned name ref (the const
// pool holds the canonical interned ref); the name string is materialized only for a `with` object
// level's HasProperty and the throwing branches.
func (vm *VM) envResolveName(frame mem.Ref, numRegs uint16, keyRef uint32, typeof, strict bool) (value.Value, error) {
	lex := vm.readLexEnv(frame, numRegs)
	env := uint32(0)
	if lex.IsEnv() {
		env = lex.Ref()
	}
	for ; env != 0; env = vm.envParent(env) {
		if vm.envKind(env) == value.EnvObject { // a `with` object env: resolve against the with object's properties
			if obj := vm.envObj(env); obj != 0 {
				// HasBinding = HasProperty(bindings, N) — proxy-aware, so a `has` trap runs and its throw propagates.
				has, herr := vm.hasPropertyRef(obj, keyRef, vm.mem.ReadString(keyRef))
				if herr != nil {
					return value.Undefined, herr
				}
				if has {
					blocked, berr := vm.withBindingBlocked(obj, keyRef)
					if berr != nil {
						return value.Undefined, berr
					}
					if !blocked {
						return vm.withGetBindingValue(obj, keyRef, strict)
					}
				}
			}
			continue
		}
		if sh, ok := vm.envResolvedShape(env); ok {
			for i, nm := range sh.names {
				if nm == keyRef {
					v := vm.envGet(env, uint32(i))
					if v.IsMissing() {
						return value.Undefined, vm.throwRef("Cannot access '" + vm.mem.ReadString(keyRef) + "' before initialization")
					}
					return v, nil
				}
			}
		}
		if dict := vm.readU32(env, value.EnvDictOff); dict != 0 { // eval-introduced names
			if v, bound := vm.getProp(dict, keyRef); bound {
				return v, nil
			}
		}
	}
	if typeof {
		return vm.readGlobalForTypeofRef(keyRef)
	}
	return vm.readGlobalResolvedRef(keyRef)
}

// envResolveNameForCall is envResolveName for a CALL callee `name(...)`: it additionally returns the
// `this` value the call must use. When the name resolves through a `with` object's Object Environment
// Record, GetThisValue is that object (so `with(o){ m() }` calls m with this = o); for any other
// binding (declarative env, eval dict, or global) `this` is undefined.
func (vm *VM) envResolveNameForCall(frame mem.Ref, numRegs uint16, nameConst uint16, strict bool) (fn, thisVal value.Value, err error) {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return value.Undefined, value.Undefined, badNameIndex(nameConst)
	}
	lex := vm.readLexEnv(frame, numRegs)
	env := uint32(0)
	if lex.IsEnv() {
		env = lex.Ref()
	}
	for ; env != 0; env = vm.envParent(env) {
		if vm.envKind(env) == value.EnvObject {
			if obj := vm.envObj(env); obj != 0 {
				has, herr := vm.hasPropertyRef(obj, keyRef, vm.mem.ReadString(keyRef))
				if herr != nil {
					return value.Undefined, value.Undefined, herr
				}
				if has {
					blocked, berr := vm.withBindingBlocked(obj, keyRef)
					if berr != nil {
						return value.Undefined, value.Undefined, berr
					}
					if !blocked {
						v, rerr := vm.withGetBindingValue(obj, keyRef, strict) // step 2's HasProperty, then the Get
						if rerr != nil {
							return value.Undefined, value.Undefined, rerr
						}
						return v, value.NewObject(obj), nil // this = the with object
					}
				}
			}
			continue
		}
		if sh, ok := vm.envResolvedShape(env); ok {
			for i, nm := range sh.names {
				if nm == keyRef {
					v := vm.envGet(env, uint32(i))
					if v.IsMissing() {
						return value.Undefined, value.Undefined, vm.throwRef("Cannot access '" + vm.mem.ReadString(keyRef) + "' before initialization")
					}
					return v, value.Undefined, nil
				}
			}
		}
		if dict := vm.readU32(env, value.EnvDictOff); dict != 0 {
			if v, bound := vm.getProp(dict, keyRef); bound {
				return v, value.Undefined, nil
			}
		}
	}
	v, gerr := vm.readGlobalResolvedRef(keyRef)
	return v, value.Undefined, gerr
}

// opSetEnvName (OpSetEnvName) is the store counterpart of opGetEnvName: it walks the env chain for a
// matching binding (a static EnvShape slot — const → a TypeError — or an eval-introduced dict binding)
// and writes it, falling back to an ordinary global assignment at the chain top. mode ==
// bytecode.SetEnvVarEnv writes the frame's VariableEnvironment record INSTEAD of walking the lexical
// chain (Annex B B.3.2.3's `genv.SetMutableBinding`) — see envAssignVarEnv.
func (vm *VM) opSetEnvName(frame mem.Ref, numRegs uint16, nameConst, src, mode uint16, strict bool) error {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return badNameIndex(nameConst)
	}
	val := vm.getReg(frame, src)
	if mode == bytecode.SetEnvVarEnv {
		return vm.envAssignVarEnv(frame, numRegs, keyRef, val, strict)
	}
	return vm.envAssignName(frame, numRegs, keyRef, val, strict)
}

// envAssignVarEnv is SetMutableBinding on the frame's VariableEnvironment Record alone — no chain walk.
// Annex B B.3.2.3 step 7.b.iii-iv reads the block-local function out of the LexicalEnvironment and writes
// it to `genv`, the running execution context's VariableEnvironment.
//
// The copy is CONDITIONAL on the same step-7 verdict as the binding creation ("bindingExists is false and
// fnDefinable is true"), which EvalDeclarationInstantiation already computed for this eval invocation
// (annexBEvalVerdict → vm.annexBEval). Re-deriving it here is impossible: the walk starts at the eval's
// LexicalEnvironment, and by the time the declaration is reached the running one is the BLOCK env, which
// Skipping the check would let a vetoed name be written through the global fallback, whose first branch
// is the global LEXICAL record: `let f = 5` outside a `with` would be replaced by the function object.
//
// When the verdict passed, the binding is guaranteed to exist in varEnv (evalDeclInst created it, or it
// was already a var/parameter of the calling function), so there is no fallback: a write that finds no
// binding would be creating a var the spec declined to create.
func (vm *VM) envAssignVarEnv(frame mem.Ref, numRegs uint16, keyRef uint32, val value.Value, strict bool) error {
	if !vm.annexBEval[keyRef] {
		return nil
	}
	varEnv := vm.readVarEnv(frame, numRegs)
	if !varEnv.IsEnv() {
		return nil
	}
	if vm.envKind(varEnv.Ref()) == value.EnvGlobal {
		// CreateGlobalVarBinding's target is the global OBJECT record. Never putGlobalRef here: it consults
		// the global lexical record first, which is precisely the binding fnDefinable refused to shadow.
		if e, target := vm.globalInterceptor(); e != nil {
			return vm.icPutGlobal(e, target, keyRef, val, strict)
		}
		return vm.putGlobalOnRef(vm.globalObj, keyRef, val, strict)
	}
	_, err := vm.envAssignIn(varEnv.Ref(), keyRef, val, strict, false)
	return err
}

// opEnvDefine (OpEnvDefine) defines Strings[nameConst] = val as a binding in the current lexical
// Environment Record's dict (creating the dict if absent) — used to publish a class's per-evaluation
// private keys so a direct eval resolves them via OpGetEnvName. A no-op when there is no env record
// (a non-env-mode function never emits this op).
func (vm *VM) opEnvDefine(frame mem.Ref, numRegs uint16, nameConst uint16, val value.Value) error {
	lex := vm.readLexEnv(frame, numRegs)
	if !lex.IsEnv() {
		return nil
	}
	name, ok := vm.propName(nameConst)
	if !ok {
		return badNameIndex(nameConst)
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	dict, derr := vm.envDict(lex.Ref())
	if derr != nil {
		return derr
	}
	return vm.defineOwnProp(dict, keyRef, val, value.PropWritable)
}

// withBindingBlocked implements the @@unscopables half of an object Environment Record's HasBinding:
// once HasProperty(obj, name) holds, Get(obj, @@unscopables) and — if it is an object — ToBoolean(Get(it,
// name)); a truthy result means the name is NOT bound here (the with falls through to the outer scope).
// Either Get can run a getter and throw, which propagates.
func (vm *VM) withBindingBlocked(obj, keyRef uint32) (bool, error) {
	unsc, err := vm.readMember(value.NewObject(obj), obj, vm.symUnscopables)
	if err != nil {
		return false, err
	}
	if !unsc.IsObjectLike() {
		return false, nil
	}
	blocked, err := vm.getMemberValue(unsc, keyRef)
	if err != nil {
		return false, err
	}
	return vm.ToBoolean(blocked), nil
}

func (vm *VM) envAssignName(frame mem.Ref, numRegs uint16, keyRef uint32, val value.Value, strict bool) error {
	lex := vm.readLexEnv(frame, numRegs)
	env := uint32(0)
	if lex.IsEnv() {
		env = lex.Ref()
	}
	for ; env != 0; env = vm.envParent(env) {
		bound, err := vm.envAssignIn(env, keyRef, val, strict, false)
		if err != nil || bound {
			return err
		}
	}
	return vm.putGlobalRef(keyRef, val, strict)
}

// envAssignIn is SetMutableBinding on ONE Environment Record: it writes keyRef = val in env and
// reports whether env bound the name at all (false ⇒ the caller keeps walking outwards). Shared by
// the chain-walking envAssignName and the captured-reference OpSetEnvRef, so there is exactly one
// definition of what writing a binding means — an object env's property (@@unscopables-aware), a
// static EnvShape slot (const / a named-fn self-binding throw), or an eval-introduced dict binding.
//
// `captured` says the caller already established that this record is the reference's [[Base]]. An
// object env then writes UNCONDITIONALLY: PutValue is Set(bindings, N, V) with no second HasBinding,
// so `with(o){ x++ }` where the getter deletes o.x still writes o.x (recreating it) rather than
// falling through to the global. Re-checking there would silently undo the whole point of capturing.
func (vm *VM) envAssignIn(env, keyRef uint32, val value.Value, strict bool, captured bool) (bool, error) {
	if vm.envKind(env) == value.EnvObject { // a `with` object env: assign to the with object's property
		obj := vm.envObj(env)
		if obj == 0 {
			return false, nil
		}
		if captured {
			return true, vm.withSetBindingValue(obj, keyRef, val, strict)
		}
		if vm.hasPropertyLazyRef(obj, keyRef) {
			blocked, berr := vm.withBindingBlocked(obj, keyRef)
			if berr != nil {
				return false, berr
			}
			if !blocked {
				_, err := vm.setPropResult(obj, keyRef, val)
				return true, err
			}
		}
		return false, nil
	}
	if sh, ok := vm.envResolvedShape(env); ok {
		for i, nm := range sh.names {
			if nm == keyRef {
				attr := uint8(0)
				if i < len(sh.attrs) {
					attr = sh.attrs[i]
				}
				switch {
				case attr&bytecode.EnvAttrFnName != 0:
					// A named-fn self-binding: a strict write throws, a sloppy one is silently ignored.
					if strict {
						return true, vm.throwType("Assignment to constant variable.")
					}
					return true, nil
				case attr&bytecode.EnvAttrMutable == 0:
					return true, vm.throwType("Assignment to constant variable.") // const
				}
				return true, vm.envSet(env, uint32(i), val)
			}
		}
	}
	if dict := vm.readU32(env, value.EnvDictOff); dict != 0 { // eval-introduced names
		if _, bound := vm.getProp(dict, keyRef); bound {
			_, err := vm.setPropResult(dict, keyRef, val)
			return true, err
		}
	}
	return false, nil
}

// opGetEnvRef (OpGetEnvRef) creates the Reference Record for a free name without reading it: the
// chain depth of the Environment Record that binds it, or -1 for the global base. See the opcode's
// comment for why the depth alone is a sufficient (and GC-free) [[Base]].
func (vm *VM) opGetEnvRef(frame mem.Ref, numRegs uint16, nameConst uint16) (value.Value, error) {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return value.Undefined, badNameIndex(nameConst)
	}
	lex := vm.readLexEnv(frame, numRegs)
	env := uint32(0)
	if lex.IsEnv() {
		env = lex.Ref()
	}
	for depth := 0; env != 0; env, depth = vm.envParent(env), depth+1 {
		bound, err := vm.envBinds(env, keyRef)
		if err != nil {
			return value.Undefined, err
		}
		if bound {
			return value.Number(float64(depth)), nil
		}
	}
	return value.Number(-1), nil // unbound on the chain — the base is the global object
}

// envBinds is HasBinding on ONE Environment Record: an object env's HasProperty (minus the
// @@unscopables veto — either can run user code and throw, as the reference creation does), a static
// EnvShape slot (a TDZ/Missing slot IS bound — GetValue is what throws), or an eval dict binding.
func (vm *VM) envBinds(env, keyRef uint32) (bool, error) {
	if vm.envKind(env) == value.EnvObject {
		obj := vm.envObj(env)
		if obj == 0 {
			return false, nil
		}
		has, herr := vm.hasPropertyRef(obj, keyRef, vm.mem.ReadString(keyRef))
		if herr != nil || !has {
			return false, herr
		}
		blocked, berr := vm.withBindingBlocked(obj, keyRef)
		return !blocked, berr
	}
	if sh, ok := vm.envResolvedShape(env); ok {
		for _, nm := range sh.names {
			if nm == keyRef {
				return true, nil
			}
		}
	}
	if dict := vm.readU32(env, value.EnvDictOff); dict != 0 {
		if _, bound := vm.getProp(dict, keyRef); bound {
			return true, nil
		}
	}
	return false, nil
}

// opSetEnvRef (OpSetEnvRef) is PutValue through a reference captured by opGetEnvRef: write the
// binding in the record at that depth and NOWHERE else, so a binding a direct eval introduced nearer
// since the capture does not steal the write.
func (vm *VM) opSetEnvRef(frame mem.Ref, numRegs uint16, depthReg, src, nameConst uint16, strict bool) error {
	keyRef, ok := vm.propKeyRef(nameConst)
	if !ok {
		return badNameIndex(nameConst)
	}
	val := vm.getReg(frame, src)
	depth := int(vm.getReg(frame, depthReg).Number())
	if depth < 0 {
		return vm.putGlobalRef(keyRef, val, strict) // the reference resolved to the global object
	}
	lex := vm.readLexEnv(frame, numRegs)
	env := uint32(0)
	if lex.IsEnv() {
		env = lex.Ref()
	}
	for ; depth > 0 && env != 0; depth-- {
		env = vm.envParent(env)
	}
	if env != 0 {
		bound, err := vm.envAssignIn(env, keyRef, val, strict, true)
		if err != nil || bound {
			return err
		}
	}
	// The captured record no longer binds the name (its eval binding was deleted while the RHS ran).
	// Fall back to the ordinary chain assignment rather than inventing a binding.
	return vm.envAssignName(frame, numRegs, keyRef, val, strict)
}

// opDeleteName (OpDeleteName) implements `delete <identifier>` through the Environment Record chain: the
// binding the name resolves to is deleted, and the operator's boolean result returned. An eval-introduced
// dict binding is deletable (→ true); a declared static-slot binding (let/const/var/param) is NOT (→ false);
// a `with` object property deletes per [[Delete]]; falling off the chain deletes a global (deleteGlobalName).
func (vm *VM) opDeleteName(frame mem.Ref, numRegs, nameConst uint16) (value.Value, error) {
	name, ok := vm.propName(nameConst)
	if !ok {
		return value.Undefined, badNameIndex(nameConst)
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	lex := vm.readLexEnv(frame, numRegs)
	env := uint32(0)
	if lex.IsEnv() {
		env = lex.Ref()
	}
	for ; env != 0; env = vm.envParent(env) {
		if vm.envKind(env) == value.EnvObject { // a `with` object env: delete the with object's property
			if obj := vm.envObj(env); obj != 0 && vm.hasProperty(obj, name) {
				del, derr := vm.deletePropertyKey(obj, keyRef)
				if derr != nil {
					return value.Undefined, derr
				}
				return value.Bool(del), nil
			}
			continue
		}
		if sh, ok := vm.envResolvedShape(env); ok { // a declared binding (let/const/var/param) is not deletable
			for _, nm := range sh.names {
				if nm == keyRef {
					return value.False, nil
				}
			}
		}
		if dict := vm.readU32(env, value.EnvDictOff); dict != 0 { // an eval-introduced binding is deletable
			if _, bound := vm.getProp(dict, keyRef); bound {
				return value.Bool(vm.deleteProp(dict, keyRef)), nil
			}
		}
	}
	return vm.deleteGlobalName(keyRef)
}

// opDeleteGlobal (OpDeleteGlobal) implements `delete <identifier>` for a free/global name in a non-env
// function: [[Delete]] at the global environment (deleteGlobalName). Declared local bindings never reach
// here — the compiler resolves them to a constant false.
func (vm *VM) opDeleteGlobal(nameConst uint16) (value.Value, error) {
	name, ok := vm.propName(nameConst)
	if !ok {
		return value.Undefined, badNameIndex(nameConst)
	}
	keyRef, err := vm.internPropKey(name)
	if err != nil {
		return value.Undefined, err
	}
	return vm.deleteGlobalName(keyRef)
}

// deleteGlobalName deletes the global binding `delete x` resolves to at the env-chain top: a global lexical
// (let/const/class) is not deletable (false); a configurable global-object property deletes (true) while a
// non-configurable one does not (false); an absent name deletes vacuously (true).
func (vm *VM) deleteGlobalName(keyRef uint32) (value.Value, error) {
	if vm.globalLexicalObj != 0 {
		if _, bound := vm.getProp(vm.globalLexicalObj, keyRef); bound {
			return value.False, nil
		}
	}
	if vm.globalObj != 0 {
		del, err := vm.deletePropertyKey(vm.globalObj, keyRef)
		if err != nil {
			return value.Undefined, err
		}
		return value.Bool(del), nil
	}
	return value.True, nil
}

// opEnvPublish (OpEnvPublish) aliases each function-scope binding's box into the running env-mode
// function's activation env slot — env.slots[i] points at the same box as the binding's register (a
// KindBox: env mode forced box-all). Mutating the binding (OpSetBox) is then visible through the env to
// a direct eval / an env-resolved descendant resolving by name. Infallible: no allocation, and a
// non-box register / missing shape is skipped.
func (vm *VM) opEnvPublish(frame mem.Ref, curFunc int) {
	proto := vm.art.Funcs[curFunc]
	shapes := vm.modules[vm.curMid].envShapes
	if int(proto.EnvShapeIdx) >= len(shapes) {
		return
	}
	sh := shapes[proto.EnvShapeIdx]
	env := vm.readLexEnv(frame, proto.NumRegs)
	if !env.IsEnv() {
		return
	}
	if curFunc == 0 && vm.modules[vm.curMid].placeholders != nil {
		vm.adoptPlaceholders(vm.curMid, frame, sh)
	}
	envRef := env.Ref()
	for i, reg := range sh.regs {
		if box := vm.getReg(frame, reg); box.IsBox() {
			vm.envSetSlotBox(envRef, uint32(i), box.Ref())
		}
	}
}
