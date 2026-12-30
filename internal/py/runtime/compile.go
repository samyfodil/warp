package runtime

import (
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/unitcache"
	"github.com/samyfodil/warp/internal/value"
)

// compile(), exec() and eval() of source (docs/56 §7.57): source compiles to a unit of its own,
// cached by its text, name, mode and package; exec and eval run a code object's function with the
// globals given, and a module body with the locals mapping given.

type unitKey struct {
	src, file    string
	mode         compiler.Mode
	pkg          string
	optimize     int
	maxDigits    int
	typeComments bool
}

// compileSource is the unit source compiles to at the interpreter's -O level, compiling it the
// first time.
func (r *Runtime) compileSource(src, file string, mode compiler.Mode, pkg string) (*codeUnit, error) {
	return r.compileSourceOpt(src, file, mode, pkg, r.opts.Config.Flags.Optimize)
}

// compileSourceOpt is compileSource at -O level optimize (compile()'s argument).
func (r *Runtime) compileSourceOpt(src, file string, mode compiler.Mode, pkg string, optimize int) (*codeUnit, error) {
	return r.compileSourceWith(src, file, mode, pkg, optimize, r.parseOptions(file))
}

// compileSourceWith is compileSourceOpt parsing with opts.
func (r *Runtime) compileSourceWith(src, file string, mode compiler.Mode, pkg string, optimize int, opts parser.Options) (*codeUnit, error) {
	return r.compileUnit(src, "", file, mode, pkg, optimize, opts, false)
}

// compileModule is compileSource for an imported module: its code is cached, as CPython caches it
// in a .pyc, and read back while the source is as it was. raw is the file's bytes, which a
// hash-based .pyc holds the hash of.
func (r *Runtime) compileModule(src, raw, file, pkg string) (*codeUnit, error) {
	optimize := r.opts.Config.Flags.Optimize
	return r.compileUnit(src, raw, file, compiler.ModeExec, pkg, optimize, r.parseOptions(file), true)
}

// compileUnit is compileSourceWith, reading and writing the module cache when cache is set; raw is
// then the source file's bytes. A unit compiled from the same source since the last collection is
// reused, but by an import, which reads the module cache each time, as CPython's does: a .pyc
// rewritten since is what it runs.
func (r *Runtime) compileUnit(src, raw, file string, mode compiler.Mode, pkg string, optimize int, opts parser.Options, cache bool) (*codeUnit, error) {
	k := unitKey{src, file, mode, pkg, optimize, opts.MaxStrDigits, opts.TypeComments}
	if u, ok := r.unitCache[k]; ok && !cache {
		// Its code may be dead already, kept only until the next collection, and the caller may run
		// Python before it makes a function over it, as after compiling it.
		u.pending = true
		return u, nil
	}
	if strings.IndexByte(src, 0) >= 0 {
		return nil, nullBytesErr()
	}
	// The frozen modules and the standard library's files never change: their units serve every
	// runtime.
	frozen := strings.HasPrefix(file, "<frozen ") || r.inStdlib(file)
	frozenMu.Lock()
	fu, cached := frozenUnits[k]
	frozenMu.Unlock()
	// A source that warns is compiled again each time, as CPython compiles it, so it warns again.
	warned := false
	if warn := opts.Warn; warn != nil {
		opts.Warn = func(category, msg string, lineno int) (bool, error) {
			warned = true
			return warn(category, msg, lineno)
		}
	}
	if !cached {
		var site *pycSite
		var art *bytecode.Artifact
		var spec unitcache.Spec
		store := cache && frozen && r.opts.UnitStore != nil
		if store {
			spec = unitSpec(src, file, mode, pkg, optimize, opts)
			if art = unitcache.Load(r.opts.UnitStore, spec); art != nil && art.SourceName != file {
				art = nil
			}
		}
		// A stub whose unit is gone (pruned, another cache) is compiled again; when the unit compiled is
		// the one it names, only the unit is written.
		var stubKey unitcache.Key
		stubbed := false
		if cache && art == nil {
			if site = r.pycSiteFor(file, raw); site != nil {
				var err error
				if art, stubKey, stubbed, err = r.readPyc(site, file, pkg); err != nil {
					return nil, err
				}
				if stubbed && r.opts.UnitStore != nil {
					art = unitcache.LoadKey(r.opts.UnitStore, stubKey, bytecode.LangPy, file)
				}
			}
		}
		if art == nil {
			var err error
			if art, err = compiler.CompileUnitWith(src, file, mode, pkg, optimize, opts); err != nil {
				return nil, r.syntaxErr(err, file, src, mode == compiler.ModeEval || mode == compiler.ModeSingle)
			}
			switch {
			case site == nil:
			case frozen || r.opts.UnitStore == nil:
				r.writePyc(site, art, pkg)
			case !r.dontWriteBytecode():
				k, err := unitcache.SaveSync(r.opts.UnitStore, unitSpec(src, file, mode, pkg, optimize, opts), art)
				switch {
				case err != nil:
					r.writePyc(site, art, pkg)
				case !stubbed || k != stubKey:
					r.writeStub(site, k, file, pkg)
				}
			}
			if store && !warned && !r.dontWriteBytecode() {
				unitcache.Save(r.opts.UnitStore, spec, art)
			}
		}
		fu = frozenUnit{art, fnCalls(art)}
		if frozen && !warned {
			frozenMu.Lock()
			frozenUnits[k] = fu
			frozenMu.Unlock()
		}
	}
	u, err := r.addUnit(fu, nil)
	if err != nil {
		return nil, err
	}
	if warned || cache {
		return u, nil
	}
	if r.unitCache == nil {
		r.unitCache = map[unitKey]*codeUnit{}
	}
	r.unitCache[k] = u
	return u, nil
}

