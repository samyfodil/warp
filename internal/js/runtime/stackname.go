package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// How V8 names a stack frame (call-site-info.cc): the function's debug name, the type of the receiver
// and the property the function was called through, and SerializeJSStackFrame's line made of them:
// "Type.fn [as method] (where)", "new Fn (where)", "fn (where)" or just "where".

// jsFuncProto is the FuncProto of function object ref when it is a JavaScript function, else nil.
func (vm *VM) jsFuncProto(ref uint32) *bytecode.FuncProto {
	cell := vm.objInternal(ref)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return nil
	}
	return vm.protoRef(vm.readU32(cell, value.FuncTargetOff))
}

// sharedName is V8's SharedFunctionInfo::DebugName of flat function fn: its name as compiled, else the
// name V8's inferrer gave it; empty for the function `new Function` makes, which V8 marks to print as
// anonymous, and V8's names for a class's instance and static member initializers.
func (vm *VM) sharedName(fn uint32) string {
	switch vm.protoRef(fn).MemberInit {
	case bytecode.MemberInitInstance:
		return "<instance_members_initializer>"
	case bytecode.MemberInitStatic:
		return "<static_initializer>"
	}
	return vm.codeName(fn)
}

// codeName is V8's SharedFunctionInfo::DebugNameCStr of flat function fn, the name its code is logged
// under: sharedName's, but a class's member initializer has its class's own name, and a script's or
// module's top level has none.
func (vm *VM) codeName(fn uint32) string {
	m := vm.modules[vm.fnRefMid(fn)]
	if i := fn - m.fnBase; i == 0 || (i == 1 && m.art.SourceName == dynamicFunctionSource) {
		return ""
	}
	if p := vm.protoRef(fn); p.Name != "" || p.MemberInit != 0 {
		return p.Name
	}
	return m.inferredName(fn - m.fnBase)
}

// inferredName is the name V8's FuncNameInferrer gives the module's unnamed function i (`o.a.b =
// function () {}` is "o.a.b"), after the name of the unit it was compiled in. The names come from a
// parse of the source again (parser.InferNames), made on the first that a stack trace shows. V8 keeps
// one only for a function it compiles later (SharedFunctionInfo::CreateAndSetUncompiledData), so a
// function it compiles with the code around it has none.
func (m *module) inferredName(i uint32) string {
	if m.art.Parse.Eager {
		return ""
	}
	if m.names == nil {
		s := m.art.Parse
		names, err := parser.InferNames(m.art.Source, ast.ParseSpec{Kind: ast.SourceKind(s.Kind), StrictEval: s.StrictEval,
			Without: ast.Syntax(s.Without), Eager: s.Eager, Params: s.Params, Extensions: int(s.Extensions)})
		if err != nil || names == nil {
			names = parser.Names{}
		}
		m.names = names
	}
	p := &m.art.Funcs[i]
	n, ok := m.names.At(m.art.Source, p.SourceText)
	if !ok || n.Eager {
		return ""
	}
	return n.Inferred.Of(m.unitName(p.UnitUp))
}

// unitName is the name of unit up (bytecode.FuncProto.UnitUp) as V8 compiles it: a function's own,
// unless V8 compiles that function with the code around it, whose unit's it then is; empty for the
// program, and for a class's member initializer, which V8's parser makes with no name its inferrer
// sees.
func (m *module) unitName(up int32) string {
	for up != 0 {
		if up > 0 {
			p := &m.art.Funcs[up-1]
			if p.MemberInit != 0 {
				return ""
			}
			if n, ok := m.names.At(m.art.Source, p.SourceText); !ok || !n.Eager {
				return p.Name
			}
			up = p.UnitUp
			continue
		}
		s := &m.art.SpliceUnits[-up-1]
		if n, ok := m.names[int(s.At)]; !ok || !n.Eager {
			return s.Name
		}
		up = s.Up
	}
	return ""
}

// isFieldInitializer reports whether function object fn is a class's instance field initializer.
func (vm *VM) isFieldInitializer(fn uint32) bool {
	p := vm.jsFuncProto(fn)
	return p != nil && p.MemberInit == bytecode.MemberInitInstance
}

