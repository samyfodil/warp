package runtime

// Live module namespace construction. A Module Namespace exotic exposes a module's exports as live
// views onto the exporting module's top-level binding boxes — not a value snapshot. The boxes live in
// each module's Module Environment Record (module.envRef), published by its <main> prologue
// (OpEnvPublish). buildModuleNamespace resolves the static export name set (ResolveExport over the
// artifact ModuleRecords) and binds each name to its defining module's box via appendPropBox, so a
// later write to an exported binding — including one in a still-evaluating circular dependency — is
// observed through the namespace.

import (
	"sort"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// boxForBinding returns the box backing top-level binding `local` of module mid — its slot in the
// module's published Module Environment Record. 0 if the module is unpublished (envRef not yet
// installed) or has no such binding.
func (vm *VM) boxForBinding(mid int, local string) uint32 {
	m := vm.modules[mid]
	if m.envRef == 0 {
		return 0
	}
	shapeIdx := m.art.Funcs[0].EnvShapeIdx
	if int(shapeIdx) >= len(m.envShapes) {
		return 0
	}
	keyRef, err := vm.internPropKey(local)
	if err != nil {
		return 0
	}
	for i, nm := range m.envShapes[shapeIdx].names {
		if nm == keyRef {
			return vm.envSlotBox(m.envRef, uint32(i))
		}
	}
	return 0
}

// buildModuleNamespace builds (and caches on module.namespace) the Module Namespace exotic for module
// mid: a null-prototype, non-extensible object whose own keys are the module's exported names (sorted,
// code-unit order) each backed by the defining module's live binding box, plus a non-enumerable
// Symbol.toStringTag "Module". It evaluates re-export sources first so their bindings exist, and caches
// the object eagerly before populating so a circular re-entry shares the same (being-filled) namespace.
func (vm *VM) buildModuleNamespace(mid int) (value.Value, error) {
	m := vm.modules[mid]
	if m.namespace.IsObjectLike() {
		return m.namespace, nil // already built, or being built (circular re-entry)
	}
	nsObj, err := vm.newObject()
	if err != nil {
		return value.Undefined, err
	}
	// Namespace entries are live bindings — shared boxes (appendPropBox aliases the defining
	// module's box; a star-re-export copy still boxes so importAlias can alias it).
	vm.writeU32(nsObj.Ref(), value.ObjFlagsOff, vm.readU32(nsObj.Ref(), value.ObjFlagsOff)|value.ObjBoxedProps)
	nsRef := nsObj.Ref()
	vm.writeU32(nsRef, value.ObjProtoOff, 0) // null [[Prototype]]
	vm.shapeDemote(nsRef)
	m.namespace = nsObj // cache before populating (circular cycle break)

	art := m.art
	if art.ModuleRecord == nil {
		return nsObj, nil
	}
	// Re-export sources must evaluate (their bodies run; their boxes back our namespace entries). A
	// ~source~ re-export is the exception: it re-exports the module's [[ModuleSource]], which exists from
	// the moment the module is LOADED, and the whole point of the source phase is that the module is
	// never linked or evaluated.
	for _, ie := range art.ModuleRecord.IndirectExports {
		if ie.Import == bytecode.ImportNameSource {
			continue
		}
		if _, e := vm.resolveModule(m.path, ie.Source, false, art.ModuleRecord.RequestAttrs[ie.Source]); e != nil {
			return value.Undefined, e
		}
	}
	for _, src := range art.ModuleRecord.StarExports {
		if _, e := vm.resolveModule(m.path, src, false, art.ModuleRecord.RequestAttrs[src]); e != nil {
			return value.Undefined, e
		}
	}

	l := &moduleLinker{vm: vm, specMemo: map[string]loadResult{}}
	names := l.exportedNames(m.path, art, map[string]bool{})
	// SortStringListByCodeUnit (6.1.4.2): wtf8.Compare, not Go's byte compare (code-POINT order),
	// which disagrees for the supplementary planes.
	sort.SliceStable(names, func(i, j int) bool { return wtf8.Compare(names[i], names[j]) < 0 })
	for _, name := range names {
		res := l.resolveExport(m.path, art, name, nil)
		if res.kind != resResolved {
			continue // ambiguous/unresolvable names are not own keys (linkCheck rejects them earlier)
		}
		keyRef, kerr := vm.internPropKey(name)
		if kerr != nil {
			return value.Undefined, kerr
		}
		if res.name == resSourceBinding {
			// [[Get]] step 8: a ~source~ ResolvedBinding's value is the target module's [[ModuleSource]].
			// It is a plain value, not a binding box — the module source of a loaded module record never
			// changes — so appendProp (which boxes it, this object being a boxed-props object) is what
			// OpAliasImport needs to see for `import {x}` of the re-export. An EMPTY [[ModuleSource]] is
			// step 8.b's ReferenceError; this engine builds the namespace eagerly rather than per-[[Get]],
			// so it cannot throw only for the one key that is read — the name is simply not an own key,
			// the same way an ambiguous one is not.
			src, ok, e := vm.moduleSourceObject(res.path, res.srcClass)
			if e != nil {
				return value.Undefined, e
			}
			if !ok {
				continue
			}
			if e := vm.appendProp(nsRef, keyRef, src, value.PropWritable|value.PropEnumerable); e != nil {
				return value.Undefined, e
			}
			continue
		}
		if res.name == "*namespace*" { // `export * as ns from "m"`: the value is m's namespace object
			srcMid, ok := vm.moduleByPath[res.path]
			if !ok {
				continue
			}
			nsv, e := vm.buildModuleNamespace(srcMid)
			if e != nil {
				return value.Undefined, e
			}
			if e := vm.appendProp(nsRef, keyRef, nsv, value.PropWritable|value.PropEnumerable); e != nil {
				return value.Undefined, e
			}
			continue
		}
		defMid, ok := vm.moduleByPath[res.path]
		if !ok {
			continue
		}
		box := vm.boxForBinding(defMid, res.name)
		if box == 0 {
			continue // defining module not yet published / binding absent
		}
		if e := vm.appendPropBox(nsRef, keyRef, box, value.PropWritable|value.PropEnumerable); e != nil {
			return value.Undefined, e
		}
	}
	// Symbol.toStringTag = "Module" {!writable,!enumerable,!configurable}, last.
	if vm.symToStringTag != 0 {
		tag, e := vm.AllocString("Module")
		if e != nil {
			return value.Undefined, e
		}
		if e := vm.appendProp(nsRef, vm.symToStringTag, tag, 0); e != nil {
			return value.Undefined, e
		}
	}
	flags := vm.readU32(nsRef, value.ObjFlagsOff)
	vm.writeU32(nsRef, value.ObjFlagsOff, flags|value.ObjModuleNamespace|value.ObjNonExtensible)
	vm.shapeDemote(nsRef)
	return nsObj, nil
}