// compileTree is the unit of a tree built from node objects (compile() of an AST).
func (r *Runtime) compileTree(m *parser.Module, file string, mode compiler.Mode, optimize int, live []Value) (*codeUnit, error) {
	art, err := compiler.CompileTreeOpt(m, "", file, mode, "", optimize, r.parseOptions(file))
	if err != nil {
		return nil, r.syntaxErr(err, file, "", mode == compiler.ModeEval || mode == compiler.ModeSingle)
	}
	return r.addUnit(frozenUnit{art, fnCalls(art)}, live)
}

// addUnit loads a compiled artifact as the next unit.
func (r *Runtime) addUnit(fu frozenUnit, live []Value) (*codeUnit, error) {
	last := r.units[len(r.units)-1]
	next := last.base + last.dead
	if last.art != nil {
		next += len(last.art.Funcs)
	}
	for _, v := range live {
		r.own(v)
	}
	u := &codeUnit{art: fu.art, base: next, calls: fu.calls, pending: true, live: live}
	r.units = append(r.units, u)
	r.indexUnit(u)
	if err := r.resolvePool(u); err != nil {
		return nil, err
	}
	return u, nil
}

// parseOptions are the parse settings of the runtime's state for source named file, its warnings
// sent through the warnings module.
func (r *Runtime) parseOptions(file string) parser.Options {
	return parser.Options{MaxStrDigits: r.maxStrDigits(), Warn: func(category, msg string, lineno int) (bool, error) {
		err := r.warnExplicit(category, msg, file, lineno)
		return err != nil && r.errIs(err, category), err
	}}
}

// nullBytesErr is source_as_string's error: a SyntaxError of no place.
func nullBytesErr() error {
	return raise("SyntaxError", "source code string cannot contain null bytes")
}

// isUnitBody reports whether fi is the body of a unit compiled at run time.
func (r *Runtime) isUnitBody(fi int) bool {
	u := r.unitOf(fi)
	return u.base != 0 && fi == u.base
}

// isModuleBody reports whether fi is code whose names are a namespace's: the program's body, a
// compiled-in module's, or a run-time unit's.
func (r *Runtime) isModuleBody(fi int) bool {
	return fi == 0 || r.pyFunc(fi).Module != "" || r.isUnitBody(fi)
}

// sourceText is compile()'s source as text: a str, or bytes as decode_str (Parser/tokenizer.c)
// takes them. file names the source for a SyntaxError.
func (r *Runtime) sourceText(v Value, fn, file string) (string, error) {
	v, err := r.bufferOf(v)
	if err != nil {
		return "", err
	}
	switch {
	case v.Kind == value.KindString:
		s := r.m.ReadString(mem.Ref(v.Payload))
		if !utf8.ValidString(s) {
			if _, err := r.encodeTo(s, "utf-8", "strict"); err != nil {
				return "", err
			}
		}
		return parser.TranslateNewlines(s), nil
	case isBytesLike(v) || v.Kind == model.KMemView:
		var b string
		if v.Kind == model.KMemView {
			bs, err := r.call(r.mustAttr(v, "tobytes"), nil)
			if err != nil {
				return "", err
			}
			b = r.bytesOf(bs)
		} else {
			b = r.bytesOf(v)
		}
		s, err := r.decodeSource(b, file)
		return parser.TranslateNewlines(s), err
	}
	return "", raise("TypeError", "%s() arg 1 must be a string, bytes or code object", fn)
}