// debugName is V8's JSFunction::GetDebugName of function object ref: a "name" a script redefined to
// a string, else the compiled name; a builtin's own "name".
func (vm *VM) debugName(ref uint32) string {
	cell := vm.objInternal(ref)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagFuncCell || vm.readU32(cell, value.FuncKindOff) != value.FuncKindJS {
		return vm.functionName(ref)
	}
	fn := vm.readU32(cell, value.FuncTargetOff)
	if vm.readU32(cell, value.FuncFlagsOff)&value.FuncFlagLazyMeta != 0 {
		return vm.sharedName(fn)
	}
	if n, holder, ok := vm.dataPropertyAt(ref, "name"); ok && n.IsString() {
		s := vm.strContentBE(n.Ref())
		native := holder != ref && !vm.featureOn(FeatureFunctionNames) && vm.isPlainFunction(holder) && s == vm.sharedNameOf(holder)
		if s != vm.protoRef(fn).Name && !native {
			return s
		}
	}
	return vm.sharedName(fn)
}

// isEval reports whether m is code eval or new Function made (V8's CallSiteInfo::IsEval).
func (m *module) isEval() bool { return m.evalSite != "" || m.art.SourceName == "<eval>" }

// frameEval reports whether frame f runs code eval or new Function made.
func (vm *VM) frameEval(f traceFrame) bool {
	m, _ := vm.frameProto(f)
	return m.isEval()
}

// frameFunctionName is V8's CallSiteInfo::GetFunctionName: the debug name of the frame's function,
// "eval" for an unnamed one eval made, "" (null) for any other unnamed one.
func (vm *VM) frameFunctionName(f traceFrame) string {
	name := vm.frameDebugName(f)
	if name == "" && vm.frameEval(f) {
		return "eval"
	}
	return name
}

// frameDebugName is the debug name of the frame's function (V8's SharedFunctionInfo::DebugName), ""
// for an unnamed one.
func (vm *VM) frameDebugName(f traceFrame) string {
	var name string
	switch {
	case f.flags&frameBuiltin != 0:
		if n, ok := vm.builtinStackName(f); ok {
			return n
		}
		if f.fnObj.IsFunction() {
			name = vm.debugName(f.fnObj.Ref())
		}
	case f.flags&frameInlined != 0:
		if r, ok := vm.inlinedRun(f); ok {
			name = r.Callee
		}
	case f.fn&hostFrameBit != 0:
		m, idx := vm.frameProto(f)
		name = m.art.Funcs[idx].Name
		if m.hostCallee && f.fnObj.IsFunction() {
			name = vm.debugName(f.fnObj.Ref())
		}
	case f.fnObj.IsFunction():
		name = vm.debugName(f.fnObj.Ref())
	case vm.fnRefIdx(f.fn) != 0:
		name = vm.sharedName(f.fn)
	}
	return name
}

// isGlobalObject reports whether ref is a realm's global object.
func (vm *VM) isGlobalObject(ref uint32) bool {
	return ref == vm.globalObj || vm.realmsByGlobal[ref] != nil
}

// frameToplevel is V8's CallSiteInfo::IsToplevel: the receiver is the global object, null or undefined.
func (vm *VM) frameToplevel(f traceFrame) bool {
	if inlineRecvName(f.flags) != "" {
		return false
	}
	return f.recv == value.Undefined || f.recv == value.Null || f.recv.IsObjectLike() && vm.isGlobalObject(f.recv.Ref())
}

// frameMethodCall is V8's CallSiteInfo::IsMethodCall. A builtin V8 gives a name for stack traces
// shows that name alone, as a frame that is none.
func (vm *VM) frameMethodCall(f traceFrame) bool {
	if _, named := vm.builtinStackName(f); named {
		return false
	}
	return (f.fn&hostFrameBit == 0 || f.flags&(frameBuiltin|frameHostCall) != 0) && !vm.frameToplevel(f) && f.flags&frameConstruct == 0
}

