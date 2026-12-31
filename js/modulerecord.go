package js

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// Module records, for a host that runs its own module loader, as V8's v8::Module serves Node's:
// the host compiles each module (NewSourceModule, NewSyntheticModule), links each of its requests to
// a module it chose (Link), then instantiates and evaluates it. The Runtime does the rest: evaluation
// order, cycles, top-level await, live bindings and namespaces. A module's requests resolve only
// through its links; the ModuleHost is never asked for them.

// Module is a module record.
type Module struct {
	r        *Runtime
	mid      int
	url      string
	key      string            // its name in the VM's module table: url, unless a module had it first
	locals   map[string]string // a synthetic module's export → its binding
	evaluate func(*Module) error
	global   Value // the global of the context it was made in, which it runs in
}

// in runs f with the module's context entered, as V8 instantiates and evaluates a module in the
// context it was compiled in: its imports are that context's.
func (m *Module) in(f func() error) error { return m.r.InContext(m.global, f) }

// ModuleStatus is a module record's state, V8's Module::Status.
type ModuleStatus int

const (
	ModuleUninstantiated ModuleStatus = iota
	ModuleInstantiating
	ModuleInstantiated
	ModuleEvaluating
	ModuleEvaluated
	ModuleErrored
)

// NewSourceModule compiles source as the Module at url. A syntax error is thrown as a SyntaxError.
// Two modules may have one url: it names a module in stack traces, it is not its identity.
func (r *Runtime) NewSourceModule(url, source string) (*Module, error) {
	return r.NewSourceModuleAt(url, source, 0, 0)
}

// NewSourceModuleAt is NewSourceModule for source that starts lineOffset lines and (on its first
// line) columnOffset columns into its resource, V8's ScriptOrigin offsets: its SyntaxError's Site
// and its stack frames are in the resource's lines and columns.
func (r *Runtime) NewSourceModuleAt(url, source string, lineOffset, columnOffset int) (*Module, error) {
	syntax := func(err error) error {
		return r.convertErr(r.vm.CompileErrorAt(fmt.Errorf("%w: %w", jsruntime.ErrModuleSyntax, err), lineOffset, columnOffset))
	}
	prog, err := parser.ParseModule(url, source, r.vm.ParseOptions()...)
	if err != nil {
		if errors.Is(err, parser.ErrUnsupported) {
			return nil, err
		}
		return nil, syntax(err)
	}
	art, err := compiler.CompileModule(prog)
	if err != nil {
		if errors.Is(err, compiler.ErrEarlySyntax) {
			return nil, syntax(err)
		}
		return nil, err
	}
	return r.addModuleAt(art, url, lineOffset, columnOffset)
}

// NewProgramModule is the Module at url compiled ahead of time as p (CompileModule, LoadProgram of
// its Marshal), as V8's CompileModule consumes a code cache: nothing is parsed or compiled again.
func (r *Runtime) NewProgramModule(url string, p *Program) (*Module, error) {
	return r.NewProgramModuleAt(url, p, 0, 0)
}

// NewProgramModuleAt is NewProgramModule for source that starts lineOffset lines and (on its first
// line) columnOffset columns into its resource, as NewSourceModuleAt.
func (r *Runtime) NewProgramModuleAt(url string, p *Program, lineOffset, columnOffset int) (*Module, error) {
	if !p.IsModule() {
		return nil, fmt.Errorf("%w: %s is a Script, not a Module", ErrConfig, p.name)
	}
	return r.addModuleAt(p.art, url, lineOffset, columnOffset)
}

func (r *Runtime) addModuleAt(art *bytecode.Artifact, url string, lineOffset, columnOffset int) (*Module, error) {
	m, err := r.addModule(art, url, nil, nil)
	if err != nil {
		return nil, err
	}
	r.vm.SetModuleRecordOrigin(m.mid, lineOffset, columnOffset)
	return m, nil
}