// decodeSource is decode_str: a BOM makes the source UTF-8, and a coding spec in its first two
// lines names its encoding, which with a BOM must be UTF-8. Source in another encoding is decoded
// whole, and a failure there is the SyntaxError _PyPegen_raise_tokenizer_init_error makes; UTF-8
// source is passed on as it is, its undecodable bytes the tokenizer's and the parser's to report.
func (r *Runtime) decodeSource(b, file string) (string, error) {
	bom := strings.HasPrefix(b, "\xef\xbb\xbf")
	if bom {
		b = b[3:]
	}
	spec, enc := "", ""
	if nl := strings.IndexByte(b, '\n'); nl >= 0 {
		var more bool
		spec, more = codingSpec(b[:nl])
		if spec == "" && more {
			if nl2 := strings.IndexByte(b[nl+1:], '\n'); nl2 >= 0 {
				spec, _ = codingSpec(b[nl+1 : nl+2+nl2])
			}
		}
	}
	switch {
	case spec == "":
	case bom && spec != "utf-8":
		return "", r.tokInitErr(raise("SyntaxError", "encoding problem: %s with BOM", spec), file)
	case spec != "utf-8":
		enc = spec
	}
	if enc == "" {
		return b, nil
	}
	s, err := r.decodeFrom(b, enc, "strict")
	if err != nil {
		return "", r.tokInitErr(err, file)
	}
	return r.m.ReadString(mem.Ref(s.Payload)), nil
}

// tokInitErr is _PyPegen_raise_tokenizer_init_error: a LookupError, SyntaxError, ValueError or
// UnicodeDecodeError setting up the tokenizer becomes SyntaxError(str(err), (file, 0, -1, None)).
func (r *Runtime) tokInitErr(err error, file string) error {
	pe, ok := err.(*PyError)
	if !ok || !(r.errIs(err, "LookupError") || r.errIs(err, "SyntaxError") || r.errIs(err, "ValueError")) {
		return err
	}
	msg := pe.Msg
	if pe.Exc.Kind == model.KExc {
		msg = r.excStr(pe.Exc)
	}
	m, merr := r.newStr(msg)
	if merr != nil {
		return merr
	}
	f, merr := r.newStr(file)
	if merr != nil {
		return merr
	}
	info, merr := r.newTuple([]Value{f, Int(0), Int(-1), None})
	if merr != nil {
		return merr
	}
	e, merr := r.newExc(typeIDs["SyntaxError"], []Value{m, info})
	if merr != nil {
		return merr
	}
	return r.excError(e)
}

// codingSpec is get_coding_spec with get_normal_name: the encoding a comment line declares, "" for
// none; more is false once the line holds anything but a comment, after which no later line's spec
// counts (check_coding_spec).
func codingSpec(line string) (spec string, more bool) {
	n := len(line)
	i := 0
	for ; i < n-6; i++ {
		if line[i] == '#' {
			break
		}
		if line[i] != ' ' && line[i] != '\t' && line[i] != '\f' {
			return "", false
		}
	}
	for ; i < n-6; i++ {
		if line[i:i+6] != "coding" || line[i+6] != ':' && line[i+6] != '=' {
			continue
		}
		t := i + 7
		for t < n && (line[t] == ' ' || line[t] == '\t') {
			t++
		}
		begin := t
		for t < n && (isAlnumASCII(line[t]) || line[t] == '-' || line[t] == '_' || line[t] == '.') {
			t++
		}
		if begin < t {
			return normalEncodingName(line[begin:t]), false
		}
	}
	for k := 0; k < n; k++ {
		switch line[k] {
		case '#', '\r':
			return "", true
		case ' ', '\t', '\f':
		default:
			return "", false
		}
	}
	return "", true
}