// receiverChain is where a lookup on receiver v starts: v itself, or for a primitive, the prototype
// its wrapper would have, with own false since a wrapper's own properties hold no function.
func (vm *VM) receiverChain(v value.Value) (ref uint32, own bool) {
	if v.IsObjectLike() {
		return v.Ref(), true
	}
	return vm.primitiveProto(v), false
}

// isProxyObject reports whether ref is a proxy.
func (vm *VM) isProxyObject(ref uint32) bool {
	cell := vm.objInternal(ref)
	return cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagProxy
}

// frameTypeName is V8's CallSiteInfo::GetTypeName: for a method call, the debug name of a function
// receiver when it has one (FeatureFunctionNames), "Proxy" for a proxy receiver, else the
// receiver's constructor name (JSReceiver::GetConstructorName); "" (null) otherwise.
func (vm *VM) frameTypeName(f traceFrame) string {
	if !vm.frameMethodCall(f) {
		return ""
	}
	if name := inlineRecvName(f.flags); name != "" {
		return name
	}
	if vm.featureOn(FeatureFunctionNames) && f.recv.IsFunction() && vm.isPlainFunction(f.recv.Ref()) {
		if name := vm.debugName(f.recv.Ref()); name != "" {
			return name
		}
	}
	if f.recv.IsObjectLike() && vm.isProxyObject(f.recv.Ref()) {
		return "Proxy"
	}
	return vm.constructorName(f.recv)
}

// initialCtorKey keeps, on the prototype object the engine made for a function, that function: what
// V8 reads from the hidden class of an object `new F` made (its map's constructor), which names the
// object in a stack trace even once a script redefined the prototype's "constructor" (node's
// Module.prototype has an accessor there). A prototype a script gave a function before its first
// construct keeps that function too (nameInitialProto). On a prototype an embedder named
// (SetClassName) it keeps the name.
const initialCtorKey = "\x00initial.constructor"

// keptCtorKey keeps, on an object whose prototype changed, the record initialCtorKey left on its
// first prototype: V8 names the object by its map's constructor, which a prototype transition carries
// over, so a Channel given ActiveChannel's prototype is still a Channel. V8 has no such constructor
// for an object that no `new` of a base constructor made (a literal's is Object; a derived class's
// instance is named by its chain), so neither is kept. Keeping no hidden class, the engine cannot
// tell an object Object.create made from one `new` made: it keeps its first prototype's name.
// Undefined kept there marks an object a construct made for a new.target other than its target
// (constructedFor): named by its chain, as V8's map of it is not new_target_is_base.
const keptCtorKey = "\x00kept.constructor"

// constructedFor marks res, which a construct of target made for newTarget, as named by its chain
// when newTarget is another, base constructor whose prototype names res: V8 makes such an object a
// map that is not new_target_is_base. A derived newTarget needs no mark: constructorName never names
// an object by a derived constructor's record.
func (vm *VM) constructedFor(res, target, newTarget value.Value) error {
	if !res.IsObjectLike() || target.Ref() == newTarget.Ref() {
		return nil
	}
	if fp := vm.jsFuncProto(newTarget.Ref()); fp != nil && fp.DerivedCtor {
		return nil
	}
	if vm.isProxyObject(res.Ref()) || vm.hasPrivateSlot(res.Ref(), keptCtorKey) {
		return nil
	}
	p := vm.readU32(res.Ref(), value.ObjProtoOff)
	if p == 0 {
		return nil
	}
	if c, _, ok := vm.privateSlot(p, initialCtorKey); !ok || !c.IsFunction() || c.Ref() != newTarget.Ref() {
		return nil
	}
	return vm.setPrivateSlot(res.Ref(), keptCtorKey, value.Undefined)
}

