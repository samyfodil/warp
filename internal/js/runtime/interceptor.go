package runtime

import (
	"fmt"
	"slices"

	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// Intercepted globals: a realm whose global object an embedder intercepts, as V8 does for a context
// made from a global template with named and indexed property handlers (node's vm contexts).
//
// The realm's global object (its `this`, `globalThis`, the key it is known by) is a global proxy: a
// cell shaped like a Proxy's whose target is the realm's own global object, which InstallBuiltins
// filled, and whose handler is a marker object naming the Interceptor. Every operation that reaches
// the proxy (the Proxy dispatch already threaded through the engine) asks the interceptor first; one
// it declines goes on against the target as the ordinary operation, with none of Proxy's invariant
// checks, as V8's LookupIterator visits its INTERCEPTOR state before the global's own properties.
//
// Global variable access follows V8: a load asks the getter; a contextual store (`x = v`, and a
// declared global's initialization) asks the setter with contextual set, then stores on the target
// unless intercepted; a `var` declaration defines on the target without asking (V8's
// OWN_SKIP_INTERCEPTOR); a let/const/class lives in the realm's lexical record and is never
// intercepted. The free-global box cache only caches the global object's own properties, and the proxy
// has none, so lowered code always resolves an intercepted realm's globals through these paths.

// Interceptor is an embedder's handlers on a realm's global object. Each reports whether it
// intercepted the operation; declining lets the operation go on against the realm's own global
// properties. global is the realm's global object (its proxy); key is a String or Symbol.
type Interceptor interface {
	// Get is [[Get]]: the value, when intercepted.
	Get(global, key value.Value) (v value.Value, intercepted bool, err error)
	// Set is [[Set]]. contextual is a store to a variable (`x = v`) rather than to a property of the
	// global (`this.x = v`); throwOnError is the store's strictness.
	Set(global, key, v value.Value, contextual, throwOnError bool) (intercepted bool, err error)
	// Query reports a property's presence and its attribute flags (value.PropWritable,
	// PropEnumerable, PropConfigurable).
	Query(global, key value.Value) (flags uint32, intercepted bool, err error)
	// Delete is [[Delete]]: the result, when intercepted.
	Delete(global, key value.Value) (deleted, intercepted bool, err error)
	// Define is [[DefineOwnProperty]] with a property descriptor object.
	Define(global, key, desc value.Value) (intercepted bool, err error)
	// Descriptor is [[GetOwnProperty]]: a property descriptor object, when intercepted.
	Descriptor(global, key value.Value) (desc value.Value, intercepted bool, err error)
	// Keys is the interceptor's own keys, reported after the global's own.
	Keys(global value.Value) ([]value.Value, error)
}

// ForwardingInterceptor is an Interceptor whose Get of a string key is declarative: the [[Get]] of the
// object Forward names when that object has the key, on itself or its prototype chain (the object the
// receiver), else the realm's own global object's (declining when neither has it), a result that is
// the forward object reading as the global. The forward object is the same while the global lives
// (undefined while there is none). The engine may then read such a realm's global variables from its
// global box cache (cacheForwardedGlobal), without asking Get.
type ForwardingInterceptor interface {
	Interceptor
	Forward(global value.Value) value.Value
}

// interceptorEntry is the handlers of an intercepted realm's global proxy or of an intercepted object
// (holder). named answers string and symbol keys, indexed array-index keys; a nil one declines.
type interceptorEntry struct {
	named, indexed Interceptor
	global         uint32
	object         bool
}

// handlerFor is the interceptor answering keyRef, nil when none does.
func (vm *VM) handlerFor(e *interceptorEntry, keyRef uint32) Interceptor {
	if !vm.isSymbolKey(keyRef) {
		if _, ok := canonicalIndexString(vm.mem.ReadString(keyRef)); ok {
			return e.indexed
		}
	}
	return e.named
}

// CreateInterceptedRealm builds a fresh realm (CreateRealm) whose global object ic intercepts, and
// returns that global object. Its globalThis is the global object too.
func (vm *VM) CreateInterceptedRealm(ic Interceptor) (value.Value, error) {
	inner, err := vm.CreateRealm()
	if err != nil {
		return value.Undefined, err
	}
	handler, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(handler.Ref(), value.ObjProtoOff, 0)
	proxy, err := vm.newProxy(inner, handler)
	if err != nil {
		return value.Undefined, err
	}
	if vm.interceptors == nil {
		vm.interceptors = map[uint32]*interceptorEntry{}
	}
	vm.interceptors[handler.Ref()] = &interceptorEntry{named: ic, indexed: ic, global: proxy.Ref()}
	r := vm.realmsByGlobal[inner.Ref()]
	delete(vm.realmsByGlobal, inner.Ref())
	r.globalObj = proxy.Ref()
	vm.realmsByGlobal[proxy.Ref()] = r
	for fp, g := range vm.realmByFuncProto {
		if g == inner.Ref() {
			vm.realmByFuncProto[fp] = proxy.Ref()
		}
	}
	key, err := vm.internPropKey("globalThis")
	if err != nil {
		return value.Undefined, err
	}
	if err := vm.defineOwnProp(inner.Ref(), key, proxy, value.PropWritable|value.PropConfigurable); err != nil {
		return value.Undefined, err
	}
	return proxy, nil
}

// NewInterceptedObject makes an object whose properties named (string and symbol keys) and indexed
// (array-index keys) intercept, either nil to intercept none: an instance of a V8 object template
// with named and indexed property handlers. Its prototype is proto, an object or null.
//
// It is a global proxy's kind of cell over an ordinary object, with V8's rules for an object with
// interceptors: the setter runs only when the object is the receiver of the store (an inheriting
// receiver gets its own property, unless the interceptor's query reports the key read-only), and the
// object cannot be made non-extensible.
func (vm *VM) NewInterceptedObject(named, indexed Interceptor, proto value.Value) (value.Value, error) {
	target, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	var p uint32
	if proto.IsObjectLike() {
		p = proto.Ref()
	}
	vm.writeU32(target.Ref(), value.ObjProtoOff, p)
	return vm.intercept(target, named, indexed)
}

// NewTemplateInstance makes an instance of a V8 object template (docs/81): callable through call, a
// host function's template (NewHostInstance), when call is one, else an ordinary object; intercepted
// by named and indexed when either is set (NewInterceptedObject); with the [[IsHTMLDDA]] slot when
// undetectable; code-like (ObjCodeLikeAux) when codeLike. Its prototype is proto, an object or null.
// Its own data properties are names holding vals (Template::Set), made before any interceptor sees
// the object. A callable instance has no own length or name, and call's Go function gets it as its
// HostData; call must stay alive while the instance can be called, as NewHostInstance's proto must.
func (vm *VM) NewTemplateInstance(named, indexed Interceptor, call value.Value, undetectable, codeLike bool, proto value.Value, names, vals []value.Value) (value.Value, error) {
	keys, err := vm.templateKeys(names)
	if err != nil {
		return value.Undefined, err
	}
	var obj value.Value
	if call.IsFunction() {
		// Its data is the instance, written once that is made.
		if obj, err = vm.NewHostInstance(call, call); err != nil {
			return value.Undefined, err
		}
		vm.markNonConstructor(obj)
		for _, name := range []string{"length", "name"} {
			key, err := vm.internPropKey(name)
			if err != nil {
				return value.Undefined, err
			}
			vm.deleteProp(obj.Ref(), key)
		}
	} else if obj, err = vm.newObject(); err != nil {
		return value.Undefined, err
	}
	if _, err := vm.ordinarySetProto(obj.Ref(), proto); err != nil {
		return value.Undefined, err
	}
	for i, k := range keys {
		if err := vm.appendProp(obj.Ref(), k, vals[i], value.DefaultDataAttrs); err != nil {
			return value.Undefined, err
		}
	}
	target := obj
	if named != nil || indexed != nil {
		if obj, err = vm.intercept(target, named, indexed); err != nil {
			return value.Undefined, err
		}
	}
	if call.IsFunction() {
		cell := mem.Ref(vm.objInternal(target.Ref()))
		vm.mem.Barrier(cell)
		vm.mem.WriteU32(cell, value.FuncFastDataOff, obj.Ref())
	}
	if undetectable {
		vm.mem.Cell(mem.Ref(obj.Ref())).Aux |= value.ObjUndetectableAux
	}
	if codeLike {
		vm.mem.Cell(mem.Ref(obj.Ref())).Aux |= value.ObjCodeLikeAux
	}
	return obj, nil
}

// templateKeys are the property keys of an object template's names, strings and symbols, an
// embedder's error when one is private or comes twice.
func (vm *VM) templateKeys(names []value.Value) ([]uint32, error) {
	keys := make([]uint32, len(names))
	for i, k := range names {
		keyRef, _, err := vm.propKeyArg(k)
		if err != nil {
			return nil, err
		}
		if vm.isPrivateSymRef(keyRef) || slices.Contains(keys[:i], keyRef) {
			return nil, fmt.Errorf("vm: object template name %d is private or given twice", i)
		}
		keys[i] = keyRef
	}
	return keys, nil
}

// TemplateBoilerplate is the boilerplate V8 clones for the instances of an object template with no
// hooks whose own data properties are names holding vals (Template::Set): an object of proto, an
// object or null, with those properties in order in one cell holding a direct entry for each, the
// cell a template object literal of those keys is born in. BoilerplateInstance copies it. It is a
// root of every collection until ReleaseTemplateBoilerplate. It takes fewer than
// heap.PropHashThreshold names (an object of that many keeps a hash index, which no copy may share)
// and no value that is an object, which every copy would share.
func (vm *VM) TemplateBoilerplate(proto value.Value, names, vals []value.Value) (uint32, error) {
	if len(names) >= heap.PropHashThreshold {
		return 0, fmt.Errorf("vm: an object template of %d names (at most %d)", len(names), heap.PropHashThreshold-1)
	}
	p, err := vm.templateProto(proto)
	if err != nil {
		return 0, err
	}
	keys, err := vm.templateKeys(names)
	if err != nil {
		return 0, err
	}
	direct := max(len(keys), value.DirectProps)
	obj, err := vm.mem.Alloc(value.TagObject, value.PlainBodySize(direct))
	if err != nil {
		return 0, err
	}
	vm.mem.Cell(obj).Aux = uint16(direct-value.DirectProps) << value.ObjCapExtraAuxShift
	ref := uint32(obj)
	vm.writeU32(ref, value.ObjProtoOff, p)
	for i, k := range keys {
		if vals[i].IsObjectLike() {
			return 0, fmt.Errorf("vm: object template value %d is an object", i)
		}
		if err := vm.appendProp(ref, k, vals[i], value.DefaultDataAttrs); err != nil {
			return 0, err
		}
	}
	vm.objTemplates = append(vm.objTemplates, ref)
	return ref, nil
}

// ReleaseTemplateBoilerplate lets the collector have bp (TemplateBoilerplate), which makes no more
// instances.
func (vm *VM) ReleaseTemplateBoilerplate(bp uint32) {
	if i := slices.Index(vm.objTemplates, bp); i >= 0 {
		vm.objTemplates = slices.Delete(vm.objTemplates, i, i+1)
	}
}

// BoilerplateInstance is a fresh object copied from bp (TemplateBoilerplate) with prototype proto,
// an object or null, its properties holding vals, one per name in order, when vals is not nil.
func (vm *VM) BoilerplateInstance(bp uint32, proto value.Value, vals []value.Value) (value.Value, error) {
	p, err := vm.templateProto(proto)
	if err != nil {
		return value.Undefined, err
	}
	c := vm.mem.Cell(mem.Ref(bp))
	size, aux := c.Size, c.Aux
	obj, err := vm.mem.Alloc(value.TagObject, size-mem.CellHeaderSize)
	if err != nil {
		return value.Undefined, err
	}
	// The bodies are fetched after the allocation, which may grow the backing.
	vm.mem.Cell(obj).Aux = aux
	copy(vm.mem.Body(obj), vm.mem.Body(mem.Ref(bp)))
	ref := uint32(obj)
	if vm.readU32(ref, value.ObjProtoOff) != p {
		// The boilerplate's shape is one of its own prototype's.
		vm.writeU32(ref, value.ObjProtoOff, p)
		vm.writeU32(ref, value.ObjShapeOff, 0)
	}
	if vm.readU32(ref, value.ObjFlagsOff)&value.ObjHasIndexedEntry != 0 {
		vm.dropIdxMemo() // as the append of an index key does (objHashAfterAppend)
	}
	for i, v := range vals {
		vm.heap.WriteCellValue(ref, value.ObjEntriesOff+i*value.PropEntrySize+value.PropValueOff, v)
	}
	return value.NewObject(ref), nil
}

// InstanceKeys are an object template's names as the keys ConfigureInstance gives an object
// (TemplateKeys).
type InstanceKeys struct {
	refs []uint32
	// plain: no key is one an append reports (objHashAfterAppend's "return", @@iterator, a typed
	// array getter's name, an array index), so ConfigureInstance appends them all at once.
	plain bool
}

// TemplateKeys is names as the keys of an object template: each a string or a symbol, none private
// and none given twice.
func (vm *VM) TemplateKeys(names []value.Value) (*InstanceKeys, error) {
	refs, err := vm.templateKeys(names)
	if err != nil {
		return nil, err
	}
	ik := &InstanceKeys{refs: refs, plain: true}
	for _, k := range refs {
		if k == vm.returnKey || k == vm.symIterator || vm.taGetterKey(k) {
			ik.plain = false
		} else if !vm.isSymbolKey(k) {
			if _, ok := canonicalIndexString(vm.keyIndexView(k)); ok {
				ik.plain = false
			}
		}
	}
	return ik, nil
}

// ConfigureInstance gives obj, an ordinary extensible object with no own properties, the data
// properties keys[i] = vals[i] (enumerable, configurable and writable) in order, as V8 configures an
// API constructor's receiver from its instance template (ApiNatives::ConfigureInstance). It is the
// [[Set]] of each: ok is false, with nothing done, for any other obj and when obj's prototype chain
// has a key as an accessor or a read-only property, where an assignment is no definition.
func (vm *VM) ConfigureInstance(obj value.Value, keys *InstanceKeys, vals []value.Value) (ok bool, err error) {
	if !obj.IsObjectLike() || vm.anyDeferredNs {
		return false, nil
	}
	ref := obj.Ref()
	const refuse = value.ObjModuleNamespace | value.ObjNonExtensible | value.ObjBoxedProps | value.ObjWatched
	if vm.objInternal(ref) != 0 || vm.readU32(ref, value.ObjFlagsOff)&refuse != 0 ||
		vm.readU32(ref, value.ObjCountOff) != 0 || vm.heap.HashRef(ref) != 0 || ref == vm.globalLexicalObj {
		return false, nil
	}
	proto := vm.readU32(ref, value.ObjProtoOff)
	for _, k := range keys.refs {
		if !vm.assignDefines(proto, k) {
			return false, nil
		}
	}
	if !keys.plain {
		for i, k := range keys.refs {
			if err := vm.appendPropAt(ref, k, vals[i], value.DefaultDataAttrs, uint32(i)); err != nil {
				return true, err
			}
		}
		return true, nil
	}
	return true, vm.appendAll(ref, keys.refs, vals, nil)
}

// appendAll is appendPropAt of each of keys in turn on objRef, which has no entries and none of the
// marks an append reports to, of keys no append reports: the entries and the shape, then the hash
// index once for them all. Entry i has the attributes flags[i], a writable, enumerable and
// configurable data property's for nil flags.
func (vm *VM) appendAll(objRef uint32, keys []uint32, vals []value.Value, flags []uint32) error {
	var cell uint32
	var eOff int
	for i, k := range keys {
		f := uint32(value.DefaultDataAttrs)
		if flags != nil {
			f = flags[i]
		}
		var err error
		if cell, eOff, err = vm.heap.WriteEntry(objRef, uint32(i), k, vals[i], f); err != nil {
			return err
		}
		n := uint32(i) + 1
		vm.heap.ShapeAppended(objRef, k, cell, eOff, n, vm.appendRoot(objRef, n))
	}
	if len(keys) == 0 {
		return nil
	}
	return vm.heap.IndexAppended(objRef, keys[len(keys)-1], cell, eOff, uint32(len(keys)))
}

// assignDefines reports whether assigning key to an extensible ordinary object whose prototype is
// start, and which has no own property key, defines it there (setInherited's append): the first
// object of the chain with an own property key holds it as a writable data property, or none does,
// each object up to there an ordinary one. The chain cache answers a key no object has.
func (vm *VM) assignDefines(start, key uint32) bool {
	if start == 0 || vm.chainAbsent(start, key) {
		return true
	}
	for p := start; p != 0; p = vm.readU32(p, value.ObjProtoOff) {
		if vm.objInternal(p) != 0 || vm.isNamespace(p) {
			return false
		}
		if _, _, flags, found := vm.ownEntry(p, key); found {
			return flags&value.PropAccessor == 0 && flags&value.PropWritable != 0
		}
	}
	vm.chainFill(start, 0, key, 0, 0)
	return true
}

// templateProto is the prototype ref of a template instance's proto, an object or null.
func (vm *VM) templateProto(proto value.Value) (uint32, error) {
	switch {
	case proto.IsObjectLike():
		return proto.Ref(), nil
	case proto == value.Null:
		return 0, nil
	}
	return 0, vm.protoNotObject(proto)
}

// intercept makes the intercepted object over target, an ordinary object or function.
func (vm *VM) intercept(target value.Value, named, indexed Interceptor) (value.Value, error) {
	handler, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	vm.writeU32(handler.Ref(), value.ObjProtoOff, 0)
	obj, err := vm.newProxy(target, handler)
	if err != nil {
		return value.Undefined, err
	}
	if vm.interceptors == nil {
		vm.interceptors = map[uint32]*interceptorEntry{}
	}
	vm.interceptors[handler.Ref()] = &interceptorEntry{named: named, indexed: indexed, global: obj.Ref(), object: true}
	return obj, nil
}

// pruneInterceptors forgets the intercepted objects the collector found dead (run after marking), and
// the dead objects forwarded global reads rested on, whose cells the sweep may hand to new objects:
// those reads' entries die with them.
func (vm *VM) pruneInterceptors() {
	for h, e := range vm.interceptors {
		if e.object && !vm.finRegLive(h) {
			delete(vm.interceptors, h)
		}
	}
	dead := false
	for o := range vm.globalWatch {
		if !vm.finRegLive(o) {
			delete(vm.globalWatch, o)
			dead = true
		}
	}
	if dead {
		vm.bumpGlobalGen()
	}
}

// isIntercepted reports whether objRef is an intercepted object or global proxy.
func (vm *VM) isIntercepted(objRef uint32) bool {
	_, h, ok := vm.proxyParts(objRef)
	return ok && vm.interceptorOf(h) != nil
}

// interceptorOf is the interceptor of a proxy's handler, nil for an ordinary Proxy.
func (vm *VM) interceptorOf(handlerRef uint32) *interceptorEntry {
	if len(vm.interceptors) == 0 || handlerRef == 0 {
		return nil
	}
	return vm.interceptors[handlerRef]
}

// globalInterceptor is the running realm's interceptor and its own global object, when its global is
// intercepted.
func (vm *VM) globalInterceptor() (*interceptorEntry, uint32) {
	if len(vm.interceptors) == 0 || vm.globalObj == 0 {
		return nil, 0
	}
	cell := vm.objInternal(vm.globalObj)
	if cell == 0 || vm.mem.Cell(mem.Ref(cell)).Tag != value.TagProxy {
		return nil, 0
	}
	e := vm.interceptors[vm.readU32(cell, value.ProxyHandlerOff)]
	if e == nil {
		return nil, 0
	}
	return e, vm.readU32(cell, value.ProxyTargetOff)
}

// globalBacking is the object holding the running realm's global properties: its global object, or
// for an intercepted realm the object behind its global proxy. The object record's own bindings
// (declarations, the host's globals) live there.
func (vm *VM) globalBacking() uint32 {
	if _, target := vm.globalInterceptor(); target != 0 {
		return target
	}
	return vm.globalObj
}

// RealGet reads key from an intercepted realm's own global properties (and their prototype chain),
// skipping the interceptor: V8's GetRealNamedProperty on a global proxy. global may be any object,
// whose chain is walked as V8's LookupIterator walks it: an intercepted object answers by the object
// behind it, a Proxy by its get trap (found whatever it returns) or, without one, by its target, and
// any other object by its own property, a getter called with global as the receiver. found is false
// for an absent key.
func (vm *VM) RealGet(global, key value.Value) (v value.Value, found bool, err error) {
	obj, keyRef, err := vm.realTarget(global, key)
	if err != nil {
		return value.Undefined, false, err
	}
	for o := obj; o != 0; {
		if t, h, ok := vm.proxyParts(o); ok {
			if vm.interceptorOf(h) == nil {
				trap, err := vm.getTrap(h, "get")
				if err != nil {
					return value.Undefined, false, err
				}
				if trap != value.Undefined {
					v, err = vm.proxyGet(t, h, keyRef, global)
					return v, true, err
				}
			}
			o = t
			continue
		}
		own, err := vm.hasOwnProperty(o, keyRef)
		if err != nil {
			return value.Undefined, false, err
		}
		if own {
			v, err = vm.readMember(global, o, keyRef)
			return v, true, err
		}
		o = vm.readU32(o, value.ObjProtoOff)
	}
	return value.Undefined, false, nil
}

// RealOwnFlags is the attribute flags of key on an intercepted realm's own global properties or
// their prototype chain, skipping the interceptor: V8's GetRealNamedPropertyAttributes.
func (vm *VM) RealOwnFlags(global, key value.Value) (flags uint32, found bool, err error) {
	obj, keyRef, err := vm.realTarget(global, key)
	if err != nil {
		return 0, false, err
	}
	for o := obj; o != 0; {
		if _, _, f, ok := vm.ownEntry(o, keyRef); ok && f&value.PropDeleted == 0 {
			return f & (value.PropWritable | value.PropEnumerable | value.PropConfigurable), true, nil
		}
		if t, h, ok := vm.proxyParts(o); ok && vm.interceptorOf(h) != nil {
			o = t
			continue
		}
		o = vm.readU32(o, value.ObjProtoOff)
	}
	return 0, false, nil
}

func (vm *VM) realTarget(global, key value.Value) (uint32, uint32, error) {
	if !global.IsObjectLike() {
		return 0, 0, vm.throwType("not an object")
	}
	obj := global.Ref()
	if t, h, ok := vm.proxyParts(obj); ok && vm.interceptorOf(h) != nil {
		obj = t
	}
	keyRef, err := vm.propKeyOf(key)
	return obj, keyRef, err
}

// ── the global variable paths, for an intercepted realm ───────────────────────────────────────────

// cacheForwardedGlobal is cacheGlobalEntry for a realm whose global proxy e forwards its reads
// (ForwardingInterceptor) and whose own global object is target. keyRef read there is the forward
// object's own data property, or, when no object on the forward object's prototype chain has it,
// target's own data property: the entry names that value's slot with the forwarded flavor
// (value.GCacheForwardBits), and the cell's forward ref is the forward object. A getter, a key the
// prototype chain or target's own chain answers, and a link with exotic named properties stay
// uncached. The objects the verdict rests on are watched (watchForGlobals).
func (vm *VM) cacheForwardedGlobal(gcacheRef, constIdx uint32, e *interceptorEntry, target, keyRef uint32) {
	fi, ok := e.named.(ForwardingInterceptor)
	if !ok || vm.isSymbolKey(keyRef) {
		return
	}
	fwd := vm.icCallForward(fi, value.NewObject(e.global))
	if !fwd.IsObject() {
		return
	}
	var slot uint32
	for o := fwd.Ref(); o != 0; o = vm.readU32(o, value.ObjProtoOff) {
		if vm.objInternal(o) != 0 || vm.readU32(o, value.ObjFlagsOff)&(value.ObjModuleNamespace|value.ObjDeferredNamespace) != 0 {
			return
		}
		cell, off, flags, found := vm.ownEntry(o, keyRef)
		if !found || flags&value.PropDeleted != 0 {
			continue
		}
		if o != fwd.Ref() || flags&value.PropAccessor != 0 {
			return
		}
		if raw := vm.entryRaw(cell, off); raw.IsBox() {
			slot = raw.Ref()
		} else {
			slot = cell + uint32(off) + value.PropValueOff
		}
		vm.watchForGlobals(o, true)
		break
	}
	if slot == 0 {
		cell, off, flags, found := vm.ownEntry(target, keyRef)
		if !found || flags&(value.PropDeleted|value.PropAccessor) != 0 {
			return
		}
		raw := vm.entryRaw(cell, off)
		if !raw.IsBox() {
			return
		}
		slot = raw.Ref()
		for o := fwd.Ref(); o != 0; o = vm.readU32(o, value.ObjProtoOff) {
			vm.watchForGlobals(o, true)
		}
		vm.watchForGlobals(target, false)
	}
	if prev := vm.mem.ReadU32(mem.Ref(gcacheRef), value.GCacheForwardOff); prev != fwd.Ref() {
		if prev != 0 {
			vm.bumpGlobalGen()
		}
		vm.mem.WriteU32(mem.Ref(gcacheRef), value.GCacheForwardOff, fwd.Ref())
	}
	off := value.GCacheEntriesOff + int(constIdx)*value.GCacheEntrySize
	vm.mem.WriteU32(mem.Ref(gcacheRef), off, slot)
	vm.mem.WriteU32(mem.Ref(gcacheRef), off+4, vm.mem.ReadU32(mem.Ref(gcacheRef), value.GCacheGenOff)|value.GCacheForwardBits)
}

// watchForGlobals records that a forwarded global box cache entry rests on objRef: a delete or a
// repurpose of its entries bumps the global generation, and for a prototype chain link (link), which
// gets value.ObjAppendProto, so does a new entry or a new prototype (chainLinkAppended,
// noteProtoChange). A watched object without that flag is a global object (value.ObjBoxedProps).
func (vm *VM) watchForGlobals(objRef uint32, link bool) {
	if vm.globalWatch == nil {
		vm.globalWatch = map[uint32]bool{}
	}
	vm.globalWatch[objRef] = true
	if f := vm.readU32(objRef, value.ObjFlagsOff); link && f&value.ObjAppendProto == 0 {
		vm.writeU32(objRef, value.ObjFlagsOff, f|value.ObjAppendProto)
	}
}

// watchedForGlobals reports whether a forwarded global box cache entry rests on objRef.
func (vm *VM) watchedForGlobals(objRef uint32) bool {
	return len(vm.globalWatch) != 0 && vm.readU32(objRef, value.ObjFlagsOff)&(value.ObjAppendProto|value.ObjBoxedProps) != 0 &&
		vm.globalWatch[objRef]
}

// icReadGlobal is a global variable load: the getter, then the realm's own global properties.
// typeofSoft makes an unresolvable name undefined rather than a ReferenceError.
func (vm *VM) icReadGlobal(e *interceptorEntry, target, keyRef uint32, typeofSoft bool) (value.Value, error) {
	v, hit, err := vm.icCallGet(e.named, value.NewObject(e.global), vm.keyValue(keyRef))
	if err != nil || hit {
		return v, err
	}
	if typeofSoft {
		has, err := vm.globalHasRef(target, keyRef)
		if err != nil || !has {
			return value.Undefined, err
		}
		return vm.readBoundGlobal(target, keyRef)
	}
	return vm.readGlobalFromRef(target, keyRef)
}

// icPutGlobal is a contextual store (`x = v`): the setter; declined, a store on the realm's own
// global, which in strict code must find the name with the interceptor or on the global. A name the
// query reports read-only is not stored (V8's SetPropertyInternal at an interceptor that declines:
// WriteToReadOnlyProperty), a TypeError in strict code.
func (vm *VM) icPutGlobal(e *interceptorEntry, target, keyRef uint32, v value.Value, strict bool) error {
	global, key := value.NewObject(e.global), vm.keyValue(keyRef)
	flags, queried, err := vm.icCallQuery(e.named, global, key)
	if err != nil {
		return err
	}
	found := queried
	if !found {
		if found, err = vm.globalHasRef(target, keyRef); err != nil {
			return err
		}
	}
	hit, err := vm.icCallSet(e.named, global, key, v, true, strict)
	if err != nil || hit {
		return err
	}
	if queried && flags&value.PropWritable == 0 {
		return vm.strictSetFail(strict, global, keyRef)
	}
	if strict && !found {
		thrown, err := vm.referenceError(vm.strContentBE(keyRef))
		if err != nil {
			return err
		}
		return &ThrownError{Value: thrown}
	}
	ok, err := vm.setPropResult(target, keyRef, v)
	if err != nil {
		return err
	}
	if !ok {
		return vm.strictSetFail(strict, vm.refValue(target), keyRef)
	}
	return nil
}

// ── the embedder's callbacks ─────────────────────────────────────────────────────────────────────
//
// A callback runs as a host function does (callHost counts it in hostCallDepth): the engine code that
// asks holds values only Go has, a builtin's that reads an intercepted object's items among them, so
// collection waits for the callback. One that calls JS holding no raw values lifts its own hold
// (LeaveHostCall), and no other. It ends as a host call does (unwindHost), also when it recovered a
// panic out of the JS it called.

// A callbackEntry is what a callback's call finds (hostEntry); under a pending host call (a read
// machine code made, goProxyGet), what only JS changes is what that call's bookkeeping finds
// (foundSince of saves).
type callbackEntry struct {
	depth, lifted, saves int
	found                hostFound
}

func (vm *VM) enterCallback() (e callbackEntry) {
	e.depth, e.lifted = vm.hostCallDepth, vm.hostLifted
	vm.callbackFound(&e)
	vm.hostCallDepth++
	return e
}

// callbackFound stays a call, so that enterCallback is inlined.
//
//go:noinline
func (vm *VM) callbackFound(e *callbackEntry) {
	if vm.pendHost.set {
		e.saves = len(vm.hostSaves)
		return
	}
	e.saves, e.found = -1, vm.hostFound()
}

func (vm *VM) leaveCallback(e *callbackEntry) {
	if vm.hostCallDepth != e.depth+1 {
		vm.unwindCallback(e)
	}
	vm.hostCallDepth = e.depth
}

//go:noinline
func (vm *VM) unwindCallback(e *callbackEntry) {
	f := e.found
	if e.saves >= 0 {
		f = vm.foundSince(e.saves)
	}
	vm.unwindHost(&hostEntry{e.depth, e.lifted, f})
}

// A goCallbackEntry is what enterGoCallback found: a callbackEntry, and what the exit of a host call
// puts back when a panic skipped the ends of the calls under it, which nothing does for Go the VM
// calls from a loop of its own or as a hook.
type goCallbackEntry struct {
	callbackEntry
	sp                 uint64
	saves, goArgs, mid int
	cell               uint32
	mark               uintptr
	newTarget          value.Value
}

// enterGoCallback counts a Go function the VM calls on its own, a hook or a loop's callback, as a
// host call whose hold is lifted, so collection is as it was: a panic out of it, or one it recovered
// from the JS it called, shows in the depth as a host call's does.
func (vm *VM) enterGoCallback() goCallbackEntry {
	e := vm.goCallbackState()
	vm.countGoCallback(&e)
	return e
}

// goCallbackState is what enterGoCallback captures. A loop that calls Go between steps that leave it
// all as it was takes it once and counts each call (countGoCallback).
func (vm *VM) goCallbackState() goCallbackEntry {
	vm.flushHost()
	return goCallbackEntry{callbackEntry{vm.hostCallDepth, vm.hostLifted, -1, vm.hostFound()},
		vm.mem.ReadUint64(mem.HdrStackSP), len(vm.hostSaves), len(vm.goArgs), vm.curMid,
		vm.hostCell, vm.hostFrameMark, vm.hostNewTarget}
}

func (vm *VM) countGoCallback(e *goCallbackEntry) {
	vm.hostCallDepth, vm.hostLifted = e.depth+1, e.lifted+1
}

func (vm *VM) leaveGoCallback(e *goCallbackEntry) {
	if vm.hostCallDepth != e.depth+1 {
		vm.unwindGoCallback(e)
	}
	vm.hostCallDepth, vm.hostLifted = e.depth, e.lifted
}

//go:noinline
func (vm *VM) unwindGoCallback(e *goCallbackEntry) {
	vm.unwindCallback(&e.callbackEntry)
	vm.pendHost.set = false
	if len(vm.hostSaves) > e.saves {
		vm.endHost(e.saves)
	}
	vm.goArgs, vm.hostCell, vm.hostFrameMark, vm.hostNewTarget = vm.goArgs[:e.goArgs], e.cell, e.mark, e.newTarget
	vm.mem.WriteUint64(mem.HdrStackSP, e.sp)
	if vm.curMid != e.mid {
		vm.useModule(e.mid)
	}
}

func (vm *VM) icCallGet(ic Interceptor, holder, key value.Value) (value.Value, bool, error) {
	e := vm.enterCallback()
	v, hit, err := ic.Get(holder, key)
	vm.leaveCallback(&e)
	return v, hit, err
}

func (vm *VM) icCallSet(ic Interceptor, holder, key, v value.Value, contextual, throwOnError bool) (bool, error) {
	e := vm.enterCallback()
	hit, err := ic.Set(holder, key, v, contextual, throwOnError)
	vm.leaveCallback(&e)
	return hit, err
}

func (vm *VM) icCallQuery(ic Interceptor, holder, key value.Value) (uint32, bool, error) {
	e := vm.enterCallback()
	flags, hit, err := ic.Query(holder, key)
	vm.leaveCallback(&e)
	return flags, hit, err
}

func (vm *VM) icCallDelete(ic Interceptor, holder, key value.Value) (bool, bool, error) {
	e := vm.enterCallback()
	deleted, hit, err := ic.Delete(holder, key)
	vm.leaveCallback(&e)
	return deleted, hit, err
}

func (vm *VM) icCallDefine(ic Interceptor, holder, key, desc value.Value) (bool, error) {
	e := vm.enterCallback()
	hit, err := ic.Define(holder, key, desc)
	vm.leaveCallback(&e)
	return hit, err
}

func (vm *VM) icCallDescriptor(ic Interceptor, holder, key value.Value) (value.Value, bool, error) {
	e := vm.enterCallback()
	desc, hit, err := ic.Descriptor(holder, key)
	vm.leaveCallback(&e)
	return desc, hit, err
}

func (vm *VM) icCallKeys(ic Interceptor, holder value.Value) ([]value.Value, error) {
	e := vm.enterCallback()
	keys, err := ic.Keys(holder)
	vm.leaveCallback(&e)
	return keys, err
}

func (vm *VM) icCallForward(fi ForwardingInterceptor, holder value.Value) value.Value {
	e := vm.enterCallback()
	fwd := fi.Forward(holder)
	vm.leaveCallback(&e)
	return fwd
}

// ── the proxy operations, for a global proxy or an intercepted object ─────────────────────────────

func (vm *VM) icGet(e *interceptorEntry, targetRef, keyRef uint32, receiver value.Value) (value.Value, error) {
	if ic := vm.handlerFor(e, keyRef); ic != nil {
		v, hit, err := vm.icCallGet(ic, value.NewObject(e.global), vm.keyValue(keyRef))
		if err != nil || hit {
			return v, err
		}
	}
	return vm.targetGet(targetRef, keyRef, receiver)
}

func (vm *VM) icSet(e *interceptorEntry, targetRef, keyRef uint32, v, receiver value.Value) (bool, error) {
	ic := vm.handlerFor(e, keyRef)
	if ic == nil {
		return vm.setWithReceiver(vm.refValue(targetRef), keyRef, v, receiver)
	}
	holder, key := value.NewObject(e.global), vm.keyValue(keyRef)
	isReceiver := receiver.IsObjectLike() && receiver.Ref() == e.global
	if e.object && !isReceiver {
		// V8's SetPropertyInternal at an interceptor that is not the receiver's: no setter; a key the
		// query reports goes to the receiver as its own property, read-only refusing.
		flags, hit, err := vm.icCallQuery(ic, holder, key)
		if err != nil {
			return false, err
		}
		if !hit {
			return vm.setWithReceiver(vm.refValue(targetRef), keyRef, v, receiver)
		}
		if flags&value.PropWritable == 0 {
			return false, nil
		}
		return vm.createDataOnReceiver(keyRef, v, receiver)
	}
	hit, err := vm.icCallSet(ic, holder, key, v, !isReceiver, false)
	if err != nil {
		return false, err
	}
	if hit {
		return true, nil
	}
	if e.object {
		// OrdinarySet over the own property the query reports: a read-only one refuses, which a strict
		// store throws for.
		flags, hit, err := vm.icCallQuery(ic, holder, key)
		if err != nil {
			return false, err
		}
		if hit && flags&value.PropWritable == 0 {
			return false, nil
		}
	}
	return vm.setWithReceiver(vm.refValue(targetRef), keyRef, v, receiver)
}

func (vm *VM) icHas(e *interceptorEntry, targetRef, keyRef uint32) (bool, error) {
	if ic := vm.handlerFor(e, keyRef); ic != nil {
		_, hit, err := vm.icCallQuery(ic, value.NewObject(e.global), vm.keyValue(keyRef))
		if err != nil || hit {
			return hit, err
		}
	}
	return vm.hasPropertyRef(targetRef, keyRef, vm.keyNameForArray(keyRef))
}

func (vm *VM) icDelete(e *interceptorEntry, targetRef, keyRef uint32) (bool, error) {
	if ic := vm.handlerFor(e, keyRef); ic != nil {
		deleted, hit, err := vm.icCallDelete(ic, value.NewObject(e.global), vm.keyValue(keyRef))
		if err != nil || hit {
			return deleted, err
		}
	}
	return vm.targetDeleteResult(targetRef, keyRef)
}

// icOwnKeys is the holder's own keys, each interceptor's after the own keys of its kind as V8's
// KeyAccumulator collects them: indices, the indexed interceptor's, the other own keys, the named
// interceptor's. A realm's global proxy has one interceptor for both, its keys after all own keys.
func (vm *VM) icOwnKeys(e *interceptorEntry, targetRef uint32) ([]value.Value, error) {
	own, err := vm.allOwnKeys(targetRef)
	if err != nil {
		return nil, err
	}
	holder := value.NewObject(e.global)
	var indexed, named []value.Value
	if e.object && e.indexed != nil {
		if indexed, err = vm.icCallKeys(e.indexed, holder); err != nil {
			return nil, err
		}
	}
	if e.named != nil {
		if named, err = vm.icCallKeys(e.named, holder); err != nil {
			return nil, err
		}
	}
	seen := make(map[uint32]bool, len(own)+len(indexed)+len(named))
	out := make([]value.Value, 0, len(own)+len(indexed)+len(named))
	var kerr error
	add := func(ks []value.Value) {
		for _, k := range ks {
			id, err := vm.keyID(k)
			if err != nil {
				kerr = err
				return
			}
			if !seen[id] {
				seen[id] = true
				out = append(out, k)
			}
		}
	}
	n := 0
	if e.object {
		for n < len(own) && own[n].IsString() {
			if _, ok := vm.canonicalIndexKeyRef(own[n].Ref()); !ok {
				break
			}
			n++
		}
	}
	add(own[:n])
	add(indexed)
	add(own[n:])
	add(named)
	return out, kerr
}

// icGetOwnProperty asks the descriptor callback, then as V8 does without one, the query and the
// getter: a key the query reports is a data property with its flags and the getter's value.
func (vm *VM) icGetOwnProperty(e *interceptorEntry, targetRef, keyRef uint32) (value.Value, error) {
	ic := vm.handlerFor(e, keyRef)
	if ic == nil {
		return vm.targetOwnDescriptor(targetRef, keyRef)
	}
	holder, key := value.NewObject(e.global), vm.keyValue(keyRef)
	desc, hit, err := vm.icCallDescriptor(ic, holder, key)
	if err != nil || hit {
		return desc, err
	}
	flags, hit, err := vm.icCallQuery(ic, holder, key)
	if err != nil {
		return value.Undefined, err
	}
	if !hit {
		return vm.targetOwnDescriptor(targetRef, keyRef)
	}
	v, hit, err := vm.icCallGet(ic, holder, key)
	if err != nil {
		return value.Undefined, err
	}
	if !hit {
		v = value.Undefined
	}
	return vm.fromDescFields(descFields{hasValue: true, value: v,
		hasWritable: true, writable: flags&value.PropWritable != 0,
		hasEnum: true, enumerable: flags&value.PropEnumerable != 0,
		hasConfig: true, configurable: flags&value.PropConfigurable != 0})
}

func (vm *VM) icDefineOwnProperty(e *interceptorEntry, targetRef, keyRef uint32, descObj value.Value, rec *descFields) (bool, error) {
	if ic := vm.handlerFor(e, keyRef); ic != nil {
		if descObj == value.Undefined && rec != nil {
			var err error
			if descObj, err = vm.fromDescFields(*rec); err != nil {
				return false, err
			}
		}
		hit, err := vm.icCallDefine(ic, value.NewObject(e.global), vm.keyValue(keyRef), descObj)
		if err != nil {
			return false, err
		}
		if hit {
			return true, nil
		}
	}
	if rec != nil {
		return vm.defineFromFields(targetRef, keyRef, vm.keyNameForArray(keyRef), *rec)
	}
	d, err := vm.toDescFields(descObj)
	if err != nil {
		return false, err
	}
	return vm.defineFromFields(targetRef, keyRef, vm.keyNameForArray(keyRef), d)
}