func isAlnumASCII(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// normalEncodingName is get_normal_name: utf-8 and latin-1 by their canonical names, judged on the
// first 12 bytes lowercased with '_' as '-'.
func normalEncodingName(s string) string {
	b := []byte(s)
	if len(b) > 12 {
		b = b[:12]
	}
	for i, c := range b {
		if c == '_' {
			b[i] = '-'
		} else if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	buf := string(b)
	switch {
	case buf == "utf-8" || strings.HasPrefix(buf, "utf-8-"):
		return "utf-8"
	case buf == "latin-1" || buf == "iso-8859-1" || buf == "iso-latin-1" || strings.HasPrefix(buf, "latin-1-") ||
		strings.HasPrefix(buf, "iso-8859-1-") || strings.HasPrefix(buf, "iso-latin-1-"):
		return "iso-8859-1"
	}
	return s
}

// mustAttr is obj.name, None when the lookup fails.
func (r *Runtime) mustAttr(obj Value, name string) Value {
	v, err := r.getAttr(obj, name)
	if err != nil {
		return None
	}
	return v
}

var compileModes = map[string]compiler.Mode{"exec": compiler.ModeExec, "eval": compiler.ModeEval, "single": compiler.ModeSingle}

// The compile() flags warp accepts: the __future__ features (which change nothing it compiles
// differently, or are always on) and the PyCF_ ones.
const (
	pyCFOnlyAST         = 0x0400
	pyCFTypeComments    = 0x1000
	pyCFAllowTopAwait   = 0x2000
	pyCFAllowIncomplete = 0x4000
	pyCFOptimizedAST    = 0x8400
	futureFlags         = 0x20000 | 0x40000 | 0x80000 | 0x100000 | 0x200000 | 0x400000 | 0x800000 | 0x1000000 | 0x2000000 | 0x4000000
)

func compileBuiltins() {
	def("compile", 0, nil)
	setKw(globalBuiltins["compile"], "compile", []string{"source", "filename", "mode", "flags", "dont_inherit", "optimize", "_feature_version"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("compile", args, 0, 6); err != nil {
			return Value{}, err
		}
		src, fname, mode := kwOr(kw, args, 0, "source", Value{}), kwOr(kw, args, 1, "filename", Value{}), kwOr(kw, args, 2, "mode", Value{})
		for i, v := range []Value{src, fname, mode} {
			if v.Kind == 0 {
				return Value{}, raise("TypeError", "compile() missing required argument '%s' (pos %d)", []string{"source", "filename", "mode"}[i], i+1)
			}
		}
		fl, err := r.clinicInt(kwOr(kw, args, 3, "flags", Int(0)))
		if err != nil {
			return Value{}, err
		}
		flags := int64(fl)
		if flags&^(pyCFOnlyAST|pyCFTypeComments|pyCFAllowTopAwait|pyCFAllowIncomplete|pyCFOptimizedAST|futureFlags) != 0 {
			return Value{}, raise("ValueError", "compile(): unrecognised flags")
		}
		file, _, err := r.fsPath(fname, "compile")
		if err != nil {
			return Value{}, err
		}
		if mode = r.unwrap(mode); mode.Kind != value.KindString {
			return Value{}, raise("TypeError", "compile() argument 'mode' must be str, not %s", r.typeName(mode))
		}
		modeName := r.m.ReadString(mem.Ref(mode.Payload))
		m, ok := compileModes[modeName]
		funcType := modeName == "func_type"
		if !ok && !funcType {
			if flags&pyCFOnlyAST != 0 {
				return Value{}, raise("ValueError", "compile() mode must be 'exec', 'eval', 'single' or 'func_type'")
			}
			return Value{}, raise("ValueError", "compile() mode must be 'exec', 'eval' or 'single'")
		}
		optimize := r.opts.Config.Flags.Optimize
		n, err := r.clinicInt(kwOr(kw, args, 5, "optimize", Int(-1)))
		if err != nil {
			return Value{}, err
		}
		if n != -1 {
			if n < -1 || n > 2 {
				return Value{}, raise("ValueError", "compile(): invalid optimize value")
			}
			optimize = int(n)
		}
		opts := r.parseOptions(file)
		opts.TypeComments = flags&pyCFTypeComments != 0
		if fv := kwOr(kw, args, 6, "_feature_version", Int(-1)); flags&pyCFOnlyAST != 0 {
			n, err := r.clinicInt(fv)
			if err != nil {
				return Value{}, err
			}
			if n >= 0 {
				opts.Feature, opts.FeatureVersion = true, int(n)
			}
		}
		if r.isASTNode(src) {
			if flags&pyCFOnlyAST != 0 {
				return src, nil
			}
			return r.compileFromAST(src, file, m, optimize)
		}
		if flags&pyCFOnlyAST != 0 {
			return r.compileAST(src, file, m, funcType, opts)
		}
		if funcType {
			return Value{}, raise("ValueError", "compile() mode 'func_type' requires flag PyCF_ONLY_AST")
		}
		text, err := r.sourceText(src, "compile", file)
		if err != nil {
			if r.errIs(err, "TypeError") {
				return Value{}, raise("TypeError", "compile() arg 1 must be a string, bytes or AST object")
			}
			return Value{}, err
		}
		opts.Feature = false // _feature_version is the AST's alone
		u, err := r.compileSourceWith(text, file, m, "", optimize, opts)
		if err != nil {
			return Value{}, err
		}
		if m == compiler.ModeExec {
			if r.lastExec == nil {
				r.lastExec = map[string]execUnit{}
			}
			r.lastExec[file] = execUnit{unitSpec(text, file, m, "", optimize, opts), u.art}
		}
		return r.codeObject(u.base)
	})
	def("exec", 0, nil)
	setKw(globalBuiltins["exec"], "exec", []string{"source", "globals", "locals", "closure"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("exec", args, 1, 3); err != nil {
			return Value{}, err
		}
		_, err := r.execEval("exec", args, kw)
		return None, err
	})
	def("eval", 0, nil)
	setKw(globalBuiltins["eval"], "eval", []string{"source", "globals", "locals"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("eval", args, 1, 3); err != nil {
			return Value{}, err
		}
		return r.execEval("eval", args, kw)
	})
}

// execEval is exec() or eval() (fn names which): the code, or the source compiled, run with the
// globals and locals given, the caller's when absent.
func (r *Runtime) execEval(fn string, args []Value, kw map[string]Value) (Value, error) {
	src := kwOr(kw, args, 0, "source", Value{})
	if src.Kind == 0 {
		return Value{}, raise("TypeError", "%s() missing required argument 'source' (pos 1)", fn)
	}
	globals, locals := kwOr(kw, args, 1, "globals", None), kwOr(kw, args, 2, "locals", None)
	var g mem.Ref
	switch globals.Kind {
	case model.KNone:
		g = r.curGlobals()
		if locals.Kind == model.KNone {
			var err error
			if locals, err = r.locals(); err != nil {
				return Value{}, err
			}
		}
		globals = globalsValue(g)
	case model.KDict:
		g = mem.Ref(globals.Payload)
	case model.KGlobals:
	default:
		if fn == "eval" {
			if !r.isMappingValue(globals) {
				return Value{}, raise("TypeError", "globals must be a dict")
			}
			return Value{}, raise("TypeError", "globals must be a real dict; try eval(expr, {}, mapping)")
		}
		return Value{}, raise("TypeError", "exec() globals must be a dict, not %s", r.typeName(globals))
	}
	if locals.Kind == model.KNone {
		locals = globals
	} else if !r.isMappingValue(locals) {
		if fn == "eval" {
			return Value{}, raise("TypeError", "locals must be a mapping")
		}
		return Value{}, raise("TypeError", "locals must be a mapping or None, not %s", r.typeName(locals))
	}
	r.hold(globals, locals)
	if g != 0 {
		if _, ok := r.dictGetStr(g, "__builtins__"); !ok {
			if _, err := r.importModule("builtins"); err != nil {
				return Value{}, err
			}
			if err := r.dictSetStr(g, "__builtins__", Value{Kind: model.KDict, Payload: uint64(r.builtinsDict)}); err != nil {
				return Value{}, err
			}
		}
	}
	fi, isCode := r.codeFunc(src)
	code := src
	if !isCode {
		text, err := r.sourceText(src, fn, "<string>")
		if err != nil {
			if fn == "eval" && r.errIs(err, "TypeError") {
				return Value{}, raise("TypeError", "eval() arg 1 must be a string, bytes or code object")
			}
			return Value{}, err
		}
		mode := compiler.ModeExec
		if fn == "eval" {
			mode = compiler.ModeEval
			text = strings.TrimLeft(text, " \t")
		}
		u, err := r.compileSource(text, "<string>", mode, "")
		if err != nil {
			return Value{}, err
		}
		fi = u.base
		if code, err = r.codeObject(fi); err != nil {
			return Value{}, err
		}
	}
	if err := r.audit("exec", []Value{code}); err != nil {
		return Value{}, err
	}
	closure := Value{}
	if c, ok := kw["closure"]; ok && c.Kind != model.KNone {
		closure = c
	}
	return r.runCode(fi, g, globals, locals, closure)
}

// runCode runs code fi with globals g: a module body binds names in locals when that is not
// globals; any other code is called with no arguments, as CPython's exec does.
func (r *Runtime) runCode(fi int, g mem.Ref, globals, locals, closure Value) (Value, error) {
	nfree := len(r.pyFunc(fi).FreeNames)
	var upvals uint32
	if closure.Kind != 0 || nfree > 0 {
		if !r.isModuleBody(fi) && nfree == 0 && closure.Kind != 0 {
			return Value{}, raise("TypeError", "cannot use a closure with this code object")
		}
		if closure.Kind == 0 {
			return Value{}, raise("TypeError", "code object requires a closure of exactly length %d", nfree)
		}
		cells, err := r.items(closure)
		if err != nil || closure.Kind != model.KTuple || len(cells) != nfree {
			return Value{}, raise("TypeError", "code object requires a closure of exactly length %d", nfree)
		}
		boxes := make([]uint32, nfree)
		for i, c := range cells {
			if c.Kind != value.KindBox {
				return Value{}, raise("TypeError", "closure can only contain cells")
			}
			boxes[i] = uint32(c.Payload)
		}
		if upvals, err = r.newUpvals(boxes); err != nil {
			return Value{}, err
		}
	}
	fnv, err := r.newFunctionIn(fi, upvals, g)
	if err != nil {
		return Value{}, err
	}
	if !r.isModuleBody(fi) {
		return r.call(fnv, nil)
	}
	if idx, ok := r.codeModule(fnv); ok && locals == globals && g != 0 {
		return None, r.execModule(idx, globals)
	}
	frame, err := r.pushFrame(fi, g, r.builtinsFor(g))
	if err != nil {
		return Value{}, err
	}
	if locals != globals {
		r.setRecordValue(&r.frames[len(r.frames)-1].locals, locals)
	}
	if pf := r.pyFunc(fi); pf.Frees > 0 {
		r.set(frame, int(pf.ClosureReg), fnv)
	}
	v, err := r.invoke(fi, frame)
	// Not deferred: a panic's unwinding leaves the frames above this one for the host call's end.
	r.popFrame(frame)
	return v, err
}

// nameGet reads name from a locals mapping: ok false when it is not there (a KeyError from a
// mapping that is not a dict).
func (r *Runtime) nameGet(m Value, name string) (Value, bool, error) {
	switch m.Kind {
	case model.KDict:
		v, ok := r.dictGetStr(mem.Ref(m.Payload), name)
		return v, ok, nil
	case model.KGlobals:
		v, err := r.globalGet(name)
		return v, err == nil && v.Kind != 0, err
	}
	k, err := r.newStr(name)
	if err != nil {
		return Value{}, false, err
	}
	v, err := r.getItem(m, k)
	if err != nil {
		if r.errIs(err, "KeyError") {
			return Value{}, false, nil
		}
		return Value{}, false, err
	}
	return v, true, nil
}

// isMappingValue is PyMapping_Check: the value's type subscripts.
func (r *Runtime) isMappingValue(v Value) bool {
	switch v.Kind {
	case model.KDict, model.KGlobals, model.KList, model.KTuple, value.KindString, model.KBytes, model.KByteArray,
		model.KRange, model.KMemView, model.KProxy:
		return true
	}
	_, ok := r.special(v, "__getitem__")
	return ok
}

// callMethod is obj.name(args...).
func (r *Runtime) callMethod(obj Value, name string, args ...Value) (Value, error) {
	fn, self, err := r.loadMethod(obj, name)
	if err != nil {
		return Value{}, err
	}
	if self.Kind != 0 {
		args = append([]Value{self}, args...)
	}
	return r.call(fn, args)
}

// unitSpec is what a module's unit in the unit store is compiled from.
func unitSpec(src, file string, mode compiler.Mode, pkg string, optimize int, opts parser.Options) unitcache.Spec {
	var o unitcache.Options
	o.Num(compiler.Generation).Num(uint64(mode)).Str(pkg).Num(uint64(optimize)).Num(uint64(opts.MaxStrDigits)).Bool(opts.TypeComments)
	return unitcache.Spec{Lang: bytecode.LangPy, Name: file, Source: src, Options: o.Bytes()}
}