// nameInitialProto records ctor on the prototype of objRef, the instance of ctor's first construct,
// when that prototype is no function's (a script replaced ctor.prototype before it): V8 makes ctor's
// initial map then, with ctor its constructor, so what ctor makes is named by it. A prototype another
// function's record names keeps that name, where V8 names each function's instances by its own initial
// map, and a prototype a script gives ctor after its first construct goes unrecorded, as the native
// construct path takes no such step.
func (vm *VM) nameInitialProto(objRef uint32, ctor value.Value) error {
	p := vm.readU32(objRef, value.ObjProtoOff)
	if p == 0 || vm.isProxyObject(p) || vm.hasPrivateSlot(p, initialCtorKey) {
		return nil
	}
	return vm.setPrivateSlot(p, initialCtorKey, ctor)
}

// keepCtorName keeps on objRef, whose prototype is about to change, the name its prototype gives it.
func (vm *VM) keepCtorName(objRef uint32) error {
	p := vm.readU32(objRef, value.ObjProtoOff)
	if p == 0 || vm.hasPrivateSlot(objRef, keptCtorKey) {
		return nil
	}
	c, _, ok := vm.privateSlot(p, initialCtorKey)
	if !ok {
		return nil
	}
	if c.IsFunction() {
		if fp := vm.jsFuncProto(c.Ref()); fp != nil && fp.DerivedCtor {
			return nil
		}
		if name := vm.debugName(c.Ref()); name == "" || name == "Object" {
			return nil
		}
	}
	return vm.setPrivateSlot(objRef, keptCtorKey, c)
}

// ConstructorName is constructorName for an embedder, v8::Object::GetConstructorName.
func (vm *VM) ConstructorName(v value.Value) string { return vm.constructorName(v) }

// SetClassName names the objects of prototype proto name, as V8 names the instances of a
// FunctionTemplate by its class name (v8::FunctionTemplate::SetClassName): the record
// initialCtorKey keeps is the name itself.
func (vm *VM) SetClassName(proto value.Value, name string) error {
	if !proto.IsObjectLike() {
		return vm.throwType("class name of a primitive")
	}
	s, err := vm.AllocString(name)
	if err != nil {
		return err
	}
	return vm.setPrivateSlot(proto.Ref(), initialCtorKey, s)
}

// constructorName is V8's JSReceiver::GetConstructorName of ToObject(v): the debug name of the
// function whose prototype v was made with, then the first string own @@toStringTag on its prototype
// chain, or the compiled name of a function own "constructor" of an object past v on that chain (each
// name neither empty nor "Object"), else v's class name.
//
// Objects keep no hidden class here, so the first step reads the record initialCtorKey leaves on v's
// prototype, or the one v kept when its prototype changed (keptCtorKey): an instance of a function
// whose prototype a script replaced is named by the chain. An instance of a derived class is named by
// the chain too, as V8 skips the map's constructor of an object its base made for another new.target
// (!new_target_is_base). A function's prototype object (one that keeps initialCtorKey itself) is named
// by the chain, as V8 skips the map's constructor of a prototype map: a class's prototype by its own
// @@toStringTag, not by its parent's constructor. A generator object is its generator function's,
// whatever its prototype.
func (vm *VM) constructorName(v value.Value) string {
	if v.IsObjectLike() && !vm.isProxyObject(v.Ref()) {
		if c := vm.objInternal(v.Ref()); c != 0 && vm.mem.Cell(mem.Ref(c)).Tag == value.TagGenerator {
			if name := vm.generatorDebugName(c); name != "" && name != "Object" {
				return name
			}
		}
		if vm.hasPrivateSlot(v.Ref(), iterHelperUnderlyingKey) || vm.hasPrivateSlot(v.Ref(), iterWrapUnderlyingKey) {
			return "Iterator" // V8 makes an iterator helper and Iterator.from's wrapper with %Iterator% as their constructor
		}
		var c value.Value
		var ok bool
		if !vm.hasPrivateSlot(v.Ref(), initialCtorKey) {
			c, _, ok = vm.privateSlot(v.Ref(), keptCtorKey)
			if p := vm.readU32(v.Ref(), value.ObjProtoOff); !ok && p != 0 {
				c, _, ok = vm.privateSlot(p, initialCtorKey)
			}
		}
		switch {
		case !ok:
		case c.IsString():
			return vm.strContentBE(c.Ref())
		case c.IsFunction():
			if p := vm.jsFuncProto(c.Ref()); p != nil && p.DerivedCtor {
				break
			}
			if name := vm.ctorMapName(c.Ref()); name != "" && name != "Object" {
				return name
			}
		}
	}
	ref, own := vm.receiverChain(v)
	tag, ctor := vm.symToStringTag, vm.mustKey("constructor")
	for depth := 0; ref != 0 && depth < 64; depth++ {
		if tag != 0 {
			if cell, off, flags, found := vm.ownEntry(ref, tag); found && flags&value.PropAccessor == 0 {
				if t := vm.entryValue(cell, off); t.IsString() {
					return vm.strContentBE(t.Ref())
				}
			}
		}
		if !own {
			if cell, off, flags, found := vm.ownEntry(ref, ctor); found && flags&value.PropAccessor == 0 {
				if c := vm.entryValue(cell, off); c.IsFunction() {
					if p := vm.jsFuncProto(c.Ref()); p != nil || vm.isPlainFunction(c.Ref()) {
						if name := vm.sharedNameOf(c.Ref()); name != "" && name != "Object" {
							return name
						}
					}
				}
			}
		}
		if vm.isProxyObject(ref) {
			break
		}
		own = false
		ref = vm.readU32(ref, value.ObjProtoOff)
	}
	if !v.IsObjectLike() {
		return primitiveClassName(v)
	}
	return vm.className(v.Ref())
}

