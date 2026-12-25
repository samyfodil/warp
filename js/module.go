package js

// ES modules. The VM runs module graphs itself — linking, evaluation order, cycles, top-level await,
// import(), import.meta — and asks its host only for what the spec leaves to the host:
// HostLoadImportedModule (turn a specifier into a module) and HostGetImportMetaProperties. A
// ModuleHost is that host, in Go: Resolve names the module a request refers to, Load hands over its
// source text, and ImportMeta fills in import.meta. The Runtime compiles each module once per key and
// remembers each resolution, so the host sees a request at most once however often the VM repeats it.

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// ModuleRequest is one module request: an import declaration, an export-from, or an import() call.
type ModuleRequest struct {
	// Referrer is the key of the importing module, or the name of the importing Script (RunScript's
	// name, for an import() in a script or a function it defined), or "" for none.
	Referrer string
	// Specifier is the request's module specifier, as written.
	Specifier string
	// Attributes are the request's import attributes (`with { type: "json" }`), nil for none.
	Attributes map[string]string
}

// ModuleHost resolves and loads the ES modules of a Runtime. Each context has its own module map:
// it asks the host for the modules it imports and gets its own instance of each, as each V8 context
// does. The host's functions run with the importing context entered, so GlobalObject is its global.
type ModuleHost struct {
	// Resolve returns the key of the module req names: its identity in the importing context (two
	// requests there with the same key get the same module instance), the Referrer its own requests
	// carry, and the file name its stack frames report. An error rejects the import: an *Exception
	// throws its value, any other error a TypeError carrying its message.
	Resolve func(req ModuleRequest) (key string, err error)
	// Load returns the source text of the module key names, which the Runtime compiles as a Module. A
	// syntax error in it is thrown as a SyntaxError; Load's own error as Resolve's is.
	Load func(key string) (source string, err error)
	// LoadProgram, when set, is tried before Load: a module compiled ahead of time (CompileModule,
	// LoadProgram of its Marshal), whose virtual machine code a native Runtime runs instead of
	// lowering it. A nil Program with no error leaves the module to Load.
	LoadProgram func(key string) (*Program, error)
	// ImportMeta, when set, populates a module's import.meta object the first time the module reads it.
	ImportMeta func(key string, meta Value) error
}

// SetModuleHost installs h as the Runtime's module host. Without one, import() rejects with a
// TypeError, except for the modules DefineModule defined.
func (r *Runtime) SetModuleHost(h ModuleHost) {
	r.modHost = &h
	r.modGen++
	r.modCompiled = nil
	r.installResolver()
	r.installImportMeta()
}

// installImportMeta routes the VM's import.meta hook to the module records' (SetImportMeta) for a
// record, else to the ModuleHost's.
func (r *Runtime) installImportMeta() {
	var hostMeta func(string, Value) error
	if r.modHost != nil {
		hostMeta = r.modHost.ImportMeta
	}
	if hostMeta == nil && r.recordMeta == nil {
		r.vm.SetImportMetaHook(nil)
		return
	}
	r.vm.SetImportMetaHook(func(key string, meta value.Value) error {
		rec := r.records[key]
		if rec != nil && r.recordMeta == nil || rec == nil && hostMeta == nil {
			return nil
		}
		r.depth++ // host code, which may call into JS: no job drain on its way out
		defer func() { r.depth-- }()
		m, err := r.wrap(meta)
		if err != nil {
			return r.hostErr(err)
		}
		if rec != nil {
			return r.hostErr(r.recordMeta(rec, m))
		}
		return r.hostErr(hostMeta(key, m))
	})
}

func (r *Runtime) installResolver() {
	r.vm.SetImportResolverAttrs(func(referrer, specifier string, attrs bytecode.ImportAttrs) (*bytecode.Artifact, string, error) {
		key, art, err := r.loadModule(referrer, specifier, attrs)
		if err != nil {
			return nil, "", r.hostErr(err)
		}
		return art, key, nil
	})
}

