package runtime

import "github.com/samyfodil/warp/internal/bytecode"

// Module link-time export resolution (a subset of the spec's Link phase). This is a STATIC graph walk
// over artifact ModuleRecords — it loads (compiles, never evaluates) the dependency graph via the host
// import resolver and runs ResolveExport to detect the instantiation errors that must reject an
// import() with a SyntaxError BEFORE the module evaluates:
//   - an indirect/star re-export that resolves to no binding or to two distinct bindings ("ambiguous"),
//   - an `import { x }` whose source module does not export x.
// It deliberately does NOT touch binding storage; live bindings / isolation are a later stage. A
// dependency that fails to load yields "unknown" and is skipped (the existing eval-time path handles
// it), so this phase only ever ADDS the spec's SyntaxError, never a new load error.

type exportResKind uint8

const (
	resNull      exportResKind = iota // not found, or a circular indirect-export cycle
	resResolved                       // a concrete binding
	resAmbiguous                      // reachable via two distinct bindings through `export *`
	resUnknown                        // a dependency couldn't be loaded — undecidable, do not error
)

type exportRes struct {
	kind exportResKind
	path string // resolved binding's module path
	name string // resolved binding name ("*namespace*" for an `export * as ns`, resSourceBinding for ~source~)
	// srcClass is the resolved module record's [[ModuleSourceClassName]], carried alongside a
	// resSourceBinding so the namespace builder can materialize the [[ModuleSource]] object without
	// re-walking the graph to find the artifact again.
	srcClass string
}

// resSourceBinding is a ResolvedBinding Record whose [[BindingName]] is ~source~: the binding is
// exportRes.path's module record's [[ModuleSource]], not one of its exports. It sits in the same
// namespace as "*namespace*" (~namespace-object~), which it deliberately mirrors.
const resSourceBinding = "*source*"

// moduleLinker memoizes per-(referrer,spec) resolutions for one link check so the graph walk compiles
// each dependency at most once.
type moduleLinker struct {
	vm       *VM
	specMemo map[string]loadResult // key: referrerPath + "\x00" + spec
}

type loadResult struct {
	path string
	art  *bytecode.Artifact
	ok   bool
}

func (l *moduleLinker) load(referrerPath, spec string, attrs bytecode.ImportAttrs) loadResult {
	// The memo key folds in the "type" attribute (the only one this engine's resolvers act on): the same
	// (referrer, spec) pair with a different type is a DIFFERENT module (text-self.js's whole point — a
	// module importing its own path again with `with {type:"text"}` must not memo-hit its own JS load).
	key := referrerPath + "\x00" + spec + "\x00" + attrs["type"]
	if r, ok := l.specMemo[key]; ok {
		return r
	}
	art, path, err := l.vm.loadImport(referrerPath, spec, attrs)
	r := loadResult{path: path, art: art, ok: err == nil && art != nil}
	l.specMemo[key] = r
	return r
}

// graphLoads reports whether the whole static dependency graph rooted at (path, art) loads (compiles)
// without a host-resolution failure — i.e. every RequestedModule transitively resolves. False means a
// dependency is missing/unresolvable, so the spec's resolution phase fails before any export check.
func (l *moduleLinker) graphLoads(path string, art *bytecode.Artifact, seen map[string]bool) bool {
	if seen[path] || art == nil || art.ModuleRecord == nil {
		return true
	}
	seen[path] = true
	for _, spec := range art.ModuleRecord.Requested {
		dep := l.load(path, spec, art.ModuleRecord.RequestAttrs[spec])
		if !dep.ok {
			return false
		}
		if !l.graphLoads(dep.path, dep.art, seen) {
			return false
		}
	}
	return true
}

// resolveExport implements ResolveExport(module, exportName) over ModuleRecords. resolveSet guards
// indirect-export cycles (its entries are (path,name) pairs already in progress).
func (l *moduleLinker) resolveExport(path string, art *bytecode.Artifact, name string, resolveSet [][2]string) exportRes {
	mr := art.ModuleRecord
	if mr == nil {
		return exportRes{kind: resUnknown}
	}
	for _, rs := range resolveSet {
		if rs[0] == path && rs[1] == name {
			return exportRes{kind: resNull} // circular import of an indirect export → break with null
		}
	}
	// Copy so star-export siblings don't observe each other's appended entries.
	rset := make([][2]string, len(resolveSet)+1)
	copy(rset, resolveSet)
	rset[len(resolveSet)] = [2]string{path, name}

	for _, le := range mr.LocalExports {
		if le.Exported == name {
			return exportRes{kind: resResolved, path: path, name: le.Local}
		}
	}
	for _, ie := range mr.IndirectExports {
		if ie.Exported == name {
			dep := l.load(path, ie.Source, mr.RequestAttrs[ie.Source])
			if !dep.ok {
				return exportRes{kind: resUnknown}
			}
			if ie.Import == "*" {
				return exportRes{kind: resResolved, path: dep.path, name: "*namespace*"}
			}
			if ie.Import == bytecode.ImportNameSource {
				// ResolveExport step for an indirect entry whose [[ImportName]] is ~source~: the result is
				// the SOURCE module, not a name looked up inside it. Two re-exporters of the same
				// `import source` therefore produce identical ([[Module]], [[BindingName]]) pairs, which is
				// what keeps the star-export ambiguity check from calling them ambiguous.
				var class string
				if dep.art.ModuleRecord != nil {
					class = dep.art.ModuleRecord.SourceClass
				}
				return exportRes{kind: resResolved, path: dep.path, name: resSourceBinding, srcClass: class}
			}
			return l.resolveExport(dep.path, dep.art, ie.Import, rset)
		}
	}
	if name == "default" {
		return exportRes{kind: resNull} // a default export is never provided by `export *`
	}
	star := exportRes{kind: resNull}
	for _, src := range mr.StarExports {
		dep := l.load(path, src, mr.RequestAttrs[src])
		if !dep.ok {
			return exportRes{kind: resUnknown}
		}
		r := l.resolveExport(dep.path, dep.art, name, rset)
		switch r.kind {
		case resAmbiguous, resUnknown:
			return r
		case resResolved:
			if star.kind == resNull {
				star = r
			} else if star.path != r.path || star.name != r.name {
				return exportRes{kind: resAmbiguous}
			}
		}
	}
	return star
}