// generatorDebugName is the debug name of the function that made generator cell c, read from the
// function object its frame keeps.
func (vm *VM) generatorDebugName(c uint32) string {
	fn := vm.readU32(c, value.GenFuncOff)
	if frame := vm.readU32(c, value.GenFrameOff); frame != 0 && vm.featureOn(FeatureFunctionNames) {
		if fo := vm.readFuncObj(mem.Ref(frame), vm.protoRef(fn).NumRegs); fo.IsFunction() {
			return vm.debugName(fo.Ref())
		}
	}
	return vm.sharedName(fn)
}

// ctorMapName is the name GetConstructorName gives an object by the function its map was made by:
// the function's debug name, its compiled name without FeatureFunctionNames (V8 12.9's
// SharedFunctionInfo::DebugName).
func (vm *VM) ctorMapName(ref uint32) string {
	if vm.featureOn(FeatureFunctionNames) {
		return vm.debugName(ref)
	}
	return vm.sharedNameOf(ref)
}

// isPlainFunction reports whether function object ref is a JSFunction to V8: a JavaScript function
// or a builtin, not a bound function or a proxy.
func (vm *VM) isPlainFunction(ref uint32) bool {
	cell := vm.objInternal(ref)
	return cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell
}

// isClassCtor reports whether function object ref is a class's constructor.
func (vm *VM) isClassCtor(ref uint32) bool {
	p := vm.jsFuncProto(ref)
	return p != nil && p.IsClassCtor
}

// sharedNameOf is V8's SharedFunctionInfo::DebugName of function object ref: the compiled name of a
// JavaScript function, a builtin's name.
func (vm *VM) sharedNameOf(ref uint32) string {
	cell := vm.objInternal(ref)
	if cell != 0 && vm.mem.Cell(mem.Ref(cell)).Tag == value.TagFuncCell && vm.readU32(cell, value.FuncKindOff) == value.FuncKindJS {
		return vm.sharedName(vm.readU32(cell, value.FuncTargetOff))
	}
	return vm.functionName(ref)
}

// primitiveClassName is the class name of a primitive's wrapper.
func primitiveClassName(v value.Value) string {
	switch {
	case v.IsString():
		return "String"
	case v.IsNumber():
		return "Number"
	case v.IsBool():
		return "Boolean"
	case v.IsSymbol():
		return "Symbol"
	case v.IsBigInt():
		return "BigInt"
	}
	return "Object"
}