// NewSyntheticModule makes the Synthetic Module at url, whose namespace has exactly exports.
// evaluate runs once, when the module is evaluated, and sets their values with SetExport; its error
// is the module's evaluation error (an *Exception throws its value, any other error an Error).
func (r *Runtime) NewSyntheticModule(url string, exports []string, evaluate func(*Module) error) (*Module, error) {
	art, locals, err := syntheticArtifact(url, exports)
	if err != nil {
		return nil, err
	}
	m, err := r.addModule(art, url, locals, evaluate)
	if err != nil {
		return nil, err
	}
	if r.synthRecords == nil {
		r.synthRecords = map[*bytecode.Artifact]*Module{}
	}
	r.synthRecords[art] = m
	r.vm.SetSyntheticModuleHook(r.evaluateSynthetic)
	return m, nil
}

func (r *Runtime) addModule(art *bytecode.Artifact, url string, locals map[string]string, evaluate func(*Module) error) (*Module, error) {
	if r.faultErr != nil {
		return nil, r.faultErr
	}
	key := url
	if _, taken := r.vm.ModuleRecordByURL(key); taken || r.records[key] != nil {
		r.recordSeq++
		key = url + "\x00" + strconv.Itoa(r.recordSeq)
	}
	global, err := r.GlobalObject()
	if err != nil {
		return nil, err
	}
	mid, err := r.vm.AddModuleRecord(art, key)
	if err != nil {
		return nil, r.convertErr(err)
	}
	m := &Module{r: r, mid: mid, url: url, key: key, locals: locals, evaluate: evaluate, global: global}
	if r.records == nil {
		r.records = map[string]*Module{}
	}
	r.records[key] = m
	return m, nil
}

// URL is the url the module was made under.
func (m *Module) URL() string { return m.url }

// SourceMappingURL is the value of a source text module's last `//# sourceMappingURL=` comment, ""
// for none or a synthetic module: V8's UnboundModuleScript::GetSourceMappingURL.
func (m *Module) SourceMappingURL() string { return m.r.vm.UnitSourceMappingURL(m.mid) }

// Requests are the module's requests, in source order, each specifier once.
func (m *Module) Requests() []ModuleRequest {
	specs, attrs := m.r.vm.ModuleRequests(m.mid)
	out := make([]ModuleRequest, len(specs))
	for i, s := range specs {
		out[i] = ModuleRequest{Referrer: m.url, Specifier: s, Attributes: attrs[i]}
	}
	return out
}

// Link resolves the module's requests: specifier → the module it names.
func (m *Module) Link(deps map[string]*Module) {
	ids := make(map[string]int, len(deps))
	for spec, d := range deps {
		ids[spec] = d.mid
	}
	m.r.vm.LinkModuleRecord(m.mid, ids)
}

// Instantiate checks the linked graph's imports against its exports, V8's InstantiateModule. A
// failure is a *LinkError, the thrown SyntaxError and where it points.
func (m *Module) Instantiate() error {
	r := m.r
	if r.faultErr != nil {
		return r.faultErr
	}
	var err error
	if ierr := m.in(func() error {
		err = r.vm.InstantiateModuleRecord(m.mid)
		return nil
	}); ierr != nil {
		return ierr
	}
	var le *jsruntime.ModuleLinkError
	if !errors.As(err, &le) {
		return r.convertErr(err)
	}
	var ex *Exception
	if !errors.As(r.convertErr(le.ThrownError), &ex) {
		return r.convertErr(err)
	}
	url := le.Path
	if rec := r.records[le.Path]; rec != nil {
		url = rec.url
	}
	return &LinkError{Exception: ex, URL: url, Line: le.Line, Column: le.Col, SourceLine: le.SourceLine, Length: le.Length}
}

// LinkError is a module graph's link failure: the SyntaxError thrown, and the import (or
// re-export) it is about: the URL of the module it is in, its 1-based line and column, that line's
// text, and the length of the export name it gives.
type LinkError struct {
	*Exception
	URL          string
	Line, Column int
	SourceLine   string
	Length       int
}

func (e *LinkError) Unwrap() error { return e.Exception }

