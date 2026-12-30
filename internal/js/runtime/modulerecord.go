package runtime

import (
	"errors"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Explicit module records: a host that runs its own loader (node's ESM loader, through its
// module_wrap binding) adds each module itself, links each of its requests to a record it chose,
// then instantiates and evaluates, as V8's Module API lets an embedder do. A record's requests
// resolve only through its links, never through the import resolver; everything after that is the
// VM's own module machinery (evaluation order, cycles, top-level await, namespaces).

// ErrModuleRecordExists is what AddModuleRecord returns for a URL already in the module table.
var ErrModuleRecordExists = errors.New("vm: a module with this URL is already loaded")

// AddModuleRecord puts art in the module table under url, unevaluated, as an explicitly linked
// record, and returns its id.
func (vm *VM) AddModuleRecord(art *bytecode.Artifact, url string) (int, error) {
	if _, dup := vm.moduleByPath[url]; dup {
		return 0, ErrModuleRecordExists
	}
	mid, err := vm.registerLoadedModule(art, url)
	if err != nil {
		return 0, err
	}
	m := vm.modules[mid]
	m.explicit = true
	m.realm = realmNoDirect // the host holds the record, which the mark cannot see: it is never collected
	m.deps = map[string]int{}
	m.resource, _, _ = strings.Cut(url, "\x00") // the embedder's key for a second record of one URL
	return mid, nil
}

// SetModuleRecordOrigin places record mid's source in its resource, as a ScriptOrigin's offsets
// do: its first line is resource line lineOffset+1, and that line's columns move columnOffset right.
func (vm *VM) SetModuleRecordOrigin(mid, lineOffset, columnOffset int) {
	m := vm.modules[mid]
	m.lineOffset, m.columnOffset = lineOffset, columnOffset
}

// ModuleRequests are the specifiers record mid requests, in source order, and each one's import
// attributes.
func (vm *VM) ModuleRequests(mid int) ([]string, []bytecode.ImportAttrs) {
	mr := vm.modules[mid].art.ModuleRecord
	if mr == nil {
		return nil, nil
	}
	attrs := make([]bytecode.ImportAttrs, len(mr.Requested))
	for i, s := range mr.Requested {
		attrs[i] = mr.RequestAttrs[s]
	}
	return mr.Requested, attrs
}

// LinkModuleRecord resolves record mid's requests: specifier → the record it names.
func (vm *VM) LinkModuleRecord(mid int, deps map[string]int) {
	m := vm.modules[mid]
	for spec, dep := range deps {
		m.deps[spec] = dep
	}
}

// linkedModule is the record an explicit record's request was linked to.
func (vm *VM) linkedModule(referrer, specifier string) (*bytecode.Artifact, string, bool) {
	rmid, found := vm.moduleByPath[referrer]
	if !found || !vm.modules[rmid].explicit {
		return nil, "", false
	}
	dep, linked := vm.modules[rmid].deps[specifier]
	if !linked {
		return nil, "", false
	}
	d := vm.modules[dep]
	return d.art, d.path, true
}

// loadImport is HostLoadImportedModule: an explicit record's linked request, else the import
// resolver's answer.
func (vm *VM) loadImport(referrer, specifier string, attrs bytecode.ImportAttrs) (*bytecode.Artifact, string, error) {
	if art, path, ok := vm.linkedModule(referrer, specifier); ok {
		return art, path, nil
	}
	if vm.importResolver == nil {
		return nil, "", errNoResolver
	}
	e := vm.enterGoCallback()
	art, path, err := vm.importResolver(referrer, specifier, attrs)
	vm.leaveGoCallback(&e)
	return art, path, err
}

var errNoResolver = errors.New("no import resolver")

// ModuleLinkError is a module graph's link failure (InstantiateModuleRecord): the SyntaxError, and
// where it points, the import or re-export naming an export that does not resolve: its module's
// path, its 1-based line and UTF-16 column, that line's text, and the name's UTF-16 length.
type ModuleLinkError struct {
	*ThrownError
	Path       string
	Line, Col  int
	SourceLine string
	Length     int
}

func (e *ModuleLinkError) Unwrap() error { return e.ThrownError }

// lineColText is the 1-based line and UTF-16 column of byte offset off in src, and that line's
// text; 0, 0 for an offset outside src.
func lineColText(src string, off int) (line, col int, text string) {
	if off < 0 || off > len(src) {
		return 0, 0, ""
	}
	start := strings.LastIndexAny(src[:off], "\n\r") + 1
	line = 1 + strings.Count(src[:start], "\n") + strings.Count(src[:start], "\r") - strings.Count(src[:start], "\r\n")
	end := strings.IndexAny(src[off:], "\n\r")
	if end < 0 {
		end = len(src) - off
	}
	return line, 1 + utf16Len(src[start:off]), src[start : off+end]
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// InstantiateModuleRecord is Module::InstantiateModule: the graph's export resolution checked
// (ResolveExport for every import), and the graph's records ready to evaluate.
func (vm *VM) InstantiateModuleRecord(mid int) error {
	m := vm.modules[mid]
	if m.instantiated {
		return nil
	}
	if failure, err := vm.linkCheckAt(m.path, m.art); err != nil {
		var te *ThrownError
		if failure == nil || !errors.As(err, &te) {
			return err
		}
		line, col, text := lineColText(failure.art.Source, int(failure.pos)-1)
		return &ModuleLinkError{ThrownError: te, Path: failure.path, Line: line, Col: col, SourceLine: text, Length: utf16Len(failure.art.Source[failure.pos-1 : failure.end-1])}
	}
	var mark func(int)
	mark = func(id int) {
		d := vm.modules[id]
		if d.instantiated || !d.explicit {
			return
		}
		d.instantiated = true
		for _, dep := range d.deps {
			mark(dep)
		}
	}
	mark(mid)
	return nil
}

// EvaluateModuleRecord is Module::Evaluate: the body (and its graph's) run once, and the result is
// a promise: the [[TopLevelCapability]] of a module with top-level await (topLevelPromise), the
// evaluation promise of one waiting on its dependencies', else one already settled — fulfilled, or
// rejected with what the evaluation threw (the same value on every later call).
func (vm *VM) EvaluateModuleRecord(mid int) (value.Value, error) {
	m := vm.modules[mid]
	var err error
	switch m.status {
	case modErrored:
		err = &ThrownError{Value: m.evalError}
	case modLinked:
		_, err = vm.evaluateModuleBody(mid)
	}
	if err == nil && m.status == modEvaluated && m.evalPromise.IsObjectLike() {
		if m.art.Funcs[0].IsAsync {
			return vm.topLevelPromise(m)
		}
		return m.evalPromise, nil
	}
	prom, cell, perr := vm.newPromise()
	if perr != nil {
		return value.Undefined, perr
	}
	var te *ThrownError
	switch {
	case err == nil:
		vm.fulfillPromise(cell, value.Undefined)
	case errors.As(err, &te):
		vm.rejectPromise(cell, te.Value)
	default:
		return value.Undefined, err
	}
	return prom, nil
}

// topLevelPromise is the [[TopLevelCapability]] Module::Evaluate hands the host for m, a module with
// top-level await, made the first time it is asked for. V8 settles it in a reaction to the promise of
// the module's body (CallAsyncModuleFulfilled, CallAsyncModuleRejected), so a job after the body
// settles: with undefined, or with the body's rejection. A module that is async only for its
// dependencies needs none: V8 settles its capability in the job that runs its body.
func (vm *VM) topLevelPromise(m *module) (value.Value, error) {
	if m.topLevel.IsObjectLike() {
		return m.topLevel, nil
	}
	prom, cell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	body := vm.promiseCellOf(m.evalPromise)
	react, err := vm.newReaction(value.ReactNormal, body, cell, 0, vm.boundHosts[bhReturnUndefined], value.Undefined)
	if err != nil {
		return value.Undefined, err
	}
	vm.addReaction(body, react)
	m.topLevel = prom
	return prom, nil
}

// ModuleRecordNamespace is the record's module namespace object (V8's Module::GetModuleNamespace),
// once the record is instantiated. Before its body runs, the namespace views placeholder bindings,
// which the body's prologue adopts (adoptPlaceholders).
func (vm *VM) ModuleRecordNamespace(mid int) (value.Value, error) {
	m := vm.modules[mid]
	if m.status < modEvaluating && !m.instantiated {
		return value.Undefined, vm.makeThrow("ReferenceError", "the namespace of module "+m.path+" is read before the module is instantiated")
	}
	return vm.buildNamespace(mid, m.status < modEvaluating)
}

// ModuleRecordStatus is V8's Module::Status for the record: 0 uninstantiated, 1 instantiating,
// 2 instantiated, 3 evaluating, 4 evaluated (an async module included, as V8 reports it), 5
// errored.
func (vm *VM) ModuleRecordStatus(mid int) int {
	m := vm.modules[mid]
	switch m.status {
	case modErrored:
		return 5
	case modEvaluated:
		return 4
	case modEvaluating:
		return 3
	case modLinking:
		return 1
	}
	if m.instantiated {
		return 2
	}
	return 0
}

// ModuleRecordError is the value record mid's evaluation threw.
func (vm *VM) ModuleRecordError(mid int) value.Value {
	return vm.modules[mid].evalError
}

// IsModuleRecordAsync reports whether evaluating record mid's graph involves top-level await.
func (vm *VM) IsModuleRecordAsync(mid int) bool {
	seen := map[int]bool{}
	var walk func(int) bool
	walk = func(id int) bool {
		if seen[id] {
			return false
		}
		seen[id] = true
		m := vm.modules[id]
		if len(m.art.Funcs) > 0 && m.art.Funcs[0].IsAsync {
			return true
		}
		for _, dep := range m.deps {
			if walk(dep) {
				return true
			}
		}
		return false
	}
	return walk(mid)
}

// SetModuleRecordExport writes a synthetic record's export binding local (its namespace sees the
// new value), before or after evaluation.
func (vm *VM) SetModuleRecordExport(mid int, local string, v value.Value) error {
	box := vm.boxForBinding(mid, local)
	if box == 0 {
		return errors.New("vm: module " + vm.modules[mid].path + " has no binding " + local)
	}
	vm.writeBox(box, v)
	return nil
}

// ModuleRecordByURL is the id of the module the running realm loaded under url.
func (vm *VM) ModuleRecordByURL(url string) (int, bool) {
	mid, ok := vm.moduleByPath[url]
	return mid, ok
}

// SetDynamicImportHook makes every import() call fn at the call, V8's
// HostImportModuleDynamically: fn gets the referring unit (UnitHostDefined, UnitName), the
// specifier and the attributes. A promise it returns is the import's own, as V8's import() returns
// the embedder's promise; anything else resolves the import's promise, and a returned *ThrownError
// rejects it. nil restores the VM's own loading through the import resolver.
func (vm *VM) SetDynamicImportHook(fn func(mid int, specifier string, attrs bytecode.ImportAttrs) (value.Value, error)) {
	vm.dynamicImportHook = fn
}

// hostDynamicImport is the import() of the hook: its promise, or prom settled by what it returned.
func (vm *VM) hostDynamicImport(prom value.Value, promCell uint32, specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
	e := vm.enterGoCallback()
	res, err := vm.dynamicImportHook(vm.referrerUnit(vm.curMid), specifier, attrs)
	vm.leaveGoCallback(&e)
	if err != nil {
		var te *ThrownError
		if errors.As(err, &te) {
			vm.rejectPromise(promCell, te.Value)
			return prom, nil
		}
		return value.Undefined, err
	}
	if vm.promiseCellOf(res) != 0 {
		return res, nil
	}
	return prom, vm.resolvePromise(promCell, res)
}

// referrerUnit is the unit an import() in unit mid's code reports: mid, or for eval code the
// outermost unit whose eval made it.
func (vm *VM) referrerUnit(mid int) int {
	for n := 0; n < len(vm.modules); n++ {
		from := vm.modules[mid].evalFrom
		if from == 0 {
			break
		}
		mid = from - 1
	}
	return mid
}

// SetUnitHostDefined sets unit mid's [[HostDefined]].
func (vm *VM) SetUnitHostDefined(mid int, v value.Value) {
	vm.modules[mid].hostDefined = v
}

// UnitHostDefined is unit mid's [[HostDefined]], undefined unless the host set one.
func (vm *VM) UnitHostDefined(mid int) value.Value {
	if v := vm.modules[mid].hostDefined; v != (value.Value{}) {
		return v
	}
	return value.Undefined
}

// UnitName is the name unit mid's code reports: a module's URL, else the name its source was
// compiled under.
func (vm *VM) UnitName(mid int) string {
	m := vm.modules[mid]
	if m.path != "" {
		return m.path
	}
	return m.art.SourceName
}

// UnitSourceMappingURL is the value of unit mid's last `//# sourceMappingURL=` comment, "" for none.
func (vm *VM) UnitSourceMappingURL(mid int) string { return vm.modules[mid].art.SourceMappingURL }