// className is V8's JSReceiver::class_name: builtinTag, and what it leaves to "Object" that V8 names.
func (vm *VM) className(ref uint32) string {
	if cell := vm.objInternal(ref); cell != 0 {
		switch vm.mem.Cell(mem.Ref(cell)).Tag {
		case value.TagFuncCell, value.TagBound, value.TagWrappedFunc:
			return "Function"
		}
	}
	if vm.isGlobalObject(ref) {
		return "global"
	}
	if vm.hasPrivateSlot(ref, asyncFromSyncIterKey) {
		return "Async-from-Sync Iterator"
	}
	return vm.builtinTag(ref)
}

func (vm *VM) hasPrivateSlot(ref uint32, key string) bool {
	_, _, ok := vm.privateSlot(ref, key)
	return ok
}

// frameMethodName is V8's CallSiteInfo::GetMethodName: the property of the receiver the frame's
// function was reached through. The function's compiled name ("get "/"set " dropped) when the
// receiver's chain holds the function under it, else the one enumerable string key on that chain
// that holds it; "" (null) for none, several, or no receiver. A host frame's compiled name is its
// site's; with no function object, its site's method key stands for the lookup.
func (vm *VM) frameMethodName(f traceFrame) string {
	if inlineRecvName(f.flags) != "" && f.fnObj.IsFunction() {
		return vm.debugName(f.fnObj.Ref())
	}
	if f.recv == value.Undefined || f.recv == value.Null {
		return ""
	}
	var name string
	switch {
	case f.fn&hostFrameBit != 0 && f.flags&frameBuiltin == 0:
		m, idx := vm.frameProto(f)
		if !f.fnObj.IsFunction() {
			return m.hostMethod
		}
		name = m.art.Funcs[idx].Name
		if m.hostCallee {
			name = vm.sharedNameOf(f.fnObj.Ref())
		}
	case !f.fnObj.IsFunction():
		return ""
	case vm.isFieldInitializer(f.fnObj.Ref()):
		return "" // a class's field initializer is no method
	default:
		name = vm.sharedNameOf(f.fnObj.Ref())
	}
	fn := f.fnObj.Ref()
	if after, ok := strings.CutPrefix(name, "get "); ok {
		name = after
	} else if after, ok := strings.CutPrefix(name, "set "); ok {
		name = after
	}
	if name != "" {
		if found, ok := vm.methodAt(f.recv, name, fn); ok {
			if found {
				return name
			}
		}
	}
	return vm.inferMethodName(f.recv, fn)
}

// methodAt looks key up on receiver v's chain (stopping at a proxy, as V8's lookup does for a name it
// cannot answer without a trap): found when the property it finds holds fn as its value, getter or
// setter. ok is false when key cannot be a property name.
func (vm *VM) methodAt(v value.Value, key string, fn uint32) (found, ok bool) {
	k, err := vm.internPropKey(key)
	if err != nil {
		return false, false
	}
	ref, _ := vm.receiverChain(v)
	for depth := 0; ref != 0 && depth < 64; depth++ {
		if vm.isProxyObject(ref) {
			return false, true
		}
		if cell, off, flags, hit := vm.ownEntry(ref, k); hit {
			return vm.entryHolds(cell, off, flags, fn), true
		}
		if idx, isIdx := canonicalIndexString(key); isIdx {
			if el, has := vm.ownElement(ref, idx); has {
				return el.IsFunction() && el.Ref() == fn, true
			}
		}
		ref = vm.readU32(ref, value.ObjProtoOff)
	}
	return false, true
}

// ownElement is objRef's own dense array element idx, ok false for a hole or none (a sparse array's
// tail and a plain object's index keys are named entries).
func (vm *VM) ownElement(objRef, idx uint32) (value.Value, bool) {
	elems := vm.arrayElements(objRef)
	if elems == 0 {
		return value.Undefined, false
	}
	v := vm.elemAt(elems, idx)
	return v, v != value.Undefined
}