// SyntheticModule is an ES module whose exports are Go values, not source text (the spec's Synthetic
// Module Record). Its namespace has exactly the names in Exports; Evaluate runs once in each context
// that imports it, when the module is first evaluated there, with that context entered, and returns
// their values (a name it leaves out is undefined). Its error is the module's evaluation error: an
// *Exception throws its value, any other error an Error carrying its message, and every later import
// throws the same value.
type SyntheticModule struct {
	Exports  []string
	Evaluate func() (map[string]Value, error)
}

type syntheticDef struct {
	mod    SyntheticModule
	art    *bytecode.Artifact
	locals map[string]string // export name → its binding
}

// DefineModule makes specifier name m in every module request of the Runtime, from any referrer,
// ahead of the ModuleHost. The specifier is the module's key. Defining a specifier again replaces the
// definition for the requests that have not loaded it yet.
func (r *Runtime) DefineModule(specifier string, m SyntheticModule) error {
	if m.Evaluate == nil {
		return fmt.Errorf("%w: synthetic module %s has no Evaluate", ErrConfig, specifier)
	}
	art, locals, err := syntheticArtifact(specifier, m.Exports)
	if err != nil {
		return err
	}
	if r.synth == nil {
		r.synth = map[string]*syntheticDef{}
		r.vm.SetSyntheticModuleHook(r.evaluateSynthetic)
		if r.modHost == nil {
			r.installResolver()
		}
	}
	r.synth[specifier] = &syntheticDef{mod: m, art: art, locals: locals}
	return nil
}

// syntheticArtifact lays out a synthetic module's exports as `let` bindings it exports, and returns
// each export's binding.
func syntheticArtifact(name string, exports []string) (*bytecode.Artifact, map[string]string, error) {
	locals := map[string]string{}
	decl := &ast.VarDecl{Kind: "let"}
	exp := &ast.ExportDecl{}
	for i, e := range exports {
		if _, dup := locals[e]; dup {
			return nil, nil, fmt.Errorf("%w: synthetic module %s exports %q twice", ErrConfig, name, e)
		}
		local := "$" + strconv.Itoa(i)
		locals[e] = local
		decl.Bindings = append(decl.Bindings, ast.Binding{Target: &ast.IdentPat{Name: local}})
		exp.Named = append(exp.Named, ast.ExportSpec{Local: local, Exported: e})
	}
	prog := &ast.Program{Body: []ast.Stmt{exp}, Source: &ast.SourceInfo{Name: name}}
	if len(decl.Bindings) > 0 {
		prog.Body = []ast.Stmt{decl, exp}
	}
	art, err := compiler.CompileModule(prog)
	if err != nil {
		return nil, nil, err
	}
	return art, locals, nil
}

func (r *Runtime) evaluateSynthetic(art *bytecode.Artifact, key string, set func(local string, v value.Value) error) error {
	if m := r.synthRecords[art]; m != nil {
		r.depth++
		err := m.evaluate(m)
		r.depth--
		return r.evalErr(err)
	}
	d := r.synth[key]
	if d == nil || d.art != art {
		return nil
	}
	r.depth++ // host code, which may call into JS: no job drain on its way out
	vals, err := d.mod.Evaluate()
	r.depth--
	if err != nil {
		return r.evalErr(err)
	}
	for name, v := range vals {
		local, ok := d.locals[name]
		if !ok {
			return fmt.Errorf("synthetic module %s does not export %q", key, name)
		}
		raw, err := r.raw(v)
		if err != nil {
			return err
		}
		if err := set(local, raw); err != nil {
			return err
		}
	}
	return nil
}

// evalErr is a synthetic module's evaluation error as the VM throws it: an *Exception its value, an
// engine error as it is, any other error an Error carrying its message.
func (r *Runtime) evalErr(err error) error {
	var ex *Exception
	var ee *EngineError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ex):
		return r.thrown(ex.val)
	case errors.As(err, &ee):
		return ee.Err
	}
	e, nerr := r.NewError("Error", err.Error())
	if nerr != nil {
		return nerr
	}
	return r.thrown(e)
}