// Evaluate runs the module's graph, once, and returns a promise for its completion, V8's Evaluate:
// a graph with top-level await settles later, any other is settled already, rejected with what the
// evaluation threw.
func (m *Module) Evaluate() (_ Value, err error) {
	r := m.r
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	defer r.endFault(r.armFault(), &err)
	var out Value
	err = m.in(func() error {
		r.enter()
		entry := r.enterJS()
		res, err := r.vm.EvaluateModuleRecord(m.mid)
		r.leaveJS(entry)
		if err == nil {
			out, err = r.wrap(res)
		}
		return r.leave(err)
	})
	if err != nil {
		return Value{}, err
	}
	return out, nil
}

// Namespace is the module's namespace object.
func (m *Module) Namespace() (Value, error) {
	r := m.r
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	var ns Value
	err := m.in(func() error {
		var err error
		ns, err = r.wrapErr(r.vm.ModuleRecordNamespace(m.mid))
		return err
	})
	return ns, err
}

// Status is the module's state.
func (m *Module) Status() ModuleStatus { return ModuleStatus(m.r.vm.ModuleRecordStatus(m.mid)) }

// Error is what the module's evaluation threw, for a module in ModuleErrored.
func (m *Module) Error() (Value, error) { return m.r.wrap(m.r.vm.ModuleRecordError(m.mid)) }

// IsGraphAsync reports whether evaluating the module's linked graph involves top-level await.
func (m *Module) IsGraphAsync() bool { return m.r.vm.IsModuleRecordAsync(m.mid) }

// SetExport sets a synthetic module's export name to v.
func (m *Module) SetExport(name string, v Value) error {
	if m.r.faultErr != nil {
		return m.r.faultErr
	}
	local, ok := m.locals[name]
	if !ok {
		return fmt.Errorf("synthetic module %s does not export %q", m.url, name)
	}
	raw, err := m.r.raw(v)
	if err != nil {
		return err
	}
	return m.r.vm.SetModuleRecordExport(m.mid, local, raw)
}

// SetHostDefined attaches v to the module: what ImportReferrer.HostDefined reports for an import()
// in its code.
func (m *Module) SetHostDefined(v Value) error {
	raw, err := m.r.raw(v)
	if err != nil {
		return err
	}
	m.r.vm.SetUnitHostDefined(m.mid, raw)
	return nil
}

// ImportReferrer is the code an import() call is in: its name (a module's URL, a script's name) and
// what the host attached to it.
type ImportReferrer struct {
	Name        string
	HostDefined Value
}

// SetDynamicImport makes every import() call fn at the call, with the referrer, the specifier and the
// attributes: a promise fn returns is the import's own, as V8's import() returns the embedder's promise
// (HostImportModuleDynamically); anything else it returns resolves the import's promise, and fn's
// error rejects it (an *Exception with its value, any other error with a TypeError). nil restores the
// ModuleHost's loading.
func (r *Runtime) SetDynamicImport(fn func(ref ImportReferrer, specifier string, attrs map[string]string) (Value, error)) {
	if fn == nil {
		r.vm.SetDynamicImportHook(nil)
		return
	}
	r.vm.SetDynamicImportHook(func(mid int, specifier string, attrs bytecode.ImportAttrs) (value.Value, error) {
		hd, err := r.wrap(r.vm.UnitHostDefined(mid))
		if err != nil {
			return value.Undefined, err
		}
		name := r.vm.UnitName(mid)
		if m := r.records[name]; m != nil {
			name = m.url
		}
		var res Value
		r.asHostCode(func() { res, err = fn(ImportReferrer{Name: name, HostDefined: hd}, specifier, attrs) })
		if err != nil {
			return value.Undefined, r.hostErr(r.hostThrow(err))
		}
		return r.raw(res)
	})
}

// SetImportMeta makes fn populate each module record's import.meta object, the first time the module
// reads it.
func (r *Runtime) SetImportMeta(fn func(m *Module, meta Value) error) {
	r.recordMeta = fn
	r.installImportMeta()
}