// exportedNames implements GetExportedNames(module): the set of names a module's namespace exposes —
// its local + indirect export names, plus (transitively) every non-"default" name its `export *`
// sources expose. seen guards `export *` cycles. Order: local/indirect in record order, then star
// names; the caller sorts for the namespace's [[OwnPropertyKeys]].
func (l *moduleLinker) exportedNames(path string, art *bytecode.Artifact, seen map[string]bool) []string {
	if seen[path] || art.ModuleRecord == nil {
		return nil
	}
	seen[path] = true
	mr := art.ModuleRecord
	set := map[string]bool{}
	var names []string
	add := func(n string) {
		if !set[n] {
			set[n] = true
			names = append(names, n)
		}
	}
	for _, le := range mr.LocalExports {
		add(le.Exported)
	}
	for _, ie := range mr.IndirectExports {
		add(ie.Exported)
	}
	for _, src := range mr.StarExports {
		dep := l.load(path, src, mr.RequestAttrs[src])
		if !dep.ok {
			continue
		}
		for _, n := range l.exportedNames(dep.path, dep.art, seen) {
			if n != "default" { // a default export never propagates through `export *`
				add(n)
			}
		}
	}
	return names
}

// linkCheck walks the static module graph rooted at (rootPath, rootArt) and returns a SyntaxError (a
// *ThrownError) if any module's indirect/star re-export resolves to null or "ambiguous", or any named
// import is unresolvable. Returns nil when the graph links cleanly or a dependency can't be loaded
// (left to the existing evaluation path). No-op without a resolver or module record.
func (vm *VM) linkCheck(rootPath string, rootArt *bytecode.Artifact) error {
	_, err := vm.linkCheckAt(rootPath, rootArt)
	return err
}

// linkFailure is where a link check failed: the module whose import or re-export names the export
// that does not resolve, and where in its source (ast.Pos) V8 points: the local binding of a default
// import, the name an import imports, or all of a re-export's `a as b`.
type linkFailure struct {
	art      *bytecode.Artifact
	path     string
	pos, end int32
}

// linkCheckAt is linkCheck, also saying where a failure points.
func (vm *VM) linkCheckAt(rootPath string, rootArt *bytecode.Artifact) (*linkFailure, error) {
	if rootArt.ModuleRecord == nil {
		return nil, nil
	}
	l := &moduleLinker{vm: vm, specMemo: map[string]loadResult{}}
	// Spec ordering: every HostResolveImportedModule (dependency resolution) happens before any
	// ResolveExport/ResolveImport check. So a host-resolution failure anywhere in the graph precedes
	// (and outranks) any SyntaxError. If the graph does not fully load, defer entirely to evaluation —
	// the eval-time OpRequireModule produces the host error (a non-SyntaxError), which must win.
	if !l.graphLoads(rootPath, rootArt, map[string]bool{}) {
		return nil, nil
	}
	seen := map[string]bool{}
	var failure *linkFailure
	var walk func(path string, art *bytecode.Artifact) error
	walk = func(path string, art *bytecode.Artifact) error {
		if seen[path] || art.ModuleRecord == nil {
			return nil
		}
		seen[path] = true
		mr := art.ModuleRecord
		// The messages are V8's, which hosts (node) show as they are.
		for _, ie := range mr.IndirectExports {
			kind := l.resolveExport(path, art, ie.Exported, nil).kind
			if kind == resNull || kind == resAmbiguous {
				failure = &linkFailure{art: art, path: path, pos: ie.Pos, end: ie.End}
			}
			switch kind {
			case resNull:
				return vm.makeThrow("SyntaxError", "The requested module '"+ie.Source+"' does not provide an export named '"+ie.Import+"'")
			case resAmbiguous:
				return vm.makeThrow("SyntaxError", "The requested module '"+ie.Source+"' contains conflicting star exports for name '"+ie.Import+"'")
			}
		}
		for _, im := range mr.Imports {
			if im.Import == "*" { // a namespace import always resolves
				continue
			}
			dep := l.load(path, im.Source, mr.RequestAttrs[im.Source])
			if !dep.ok {
				continue
			}
			kind := l.resolveExport(dep.path, dep.art, im.Import, nil).kind
			if kind == resNull || kind == resAmbiguous {
				failure = &linkFailure{art: art, path: path, pos: im.Pos, end: im.End}
			}
			switch kind {
			case resNull:
				return vm.makeThrow("SyntaxError", "The requested module '"+im.Source+"' does not provide an export named '"+im.Import+"'")
			case resAmbiguous:
				return vm.makeThrow("SyntaxError", "The requested module '"+im.Source+"' contains conflicting star exports for name '"+im.Import+"'")
			}
		}
		for _, spec := range mr.Requested {
			dep := l.load(path, spec, mr.RequestAttrs[spec])
			if !dep.ok {
				continue
			}
			if err := walk(dep.path, dep.art); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(rootPath, rootArt); err != nil {
		return failure, err
	}
	return nil, nil
}