// hostErr maps an error from the host's callbacks onto what the VM throws: an *Exception its value, a
// module syntax error a SyntaxError, anything else a TypeError (the VM's default for a host failure).
func (r *Runtime) hostErr(err error) error {
	var ex *Exception
	if errors.As(err, &ex) {
		return r.thrown(ex.val)
	}
	var ee *EngineError
	if errors.As(err, &ee) {
		return ee.Err
	}
	return err
}

// moduleMemo is what a realm's imports asked the host: the key each request resolved to, and the
// compiled form of each key. It is the realm's, kept in its host slot, so each realm asks the host for
// its own modules and the memo goes with the realm.
type moduleMemo struct {
	gen      int
	resolved map[string]string             // requestKey → module key
	arts     map[string]*bytecode.Artifact // module key → its compiled form
}

// compiledModule is the source a key last loaded and its compiled form, which every context that
// loads the same source under the key shares, as V8's compilation cache shares a script's.
type compiledModule struct {
	src string
	art *bytecode.Artifact
}

// modules is the running realm's moduleMemo.
func (r *Runtime) modules() *moduleMemo {
	slot := r.vm.RealmHostSlot()
	if m, ok := (*slot).(*moduleMemo); ok && m.gen == r.modGen {
		return m
	}
	m := &moduleMemo{gen: r.modGen, resolved: map[string]string{}, arts: map[string]*bytecode.Artifact{}}
	*slot = m
	return m
}

// requestKey is the memo key of one request: the same (referrer, specifier, attributes) always names
// the same module (HostLoadImportedModule must be idempotent), so the host is asked once.
func requestKey(referrer, specifier string, attrs map[string]string) string {
	var b strings.Builder
	b.WriteString(referrer)
	b.WriteByte(0)
	b.WriteString(specifier)
	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteByte(0)
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteString(attrs[k])
	}
	return b.String()
}

// loadModule resolves a request and compiles the module it names (once per key). Failures are not
// remembered: a later request for the same module asks the host again.
func (r *Runtime) loadModule(referrer, specifier string, attrs map[string]string) (string, *bytecode.Artifact, error) {
	if d, ok := r.synth[specifier]; ok {
		return specifier, d.art, nil
	}
	h := r.modHost
	if h == nil {
		return "", nil, errors.New("modules are not supported by this host")
	}
	memo := r.modules()
	rk := requestKey(referrer, specifier, attrs)
	key, ok := memo.resolved[rk]
	if !ok {
		var err error
		r.depth++ // the host may call into JS; it runs inside a VM operation, so nothing may drain
		key, err = h.Resolve(ModuleRequest{Referrer: referrer, Specifier: specifier, Attributes: attrs})
		r.depth--
		if err != nil {
			return "", nil, err
		}
		memo.resolved[rk] = key
	}
	if art, ok := memo.arts[key]; ok {
		return key, art, nil
	}
	if h.LoadProgram != nil {
		r.depth++
		p, err := h.LoadProgram(key)
		r.depth--
		if err != nil {
			return "", nil, err
		}
		if p != nil {
			if p.art.ModuleRecord == nil {
				return "", nil, fmt.Errorf("%s: LoadProgram gave a Script, not a Module", key)
			}
			memo.arts[key] = p.art
			return key, p.art, nil
		}
	}
	r.depth++
	src, err := h.Load(key)
	r.depth--
	if err != nil {
		return "", nil, err
	}
	if c, ok := r.modCompiled[key]; ok && c.src == src {
		memo.arts[key] = c.art
		return key, c.art, nil
	}
	prog, perr := parser.ParseModule(key, src, r.vm.ParseOptions()...)
	if perr != nil {
		if errors.Is(perr, parser.ErrUnsupported) {
			return "", nil, perr // an engine gap, not the program's syntax error
		}
		return "", nil, fmt.Errorf("%w: %w", jsruntime.ErrModuleSyntax, perr)
	}
	art, cerr := compiler.CompileModule(prog)
	if cerr != nil {
		if errors.Is(cerr, compiler.ErrEarlySyntax) {
			return "", nil, fmt.Errorf("%w: %w", jsruntime.ErrModuleSyntax, cerr)
		}
		return "", nil, cerr
	}
	memo.arts[key] = art
	if r.modCompiled == nil {
		r.modCompiled = map[string]compiledModule{}
	}
	r.modCompiled[key] = compiledModule{src, art}
	return key, art, nil
}