// entryHolds reports whether a property entry holds fn: as its data value, or its getter or setter.
func (vm *VM) entryHolds(cell uint32, off int, flags, fn uint32) bool {
	if vm.legacyEntry(cell, off, flags) {
		return false
	}
	if flags&value.PropAccessor == 0 {
		v := vm.entryValue(cell, off)
		return v.IsFunction() && v.Ref() == fn
	}
	acc := vm.entryPayload(cell, off)
	g, s := vm.accessorGetter(acc), vm.accessorSetter(acc)
	if vm.isLazyDataGetter(g) {
		return false
	}
	return g.IsFunction() && g.Ref() == fn || s.IsFunction() && s.Ref() == fn
}

// inferMethodName is V8's InferMethodName: the enumerable string key, on receiver v's chain up to a
// proxy, whose property holds fn; "" when none does or two different keys do.
func (vm *VM) inferMethodName(v value.Value, fn uint32) string {
	ref, _ := vm.receiverChain(v)
	name, ambiguous := uint32(0), false
	for depth := 0; ref != 0 && depth < 64 && !ambiguous; depth++ {
		if vm.isProxyObject(ref) {
			break
		}
		vm.forEachEntry(ref, func(cell uint32, off int, key uint32) bool {
			flags := vm.readU32(cell, off+value.PropFlagsOff)
			if !isOwnProperty(flags) || flags&value.PropEnumerable == 0 || vm.isSymbolKey(key) || !vm.entryHolds(cell, off, flags, fn) {
				return true
			}
			if _, isIdx := canonicalIndexString(vm.mem.ViewString(key)); isIdx {
				return true // an element, which V8 keeps apart from the named properties it searches
			}
			if name != 0 && name != key {
				ambiguous = true
				return false
			}
			name = key
			return true
		})
		ref = vm.readU32(ref, value.ObjProtoOff)
	}
	if ambiguous || name == 0 {
		return ""
	}
	return vm.strContentBE(name)
}

// isIdentifierName is V8's String::IsIdentifier.
func isIdentifierName(s string) bool {
	return !strings.ContainsRune(s, '\\') && parser.IsIdentifier(s)
}

// endsWithMethodName is V8's StringEndsWithMethodName: subject is method, or ends with "." or " "
// and method.
func endsWithMethodName(subject, method string) bool {
	if subject == method {
		return true
	}
	if !strings.HasSuffix(subject, method) || len(subject) == len(method) {
		return false
	}
	c := subject[len(subject)-len(method)-1]
	return c == '.' || c == ' '
}

// frameName is the part of V8's SerializeJSStackFrame line ahead of the location: "" when the line is
// the location alone.
func (vm *VM) frameName(f traceFrame) string {
	fname := vm.frameFunctionName(f)
	switch {
	case vm.frameMethodCall(f):
		return vm.methodCallName(f, fname)
	case f.flags&frameConstruct != 0:
		if fname == "" {
			fname = "<anonymous>"
		}
		return "new " + fname
	}
	return fname
}

// methodCallName is V8's AppendMethodCall: V8 12.9's types a class constructor receiver by its debug
// name (without FeatureFunctionNames).
func (vm *VM) methodCallName(f traceFrame, fname string) string {
	typeName := vm.frameTypeName(f)
	if !vm.featureOn(FeatureFunctionNames) && f.recv.IsFunction() && vm.isClassCtor(f.recv.Ref()) {
		if name := vm.debugName(f.recv.Ref()); name != "" {
			typeName = name
		}
	}
	method := vm.frameMethodName(f)
	var b strings.Builder
	if fname != "" {
		if typeName != "" && isIdentifierName(fname) && fname != typeName {
			b.WriteString(typeName)
			b.WriteByte('.')
		}
		b.WriteString(fname)
		if method != "" && !endsWithMethodName(fname, method) {
			b.WriteString(" [as ")
			b.WriteString(method)
			b.WriteByte(']')
		}
		return b.String()
	}
	if typeName != "" {
		b.WriteString(typeName)
		b.WriteByte('.')
	}
	if method != "" {
		b.WriteString(method)
	} else {
		b.WriteString("<anonymous>")
	}
	return b.String()
}