// ImportModule is import(specifier) from Go, resolved as if referrer had issued it: a promise for the
// module's namespace object. Like import() it loads and evaluates from the job queue — the drain that
// follows this call, or the host's RunJobs WithManualJobs — and every failure rejects the promise.
func (r *Runtime) ImportModule(referrer, specifier string, attrs map[string]string) (_ Value, err error) {
	if r.faultErr != nil {
		return Value{}, r.faultErr
	}
	defer r.endFault(r.armFault(), &err)
	r.enter()
	entry := r.enterJS()
	p, err := r.vm.ImportModule(referrer, specifier, attrs)
	r.leaveJS(entry)
	var out Value
	if err == nil {
		out, err = r.wrap(p)
	}
	if err = r.leave(err); err != nil {
		return Value{}, err
	}
	return out, nil
}

// ErrAsyncModule is what EvaluateModule returns, wrapped, for a graph that contains a module with
// top-level await: such a graph cannot be evaluated synchronously, and nothing in it was evaluated.
var ErrAsyncModule = errors.New("the module graph has top-level await")

// ErrModuleCycle is what EvaluateModule returns, wrapped, when a module of the graph is still being
// evaluated: a cycle leads back to it from its own evaluation.
var ErrModuleCycle = errors.New("the module is being evaluated")

// ModuleGraphError is the error EvaluateModule returns for a graph it refuses to evaluate: Err is
// ErrAsyncModule or ErrModuleCycle, Key the module that makes it so (the one with top-level await, or
// the one being evaluated). For a cycle through a dependency, Request is the request that leads to it
// (its Referrer and Specifier); for the requested module itself, Request is the zero value.
type ModuleGraphError struct {
	Err     error
	Key     string
	Request ModuleRequest
}

func (e *ModuleGraphError) Error() string { return e.Key + ": " + e.Err.Error() }
func (e *ModuleGraphError) Unwrap() error { return e.Err }

// EvaluateModule resolves specifier against referrer, then links and evaluates its graph
// synchronously, returning the module's namespace — what a static import does, run from Go (Node's
// require() of an ES module). The graph is loaded first, as linking does, and nothing is evaluated
// when it is refused: a module being evaluated is a *ModuleGraphError wrapping ErrModuleCycle, a
// module with top-level await (and not yet evaluated) one wrapping ErrAsyncModule. check, when not
// nil, sees each request of the part of the graph not yet evaluated, and the key it resolved to; its
// error refuses the graph too. A module already evaluated returns its namespace.
func (r *Runtime) EvaluateModule(referrer, specifier string, attrs map[string]string, check func(req ModuleRequest, key string) error) (ns Value, key string, err error) {
	if r.faultErr != nil {
		return Value{}, "", r.faultErr
	}
	defer r.endFault(r.armFault(), &err)
	key, _, err = r.loadModule(referrer, specifier, attrs)
	if err != nil {
		return Value{}, "", r.hostThrow(err)
	}
	switch r.vm.ModuleStateOf(key) {
	case jsruntime.ModuleEvaluating:
		return Value{}, key, &ModuleGraphError{Err: ErrModuleCycle, Key: key}
	case jsruntime.ModuleAbsent, jsruntime.ModuleLinked:
		w := graphWalk{r: r, check: check, seen: map[string]bool{}}
		if err := w.walk(key); err != nil {
			return Value{}, key, r.hostThrow(err)
		}
		if w.async != "" {
			return Value{}, key, &ModuleGraphError{Err: ErrAsyncModule, Key: w.async}
		}
	}
	r.enter()
	entry := r.enterJS()
	res, err := r.vm.EvaluateModule(referrer, specifier, attrs)
	r.leaveJS(entry)
	if err == nil {
		ns, err = r.wrap(res)
	}
	if err = r.leave(err); err != nil {
		return Value{}, key, err
	}
	return ns, key, nil
}

// graphWalk loads the not-yet-evaluated part of a module graph depth-first, in request order, as
// linking does: the first failure (a resolution error, a cycle into a module being evaluated, the
// host's check) stops it, and it remembers the first module with top-level await it saw.
type graphWalk struct {
	r     *Runtime
	check func(ModuleRequest, string) error
	seen  map[string]bool
	async string
}

func (w *graphWalk) walk(key string) error {
	if w.seen[key] {
		return nil
	}
	w.seen[key] = true
	art := w.r.modules().arts[key]
	if art == nil {
		return nil
	}
	if w.async == "" && len(art.Funcs) > 0 && art.Funcs[0].IsAsync {
		w.async = key
	}
	if art.ModuleRecord == nil {
		return nil
	}
	for _, spec := range art.ModuleRecord.Requested {
		attrs := art.ModuleRecord.RequestAttrs[spec]
		dep, _, err := w.r.loadModule(key, spec, attrs)
		if err != nil {
			return err
		}
		req := ModuleRequest{Referrer: key, Specifier: spec, Attributes: attrs}
		switch w.r.vm.ModuleStateOf(dep) {
		case jsruntime.ModuleEvaluating:
			return &ModuleGraphError{Err: ErrModuleCycle, Key: dep, Request: req}
		case jsruntime.ModuleEvaluated, jsruntime.ModuleErrored:
			continue
		}
		if w.check != nil {
			if err := w.check(req, dep); err != nil {
				return err
			}
		}
		if err := w.walk(dep); err != nil {
			return err
		}
	}
	return nil
}

// hostThrow turns a host callback's error into the error a Go caller of the Runtime sees: the
// *Exception it is, or a thrown TypeError / SyntaxError built the way the VM builds them.
func (r *Runtime) hostThrow(err error) error {
	var ex *Exception
	var ee *EngineError
	var ge *ModuleGraphError
	if errors.As(err, &ex) || errors.As(err, &ee) || errors.As(err, &ge) {
		return err
	}
	if errors.Is(err, jsruntime.ErrModuleSyntax) {
		return r.convertErr(r.vm.CompileError(err))
	}
	e, nerr := r.NewError("TypeError", err.Error())
	if nerr != nil {
		return nerr
	}
	return r.Throw(e)
}

// CheckSyntax is the package's CheckSyntax with r's features: syntax a feature r is without brings is
// an error.
func (r *Runtime) CheckSyntax(src string, module bool) error {
	return checkSyntax(src, module, r.vm.ParseOptions())
}

// CheckSyntax reports whether src is a valid Script, or with module true a valid Module: it parses
// and compiles src (early errors included) and runs nothing. A host that must tell the two apart by
// their syntax alone (Node's detection of ES module syntax in a .js file no package.json types) asks
// it both ways. The error is the parser's or the compiler's.
func CheckSyntax(src string, module bool) error { return checkSyntax(src, module, nil) }

func checkSyntax(src string, module bool, opts []parser.Option) error {
	if module {
		prog, err := parser.ParseModule("", src, opts...)
		if err != nil {
			return err
		}
		_, err = compiler.CompileModule(prog)
		return err
	}
	prog, err := parser.Parse("", src, opts...)
	if err != nil {
		return err
	}
	_, err = compiler.Compile(prog)
	return err
}
