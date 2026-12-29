// Package compiler compiles a Python AST to the shared register bytecode (docs/56): core ops plus the
// Python ops, in an Artifact whose Lang is LangPy.
package compiler

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/py/stdlib"
	"github.com/samyfodil/warp/internal/value"
)

// Unsupported is a construct the compiler does not lower yet.
type Unsupported struct {
	What string
	Line parser.Pos
}

func (e *Unsupported) Error() string { return fmt.Sprintf("line %d: unsupported: %s", e.Line, e.What) }

func fail(what string, n parser.Node) {
	panic(&Unsupported{What: what, Line: n.Line()})
}

// forbidDebug is forbidden_name: __debug__ is never assigned or deleted.
func forbidDebug(name string, n parser.Node, del bool) {
	if name != "__debug__" {
		return
	}
	if del {
		syntaxErr("cannot delete __debug__", n)
	}
	syntaxErr("cannot assign to __debug__", n)
}

// syntaxErrAt raises a compile-stage SyntaxError at span sp, on line.
func syntaxErrAt(msg string, line parser.Pos, sp parser.Span) {
	panic(&parser.SyntaxError{Line: line, Msg: msg, Where: &sp, Compile: true})
}

// argsOf is the parameters of a function or lambda node.
func argsOf(n parser.Node) *parser.Arguments {
	switch n := n.(type) {
	case *parser.FunctionDef:
		return n.Args
	case *parser.Lambda:
		return n.Args
	}
	return nil
}

// syntaxErr raises the SyntaxError CPython's compiler or symtable raises for n.
func syntaxErr(msg string, n parser.Node) {
	se := &parser.SyntaxError{Line: n.Line(), Msg: msg, Compile: true}
	if sp, ok := parser.SpanOf(n); ok && sp != (parser.Span{}) {
		se.Where = &sp
	}
	panic(se)
}

// A Loader returns the source of the Python module an import names, when it has one, and the file it
// read it from: "" for a frozen stdlib module.
type Loader func(name string) (src, file string, ok bool)

// FrozenLoader finds the modules CPython freezes; a package is found as its __init__.
func FrozenLoader(name string) (string, string, bool) {
	if _, pkg, ok := stdlib.Frozen(name); ok && pkg {
		return "", "", false
	}
	src, ok := stdlib.FrozenSource(name)
	return src, "", ok
}

// frozenFile is what a frozen module's code names as its file: <frozen origname>, the module
// itself for code that has no file.
func frozenFile(name string) string {
	orig, _, _ := stdlib.Frozen(name)
	if orig = strings.TrimPrefix(orig, "<"); orig == "" {
		return name
	}
	return orig
}

// Compile parses and compiles a program, the frozen stdlib modules it imports compiled in. name is
// the source's name, kept for messages.
func Compile(src, name string) (*bytecode.Artifact, error) {
	return CompileWith(src, name, FrozenLoader)
}

// CompileWith compiles a program and, compiled in, every Python module it imports transitively
// that load finds (docs/56 §7.25).
func CompileWith(src, name string, load Loader) (art *bytecode.Artifact, err error) {
	return CompileWithOpt(src, name, load, 0)
}

// CompileWithOpt is CompileWith at -O level optimize.
func CompileWithOpt(src, name string, load Loader, optimize int) (art *bytecode.Artifact, err error) {
	return CompileWithOpts(src, name, load, optimize, parser.Options{})
}

// CompileWithOpts is CompileWithOpt parsing the program with opts.
func CompileWithOpts(src, name string, load Loader, optimize int, opts parser.Options) (art *bytecode.Artifact, err error) {
	mod, err := parser.ParseWith(src, opts)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case *Unsupported, *parser.SyntaxError:
				art, err = nil, fmt.Errorf("%s: %w", name, e.(error))
			case *moduleError:
				art, err = nil, e
			default:
				panic(r)
			}
		}
	}()
	return compileModule(mod, name, src, load, optimize, opts.Warn), nil
}

// Mode is what compile() compiles source as.
type Mode int

const (
	ModeExec   Mode = iota // a module body
	ModeEval               // an expression, the body's return value
	ModeSingle             // one interactive statement: expression values go to sys.displayhook
)

// CompileUnit compiles source on its own, as compile() does at run time (docs/56 §7.57): its imports
// stay imports by name, resolved when they run; pkg resolves relative ones. Function 0 is the body.
func CompileUnit(src, filename string, mode Mode, pkg string) (art *bytecode.Artifact, err error) {
	return CompileUnitOpt(src, filename, mode, pkg, 0)
}

// CompileUnitOpt is CompileUnit at -O level optimize.
func CompileUnitOpt(src, filename string, mode Mode, pkg string, optimize int) (art *bytecode.Artifact, err error) {
	return CompileUnitWith(src, filename, mode, pkg, optimize, parser.Options{})
}

// CompileUnitWith is CompileUnitOpt parsing with opts.
func CompileUnitWith(src, filename string, mode Mode, pkg string, optimize int, opts parser.Options) (art *bytecode.Artifact, err error) {
	var m *parser.Module
	if mode == ModeEval {
		e, perr := parser.ParseExpressionWith(src, opts)
		if perr != nil {
			return nil, perr
		}
		m = &parser.Module{Body: []parser.Stmt{&parser.Return{At: e.Line(), Value: e}}}
	} else {
		parse := parser.ParseWith
		if mode == ModeSingle {
			parse = parser.ParseSingleWith
		}
		if m, err = parse(src, opts); err != nil {
			return nil, err
		}
	}
	return CompileTreeOpt(m, src, filename, mode, pkg, optimize, opts)
}

// CompileTreeOpt compiles a lowered tree; src is its source text, empty for a tree built from
// node objects. An eval tree is a module of one Return.
func CompileTreeOpt(m *parser.Module, src, filename string, mode Mode, pkg string, optimize int, opts parser.Options) (art *bytecode.Artifact, err error) {
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case *Unsupported:
				art, err = nil, e
			case *parser.SyntaxError:
				art, err = nil, e
			case *moduleError:
				art, err = nil, e.err
			default:
				panic(r)
			}
		}
	}()
	u := &unit{
		optimize:    optimize,
		art:         &bytecode.Artifact{Lang: bytecode.LangPy, SourceName: filename, Source: src},
		strs:        map[string]uint16{},
		consts:      map[value.Value]int{},
		bigs:        map[string]int{},
		folded:      map[parser.Expr]*pyConst{},
		modules:     map[string]int{},
		mod:         -1,
		interactive: mode == ModeSingle,
		warn:        opts.Warn,
	}
	if err := resolveRelative(m.Body, pkg); err != nil {
		panic(&moduleError{filename, err})
	}
	u.scopes = symtable(m)
	u.warnings(m)
	body := u.newFunc("<module>", nil, nil, nil)
	body.globals = map[string]bool{}
	moduleGlobals(m.Body, body.globals)
	u.art.PyFuncs[body.fi].FirstLine = 1
	if mode == ModeEval {
		body.setLine(m.Body[0].Line())
		body.ret(m.Body[0].(*parser.Return).Value)
	} else {
		for _, s := range m.Body {
			body.stmt(s)
		}
		body.implicitReturn()
	}
	body.finish()
	var code []byte
	for i := range u.art.Funcs {
		u.art.Funcs[i].Entry = uint32(len(code))
		bytecode.Optimize(u.bodies[i].Code(), u.art.PyFuncs[i].Lines)
		code = append(code, u.bodies[i].Code()...)
		u.art.Funcs[i].Length = uint32(len(code)) - u.art.Funcs[i].Entry
	}
	u.art.Code = code
	return u.art, nil
}

// moduleError is a failure compiling an imported module, named after its file.
type moduleError struct {
	file string
	err  error
}

func (e *moduleError) Error() string { return e.file + ": " + e.err.Error() }
func (e *moduleError) Unwrap() error { return e.err }

type unit struct {
	// warn is compile()'s warning hook (parser.Options.Warn), nil for none.
	warn   func(category, msg string, lineno int) (bool, error)
	scopes map[parser.Node]*scope
	art    *bytecode.Artifact
	strs   map[string]uint16
	consts map[value.Value]int
	folded map[parser.Expr]*pyConst // what constant made of each expression, nil for none
	bigs   map[string]int
	bodies []*bytecode.Emitter
	// load finds imported modules; modules indexes those compiled; mod is the one being compiled,
	// -1 for the program.
	load    Loader
	modules map[string]int
	mod     int
	// interactive is compile()'s 'single' mode: the module body's expression statements print.
	interactive bool
	// optimize is -O's level: 1 drops asserts and makes __debug__ False, 2 also drops docstrings.
	optimize int
}

func (u *unit) str(s string) uint16 {
	if i, ok := u.strs[s]; ok {
		return i
	}
	if len(u.art.Strings) > math.MaxUint16 {
		panic(&Unsupported{What: "more than 65536 names and strings"})
	}
	u.strs[s] = uint16(len(u.art.Strings))
	u.art.Strings = append(u.art.Strings, s)
	return u.strs[s]
}

func (u *unit) konst(v value.Value) int {
	if i, ok := u.consts[v]; ok {
		return i
	}
	u.consts[v] = len(u.art.Constants)
	u.art.Constants = append(u.art.Constants, v)
	return u.consts[v]
}

// loadConst loads constant v into register dst, past the first 65,536 constants through the wide
// form.
func (f *fc) loadConst(dst uint16, v value.Value) {
	if k := f.u.konst(v); k <= math.MaxUint16 {
		f.emit(bytecode.OpLoadConst, dst, uint16(k), 0)
	} else {
		f.emit(bytecode.OpPyLoadConstW, dst, uint16(k), uint16(k>>16))
	}
}

func compileModule(m *parser.Module, name, src string, load Loader, optimize int, warn func(string, string, int) (bool, error)) *bytecode.Artifact {
	u := &unit{
		warn:     warn,
		optimize: optimize,
		art:      &bytecode.Artifact{Lang: bytecode.LangPy, SourceName: name, Source: src},
		strs:     map[string]uint16{},
		consts:   map[value.Value]int{},
		bigs:     map[string]int{},
		folded:   map[parser.Expr]*pyConst{},
		load:     load,
		modules:  map[string]int{},
		mod:      -1,
	}
	if err := resolveRelative(m.Body, ""); err != nil {
		panic(&moduleError{name, err})
	}
	u.scopes = symtable(m)
	u.warnings(m)
	body := u.newFunc("<module>", nil, nil, nil)
	body.globals = map[string]bool{}
	moduleGlobals(m.Body, body.globals)
	u.art.PyFuncs[body.fi].FirstLine = 1
	for _, s := range m.Body {
		body.stmt(s)
	}
	body.implicitReturn()
	body.finish()
	for _, n := range imports(m.Body) {
		u.compileImport(n)
	}

	var code []byte
	for i := range u.art.Funcs {
		u.art.Funcs[i].Entry = uint32(len(code))
		bytecode.Optimize(u.bodies[i].Code(), u.art.PyFuncs[i].Lines)
		code = append(code, u.bodies[i].Code()...)
		u.art.Funcs[i].Length = uint32(len(code)) - u.art.Funcs[i].Entry
	}
	u.art.Code = code
	return u.art
}

type loop struct {
	breaks, continues []int
	depth             int // len(fblocks) at the loop
}

// An fblock is a try region a jump out of it must leave: its handler is popped, and a finally body
// runs inline.
type fblock struct {
	finally []parser.Stmt
	exit    uint16     // a with statement's bound __exit__ (__aexit__ when async), when with is set
	line    parser.Pos // the with statement's line, which its __exit__ calls run at
	with    bool
	async   bool
	unbind  string // an except clause's name, unbound however the clause is left
	handled int    // the except clauses around the region
}

type fc struct {
	// rangeFallback is set while a range loop's fallback is compiled: the loops in it iterate.
	rangeFallback bool
	u             *unit
	fi            int
	e             *bytecode.Emitter
	locals        map[string]uint16 // nil for the module body: every name is global
	globals       map[string]bool   // names a `global` statement declares
	bound         map[string]bool   // locals definitely bound at this point of the walk
	next          uint16
	live          []uint16 // each emitted instruction's live-register bound
	numRegs       uint16
	loops         []*loop
	scopes        []map[string]uint16 // comprehension targets, innermost last
	// unboundScoped are the comprehension targets' registers that may be read before their clause
	// binds them, by name.
	unboundScoped map[uint16]string
	fblocks       []fblock
	excRegs       []uint16    // the exception of each enclosing except clause, innermost last
	excLeft       int         // how many of them a finally body being run inline by unwind is outside
	line          int         // the source line the instructions being emitted come from
	span          parser.Span // the source range they come from (setSpan)
	class         bool        // a class body: unbound names read the global, defs are methods
	// ns marks a class body that binds its names in the namespace __prepare__ made, which its frame
	// carries as its locals mapping (docs/56 §7.57); its cells stay registers.
	ns     bool
	genexp bool   // a generator expression's function: its targets are its locals
	lambda bool   // a lambda's function
	method bool   // a def in a class body: super() names its class
	qual   string // a class body's qualified name, the prefix of its methods' names

	cells      map[string]bool   // locals some nested function uses: their registers hold cells
	frees      map[string]uint16 // free variables, by upvalue index
	closureReg uint16            // where the binder puts the running closure's cells, when frees exist

	// asyncGen marks an async generator: its yields are wrapped (docs/56 §7.47).
	asyncGen bool
	// ann marks an annotation scope (generics.go), annClass one in a class body; annParent is the
	// function it is in, which names what it defines.
	ann, annClass bool
	annParent     *fc
}

// newFunc starts compiling a function: body and sc are nil for the module, whose names are all
// global.
func (u *unit) newFunc(name string, args *parser.Arguments, body []parser.Stmt, sc *scope) *fc {
	fi := len(u.art.Funcs)
	var params []string
	pf := bytecode.PyFunc{}
	npos := 0
	if args != nil {
		// compiler_check_debug_args.
		for _, p := range append(append(append(append([]string{}, args.PosOnly...), args.Args...), args.VarArg), append(args.KwOnly, args.KwArg)...) {
			if p == "__debug__" {
				syntaxErrAt("cannot assign to __debug__", 0, args.Spans[p])
			}
		}
		params = append(append(append(params, args.PosOnly...), args.Args...), args.KwOnly...)
		npos = len(args.PosOnly) + len(args.Args)
		pf.PosOnly, pf.KwOnly = uint16(len(args.PosOnly)), uint16(len(args.KwOnly))
		if args.VarArg != "" {
			params = append(params, args.VarArg)
			pf.VarArgs = true
		}
		if args.KwArg != "" {
			params = append(params, args.KwArg)
			pf.VarKw = true
		}
	}
	pf.Params = params
	u.art.Funcs = append(u.art.Funcs, bytecode.FuncProto{Name: name, NumParams: uint16(npos), ArgCount: uint16(npos)})
	pf.ModuleOf = uint16(u.mod + 1)
	u.art.PyFuncs = append(u.art.PyFuncs, pf)
	u.bodies = append(u.bodies, &bytecode.Emitter{})
	f := &fc{u: u, fi: fi, e: u.bodies[fi]}
	if sc == nil {
		return f
	}
	f.asyncGen = sc.generator && sc.async
	f.ann, f.annClass = sc.ann, sc.annClass
	f.locals, f.globals, f.bound = map[string]uint16{}, map[string]bool{}, map[string]bool{}
	f.cells, f.frees = map[string]bool{}, map[string]uint16{}
	declared(body, f.globals)
	for _, p := range params {
		if _, dup := f.locals[p]; dup {
			if a := argsOf(sc.at); a != nil {
				if sp, ok := a.Spans[p]; ok {
					syntaxErrAt("duplicate argument '"+p+"' in function definition", sc.at.Line(), sp)
				}
			}
			syntaxErr("duplicate argument '"+p+"' in function definition", sc.at)
		}
		f.locals[p] = uint16(len(f.locals))
		f.bound[p] = true
	}
	for _, n := range assigned(body) {
		if _, ok := f.locals[n]; !ok && sc.local(n) {
			f.locals[n] = uint16(len(f.locals))
		}
	}
	// Names bound inside expressions (:=) are locals too; sorted, so the registers are reproducible.
	var extra []string
	for n := range sc.bound {
		if _, ok := f.locals[n]; !ok && sc.local(n) {
			extra = append(extra, n)
		}
	}
	sort.Strings(extra)
	for _, n := range extra {
		f.locals[n] = uint16(len(f.locals))
	}
	for n := range sc.cells {
		f.cells[n] = true
		if _, ok := f.locals[n]; !ok {
			f.locals[n] = uint16(len(f.locals)) // a class body's implicit __class__ cell
		}
	}
	for i, n := range sc.frees {
		f.frees[n] = uint16(i)
	}
	f.next = uint16(len(f.locals))
	names := make([]string, len(f.locals))
	for n, reg := range f.locals {
		names[reg] = n
	}
	u.art.PyFuncs[fi].Locals, u.art.PyFuncs[fi].FreeNames = names, sc.frees
	u.art.PyFuncs[fi].Introspects = sc.used["locals"] || sc.used["vars"] || sc.used["dir"]
	u.art.PyFuncs[fi].Generator = sc.generator
	u.art.PyFuncs[fi].Coroutine = sc.async
	if len(sc.frees) > 0 {
		f.closureReg = f.next
		f.next++
		u.art.PyFuncs[fi].ClosureReg = f.closureReg
		u.art.PyFuncs[fi].Frees = uint16(len(sc.frees))
	}
	f.numRegs = f.next
	return f
}

// prologue boxes each cell variable: a parameter's cell holds the argument, another starts unbound.
func (f *fc) prologue() {
	regs := make([]int, 0, len(f.cells))
	for n := range f.cells {
		regs = append(regs, int(f.locals[n]))
	}
	sort.Ints(regs)
	for _, r := range regs {
		f.emit(bytecode.OpBoxLocal, uint16(r), 0, 0)
	}
}

// upvalues says where each of child's free variables comes from in f: a cell register, or one of f's
// own upvalues.
func (f *fc) upvalues(child *fc) []bytecode.UpvalSource {
	names := make([]string, len(child.frees))
	for n, i := range child.frees {
		names[i] = n
	}
	out := make([]bytecode.UpvalSource, len(names))
	for i, n := range names {
		if f.cells[n] {
			out[i] = bytecode.UpvalSource{FromParentLocal: true, Index: f.locals[n]}
		} else {
			out[i] = bytecode.UpvalSource{Index: f.frees[n]}
		}
	}
	return out
}

// nestedName is the qualified name of a function defined in f: a method's class prefix, or
// outer.<locals>. inside a function.
func (f *fc) nestedName(name string) string {
	switch {
	case f.ann:
		// An annotation scope is not part of a qualified name.
		return f.annParent.nestedName(name)
	case f.class:
		return f.qual + name
	case f.locals != nil:
		return f.u.art.Funcs[f.fi].Name + ".<locals>." + name
	}
	return name
}

// defName is the qualified name of a def or class statement in f: its bare name when f declares
// it global, as compiler_set_qualname's GLOBAL_EXPLICIT.
func (f *fc) defName(name string) string {
	if f.ann {
		return f.annParent.defName(name)
	}
	if f.globals[name] {
		return name
	}
	return f.nestedName(name)
}

// firstLine is a def's or a class's co_firstlineno: its first decorator's line, else its own.
func firstLine(at parser.Pos, decorators []parser.Expr) parser.Pos {
	if len(decorators) > 0 {
		return decorators[0].Line()
	}
	return at
}

// compileDef compiles a function defined in parent.
func (u *unit) compileDef(d *parser.FunctionDef, parent *fc) *fc {
	f := u.newFunc(parent.defName(d.Name), d.Args, d.Body, u.scopes[d])
	pf := &u.art.PyFuncs[f.fi]
	pf.Doc, pf.HasDoc = parser.Docstring(d.Body)
	body := d.Body
	if pf.HasDoc {
		// The docstring is the function's __doc__, no code of its own.
		body = body[1:]
	}
	if u.optimize >= 2 {
		pf.Doc, pf.HasDoc = "", false
	}
	pf.FirstLine = uint32(firstLine(d.At, d.Decorators))
	f.method = parent.class || parent.ann && parent.annParent.class
	f.u.art.Funcs[f.fi].Upvalues = parent.upvalues(f)
	f.prologue()
	f.block(body)
	f.implicitReturn()
	f.finish()
	return f
}

// compileGenExp compiles a generator expression's function: its parameter .0 is the iterator of
// the first iterable, and each item the clauses produce is yielded.
func (u *unit) compileGenExp(g *parser.GeneratorExp, parent *fc) *fc {
	f := u.newFunc(parent.nestedName("<genexpr>"), &parser.Arguments{Args: []string{".0"}}, nil, u.scopes[g])
	f.u.art.Funcs[f.fi].Upvalues = parent.upvalues(f)
	f.u.art.PyFuncs[f.fi].FirstLine = uint32(g.At)
	f.prologue()
	f.setLine(g.At)
	f.genexp = true
	f.scopes = append(f.scopes, map[string]uint16{})
	f.clause(g.Generators, 0, f.locals[".0"], 0, 0, g.Elt, nil)
	f.scopes = f.scopes[:len(f.scopes)-1]
	f.ret(nil)
	f.finish()
	return f
}

// compileLambda compiles a lambda defined in parent: a function returning its body.
func (u *unit) compileLambda(l *parser.Lambda, parent *fc) *fc {
	f := u.newFunc(parent.nestedName("<lambda>"), l.Args, nil, u.scopes[l])
	f.u.art.Funcs[f.fi].Upvalues = parent.upvalues(f)
	f.u.art.PyFuncs[f.fi].FirstLine = uint32(l.At)
	f.lambda = true
	f.prologue()
	f.ret(l.Body)
	f.finish()
	return f
}

// defStmt compiles a def and binds its function. Defaults that are all constants live in the
// artifact and the function stays a constant; otherwise they are evaluated here, once, into a
// function cell (docs/56 §7.5).
func (f *fc) defStmt(d *parser.FunctionDef) {
	forbidDebug(d.Name, d, false)
	mark := f.next
	decs := f.decorators(d.Decorators)
	if len(d.TypeParams) > 0 {
		r := f.expr(lowerDef(d, f.class))
		f.decorate(decs, d.Decorators, r, d.At)
		f.store(&parser.Name{At: d.At, Id: d.BindName()}, r)
		f.next = mark
		return
	}
	child := f.u.compileDef(d, f)
	r := f.makeFunc(child, d.Args)
	f.annotate(r, d)
	f.decorate(decs, d.Decorators, r, d.At)
	f.store(&parser.Name{At: d.At, Id: d.BindName()}, r)
	f.next = mark
}

// annotate sets a function's __annotations__ from its def: each annotated parameter in signature
// order, then return, evaluated now as CPython evaluates them.
func (f *fc) annotate(fn uint16, d *parser.FunctionDef) {
	if len(d.Args.Annotations) == 0 && d.Returns == nil {
		return
	}
	mark := f.next
	dict := f.tmp()
	f.emit(bytecode.OpPyBuildDict, dict, 0, 0)
	put := func(name string, e parser.Expr) {
		key := f.tmp()
		f.loadConst(key, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(name))})
		f.emit(bytecode.OpPySetItem, dict, key, f.expr(e))
	}
	for _, a := range d.Args.Annotations {
		put(a.Name, a.Ann)
	}
	if d.Returns != nil {
		put("return", d.Returns)
	}
	f.emit(bytecode.OpPySetAttr, fn, f.u.str("__annotations__"), dict)
	f.next = mark
}

// decorators evaluates decorator expressions, top to bottom, into consecutive registers.
func (f *fc) decorators(ds []parser.Expr) []uint16 {
	var regs []uint16
	for _, d := range ds {
		r := f.tmp()
		f.exprInto(d, r)
		regs = append(regs, r)
	}
	return regs
}

// decorate applies decorators bottom up, each at its line: r = decs[0](decs[1](... r)). What follows
// is at the statement's line, at.
func (f *fc) decorate(decs []uint16, exprs []parser.Expr, r uint16, at parser.Pos) {
	defer f.setLine(at)
	for i := len(decs) - 1; i >= 0; i-- {
		f.setLine(exprs[i].Line())
		base := f.tmp()
		f.tmp()
		f.emit(bytecode.OpMov, base, decs[i], 0)
		f.emit(bytecode.OpMov, base+1, r, 0)
		f.emit(bytecode.OpPyCall, r, base, 1)
	}
}

// makeFunc makes child's function value in a fresh register: a constant when its defaults are all
// constants and it has no free variables, else a function cell (OpPyMakeFunc) holding the defaults
// evaluated now and the cells its free variables name.
func (f *fc) makeFunc(child *fc, a *parser.Arguments) uint16 {
	fi := child.fi
	consts := true
	var defs, kwdefs []int32
	for _, e := range a.Defaults {
		v, ok := f.constOf(e)
		if consts = consts && ok; consts {
			defs = append(defs, int32(f.u.konst(v)))
		}
	}
	for _, e := range a.KwDefaults {
		if e == nil {
			kwdefs = append(kwdefs, -1)
			continue
		}
		v, ok := f.constOf(e)
		if consts = consts && ok; consts {
			kwdefs = append(kwdefs, int32(f.u.konst(v)))
		}
	}
	r := f.tmp()
	if consts {
		pf := &f.u.art.PyFuncs[fi]
		pf.Defaults, pf.KwDefaults = defs, kwdefs
		if len(child.frees) == 0 {
			f.loadConst(r, value.Value{Kind: model.KFunc, Payload: uint64(fi)})
			return r
		}
	}
	mark := f.next
	base := f.next
	dt, kd := f.tmp(), f.tmp()
	if len(a.Defaults) > 0 && !consts {
		elts := f.next
		for _, e := range a.Defaults {
			f.exprInto(e, f.tmp())
		}
		f.emit(bytecode.OpPyBuildTuple, dt, elts, uint16(len(a.Defaults)))
	} else {
		f.loadConst(dt, value.Value{Kind: model.KNone, Payload: 0})
	}
	pairs := f.next
	n := 0
	for i, e := range a.KwDefaults {
		if e != nil && !consts {
			f.loadConst(f.tmp(), value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(a.KwOnly[i]))})
			f.exprInto(e, f.tmp())
			n++
		}
	}
	if n > 0 {
		f.emit(bytecode.OpPyBuildDict, kd, pairs, uint16(n))
	} else {
		f.loadConst(kd, value.Value{Kind: model.KNone, Payload: 0})
	}
	f.emit(bytecode.OpPyMakeFunc, r, uint16(fi), base)
	f.next = mark
	return r
}

// liveOf is the pool value of a constant a tree built from node objects gave as its object.
func liveOf(e parser.Expr) (value.Value, bool) {
	var live int32
	switch e := e.(type) {
	case *parser.Int:
		live = e.Live
	case *parser.Str:
		live = e.Live
	case *parser.Bytes:
		live = e.Live
	case *parser.Imag:
		live = e.Live
	case *parser.Complex:
		live = e.Live
	case *parser.Const:
		live = e.Live
	case *parser.Tuple:
		live = e.Live
	}
	return value.Value{Kind: model.KLiveConst, Payload: uint64(live - 1)}, live > 0
}

// constOf is e's value when it is a constant the pool holds: a literal or a signed number.
func (f *fc) constOf(e parser.Expr) (value.Value, bool) {
	if v, ok := liveOf(e); ok {
		return v, true
	}
	switch e := e.(type) {
	case *parser.Int:
		if e.Big == nil && model.IsSmall(e.V) {
			return value.Value{Kind: model.KInt, Payload: uint64(e.V)}, true
		}
	case *parser.Float:
		return value.Value{Kind: model.KFloat, Payload: math.Float64bits(e.V)}, true
	case *parser.Str:
		return value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(e.S))}, true
	case *parser.Bytes:
		return value.Value{Kind: model.KBytesConst, Payload: uint64(f.u.str(e.S))}, true
	case *parser.Imag:
		return value.Value{Kind: model.KImagConst, Payload: math.Float64bits(e.V)}, true
	case *parser.Complex:
		return f.u.complexConst(e), true
	case *parser.Const:
		switch e.V {
		case "True":
			return value.Value{Kind: model.KBool, Payload: 1}, true
		case "False":
			return value.Value{Kind: model.KBool, Payload: 0}, true
		case "Ellipsis":
			return value.Value{Kind: model.KEllipsis, Payload: 0}, true
		}
		return value.Value{Kind: model.KNone, Payload: 0}, true
	case *parser.UnaryOp:
		if e.Op != "-" {
			break
		}
		switch x := e.Operand.(type) {
		case *parser.Int:
			if x.Big == nil && model.IsSmall(-x.V) {
				return value.Value{Kind: model.KInt, Payload: uint64(-x.V)}, true
			}
		case *parser.Float:
			return value.Value{Kind: model.KFloat, Payload: math.Float64bits(-x.V)}, true
		}
	}
	return value.Value{}, false
}

// compileClass compiles a class body to a function that runs in the namespace __prepare__ made (its
// frame's locals mapping), as CPython's: __module__ and __qualname__ first, then the body; it
// returns its __class__ cell, None when it has none, which the class statement checks.
func (u *unit) compileClass(d *parser.ClassDef, parent *fc) *fc {
	name := parent.defName(d.Name)
	f := u.newFunc(name, nil, d.Body, u.scopes[d])
	f.class, f.ns = true, true
	f.qual = name + "."
	f.u.art.Funcs[f.fi].Upvalues = parent.upvalues(f)
	first := firstLine(d.At, d.Decorators)
	f.u.art.PyFuncs[f.fi].FirstLine = uint32(first)
	f.prologue()
	f.setLine(first)
	r := f.tmp()
	f.emit(bytecode.OpPyGetGlobal, r, f.u.str("__name__"), 0)
	f.emit(bytecode.OpPySetGlobal, f.u.str("__module__"), r, 0)
	f.loadConst(r, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(name))})
	f.emit(bytecode.OpPySetGlobal, f.u.str("__qualname__"), r, 0)
	f.next = r
	f.block(d.Body)
	f.noLine()
	if f.cells["__class__"] {
		cell := f.locals["__class__"]
		f.emit(bytecode.OpPySetGlobal, f.u.str("__classcell__"), cell, 0)
		f.emit(bytecode.OpReturn, cell, 0, 0)
	} else {
		none := f.tmp()
		f.loadConst(none, value.Value{Kind: model.KNone, Payload: 0})
		f.emit(bytecode.OpReturn, none, 0, 0)
	}
	f.finish()
	return f
}

// classStmt builds a class from its name, bases and body function, and binds it.
func (f *fc) classStmt(d *parser.ClassDef) {
	forbidDebug(d.Name, d, false)
	for _, k := range d.Keywords {
		if k.Arg == "__debug__" {
			syntaxErrAt("cannot assign to __debug__", k.Value.Line(), k.Span)
		}
	}
	decs := f.decorators(d.Decorators)
	if len(d.TypeParams) > 0 {
		cls := f.expr(lowerClass(d, f.class))
		f.decorate(decs, d.Decorators, cls, d.At)
		f.store(&parser.Name{At: d.At, Id: d.BindName()}, cls)
		return
	}
	child := f.u.compileClass(d, f)
	base := f.next
	name, bases, body := f.tmp(), f.tmp(), f.tmp()
	f.loadConst(name, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(d.Name))})
	if starAt(d.Bases) >= 0 {
		l := f.unpackDisplay(d.Bases, starAt(d.Bases), bytecode.OpPyBuildList, bytecode.OpPyListAppend, bytecode.OpPyListExtend)
		f.emit(bytecode.OpPyToTuple, bases, l, 0)
		f.next = body + 1
	} else {
		elts := f.next
		for _, b := range d.Bases {
			f.exprInto(b, f.tmp())
		}
		f.emit(bytecode.OpPyBuildTuple, bases, elts, uint16(len(d.Bases)))
		f.next = body + 1
	}
	// The body function, a closure when it reads or passes on an enclosing function's variables.
	mark := f.next
	f.emit(bytecode.OpMov, body, f.makeFunc(child, &parser.Arguments{}), 0)
	f.next = mark
	withKw := uint16(0)
	if len(d.Keywords) > 0 {
		withKw = 1
		kw := f.tmp()
		f.emit(bytecode.OpPyBuildDict, kw, 0, 0)
		for _, k := range d.Keywords {
			mark := f.next
			if k.Arg == "" {
				f.emit(bytecode.OpPyDictUpdate, kw, f.expr(k.Value), 0)
			} else {
				key := f.tmp()
				f.loadConst(key, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(k.Arg))})
				f.emit(bytecode.OpPySetItem, kw, key, f.expr(k.Value))
			}
			f.next = mark
		}
	}
	cls := f.tmp()
	f.emit(bytecode.OpPyMakeClass, cls, base, withKw)
	f.decorate(decs, d.Decorators, cls, d.At)
	f.store(&parser.Name{At: d.At, Id: d.BindName()}, cls)
}

func (f *fc) finish() {
	f.u.art.Funcs[f.fi].NumRegs = f.numRegs
	// An except clause's exception stays live through the clause: sys.exception() and an implicit
	// __context__ read it from the frame.
	for _, h := range f.u.art.PyFuncs[f.fi].Handlers {
		for k := h.Lo; k < h.Hi && int(k) < len(f.live); k++ {
			f.live[k] = max(f.live[k], h.Reg+1)
		}
	}
	f.u.art.PyFuncs[f.fi].LiveRegs = f.live
}

// declared collects the names a `global` statement anywhere in body declares.
func declared(body []parser.Stmt, out map[string]bool) {
	for _, s := range body {
		switch s := s.(type) {
		case *parser.Global:
			for _, n := range s.Names {
				out[n] = true
			}
		case *parser.If:
			declared(s.Body, out)
			declared(s.Else, out)
		case *parser.While:
			declared(s.Body, out)
			declared(s.Else, out)
		case *parser.For:
			declared(s.Body, out)
			declared(s.Else, out)
		case *parser.FunctionDef, *parser.ClassDef:
			// A scope of its own.
		case *parser.With:
			declared(s.Body, out)
		case *parser.Match:
			for _, c := range s.Cases {
				declared(c.Body, out)
			}
		case *parser.Try:
			declared(s.Body, out)
			for _, h := range s.Handlers {
				declared(h.Body, out)
			}
			declared(s.Else, out)
			declared(s.Finally, out)
		}
	}
}

// moduleGlobals is the names a global statement declares anywhere in a module: CPython's symtable
// marks each global in the module's own symbols (st_global), so the module body reaches the name as
// a global too, past a locals mapping exec gave it.
func moduleGlobals(body []parser.Stmt, out map[string]bool) {
	for _, s := range body {
		parser.Inspect(s, func(n any) bool {
			if g, ok := n.(*parser.Global); ok {
				for _, name := range g.Names {
					out[name] = true
				}
			}
			return true
		})
	}
}

// assigned lists the names body binds (assignment, augmented assignment, for targets), in order.
func assigned(body []parser.Stmt) []string {
	var out []string
	seen := map[string]bool{}
	var add func(e parser.Expr)
	add = func(e parser.Expr) {
		switch e := e.(type) {
		case *parser.Name:
			if !seen[e.Id] {
				seen[e.Id] = true
				out = append(out, e.Id)
			}
		case *parser.Tuple:
			for _, x := range e.Elts {
				add(x)
			}
		case *parser.List:
			for _, x := range e.Elts {
				add(x)
			}
		case *parser.Starred:
			add(e.Value)
		}
	}
	var walk func([]parser.Stmt)
	walk = func(ss []parser.Stmt) {
		for _, s := range ss {
			switch s := s.(type) {
			case *parser.Assign:
				for _, t := range s.Targets {
					add(t)
				}
			case *parser.AugAssign:
				add(s.Target)
			case *parser.FunctionDef:
				add(&parser.Name{Id: s.BindName()})
			case *parser.ClassDef:
				add(&parser.Name{Id: s.BindName()})
			case *parser.TypeAlias:
				add(s.Name)
			case *parser.For:
				add(s.Target)
				walk(s.Body)
				walk(s.Else)
			case *parser.While:
				walk(s.Body)
				walk(s.Else)
			case *parser.If:
				walk(s.Body)
				walk(s.Else)
			case *parser.With:
				for _, it := range s.Items {
					if it.Vars != nil {
						add(it.Vars)
					}
				}
				walk(s.Body)
			case *parser.Import:
				for _, a := range s.Names {
					add(&parser.Name{Id: importBinding(a)})
				}
			case *parser.ImportFrom:
				for _, a := range s.Names {
					if a.Name != "*" {
						add(&parser.Name{Id: importBinding(a)})
					}
				}
			case *parser.Try:
				walk(s.Body)
				for _, h := range s.Handlers {
					if h.Name != "" {
						add(&parser.Name{Id: h.Name})
					}
					walk(h.Body)
				}
				walk(s.Else)
				walk(s.Finally)
			}
		}
	}
	walk(body)
	return out
}

// emit and emitJump append an instruction and record its live-register bound (PyFunc.LiveRegs).
func (f *fc) emit(op bytecode.Op, a, b, c uint16) int {
	live := f.next
	// A call is where a collection can run: its bound covers its argument region and destination
	// whatever the allocator has released.
	var end uint16
	switch op {
	case bytecode.OpPyCall, bytecode.OpPyCallMethod:
		end = b + 1 + c
	case bytecode.OpPyCallKw:
		end = b + 1 + (c & 0xFF) + 2*(c>>8&0x7F)
	case bytecode.OpPyCallEx:
		end = b + 3
	}
	if end > 0 {
		live = max(live, end, a+1)
	}
	f.live = append(f.live, live)
	return f.e.Emit(op, a, b, c)
}

func (f *fc) emitJump(op bytecode.Op, target int, b, c uint16) int {
	f.live = append(f.live, f.next)
	return f.e.EmitJump(op, target, b, c)
}

// stmtStart records that a statement, or an except clause, starts here.
func (f *fc) stmtStart() {
	pf := &f.u.art.PyFuncs[f.fi]
	if ip := uint32(f.here()); len(pf.Stmts) == 0 || pf.Stmts[len(pf.Stmts)-1] != ip {
		pf.Stmts = append(pf.Stmts, ip)
	}
}

// jumpIf branches, to the jumps it returns for the caller to patch, when test's truth is sense, and
// falls through otherwise, as CPython's compiler_jump_if: and, or, not and comparisons become
// branches with no bool in between, each operand tested once and in order. A literal test is decided
// here, as CPython's optimizer folds it, so the code it rules out cannot run; its line keeps an
// instruction.
func (f *fc) jumpIf(test parser.Expr, sense bool) []int {
	if truth, ok := f.constTruth(test); ok {
		f.setLine(test.Line())
		if truth == sense {
			return []int{f.emitJump(bytecode.OpJump, 0, 0, 0)}
		}
		f.emit(bytecode.OpNop, 0, 0, 0)
		return nil
	}
	defer f.where(test)()
	switch e := test.(type) {
	case *parser.UnaryOp:
		if e.Op == "not" {
			return f.jumpIf(e.Operand, !sense)
		}
	case *parser.BoolOp:
		decides := e.Op == "or" // the truth of an operand that settles the whole
		var exits, skips []int
		var pre map[string]bool
		for i, v := range e.Values {
			switch {
			case sense == decides:
				exits = append(exits, f.jumpIf(v, decides)...)
			case i == len(e.Values)-1:
				exits = append(exits, f.jumpIf(v, sense)...)
			default:
				skips = append(skips, f.jumpIf(v, decides)...)
			}
			if i == 0 {
				pre = f.snapshot() // the first operand always runs
			}
		}
		f.patchAll(skips)
		f.bound = pre
		return exits
	case *parser.Compare:
		return f.compareJump(e, sense)
	}
	mark := f.next
	at := f.emitJump(jumpOp(sense), 0, f.expr(test), 0)
	f.next = mark
	return []int{at}
}

func jumpOp(sense bool) bytecode.Op {
	if sense {
		return bytecode.OpPyJumpIfTrue
	}
	return bytecode.OpPyJumpIfFalse
}

// compareJump is jumpIf of a comparison: a chain leaves at its first false link, and not in and is
// not branch the other way instead of negating.
func (f *fc) compareJump(e *parser.Compare, sense bool) []int {
	mark := f.next
	defer func() { f.next = mark }()
	left := f.operand(e.Left, e.Comparators...)
	dst := f.tmp()
	var exits, skips []int
	var pre map[string]bool
	for i, op := range e.Ops {
		right := f.compared(e, i)
		negated := f.compareOp(op, dst, left, right, e)
		switch {
		case i < len(e.Ops)-1 && sense:
			skips = append(skips, f.emitJump(jumpOp(negated), 0, dst, 0))
		case i < len(e.Ops)-1:
			exits = append(exits, f.emitJump(jumpOp(negated), 0, dst, 0))
		default:
			exits = append(exits, f.emitJump(jumpOp(sense != negated), 0, dst, 0))
		}
		if i == 0 {
			pre = f.snapshot()
		}
		left = right
	}
	f.patchAll(skips)
	f.bound = pre
	return exits
}

// compareOp emits the comparison op of left and right into dst, reporting whether dst holds the
// negation of the result (not in, is not).
func (f *fc) compareOp(op string, dst, left, right uint16, at parser.Node) bool {
	switch op {
	case "in", "not in":
		f.emit(bytecode.OpPyContains, dst, left, right)
	case "is", "is not":
		f.emit(bytecode.OpPyIs, dst, left, right)
	default:
		vop, ok := cmpOps[op]
		if !ok {
			fail("comparison operator "+op, at)
		}
		f.emit(vop, dst, left, right)
	}
	return op == "not in" || op == "is not"
}

// iterInto evaluates an iterable as CPython's optimizer leaves it: a list display as the tuple of its
// items, a set display of constants as a frozenset constant.
func (f *fc) iterInto(x parser.Expr, dst uint16) {
	switch x := x.(type) {
	case *parser.List:
		if starAt(x.Elts) < 0 {
			f.exprInto(&parser.Tuple{At: x.At, Span: x.Span, Elts: x.Elts}, dst)
			return
		}
	case *parser.Set:
		if starAt(x.Elts) < 0 && f.u.allConst(x.Elts) {
			defer f.where(x)()
			items := make([]*pyConst, len(x.Elts))
			for i, e := range x.Elts {
				items[i] = f.u.constant(e)
			}
			f.loadConst(dst, f.u.poolValue(&pyConst{kind: cFrozenSet, items: items}))
			return
		}
	}
	f.exprInto(x, dst)
}

// compared is the register of comparator i of e: the container of an in test as iterInto leaves it.
func (f *fc) compared(e *parser.Compare, i int) uint16 {
	x := e.Comparators[i]
	if op := e.Ops[i]; i == len(e.Ops)-1 && (op == "in" || op == "not in") {
		switch x.(type) {
		case *parser.List, *parser.Set:
			r := f.tmp()
			f.iterInto(x, r)
			return r
		}
	}
	return f.operand(x, e.Comparators[i+1:]...)
}

func (f *fc) patchAll(at []int) {
	for _, a := range at {
		f.patch(a)
	}
}

// where attributes what follows to e's line and range, until the returned function runs.
func (f *fc) where(e parser.Expr) func() {
	unlocate := f.locate(e)
	if n := e.Line(); n > 0 && int(n) != f.line {
		// An expression on another line than the code around it is attributed to its own line, as
		// CPython locates each instruction at its node: a lambda's or generator expression's body, or
		// a later line of a statement.
		saved := parser.Pos(f.line)
		f.setLine(n)
		return func() {
			f.setLine(saved)
			unlocate()
		}
	}
	return unlocate
}

// constTruth is the truth of test when CPython's optimizer reduces it to a constant, ok false for
// anything else.
func (f *fc) constTruth(test parser.Expr) (truth, ok bool) {
	if c := f.u.constant(test); c != nil {
		return c.truth(), true
	}
	return false, false
}

// loopRange records a for loop's instructions, from top to here.
func (f *fc) loopRange(top int) {
	pf := &f.u.art.PyFuncs[f.fi]
	pf.Loops = append(pf.Loops, bytecode.LoopRange{Lo: uint32(top), Hi: uint32(f.here())})
}

func (f *fc) here() int {
	n := f.e.Len()
	if n > bytecode.MaxTarget {
		panic(&Unsupported{What: "function too large for a jump target"})
	}
	return n
}

func (f *fc) patch(at int) { f.e.PatchTarget(at, f.here()) }

// setLine starts a Lines row: the instructions emitted from here on come from source line n.
// setSpan locates the instructions emitted from here on at source range sp, the node they come
// from, as CPython locates each instruction (PEP 657). A tree compiled from node objects has no
// source to locate them in.
func (f *fc) setSpan(sp parser.Span) {
	if f.u.art.Source == "" || sp == f.span {
		return
	}
	f.span = sp
	pf := &f.u.art.PyFuncs[f.fi]
	e := bytecode.SpanEntry{IP: uint32(f.here()), Start: sp.Start, End: sp.End}
	if sp == (parser.Span{}) {
		e.Start, e.End = -1, -1
	}
	if k := len(pf.Spans); k > 0 && pf.Spans[k-1].IP == e.IP {
		pf.Spans[k-1] = e
		return
	}
	pf.Spans = append(pf.Spans, e)
}

// locate locates what follows at n's range, restored when the returned function runs.
func (f *fc) locate(n any) func() {
	sp, ok := parser.SpanOf(n)
	if !ok || sp == (parser.Span{}) {
		return func() {}
	}
	saved := f.span
	f.setSpan(sp)
	return func() { f.setSpan(saved) }
}

func (f *fc) setLine(n parser.Pos) {
	if int(n) == f.line || n <= 0 {
		return
	}
	f.line = int(n)
	pf := &f.u.art.PyFuncs[f.fi]
	ip := uint32(f.here())
	if k := len(pf.Lines); k > 0 && pf.Lines[k-1].IP == ip {
		pf.Lines[k-1].Pos = uint32(n)
		return
	}
	pf.Lines = append(pf.Lines, bytecode.PosEntry{IP: ip, Pos: uint32(n)})
}

// noLine starts code with no line of its own (row Pos 0), the bookkeeping between statements such
// as a jump over an else body or a body's implicit return: CPython gives each path into it the line
// it came from, so tracing reports none for it.
func (f *fc) noLine() {
	if f.line == 0 {
		return
	}
	pf := &f.u.art.PyFuncs[f.fi]
	ip := uint32(f.here())
	if k := len(pf.Lines); k > 0 && pf.Lines[k-1].IP == ip {
		pf.Lines[k-1].Pos = 0
	} else {
		pf.Lines = append(pf.Lines, bytecode.PosEntry{IP: ip})
	}
	f.line = 0
}

// noLocation starts code with no line at all (row NoLine): unlike noLine's, it takes none from
// the code run before it.
func (f *fc) noLocation() {
	pf := &f.u.art.PyFuncs[f.fi]
	ip := uint32(f.here())
	if k := len(pf.Lines); k > 0 && pf.Lines[k-1].IP == ip {
		pf.Lines[k-1].Pos = bytecode.NoLine
	} else {
		pf.Lines = append(pf.Lines, bytecode.PosEntry{IP: ip, Pos: bytecode.NoLine})
	}
	f.line = -1
}

func (f *fc) implicitReturn() {
	f.noLine()
	f.ret(nil)
}

// maxBuild is the most items a display or f-string builds from registers at once; past it, the
// rest are added in turn, as the register file is 65,535 deep.
const maxBuild = 4096

func (f *fc) tmp() uint16 {
	r := f.next
	if r == math.MaxUint16 {
		panic(&Unsupported{What: "too many registers"})
	}
	f.next++
	if f.next > f.numRegs {
		f.numRegs = f.next
	}
	return r
}

func (f *fc) ret(e parser.Expr) {
	mark := f.next
	var r uint16
	if e == nil {
		r = f.tmp()
		f.loadConst(r, value.Value{Kind: model.KNone, Payload: 0})
	} else {
		r = f.expr(e)
	}
	if len(f.fblocks) > 0 {
		// The value is taken before any finally body runs, which may reassign the local it came from.
		if r < uint16(len(f.locals)) {
			t := f.tmp()
			f.emit(bytecode.OpMov, t, r, 0)
			r = t
		}
		f.unwind(0)
	}
	f.emit(bytecode.OpReturn, r, 0, 0)
	f.next = mark
}

// unwind leaves the try regions above depth, innermost first: it pops each handler and runs each
// finally body inline, compiled as code outside its own region.
func (f *fc) unwind(depth int) {
	saved, left := f.fblocks, f.excLeft
	for i := len(saved) - 1; i >= depth; i-- {
		if saved[i].with {
			f.setLine(saved[i].line)
		}
		f.emit(bytecode.OpPopHandler, 0, 0, 0)
		switch {
		case saved[i].with && saved[i].async:
			f.aexit(saved[i].exit)
		case saved[i].with:
			f.emit(bytecode.OpPyWithExit, saved[i].exit, 0, 0)
		case saved[i].unbind != "":
			f.unbind(saved[i].unbind, saved[i].line)
		}
		if saved[i].finally != nil {
			f.fblocks, f.excLeft = saved[:i], len(f.excRegs)-saved[i].handled
			f.block(saved[i].finally)
		}
	}
	f.fblocks, f.excLeft = saved, left
}

// push enters a try region.
func (f *fc) push(b fblock) {
	b.handled = len(f.excRegs) - f.excLeft
	f.fblocks = append(f.fblocks, b)
}

// local is the register of a function-local name, after an unbound check when the walk cannot prove
// the name bound here.
func (f *fc) local(n *parser.Name) (uint16, bool) {
	if r, ok := f.scoped(n.Id); ok {
		if _, unbound := f.unboundScoped[r]; unbound {
			f.emit(bytecode.OpPyCheckBound, r, f.u.str(n.Id), 0)
		}
		return r, true
	}
	if f.locals == nil || f.cells[n.Id] || f.ns {
		return 0, false
	}
	l, ok := f.locals[n.Id]
	if !ok || f.class && !f.bound[n.Id] {
		return 0, false
	}
	if !f.bound[n.Id] {
		f.emit(bytecode.OpPyCheckBound, l, f.u.str(n.Id), 0)
		f.bound[n.Id] = true
	}
	return l, true
}

// scoped is the register of a comprehension target in scope.
func (f *fc) scoped(name string) (uint16, bool) {
	for i := len(f.scopes) - 1; i >= 0; i-- {
		if r, ok := f.scopes[i][name]; ok {
			return r, true
		}
	}
	return 0, false
}

// target is the local register a name assignment writes, if the name is local.
func (f *fc) target(e parser.Expr) (uint16, bool) {
	n, ok := e.(*parser.Name)
	if !ok {
		return 0, false
	}
	if r, ok := f.scoped(n.Id); ok {
		return r, true
	}
	if f.locals == nil || f.cells[n.Id] || f.ns {
		return 0, false
	}
	l, ok := f.locals[n.Id]
	return l, ok
}

// writesOnce reports whether exprInto(e, dst) reads every operand before its single write of dst,
// so dst may be one of e's own operands.
func writesOnce(e parser.Expr) bool {
	switch e := e.(type) {
	case *parser.Int, *parser.Float, *parser.Imag, *parser.Complex, *parser.Str, *parser.Bytes, *parser.Const, *parser.Name, *parser.Call,
		*parser.List, *parser.Tuple, *parser.Dict, *parser.Set, *parser.Subscript, *parser.Attribute:
		return true
	case *parser.BinOp:
		_, ok := binOps[e.Op]
		return ok
	case *parser.UnaryOp:
		return true
	}
	return false
}

// parallelAssign compiles a, b = x, y without building the tuple, as CPython's swap elimination does:
// the values are evaluated in order, then stored to the targets in order. It reports false when the
// assignment is not a tuple display of as many values as targets.
func (f *fc) parallelAssign(s *parser.Assign) bool {
	if len(s.Targets) != 1 {
		return false
	}
	var targets []parser.Expr
	switch t := s.Targets[0].(type) {
	case *parser.Tuple:
		targets = t.Elts
	case *parser.List:
		targets = t.Elts
	}
	v, ok := s.Value.(*parser.Tuple)
	if !ok || len(targets) == 0 || len(v.Elts) != len(targets) || len(targets) > maxBuild ||
		starAt(targets) >= 0 || starAt(v.Elts) >= 0 || f.u.constant(v) != nil {
		return false
	}
	mark := f.next
	base := f.next
	for _, e := range v.Elts {
		f.exprInto(e, f.tmp())
	}
	saved := parser.Pos(f.line)
	for i, t := range targets {
		f.setLine(t.Line())
		f.store(t, base+uint16(i))
	}
	f.setLine(saved)
	f.next = mark
	return true
}

// store writes register r to the name target.
func (f *fc) store(target parser.Expr, r uint16) {
	switch t := target.(type) {
	case *parser.Name:
		forbidDebug(t.Id, t, false)
	case *parser.Attribute:
		forbidDebug(t.Attr, t, false)
	}
	var elts []parser.Expr
	switch t := target.(type) {
	case *parser.Attribute:
		mark := f.next
		f.emit(bytecode.OpPySetAttr, f.expr(t.Value), f.u.str(t.Attr), r)
		f.next = mark
		return
	case *parser.Subscript:
		mark := f.next
		obj := f.expr(t.Value)
		if sl, ok := t.Index.(*parser.Slice); ok {
			f.emit(bytecode.OpPySetSlice, obj, f.sliceBounds(sl), r)
		} else {
			f.emit(bytecode.OpPySetItem, obj, f.expr(t.Index), r)
		}
		f.next = mark
		return
	case *parser.Tuple:
		elts = t.Elts
	case *parser.List:
		elts = t.Elts
	}
	if elts != nil || isEmptySeq(target) {
		mark := f.next
		base := f.next
		for range elts {
			f.tmp()
		}
		if star := starAt(elts); star >= 0 {
			if star > 255 {
				syntaxErr("too many expressions in star-unpacking assignment", target)
			}
			f.emit(bytecode.OpMov, base, r, 0)
			f.emit(bytecode.OpPyUnpackEx, base, uint16(len(elts)-star-1), uint16(star))
		} else {
			f.emit(bytecode.OpPyUnpack, base, r, uint16(len(elts)))
		}
		// Each target is stored at its own line.
		saved := parser.Pos(f.line)
		for i, e := range elts {
			if st, ok := e.(*parser.Starred); ok {
				e = st.Value
			}
			f.setLine(e.Line())
			f.store(e, base+uint16(i))
		}
		f.setLine(saved)
		f.next = mark
		return
	}
	n, ok := target.(*parser.Name)
	if !ok {
		fail(fmt.Sprintf("assignment to %T", target), target)
	}
	if _, scoped := f.scoped(n.Id); !scoped {
		if f.cells[n.Id] {
			f.emit(bytecode.OpSetBox, f.locals[n.Id], r, 0)
			return
		}
		// A class body binds a name it assigns in its namespace, even one it passes on to its
		// methods from the enclosing function; one it declares global, in the globals.
		if _, classLocal := f.locals[n.Id]; !(f.ns && classLocal) && !(f.class && f.globals[n.Id]) {
			if i, ok := f.frees[n.Id]; ok {
				f.emit(bytecode.OpSetUpval, i, r, 0)
				return
			}
		}
	}
	if l, ok := f.target(n); ok {
		if l != r {
			f.emit(bytecode.OpMov, l, r, 0)
		}
		if _, ok := f.scoped(n.Id); !ok {
			f.bound[n.Id] = true
		} else {
			delete(f.unboundScoped, l)
		}
		return
	}
	f.emit(bytecode.OpPySetGlobal, f.u.str(n.Id), r, f.declaredGlobal(n.Id))
}

// declaredGlobal is 1 for a name a global statement declares in a module body, whose global ops then
// skip a locals mapping exec gave the body (docs/56 §7.57), else 0.
func (f *fc) declaredGlobal(name string) uint16 {
	if (f.locals == nil || f.ns) && f.globals[name] {
		return 1
	}
	return 0
}

// starAt is the index of the starred element, or -1.
func starAt(elts []parser.Expr) int {
	for i, x := range elts {
		if _, ok := x.(*parser.Starred); ok {
			return i
		}
	}
	return -1
}

func isEmptySeq(e parser.Expr) bool {
	switch e := e.(type) {
	case *parser.Tuple:
		return len(e.Elts) == 0
	case *parser.List:
		return len(e.Elts) == 0
	}
	return false
}

func (f *fc) stmt(s parser.Stmt) {
	mark := f.next
	defer func() { f.next = mark }()
	switch {
	case s.Line() == parser.NoLocation:
		f.noLocation()
	case s.Line() <= 0:
		// Code lowering adds, with no line of its own.
		f.noLine()
	}
	f.setLine(s.Line())
	f.stmtStart()
	defer f.locate(s)()
	switch s := s.(type) {
	case *parser.ExprStmt:
		v := f.expr(s.Value)
		if f.u.interactive && f.locals == nil && !f.class && !s.Discard {
			// PRINT_EXPR: sys.displayhook(value), whatever names the code binds.
			base, self := f.tmp(), f.tmp()
			f.emit(bytecode.OpPyImport, self, f.u.str("sys"), 0)
			f.emit(bytecode.OpPyLoadMethod, base, self, f.u.str("displayhook"))
			f.emit(bytecode.OpMov, f.tmp(), v, 0)
			f.emit(bytecode.OpPyCallMethod, f.tmp(), base, 2)
		}
	case *parser.Assign:
		if s.Docstring && f.u.optimize >= 2 {
			s = &parser.Assign{At: s.At, Targets: s.Targets, Value: &parser.Const{At: s.At, V: "None"}}
		}
		if l, ok := f.target(s.Targets[0]); ok && len(s.Targets) == 1 && writesOnce(s.Value) {
			f.exprInto(s.Value, l)
			f.bound[s.Targets[0].(*parser.Name).Id] = true
			return
		}
		if f.parallelAssign(s) {
			return
		}
		r := f.expr(s.Value)
		for _, t := range s.Targets {
			f.store(t, r)
		}
	case *parser.AugAssign:
		if _, ok := binOps[s.Op]; !ok {
			fail("augmented assignment "+s.Op+"=", s)
		}
		op := augOp(s.Op)
		if l, ok := f.target(s.Target); ok {
			f.emit(op, l, f.expr(s.Target), f.expr(s.Value))
			return
		}
		if at, ok := s.Target.(*parser.Attribute); ok {
			obj, t := f.expr(at.Value), f.tmp()
			f.emit(bytecode.OpPyGetAttr, t, obj, f.u.str(at.Attr))
			f.emit(op, t, t, f.expr(s.Value))
			f.emit(bytecode.OpPySetAttr, obj, f.u.str(at.Attr), t)
			return
		}
		if sub, ok := s.Target.(*parser.Subscript); ok {
			obj, t := f.expr(sub.Value), f.tmp()
			if sl, ok := sub.Index.(*parser.Slice); ok {
				base := f.sliceBounds(sl)
				f.emit(bytecode.OpPyGetSlice, t, obj, base)
				f.emit(op, t, t, f.expr(s.Value))
				f.emit(bytecode.OpPySetSlice, obj, base, t)
				return
			}
			key := f.expr(sub.Index)
			f.emit(bytecode.OpPyGetItem, t, obj, key)
			f.emit(op, t, t, f.expr(s.Value))
			f.emit(bytecode.OpPySetItem, obj, key, t)
			return
		}
		r := f.tmp()
		f.emit(op, r, f.expr(s.Target), f.expr(s.Value))
		f.store(s.Target, r)
	case *parser.Return:
		if f.locals == nil || f.class {
			syntaxErr("'return' outside function", s)
		}
		if s.Value != nil && f.asyncGen {
			syntaxErr("'return' with value in async generator", s)
		}
		f.ret(s.Value)
	case *parser.AnnDecl:
		forbidDebug(s.Id, s, false)
	case *parser.SetupAnnotations:
		f.emit(bytecode.OpPySetupAnnotations, f.u.str("__annotations__"), 0, 0)
	case *parser.Pass:
		// A line of its own, for tracing.
		f.emit(bytecode.OpNop, 0, 0, 0)
	case *parser.Global, *parser.Nonlocal:
	case *parser.If:
		jf := f.jumpIf(s.Test, false)
		pre := f.snapshot()
		f.block(s.Body)
		afterBody, bodyEnds := f.bound, ends(s.Body)
		if len(s.Else) == 0 {
			f.patchAll(jf)
			f.join(pre, afterBody, bodyEnds, false)
			return
		}
		f.noLine()
		j := f.emitJump(bytecode.OpJump, 0, 0, 0)
		f.patchAll(jf)
		f.bound = pre
		f.block(s.Else)
		f.join(afterBody, f.bound, bodyEnds, ends(s.Else))
		f.patch(j)
	case *parser.While:
		top := f.here()
		jf := f.jumpIf(s.Test, false)
		pre := f.snapshot()
		l := &loop{depth: len(f.fblocks)}
		f.loops = append(f.loops, l)
		f.block(s.Body)
		f.loops = f.loops[:len(f.loops)-1]
		for _, at := range l.continues {
			f.e.PatchTarget(at, top)
		}
		f.noLine()
		f.emitJump(bytecode.OpJump, top, 0, 0)
		f.patchAll(jf)
		f.bound = pre
		f.block(s.Else)
		f.bound = pre
		for _, at := range l.breaks {
			f.patch(at)
		}
	case *parser.For:
		if s.Async {
			f.asyncFor(s)
		} else if f.isRangeLoop(s) {
			f.forRange(s)
		} else {
			f.forIter(s)
		}
	case *parser.Break:
		if len(f.loops) == 0 {
			syntaxErr("'break' outside loop", s)
		}
		l := f.loops[len(f.loops)-1]
		if len(f.fblocks) > l.depth {
			// The line's own instruction, ahead of the exits that run at other lines.
			f.emit(bytecode.OpNop, 0, 0, 0)
		}
		f.unwind(l.depth)
		l.breaks = append(l.breaks, f.emitJump(bytecode.OpJump, 0, 0, 0))
	case *parser.Continue:
		if len(f.loops) == 0 {
			syntaxErr("'continue' not properly in loop", s)
		}
		l := f.loops[len(f.loops)-1]
		if len(f.fblocks) > l.depth {
			// The line's own instruction, ahead of the exits that run at other lines.
			f.emit(bytecode.OpNop, 0, 0, 0)
		}
		f.unwind(l.depth)
		l.continues = append(l.continues, f.emitJump(bytecode.OpJump, 0, 0, 0))
	case *parser.Try:
		f.try(s)
	case *parser.With:
		if s.Async {
			f.asyncWith(s.At, s.Items, s.Body)
		} else {
			f.with(s.At, s.Items, s.Body)
		}
	case *parser.Match:
		f.match(s)
	case *parser.Import:
		for _, a := range s.Names {
			r := f.tmp()
			f.emit(bytecode.OpPyImport, r, f.u.str(a.Name), 0)
			if top, _, dotted := strings.Cut(a.Name, "."); dotted && a.AsName == "" {
				// import a.b binds a, whose attribute b the import of a.b set.
				f.emit(bytecode.OpPyImport, r, f.u.str(top), 0)
			}
			forbidDebug(importBinding(a), s, false)
			f.store(&parser.Name{At: s.At, Id: importBinding(a)}, r)
		}
	case *parser.ImportFrom:
		if s.Module == "__future__" {
			return // a compile-time directive, which the parser has applied
		}
		mod := f.tmp()
		// A relative import left relative is its module name after one dot per level.
		f.emit(bytecode.OpPyImport, mod, f.u.str(strings.Repeat(".", s.Level)+s.Module), 0)
		if s.Names[0].Name == "*" {
			f.emit(bytecode.OpPyImportStar, mod, 0, 0)
			return
		}
		for _, a := range s.Names {
			r := f.tmp()
			f.emit(bytecode.OpPyImportFrom, r, mod, f.u.str(a.Name))
			forbidDebug(importBinding(a), s, false)
			f.store(&parser.Name{At: s.At, Id: importBinding(a)}, r)
		}
	case *parser.Delete:
		for _, t := range s.Targets {
			f.del(t)
		}
	case *parser.Raise:
		switch {
		case s.Exc != nil:
			e, cause, flag := f.expr(s.Exc), uint16(0), uint16(0)
			if s.Cause != nil {
				cause, flag = f.expr(s.Cause), 1
			}
			f.emit(bytecode.OpPyRaise, e, cause, flag)
		case len(f.excRegs) > 0:
			f.emit(bytecode.OpThrow, f.excRegs[len(f.excRegs)-1], 0, 0)
		default:
			r := f.tmp()
			f.loadConst(r, value.Value{Kind: model.KNone, Payload: 0})
			f.emit(bytecode.OpThrow, r, 0, 0)
		}
	case *parser.Assert:
		if f.u.optimize > 0 {
			break
		}
		ok := f.jumpIf(s.Test, true)
		if s.Msg != nil {
			f.emit(bytecode.OpPyAssertFail, f.expr(s.Msg), 1, 0)
		} else {
			f.emit(bytecode.OpPyAssertFail, 0, 0, 0)
		}
		f.patchAll(ok)
	case *parser.FunctionDef:
		f.defStmt(s)
	case *parser.ClassDef:
		f.classStmt(s)
	case *parser.TypeAlias:
		mark := f.next
		f.store(s.Name, f.expr(lowerAlias(s, f.class)))
		f.next = mark
	default:
		fail(fmt.Sprintf("statement %T", s), s)
	}
}

func (f *fc) snapshot() map[string]bool {
	m := make(map[string]bool, len(f.bound))
	for k, v := range f.bound {
		m[k] = v
	}
	return m
}

// join sets the bound set where two paths meet: a path that ends in a jump or return does not reach
// the join, so only the other one counts.
func (f *fc) join(a, b map[string]bool, aEnds, bEnds bool) {
	switch {
	case aEnds && bEnds:
		f.bound = a
	case aEnds:
		f.bound = b
	case bEnds:
		f.bound = a
	default:
		m := map[string]bool{}
		for k := range a {
			if b[k] {
				m[k] = true
			}
		}
		f.bound = m
	}
}

// ends reports whether a block never falls through its last statement.
func ends(body []parser.Stmt) bool {
	if len(body) == 0 {
		return false
	}
	switch body[len(body)-1].(type) {
	case *parser.Return, *parser.Break, *parser.Continue, *parser.Raise:
		return true
	}
	return false
}

// try compiles try/except/else/finally (docs/56 §7.3). The except clauses test the exception in
// order and re-raise it when none matches; a finally body is compiled on the normal path, on the
// exception path (then re-raise), and at every jump that leaves the try (unwind).
func (f *fc) try(s *parser.Try) {
	if s.Handles != nil {
		r := f.tmp()
		f.exprInto(s.Handles, r)
		at := f.here()
		f.excRegs = append(f.excRegs, r)
		f.block(s.Body)
		f.excRegs = f.excRegs[:len(f.excRegs)-1]
		f.handledRange(at, r)
		return
	}
	pre := f.snapshot()
	var finReg uint16
	pushFin := -1
	if s.Finally != nil {
		finReg = f.tmp()
		pushFin = f.emit(bytecode.OpPushHandler, 0, finReg, 0)
		f.push(fblock{finally: s.Finally})
	}
	if len(s.Handlers) == 0 {
		f.block(s.Body)
	} else {
		exc := f.tmp()
		push := f.emit(bytecode.OpPushHandler, 0, exc, 0)
		f.push(fblock{})
		f.block(s.Body)
		f.fblocks = f.fblocks[:len(f.fblocks)-1]
		f.noLine()
		f.emit(bytecode.OpPopHandler, 0, 0, 0)
		f.block(s.Else)
		f.noLine()
		done := []int{f.emitJump(bytecode.OpJump, 0, 0, 0)}
		f.e.PatchTarget(push, f.here())
		handlersAt := f.here()
		f.excRegs = append(f.excRegs, exc)
		for _, h := range s.Handlers {
			f.bound = copyBound(pre)
			if h.At <= 0 {
				f.noLine()
			}
			f.setLine(h.At)
			f.stmtStart()
			if h.Type == nil && h.Name == "" {
				f.emit(bytecode.OpNop, 0, 0, 0)
			}
			next := -1
			if h.Type != nil {
				mark := f.next
				m := f.tmp()
				f.emit(bytecode.OpPyExcMatch, m, exc, f.expr(h.Type))
				next = f.emitJump(bytecode.OpPyJumpIfFalse, 0, m, 0)
				f.next = mark
			}
			if h.Name != "" {
				if h.Name == "__debug__" {
					syntaxErrAt("cannot assign to __debug__", h.At, h.Span)
				}
				f.store(&parser.Name{At: h.At, Id: h.Name}, exc)
				f.namedHandler(h)
			} else {
				f.block(h.Body)
				f.noLine()
			}
			done = append(done, f.emitJump(bytecode.OpJump, 0, 0, 0))
			if next >= 0 {
				f.patch(next)
			}
		}
		// The re-raise when no clause matched is at the last one's line, as CPython's.
		if last := s.Handlers[len(s.Handlers)-1]; last.Type != nil {
			f.setLine(last.At)
		}
		f.emit(bytecode.OpThrow, exc, 0, 0)
		pf := &f.u.art.PyFuncs[f.fi]
		pf.Handlers = append(pf.Handlers, bytecode.HandlerRange{Lo: uint32(handlersAt), Hi: uint32(f.here()), Reg: exc})
		f.excRegs = f.excRegs[:len(f.excRegs)-1]
		for _, at := range done {
			f.patch(at)
		}
	}
	f.bound = copyBound(pre)
	if s.Finally == nil {
		return
	}
	f.fblocks = f.fblocks[:len(f.fblocks)-1]
	f.noLine()
	f.emit(bytecode.OpPopHandler, 0, 0, 0)
	f.block(s.Finally)
	after := f.bound
	f.noLine()
	j := f.emitJump(bytecode.OpJump, 0, 0, 0)
	f.e.PatchTarget(pushFin, f.here())
	f.bound = copyBound(pre)
	// The exception unwinding through is the one the finally block handles.
	at := f.here()
	f.excRegs = append(f.excRegs, finReg)
	f.block(s.Finally)
	f.excRegs = f.excRegs[:len(f.excRegs)-1]
	f.emit(bytecode.OpThrow, finReg, 0, 0)
	f.handledRange(at, finReg)
	f.patch(j)
	f.bound = after
}

// namedHandler compiles the body of `except E as name` as CPython does, `try: body finally:
// name = None; del name`: the name is unbound however the clause is left, a return, break or
// continue (unwind) and an exception, rethrown from the instruction that raised it (RERAISE 1).
func (f *fc) namedHandler(h *parser.ExceptHandler) {
	clean := f.tmp()
	push := f.emit(bytecode.OpPushHandler, 0, clean, 0)
	f.push(fblock{unbind: h.Name, line: h.At})
	f.block(h.Body)
	f.fblocks = f.fblocks[:len(f.fblocks)-1]
	f.noLine()
	f.emit(bytecode.OpPopHandler, 0, 0, 0)
	f.unbind(h.Name, h.At)
	after := f.bound
	j := f.emitJump(bytecode.OpJump, 0, 0, 0)
	f.e.PatchTarget(push, f.here())
	at := f.here()
	f.unbind(h.Name, h.At)
	f.emit(bytecode.OpThrow, clean, 1, 0)
	f.handledRange(at, clean)
	f.patch(j)
	f.bound = after
}

// with compiles a with statement, one item at a time: __enter__'s value to the target, the body under
// a handler that offers an exception to __exit__ (re-raised unless it returns true), and __exit__
// with no exception on the normal path and on every jump out (unwind).
func (f *fc) with(line parser.Pos, items []parser.WithItem, body []parser.Stmt) {
	if len(items) == 0 {
		f.block(body)
		return
	}
	pre := f.snapshot()
	mgr, val, exit, exc := f.tmp(), f.tmp(), f.tmp(), f.tmp()
	f.exprInto(items[0].Context, mgr)
	f.emit(bytecode.OpPyWithEnter, val, mgr, exit)
	push := f.emit(bytecode.OpPushHandler, 0, exc, 0)
	f.push(fblock{with: true, exit: exit, line: line})
	if items[0].Vars != nil {
		f.setLine(items[0].Vars.Line())
		f.store(items[0].Vars, val)
	}
	f.with(line, items[1:], body)
	f.fblocks = f.fblocks[:len(f.fblocks)-1]
	f.setLine(line)
	f.emit(bytecode.OpPopHandler, 0, 0, 0)
	f.emit(bytecode.OpPyWithExit, exit, 0, 0)
	after := f.bound
	done := f.emitJump(bytecode.OpJump, 0, 0, 0)
	f.e.PatchTarget(push, f.here())
	// __exit__ runs as the exception's handler: one it raises has the exception as its context.
	at := f.here()
	f.emit(bytecode.OpPyWithExc, exit, exc, 0)
	f.handledRange(at, exc)
	f.patch(done)
	// A suppressed exception reaches the end too, from any point of the body.
	f.join(pre, after, false, false)
}

// handledRange records the code from at to here as handling the exception in register exc, which
// an exception raised there takes as its context (handledException).
func (f *fc) handledRange(at int, exc uint16) {
	pf := &f.u.art.PyFuncs[f.fi]
	pf.Handlers = append(pf.Handlers, bytecode.HandlerRange{Lo: uint32(at), Hi: uint32(f.here()), Reg: exc})
}

// awaitInto awaits the iterator in aw (from OpPyAwaitable and its kin) into dst: yield from it.
func (f *fc) awaitInto(dst, aw uint16) {
	f.loadConst(dst, value.Value{Kind: model.KNone, Payload: 0})
	f.emit(bytecode.OpPyYieldFrom, dst, aw, 0)
}

// aexit awaits an async with's __aexit__(None, None, None).
func (f *fc) aexit(exit uint16) {
	mark := f.next
	aw, res := f.tmp(), f.tmp()
	f.emit(bytecode.OpPyAWithExit, aw, exit, 0)
	f.awaitInto(res, aw)
	f.next = mark
}

// asyncWith compiles async with as with is, each __aenter__ and __aexit__ result awaited.
func (f *fc) asyncWith(line parser.Pos, items []parser.WithItem, body []parser.Stmt) {
	if len(items) == 0 {
		f.block(body)
		return
	}
	pre := f.snapshot()
	mgr, val, exit, exc := f.tmp(), f.tmp(), f.tmp(), f.tmp()
	f.tmp() // R[exc+1]: where OpPyAWithExc leaves the handler's entry for OpPyReraise
	res := f.tmp()
	f.exprInto(items[0].Context, mgr)
	f.emit(bytecode.OpPyAWithEnter, val, mgr, exit)
	f.awaitInto(res, val)
	push := f.emit(bytecode.OpPushHandler, 0, exc, 0)
	f.push(fblock{with: true, async: true, exit: exit, line: line})
	if items[0].Vars != nil {
		f.setLine(items[0].Vars.Line())
		f.store(items[0].Vars, res)
	}
	f.asyncWith(line, items[1:], body)
	f.fblocks = f.fblocks[:len(f.fblocks)-1]
	f.setLine(line)
	f.emit(bytecode.OpPopHandler, 0, 0, 0)
	f.aexit(exit)
	after := f.bound
	done := f.emitJump(bytecode.OpJump, 0, 0, 0)
	f.e.PatchTarget(push, f.here())
	at := f.here()
	f.emit(bytecode.OpPyAWithExc, val, exit, exc)
	f.awaitInto(res, val)
	f.emit(bytecode.OpPyReraise, res, exc, 0)
	f.handledRange(at, exc)
	f.patch(done)
	f.join(pre, after, false, false)
}

// asyncFor compiles async for: __anext__()'s awaitable awaited under a handler that ends the loop
// (running the else body) on StopAsyncIteration and re-raises anything else.
func (f *fc) asyncFor(s *parser.For) {
	it, exc, aw, item := f.tmp(), f.tmp(), f.tmp(), f.tmp()
	f.exprInto(s.Iter, it)
	f.emit(bytecode.OpPyGetAIter, it, it, 0)
	top := f.here()
	push := f.emit(bytecode.OpPushHandler, 0, exc, 0)
	f.emit(bytecode.OpPyGetANext, aw, it, 0)
	f.awaitInto(item, aw)
	f.emit(bytecode.OpPopHandler, 0, 0, 0)
	pre := f.snapshot()
	f.store(s.Target, item)
	l := &loop{depth: len(f.fblocks)}
	f.loops = append(f.loops, l)
	f.block(s.Body)
	f.loops = f.loops[:len(f.loops)-1]
	for _, at := range l.continues {
		f.e.PatchTarget(at, top)
	}
	f.noLine()
	f.emitJump(bytecode.OpJump, top, 0, 0)
	f.loopRange(top)
	f.e.PatchTarget(push, f.here())
	mark := f.next
	m := f.tmp()
	f.emit(bytecode.OpPyExcMatch, m, exc, f.expr(&parser.Name{At: s.At, Id: "StopAsyncIteration"}))
	other := f.emitJump(bytecode.OpPyJumpIfFalse, 0, m, 0)
	f.next = mark
	f.dropIter(it)
	f.bound = pre
	f.block(s.Else)
	f.bound = pre
	end := f.emitJump(bytecode.OpJump, 0, 0, 0)
	f.patch(other)
	f.emit(bytecode.OpThrow, exc, 0, 0)
	f.patch(end)
	for _, at := range l.breaks {
		f.patch(at)
	}
}

// del compiles one del target.
func (f *fc) del(t parser.Expr) {
	mark := f.next
	defer func() { f.next = mark }()
	switch t := t.(type) {
	case *parser.Name:
		forbidDebug(t.Id, t, true) // an attribute's is checked on store alone
	}
	switch t := t.(type) {
	case *parser.Name:
		if l, ok := f.target(t); ok && !f.cells[t.Id] && !f.ns {
			if _, scoped := f.scoped(t.Id); !scoped && !f.bound[t.Id] {
				f.emit(bytecode.OpPyCheckBound, l, f.u.str(t.Id), 0)
			}
			f.unbind(t.Id, t.At)
			return
		}
		if _, classLocal := f.locals[t.Id]; f.cells[t.Id] || f.isFree(t.Id) && !(f.ns && classLocal) && !(f.class && f.globals[t.Id]) {
			check := f.tmp()
			f.exprInto(t, check)
			f.unbind(t.Id, t.At)
			return
		}
		f.emit(bytecode.OpPyDelGlobal, f.u.str(t.Id), 0, f.declaredGlobal(t.Id))
	case *parser.Subscript:
		obj := f.expr(t.Value)
		if sl, ok := t.Index.(*parser.Slice); ok {
			f.emit(bytecode.OpPyDelSlice, obj, f.sliceBounds(sl), 0)
			return
		}
		f.emit(bytecode.OpPyDelItem, obj, f.expr(t.Index), 0)
	case *parser.Attribute:
		f.emit(bytecode.OpPyDelAttr, f.expr(t.Value), f.u.str(t.Attr), 0)
	case *parser.Tuple:
		for _, x := range t.Elts {
			f.del(x)
		}
	case *parser.List:
		for _, x := range t.Elts {
			f.del(x)
		}
	}
}

func (f *fc) isFree(n string) bool {
	_, ok := f.frees[n]
	return ok
}

// match compiles a match statement: each case's pattern tests jump to the next case on failure.
func (f *fc) match(s *parser.Match) {
	subj := f.tmp()
	f.exprInto(s.Subject, subj)
	pre := f.snapshot()
	var ends []int
	for i, c := range s.Cases {
		mark := f.next
		f.bound = copyBound(pre)
		var fails []int
		checkCase(c.Pattern, c.Guard != nil || i == len(s.Cases)-1)
		// The case runs at its line, an irrefutable one with no code too.
		f.setLine(c.Pattern.Line())
		at := f.here()
		f.pattern(c.Pattern, subj, &fails)
		if c.Guard != nil {
			fails = append(fails, f.jumpIf(c.Guard, false)...)
		}
		if f.here() == at {
			f.emit(bytecode.OpNop, 0, 0, 0)
		}
		f.block(c.Body)
		f.noLine()
		ends = append(ends, f.emitJump(bytecode.OpJump, 0, 0, 0))
		for _, at := range fails {
			f.patch(at)
		}
		f.next = mark
	}
	for _, at := range ends {
		f.patch(at)
	}
	f.bound = copyBound(pre)
}

// failIfNone adds a jump to fails taken when r is None (a destructuring op's no-match).
func (f *fc) failIfNone(r uint16, fails *[]int) {
	n, t := f.tmp(), f.tmp()
	f.loadConst(n, value.Value{Kind: model.KNone, Payload: 0})
	f.emit(bytecode.OpPyIs, t, r, n)
	*fails = append(*fails, f.emitJump(bytecode.OpPyJumpIfTrue, 0, t, 0))
}

// item loads r[i] into a fresh register.
func (f *fc) item(r uint16, i int) uint16 {
	k, x := f.tmp(), f.tmp()
	f.loadConst(k, value.Value{Kind: model.KInt, Payload: uint64(i)})
	f.emit(bytecode.OpPyGetItem, x, r, k)
	return x
}

func patternBinds(p parser.Pattern, out map[string]bool) {
	switch p := p.(type) {
	case *parser.MatchSequence:
		for _, x := range p.Patterns {
			patternBinds(x, out)
		}
	case *parser.MatchMapping:
		for _, x := range p.Patterns {
			patternBinds(x, out)
		}
		if p.Rest != "" {
			out[p.Rest] = true
		}
	case *parser.MatchClass:
		for _, x := range append(append([]parser.Pattern(nil), p.Patterns...), p.KwdPatterns...) {
			patternBinds(x, out)
		}
	case *parser.MatchStar:
		if p.Name != "" {
			out[p.Name] = true
		}
	case *parser.MatchAs:
		if p.Pattern != nil {
			patternBinds(p.Pattern, out)
		}
		if p.Name != "" {
			out[p.Name] = true
		}
	case *parser.MatchOr:
		patternBinds(p.Patterns[0], out)
	}
}

// pattern compiles a test of subj against p, binding captures, each failure a jump added to fails.
func (f *fc) pattern(p parser.Pattern, subj uint16, fails *[]int) {
	mark := f.next
	defer func() { f.next = mark }()
	// pattern_helper_store_name and validate_kwd_attrs.
	switch p := p.(type) {
	case *parser.MatchAs:
		forbidDebug(p.Name, p, false)
	case *parser.MatchStar:
		forbidDebug(p.Name, p, false)
	case *parser.MatchMapping:
		forbidDebug(p.Rest, p, false)
	case *parser.MatchClass:
		for i, a := range p.KwdAttrs {
			forbidDebug(a, p.KwdPatterns[i], false)
		}
	}
	switch p := p.(type) {
	case *parser.MatchAs:
		if p.Pattern != nil {
			f.pattern(p.Pattern, subj, fails)
		}
		if p.Name != "" {
			f.store(&parser.Name{At: p.At, Id: p.Name}, subj)
		}
	case *parser.MatchValue:
		v, eq := f.tmp(), f.tmp()
		f.exprInto(p.Value, v)
		f.emit(bytecode.OpPyEq, eq, subj, v)
		*fails = append(*fails, f.emitJump(bytecode.OpPyJumpIfFalse, 0, eq, 0))
	case *parser.MatchSingleton:
		v, is := f.tmp(), f.tmp()
		f.exprInto(&parser.Const{At: p.At, V: p.Value}, v)
		f.emit(bytecode.OpPyIs, is, subj, v)
		*fails = append(*fails, f.emitJump(bytecode.OpPyJumpIfFalse, 0, is, 0))
	case *parser.MatchOr:
		want := map[string]bool{}
		patternBinds(p.Patterns[0], want)
		var oks []int
		for _, alt := range p.Patterns {
			got := map[string]bool{}
			patternBinds(alt, got)
			if len(got) != len(want) {
				syntaxErr("alternative patterns bind different names", p)
			}
			for n := range got {
				if !want[n] {
					syntaxErr("alternative patterns bind different names", p)
				}
			}
			var altFails []int
			f.pattern(alt, subj, &altFails)
			oks = append(oks, f.emitJump(bytecode.OpJump, 0, 0, 0))
			for _, at := range altFails {
				f.patch(at)
			}
		}
		*fails = append(*fails, f.emitJump(bytecode.OpJump, 0, 0, 0))
		for _, at := range oks {
			f.patch(at)
		}
	case *parser.MatchSequence:
		star := -1
		for i, x := range p.Patterns {
			if _, ok := x.(*parser.MatchStar); ok {
				if star >= 0 {
					syntaxErr("multiple starred names in sequence pattern", p)
				}
				star = i
			}
		}
		// compiler_pattern_sequence: only wildcards read no item, a wildcard star subscripts the items
		// read, anything else unpacks (bytecode.OpPyMatchSeq; runtime seqUnpack and kin).
		wildcard := func(x parser.Pattern) bool {
			switch x := x.(type) {
			case *parser.MatchAs:
				return x.Pattern == nil && x.Name == ""
			case *parser.MatchStar:
				return x.Name == ""
			}
			return false
		}
		onlyWild := true
		for _, x := range p.Patterns {
			onlyWild = onlyWild && wildcard(x)
		}
		before, after, flag := len(p.Patterns), 0, 0
		if star >= 0 {
			before, after, flag = star, len(p.Patterns)-star-1, 1
			if wildcard(p.Patterns[star]) {
				flag = 2
			}
		}
		if onlyWild {
			before, after, flag = len(p.Patterns), 0, 3
			if star >= 0 {
				before, after = len(p.Patterns)-1, 1
			}
		}
		if before > 127 || after > 127 {
			fail("sequence pattern too long", p)
		}
		r := f.tmp()
		f.emit(bytecode.OpPyMatchSeq, r, subj, uint16(before|after<<7|flag<<14))
		f.failIfNone(r, fails)
		if onlyWild {
			break
		}
		for i, x := range p.Patterns {
			if st, ok := x.(*parser.MatchStar); ok {
				if st.Name != "" {
					forbidDebug(st.Name, st, false)
					f.store(&parser.Name{At: st.At, Id: st.Name}, f.item(r, i))
				}
				continue
			}
			f.pattern(x, f.item(r, i), fails)
		}
	case *parser.MatchMapping:
		base := f.next
		keys, flag := f.tmp(), f.tmp()
		elts := f.next
		for _, k := range p.Keys {
			f.exprInto(k, f.tmp())
		}
		f.emit(bytecode.OpPyBuildTuple, keys, elts, uint16(len(p.Keys)))
		f.exprInto(&parser.Const{At: p.At, V: map[bool]string{true: "True", false: "False"}[p.Rest != ""]}, flag)
		r := f.tmp()
		f.emit(bytecode.OpPyMatchMap, r, subj, base)
		f.failIfNone(r, fails)
		for i, x := range p.Patterns {
			f.pattern(x, f.item(r, i), fails)
		}
		if p.Rest != "" {
			f.store(&parser.Name{At: p.At, Id: p.Rest}, f.item(r, len(p.Keys)))
		}
	case *parser.MatchClass:
		base := f.next
		s, cls, npos, names := f.tmp(), f.tmp(), f.tmp(), f.tmp()
		f.emit(bytecode.OpMov, s, subj, 0)
		f.exprInto(p.Cls, cls)
		f.loadConst(npos, value.Value{Kind: model.KInt, Payload: uint64(len(p.Patterns))})
		elts := f.next
		for _, a := range p.KwdAttrs {
			f.loadConst(f.tmp(), value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(a))})
		}
		f.emit(bytecode.OpPyBuildTuple, names, elts, uint16(len(p.KwdAttrs)))
		r := f.tmp()
		f.emit(bytecode.OpPyMatchClass, r, base, 0)
		f.failIfNone(r, fails)
		for i, x := range append(append([]parser.Pattern(nil), p.Patterns...), p.KwdPatterns...) {
			f.pattern(x, f.item(r, i), fails)
		}
	case *parser.MatchStar:
		fail("starred pattern outside a sequence pattern", p)
	}
}

func copyBound(m map[string]bool) map[string]bool {
	c := make(map[string]bool, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// unbind deletes a name, as an except clause's `as` name is deleted when the clause ends.
func (f *fc) unbind(name string, at parser.Pos) {
	mark := f.next
	r := f.tmp()
	f.loadConst(r, value.Value{})
	f.store(&parser.Name{At: at, Id: name}, r)
	if f.locals != nil {
		f.bound[name] = false
	}
	f.next = mark
}

func (f *fc) block(ss []parser.Stmt) {
	for _, s := range ss {
		f.stmt(s)
	}
}

// isRangeLoop reports whether s is `for t in range(...)` with a literal step (or none), which
// forRange compiles to a counted loop; any other for loop iterates, as does every loop inside a
// range loop's fallback (rangeFallback), so a nest of them is compiled once more, not once per level.
func (f *fc) isRangeLoop(s *parser.For) bool {
	if f.rangeFallback {
		return false
	}
	call, ok := s.Iter.(*parser.Call)
	if !ok || len(call.Args) < 1 || len(call.Args) > 3 {
		return false
	}
	if fn, ok := call.Func.(*parser.Name); !ok || fn.Id != "range" {
		return false
	}
	if _, isLocal := f.target(&parser.Name{Id: "range"}); isLocal {
		return false
	}
	if len(call.Args) == 3 {
		v, ok := literalInt(call.Args[2])
		return ok && v != 0
	}
	return true
}

// forIter compiles a for loop over any iterable: the iterator lives in a hidden register, and
// OpPyForIter leaves the loop when it is exhausted.
func (f *fc) forIter(s *parser.For) {
	it, item := f.tmp(), f.tmp()
	f.iterInto(s.Iter, it)
	f.emit(bytecode.OpPyGetIter, it, it, 0)
	f.iterLoop(s, it, item)
}

// iterLoop is a for loop's body, else clause, breaks and continues over the iterator in it.
func (f *fc) iterLoop(s *parser.For, it, item uint16) {
	top := f.here()
	exit := f.emitJump(bytecode.OpPyForIter, 0, it, item)
	pre := f.snapshot()
	f.store(s.Target, item)
	l := &loop{depth: len(f.fblocks)}
	f.loops = append(f.loops, l)
	f.block(s.Body)
	f.loops = f.loops[:len(f.loops)-1]
	for _, at := range l.continues {
		f.e.PatchTarget(at, top)
	}
	f.noLine()
	f.emitJump(bytecode.OpJump, top, 0, 0)
	f.loopRange(top)
	f.patch(exit)
	f.dropIter(it)
	f.bound = pre
	f.block(s.Else)
	f.bound = pre
	for _, at := range l.breaks {
		f.patch(at)
	}
}

// forRange desugars `for t in range(...)` into a counted loop over a hidden counter, behind
// OpPyRangeGuard: when the name range is not the builtin, or a bound is not an int, the loop runs
// over what calling it gives, as any for loop does. The step is a literal (isRangeLoop), so the loop
// test's direction is known. The callee and the arguments sit in consecutive registers, as a call
// takes them, so the fallback calls range with exactly the arguments the source gave.
func (f *fc) forRange(s *parser.For) {
	call := s.Iter.(*parser.Call)
	step := int64(1)
	if len(call.Args) == 3 {
		step, _ = literalInt(call.Args[2])
	}
	rng := f.tmp()
	f.exprInto(call.Func, rng)
	var cur, stop uint16
	if len(call.Args) == 1 {
		stop, cur = f.tmp(), f.tmp()
		f.exprInto(call.Args[0], stop)
		f.loadConst(cur, value.Value{Kind: model.KInt, Payload: 0})
	} else {
		cur, stop = f.tmp(), f.tmp()
		f.exprInto(call.Args[0], cur)
		f.exprInto(call.Args[1], stop)
	}
	inc := f.tmp()
	f.loadConst(inc, value.Value{Kind: model.KInt, Payload: uint64(step)})
	entry := f.snapshot()
	generic := f.emitJump(bytecode.OpPyRangeGuard, 0, rng, 0)
	cmp := bytecode.OpPyLt
	if step < 0 {
		cmp = bytecode.OpPyGt
	}
	top := f.here()
	t := f.tmp()
	f.emit(cmp, t, cur, stop)
	jf := f.emitJump(bytecode.OpPyJumpIfFalse, 0, t, 0)
	pre := f.snapshot()
	f.store(s.Target, cur)
	l := &loop{depth: len(f.fblocks)}
	f.loops = append(f.loops, l)
	f.block(s.Body)
	f.loops = f.loops[:len(f.loops)-1]
	for _, at := range l.continues {
		f.patch(at)
	}
	// The step and the test are the for line's, as FOR_ITER is: a traced loop reports it once an
	// iteration, and leaving the loop reports no other line.
	f.setLine(s.Line())
	f.emit(bytecode.OpPyAdd, cur, cur, inc)
	f.emitJump(bytecode.OpJump, top, 0, 0)
	f.loopRange(top)
	f.patch(jf)
	f.bound = pre
	f.block(s.Else)
	f.bound = pre
	done := f.emitJump(bytecode.OpJump, 0, 0, 0)
	f.patch(generic)
	f.bound = copyBound(entry)
	it, item := f.tmp(), f.tmp()
	f.emit(bytecode.OpPyCall, it, rng, uint16(len(call.Args)))
	f.emit(bytecode.OpPyGetIter, it, it, 0)
	outer := f.rangeFallback
	f.rangeFallback = true
	f.iterLoop(s, it, item)
	f.rangeFallback = outer
	f.patch(done)
	// A break leaves past the generic loop too, from its own line.
	for _, at := range l.breaks {
		f.patch(at)
	}
	f.bound = entry
}

func literalInt(e parser.Expr) (int64, bool) {
	switch e := e.(type) {
	case *parser.Int:
		if e.Big == nil {
			return e.V, true
		}
	case *parser.UnaryOp:
		if e.Op == "-" {
			if v, ok := literalInt(e.Operand); ok {
				return -v, true
			}
		}
	}
	return 0, false
}

// expr evaluates e and returns the register holding it: a local's own register, else a fresh temp.
func (f *fc) expr(e parser.Expr) uint16 {
	if n, ok := e.(*parser.Name); ok {
		if l, ok := f.local(n); ok {
			return l
		}
	}
	r := f.tmp()
	f.exprInto(e, r)
	return r
}

// operand is expr(e) for an operand read before later ones: a local copied out of its register when
// one of them rebinds it with :=, so that the operand keeps the value it had when it was read.
func (f *fc) operand(e parser.Expr, later ...parser.Expr) uint16 {
	if n, ok := e.(*parser.Name); ok && rebinds(n.Id, later) {
		r := f.tmp()
		f.exprInto(e, r)
		return r
	}
	return f.expr(e)
}

// rebinds reports whether one of es assigns name with :=.
func rebinds(name string, es []parser.Expr) bool {
	found := false
	for _, e := range es {
		parser.Inspect(e, func(n any) bool {
			switch n := n.(type) {
			case *parser.Lambda:
				return false
			case *parser.NamedExpr:
				found = found || n.Target.Id == name
			}
			return !found
		})
	}
	return found
}

var binOps = map[string]bytecode.Op{
	"+": bytecode.OpPyAdd, "-": bytecode.OpPySub, "*": bytecode.OpPyMul,
	"/": bytecode.OpPyTrueDiv, "//": bytecode.OpPyFloorDiv, "%": bytecode.OpPyMod,
	"**": bytecode.OpPyPow, "<<": bytecode.OpPyLShift, ">>": bytecode.OpPyRShift,
	"&": bytecode.OpPyAnd, "|": bytecode.OpPyOr, "^": bytecode.OpPyXor, "@": bytecode.OpPyMatMul,
}

// augOps is the op each augmented assignment applies: the left operand's __ixxx__ when it has one,
// and += and *= in place on a list, -=, |=, &= and ^= on a set, |= on a dict.
var augOps = map[string]bytecode.Op{
	"+": bytecode.OpPyInPlaceAdd, "*": bytecode.OpPyInPlaceMul, "-": bytecode.OpPyInPlaceSub,
	"|": bytecode.OpPyInPlaceOr, "&": bytecode.OpPyInPlaceAnd, "^": bytecode.OpPyInPlaceXor,
	"@": bytecode.OpPyInPlaceMatMul, "/": bytecode.OpPyInPlaceTrueDiv, "//": bytecode.OpPyInPlaceFloorDiv,
	"%": bytecode.OpPyInPlaceMod, "**": bytecode.OpPyInPlacePow, "<<": bytecode.OpPyInPlaceLShift,
	">>": bytecode.OpPyInPlaceRShift,
}

func augOp(op string) bytecode.Op { return augOps[op] }

var cmpOps = map[string]bytecode.Op{
	"<": bytecode.OpPyLt, "<=": bytecode.OpPyLe, ">": bytecode.OpPyGt,
	">=": bytecode.OpPyGe, "==": bytecode.OpPyEq, "!=": bytecode.OpPyNe,
}

func (f *fc) exprInto(e parser.Expr, dst uint16) {
	mark := f.next
	defer func() { f.next = mark }()
	defer f.where(e)()
	if v, ok := liveOf(e); ok {
		f.loadConst(dst, v)
		return
	}
	switch e.(type) {
	case *parser.BinOp, *parser.UnaryOp, *parser.Subscript, *parser.Tuple:
		if c := f.u.constant(e); c != nil {
			f.loadConst(dst, f.u.poolValue(c))
			return
		}
	}
	switch e := e.(type) {
	case *parser.Int:
		v := value.Value{Kind: model.KInt, Payload: uint64(e.V)}
		if e.Big != nil || !model.IsSmall(e.V) {
			digits := fmt.Sprint(e.V)
			if e.Big != nil {
				digits = e.Big.String()
			}
			v = value.Value{Kind: value.KindBigIntConst, Payload: uint64(f.u.bigConst(digits))}
		}
		f.loadConst(dst, v)
	case *parser.Float:
		f.loadConst(dst, value.Value{Kind: model.KFloat, Payload: math.Float64bits(e.V)})
	case *parser.Str:
		f.loadConst(dst, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(e.S))})
	case *parser.Bytes:
		f.loadConst(dst, value.Value{Kind: model.KBytesConst, Payload: uint64(f.u.str(e.S))})
	case *parser.Imag:
		f.loadConst(dst, value.Value{Kind: model.KImagConst, Payload: math.Float64bits(e.V)})
	case *parser.Complex:
		f.loadConst(dst, f.u.complexConst(e))
	case *parser.Const:
		v := value.Value{Kind: model.KNone, Payload: 0}
		switch e.V {
		case "True":
			v = value.Value{Kind: model.KBool, Payload: 1}
		case "False":
			v = value.Value{Kind: model.KBool, Payload: 0}
		case "Ellipsis":
			v = value.Value{Kind: model.KEllipsis, Payload: 0}
		}
		f.loadConst(dst, v)
	case *parser.Name:
		// __debug__ is a constant, as CPython's compiler makes it.
		if e.Id == "__debug__" {
			f.loadConst(dst, value.Value{Kind: model.KBool, Payload: uint64(b2u(f.u.optimize == 0))})
			return
		}
		if _, local := f.locals[e.Id]; f.annClass && !local && e.Id != classDictName {
			f.classDictLoad(e, dst)
			return
		}
		if l, ok := f.local(e); ok {
			if l != dst {
				f.emit(bytecode.OpMov, dst, l, 0)
			}
			return
		}
		if _, scoped := f.scoped(e.Id); !scoped {
			if f.cells[e.Id] {
				f.emit(bytecode.OpGetBox, dst, f.locals[e.Id], f.u.str(e.Id))
				return
			}
			// A comprehension in a class body does not see the class's names, as if it were the
			// nested function CPython used to compile it to.
			if f.ns && len(f.scopes) > 0 {
				if i, ok := f.frees[e.Id]; ok {
					f.emit(bytecode.OpGetUpval, dst, i, f.u.str(e.Id))
				} else {
					f.emit(bytecode.OpPyGetGlobal, dst, f.u.str(e.Id), 1)
				}
				return
			}
			// A class body reads a name it assigns from its namespace, then the globals, never
			// from a cell it only passes on; a free name it only reads from its namespace, then
			// the cell (LOAD_FROM_DICT_OR_DEREF).
			if _, classLocal := f.locals[e.Id]; !(f.class && classLocal) && !(f.class && f.globals[e.Id]) {
				if i, ok := f.frees[e.Id]; ok {
					if f.ns {
						f.emit(bytecode.OpPyClassDeref, dst, i, f.u.str(e.Id))
						return
					}
					f.emit(bytecode.OpGetUpval, dst, i, f.u.str(e.Id))
					return
				}
			}
		}
		if l, ok := f.locals[e.Id]; ok && f.class && !f.ns {
			f.emit(bytecode.OpPyClassGet, dst, l, f.u.str(e.Id))
			return
		}
		if mod, ok := builtinModules[e.Id]; ok {
			f.u.compileImport(mod)
		}
		f.emit(bytecode.OpPyGetGlobal, dst, f.u.str(e.Id), f.declaredGlobal(e.Id))
	case *parser.BinOp:
		f.binop(e.Op, e.Left, e.Right, dst)
	case *parser.UnaryOp:
		switch e.Op {
		case "-":
			f.emit(bytecode.OpPyNeg, dst, f.expr(e.Operand), 0)
		case "not":
			f.emit(bytecode.OpPyNot, dst, f.expr(e.Operand), 0)
		case "~":
			f.emit(bytecode.OpPyInvert, dst, f.expr(e.Operand), 0)
		case "+":
			f.emit(bytecode.OpPyPos, dst, f.expr(e.Operand), 0)
		default:
			fail("unary operator "+e.Op, e)
		}
	case *parser.List, *parser.Tuple:
		elts, op := []parser.Expr(nil), bytecode.OpPyBuildList
		if l, ok := e.(*parser.List); ok {
			elts = l.Elts
		} else {
			elts, op = e.(*parser.Tuple).Elts, bytecode.OpPyBuildTuple
		}
		star := starAt(elts)
		if star < 0 && len(elts) > maxBuild {
			star = maxBuild // the rest added one at a time, past what registers hold
		}
		if star >= 0 {
			l := f.unpackDisplay(elts, star, bytecode.OpPyBuildList, bytecode.OpPyListAppend, bytecode.OpPyListExtend)
			if op == bytecode.OpPyBuildTuple {
				f.emit(bytecode.OpPyToTuple, dst, l, 0)
			} else {
				f.emit(bytecode.OpMov, dst, l, 0)
			}
			return
		}
		base := f.next
		for _, x := range elts {
			f.exprInto(x, f.tmp())
		}
		f.emit(op, dst, base, uint16(len(elts)))
	case *parser.Dict:
		if len(e.Keys) <= dictChunk && !slices.Contains(e.Keys, nil) {
			base := f.next
			for i := range e.Keys {
				f.exprInto(e.Keys[i], f.tmp())
				f.exprInto(e.Values[i], f.tmp())
			}
			f.emit(bytecode.OpPyBuildDict, dst, base, uint16(len(e.Keys)))
			return
		}
		f.emit(bytecode.OpMov, dst, f.dictDisplay(e), 0)
	case *parser.Set:
		star := starAt(e.Elts)
		if star < 0 && len(e.Elts) > maxBuild {
			star = maxBuild
		}
		if star >= 0 {
			f.emit(bytecode.OpMov, dst, f.unpackDisplay(e.Elts, star, bytecode.OpPyBuildSet, bytecode.OpPySetAdd, bytecode.OpPySetUpdate), 0)
			return
		}
		base := f.next
		for _, x := range e.Elts {
			f.exprInto(x, f.tmp())
		}
		n := uint16(len(e.Elts))
		if n > 2 && f.u.allConst(e.Elts) {
			n |= 0x8000
		}
		f.emit(bytecode.OpPyBuildSet, dst, base, n)
	case *parser.ListComp:
		f.comprehensionAt(e, "<listcomp>", e.Generators, dst, bytecode.OpPyBuildList, e.Elt, nil)
	case *parser.SetComp:
		f.comprehensionAt(e, "<setcomp>", e.Generators, dst, bytecode.OpPyBuildSet, e.Elt, nil)
	case *parser.DictComp:
		f.comprehensionAt(e, "<dictcomp>", e.Generators, dst, bytecode.OpPyBuildDict, e.Key, e.Value)
	case *parser.GeneratorExp:
		// A generator function called with the first iterable's iterator, as CPython compiles it.
		child := f.u.compileGenExp(e, f)
		fn := f.makeFunc(child, &parser.Arguments{})
		base := f.tmp()
		f.tmp()
		f.emit(bytecode.OpMov, base, fn, 0)
		f.iterInto(e.Generators[0].Iter, base+1)
		f.emit(iterOp(e.Generators[0]), base+1, base+1, 0)
		f.emit(bytecode.OpPyCall, dst, base, 1)
	case *parser.Yield:
		v := f.tmp()
		if e.Value != nil {
			f.exprInto(e.Value, v)
		} else {
			f.loadConst(v, value.Value{Kind: model.KNone, Payload: 0})
		}
		f.emit(bytecode.OpPyYield, dst, v, f.yieldFlags())
	case *parser.Await:
		it := f.tmp()
		f.exprInto(e.Value, it)
		f.emit(bytecode.OpPyAwaitable, it, it, 0)
		f.awaitInto(dst, it)
	case *parser.YieldFrom:
		it := f.tmp()
		f.exprInto(e.Value, it)
		f.emit(bytecode.OpPyGetIter, it, it, 0)
		f.loadConst(dst, value.Value{Kind: model.KNone, Payload: 0})
		f.emit(bytecode.OpPyYieldFrom, dst, it, 0)
	case *parser.Attribute:
		f.emit(bytecode.OpPyGetAttr, dst, f.expr(e.Value), f.u.str(e.Attr))
	case *parser.NamedExpr:
		f.exprInto(e.Value, dst)
		f.store(e.Target, dst)
	case *parser.JoinedStr:
		if len(e.Values) == 0 {
			f.loadConst(dst, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(""))})
			return
		}
		parts := func(vs []parser.Expr) uint16 {
			base := f.next
			for _, v := range vs {
				t := f.tmp()
				switch v := v.(type) {
				case *parser.Str:
					f.loadConst(t, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(v.S))})
				case *parser.FormattedValue:
					f.formatted(v, t)
				}
			}
			return base
		}
		if len(e.Values) <= maxBuild {
			f.emit(bytecode.OpPyBuildString, dst, parts(e.Values), uint16(len(e.Values)))
			return
		}
		// Too many parts for registers: the string is built a chunk at a time.
		acc, s := f.tmp(), f.tmp()
		for i := 0; i < len(e.Values); i += maxBuild {
			chunk := e.Values[i:min(i+maxBuild, len(e.Values))]
			mark := f.next
			f.emit(bytecode.OpPyBuildString, s, parts(chunk), uint16(len(chunk)))
			f.next = mark
			if i == 0 {
				f.emit(bytecode.OpMov, acc, s, 0)
			} else {
				f.emit(bytecode.OpPyAdd, acc, acc, s)
			}
		}
		f.emit(bytecode.OpMov, dst, acc, 0)
	case *parser.Lambda:
		if r := f.makeFunc(f.u.compileLambda(e, f), e.Args); r != dst {
			f.emit(bytecode.OpMov, dst, r, 0)
		}
	case *parser.AnnScope:
		f.annScope(e, dst)
	case *parser.Intrinsic:
		base := f.next
		for _, a := range e.Args {
			f.exprInto(a, f.tmp())
		}
		f.emit(bytecode.OpPyIntrinsic, dst, base, e.Which)
	case *parser.Subscript:
		obj := f.operand(e.Value, e.Index)
		if sl, ok := e.Index.(*parser.Slice); ok {
			f.emit(bytecode.OpPyGetSlice, dst, obj, f.sliceBounds(sl))
			return
		}
		f.emit(bytecode.OpPyGetItem, dst, obj, f.expr(e.Index))
	case *parser.Slice:
		f.emit(bytecode.OpPyBuildSlice, dst, f.sliceBounds(e), 0)
	case *parser.Compare:
		// a < b < c: each link short-circuits to a false result.
		left := f.operand(e.Left, e.Comparators...)
		var exits []int
		for i, op := range e.Ops {
			right := f.compared(e, i)
			if f.compareOp(op, dst, left, right, e) {
				f.emit(bytecode.OpPyNot, dst, dst, 0)
			}
			if i < len(e.Ops)-1 {
				exits = append(exits, f.emitJump(bytecode.OpPyJumpIfFalse, 0, dst, 0))
			}
			left = right
		}
		for _, at := range exits {
			f.patch(at)
		}
	case *parser.BoolOp:
		jop := bytecode.OpPyJumpIfFalse
		if e.Op == "or" {
			jop = bytecode.OpPyJumpIfTrue
		}
		var exits []int
		pre := f.snapshot()
		for i, v := range e.Values {
			f.exprInto(v, dst)
			if i == 0 {
				pre = f.snapshot() // the first operand always runs
			}
			if i < len(e.Values)-1 {
				exits = append(exits, f.emitJump(jop, 0, dst, 0))
			}
		}
		f.bound = pre
		for _, at := range exits {
			f.patch(at)
		}
	case *parser.IfExp:
		jf := f.jumpIf(e.Test, false)
		pre := f.snapshot()
		f.exprInto(e.Body, dst)
		a := f.bound
		j := f.emitJump(bytecode.OpJump, 0, 0, 0)
		f.patchAll(jf)
		f.bound = pre
		f.exprInto(e.Else, dst)
		f.join(a, f.bound, false, false)
		f.patch(j)
	case *parser.Call:
		if n, ok := e.Func.(*parser.Name); ok && n.Id == "super" && len(e.Args) == 0 && len(e.Keywords) == 0 {
			// super() with no arguments reads the running code's first argument and __class__ cell,
			// as super_init_without_args does, when the name super is the builtin.
			if _, local := f.locals["super"]; !local {
				base := f.tmp()
				f.tmp()
				f.tmp()
				f.exprInto(n, base)
				hasArg := uint16(0)
				if f.locals != nil && f.u.art.Funcs[f.fi].NumParams > 0 {
					hasArg = 1
					f.exprInto(&parser.Name{At: e.At, Id: f.u.art.PyFuncs[f.fi].Params[0]}, base+1)
				}
				if _, ok := f.frees["__class__"]; ok {
					f.exprInto(&parser.Name{At: e.At, Id: "__class__"}, base+2)
				} else {
					f.loadConst(base+2, value.Value{Kind: model.KNone, Payload: 0})
				}
				f.emit(bytecode.OpPySuper, dst, base, hasArg)
				return
			}
		}
		for _, a := range e.Args {
			if _, ok := a.(*parser.Starred); ok {
				f.callEx(e, dst)
				return
			}
		}
		for _, k := range e.Keywords {
			if k.Arg == "__debug__" {
				syntaxErrAt("cannot assign to __debug__", k.Value.Line(), k.Span) // validate_keywords
			}
		}
		for _, k := range e.Keywords {
			if k.Arg == "" {
				f.callEx(e, dst)
				return
			}
		}
		// super().m(args): the super() call's registers below the method's, which the arguments follow.
		var sup uint16
		m, method := e.Func.(*parser.Attribute)
		fused := method && f.zeroArgSuper(m.Value)
		if fused {
			sup = f.tmp()
			f.tmp()
			f.tmp()
		}
		base := f.tmp()
		argc := len(e.Args)
		op := bytecode.OpPyCall
		if method {
			// obj.m(args): the method and obj side by side, obj passed as the first argument unless
			// the attribute is not a method of obj's class.
			self := f.tmp()
			if fused {
				f.exprInto(m.Value.(*parser.Call).Func, sup)
				f.exprInto(&parser.Name{At: m.Value.(*parser.Call).At, Id: f.u.art.PyFuncs[f.fi].Params[0]}, sup+1)
				f.exprInto(&parser.Name{At: m.Value.(*parser.Call).At, Id: "__class__"}, sup+2)
				restore := f.locate(m)
				f.emit(bytecode.OpPySuperMethod, base, sup, f.u.str(m.Attr))
				restore()
			} else {
				f.exprInto(m.Value, self)
				restore := f.locate(m)
				f.emit(bytecode.OpPyLoadMethod, base, self, f.u.str(m.Attr))
				restore()
			}
			argc++
			op = bytecode.OpPyCallMethod
		} else {
			f.exprInto(e.Func, base)
		}
		for _, a := range e.Args {
			f.exprInto(a, f.tmp())
		}
		if len(e.Keywords) == 0 {
			f.emit(op, dst, base, uint16(argc))
			return
		}
		for _, k := range e.Keywords {
			f.exprInto(k.Value, f.tmp())
		}
		for _, k := range e.Keywords {
			f.loadConst(f.tmp(), value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(k.Arg))})
		}
		if argc > 255 || len(e.Keywords) > 127 {
			fail("more than 255 positional or 127 keyword arguments", e)
		}
		c := uint16(argc) | uint16(len(e.Keywords))<<8
		if op == bytecode.OpPyCallMethod {
			c |= 1 << 15
		}
		f.emit(bytecode.OpPyCallKw, dst, base, c)
	case *parser.Starred:
		syntaxErr("can't use starred expression here", e)
	default:
		fail(fmt.Sprintf("expression %T", e), e)
	}
}

// unpackDisplay builds a list or set display with a starred element at star: the items before it
// in one build, then each added or, starred, merged in. The result is a fresh register, since the
// display may read the variable it is assigned to.
func (f *fc) unpackDisplay(elts []parser.Expr, star int, build, add, merge bytecode.Op) uint16 {
	r := f.tmp()
	base := f.next
	for _, x := range elts[:star] {
		f.exprInto(x, f.tmp())
	}
	f.emit(build, r, base, uint16(star))
	for _, x := range elts[star:] {
		f.next = base
		if st, ok := x.(*parser.Starred); ok {
			f.emit(merge, r, f.expr(st.Value), 0)
		} else {
			f.emit(add, r, f.expr(x), 0)
		}
	}
	f.next = base
	return r
}

// allConst reports whether every item is a constant after CPython's AST folding: a set display of
// three or more of them is built through a frozenset constant, which orders it differently from
// adding the items in turn.
func (u *unit) allConst(es []parser.Expr) bool {
	for _, e := range es {
		if u.constant(e) == nil {
			return false
		}
	}
	return true
}

// comprehension compiles a list, set or dict comprehension inline, as CPython 3.12 does: the first
// iterable is evaluated in the enclosing scope, then each clause's targets get registers of their
// own that shadow outer names until the comprehension ends.
// comprehensionAt compiles a list, set or dict comprehension: inline, or, when the scope pass gave
// it a function scope (a nested function captures a target), as a function called with the first
// iterable's iterator, as CPython before 3.12 compiled every comprehension.
func (f *fc) comprehensionAt(node parser.Node, name string, gens []*parser.Comprehension, dst uint16, build bytecode.Op, elt, val parser.Expr) {
	sc, ok := f.u.scopes[node]
	if !ok {
		f.comprehension(gens, dst, build, elt, val)
		return
	}
	child := f.u.newFunc(f.nestedName(name), &parser.Arguments{Args: []string{".0"}}, nil, sc)
	child.u.art.Funcs[child.fi].Upvalues = f.upvalues(child)
	child.prologue()
	child.genexp = true
	out := child.tmp()
	child.emit(build, out, 0, 0)
	lo := child.here()
	child.scopes = append(child.scopes, map[string]uint16{})
	child.unboundTargets(gens)
	child.clause(gens, 0, child.locals[".0"], out, build, elt, val)
	child.compLocals(lo)
	child.scopes = child.scopes[:len(child.scopes)-1]
	child.emit(bytecode.OpReturn, out, 0, 0)
	child.finish()
	fn := f.makeFunc(child, &parser.Arguments{})
	base := f.tmp()
	f.tmp()
	f.emit(bytecode.OpMov, base, fn, 0)
	f.iterInto(gens[0].Iter, base+1)
	f.emit(iterOp(gens[0]), base+1, base+1, 0)
	if !sc.async {
		f.emit(bytecode.OpPyCall, dst, base, 1)
		return
	}
	// An async comprehension's function is a coroutine: await it.
	aw := f.tmp()
	f.emit(bytecode.OpPyCall, aw, base, 1)
	f.emit(bytecode.OpPyAwaitable, aw, aw, 0)
	f.awaitInto(dst, aw)
}

// compLocals records the innermost comprehension's targets, whose instructions began at lo.
func (f *fc) compLocals(lo int) {
	scope := f.scopes[len(f.scopes)-1]
	names := make([]string, 0, len(scope))
	for n := range scope {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool { return scope[names[i]] < scope[names[j]] })
	pf := &f.u.art.PyFuncs[f.fi]
	for _, n := range names {
		pf.CompLocals = append(pf.CompLocals, bytecode.CompLocal{Reg: scope[n], Name: n, Lo: uint32(lo), Hi: uint32(f.here())})
	}
}

// unboundTargets gives the comprehension's targets that it may read before the clause binding them
// runs their registers now, unbound: every clause's targets are the comprehension's from its start,
// so such a read raises UnboundLocalError instead of reaching a name outside.
func (f *fc) unboundTargets(gens []*parser.Comprehension) {
	targets, bound, early := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, g := range gens {
		targetNames(g.Target, targets)
	}
	reads := func(e parser.Expr) {
		parser.Inspect(e, func(n any) bool {
			if nm, ok := n.(*parser.Name); ok && targets[nm.Id] && !bound[nm.Id] {
				early[nm.Id] = true
			}
			return true
		})
	}
	var targetReads func(parser.Expr)
	targetReads = func(t parser.Expr) {
		switch t := t.(type) {
		case *parser.Tuple:
			for _, x := range t.Elts {
				targetReads(x)
			}
		case *parser.List:
			for _, x := range t.Elts {
				targetReads(x)
			}
		case *parser.Starred:
			targetReads(t.Value)
		case *parser.Subscript:
			reads(t.Value)
			reads(t.Index)
		case *parser.Attribute:
			reads(t.Value)
		}
	}
	for i, g := range gens {
		if i > 0 {
			reads(g.Iter)
		}
		targetReads(g.Target)
		targetNames(g.Target, bound)
		for _, c := range g.Ifs {
			reads(c)
		}
	}
	scope := f.scopes[len(f.scopes)-1]
	for _, g := range gens {
		for _, name := range targetList(g.Target, nil) {
			if _, done := scope[name]; done || !early[name] {
				continue
			}
			if _, local := f.locals[name]; local && f.genexp {
				continue
			}
			r := f.tmp()
			f.loadConst(r, value.Value{})
			scope[name] = r
			if f.unboundScoped == nil {
				f.unboundScoped = map[uint16]string{}
			}
			f.unboundScoped[r] = name
		}
	}
}

// targetNames adds the names target t binds to out.
func targetNames(t parser.Expr, out map[string]bool) {
	for _, name := range targetList(t, nil) {
		out[name] = true
	}
}

// targetList appends the names target t binds to out, in order.
func targetList(t parser.Expr, out []string) []string {
	switch t := t.(type) {
	case *parser.Name:
		out = append(out, t.Id)
	case *parser.Tuple:
		for _, x := range t.Elts {
			out = targetList(x, out)
		}
	case *parser.List:
		for _, x := range t.Elts {
			out = targetList(x, out)
		}
	case *parser.Starred:
		out = targetList(t.Value, out)
	}
	return out
}

// iterOp makes a comprehension clause's iterator: iter(), or aiter() for async for.
func iterOp(g *parser.Comprehension) bytecode.Op {
	if g.Async {
		return bytecode.OpPyGetAIter
	}
	return bytecode.OpPyGetIter
}

// yieldFlags is OpPyYield's C operand: PyYieldWrapped in an async generator, whose yields its
// __anext__ awaitables tell apart from the suspensions of an await, and PyYieldHandled inside a try
// or with statement or an except or finally clause, where close() must run the frame. CPython runs
// a lambda's too: its code has no StopIteration handler, so its yield's handler depth is 0, not the
// 1 gen_close looks for.
func (f *fc) yieldFlags() uint16 {
	var c uint16
	if f.asyncGen {
		c = bytecode.PyYieldWrapped
	}
	if f.lambda || len(f.fblocks) > 0 || len(f.excRegs) > f.excLeft {
		c |= bytecode.PyYieldHandled
	}
	return c
}

func (f *fc) comprehension(gens []*parser.Comprehension, dst uint16, build bytecode.Op, elt, val parser.Expr) {
	it := f.tmp()
	f.iterInto(gens[0].Iter, it)
	f.emit(iterOp(gens[0]), it, it, 0)
	f.emit(build, dst, 0, 0)
	pre := f.snapshot()
	lo := f.here()
	f.scopes = append(f.scopes, map[string]uint16{})
	f.unboundTargets(gens)
	f.clause(gens, 0, it, dst, build, elt, val)
	f.compLocals(lo)
	f.scopes = f.scopes[:len(f.scopes)-1]
	f.bound = pre // the body may never run
}

func (f *fc) clause(gens []*parser.Comprehension, i int, it, dst uint16, build bytecode.Op, elt, val parser.Expr) {
	g := gens[i]
	if i > 0 {
		it = f.tmp()
		f.iterInto(g.Iter, it)
		f.emit(iterOp(g), it, it, 0)
	}
	scope := f.scopes[len(f.scopes)-1]
	var bind func(parser.Expr)
	bind = func(t parser.Expr) {
		switch t := t.(type) {
		case *parser.Name:
			if _, local := f.locals[t.Id]; local && f.genexp {
				return
			}
			if _, ok := scope[t.Id]; !ok {
				scope[t.Id] = f.tmp()
			}
		case *parser.Tuple:
			for _, x := range t.Elts {
				bind(x)
			}
		case *parser.List:
			for _, x := range t.Elts {
				bind(x)
			}
		case *parser.Starred:
			bind(t.Value)
		}
	}
	bind(g.Target)
	item := f.tmp()
	// The loop is at the comprehension's line, as f is on entry; its targets at theirs, and the yield
	// or append and the jump back at the element's (compiler_sync_comprehension_generator).
	top := f.here()
	var exit, push int
	var exc uint16
	if g.Async {
		// async for: await __anext__(), StopAsyncIteration ending the loop, as asyncFor does.
		exc = f.tmp()
		aw := f.tmp()
		push = f.emit(bytecode.OpPushHandler, 0, exc, 0)
		f.emit(bytecode.OpPyGetANext, aw, it, 0)
		f.awaitInto(item, aw)
		f.emit(bytecode.OpPopHandler, 0, 0, 0)
	} else {
		exit = f.emitJump(bytecode.OpPyForIter, 0, it, item)
	}
	restore := f.where(g.Target)
	f.store(g.Target, item)
	restore()
	// A failed filter jumps forward to the loop's back edge, the one place a loop checks for an
	// interrupt and a collection.
	var skips []int
	for _, cond := range g.Ifs {
		skips = append(skips, f.jumpIf(cond, false)...)
	}
	mark := f.next
	if i+1 < len(gens) {
		f.clause(gens, i+1, it, dst, build, elt, val)
	}
	restore = f.where(elt)
	switch {
	case i+1 < len(gens): // the inner clause, above
	case build == 0:
		f.emit(bytecode.OpPyYield, f.tmp(), f.expr(elt), f.yieldFlags())
	case build == bytecode.OpPyBuildList:
		f.emit(bytecode.OpPyListAppend, dst, f.expr(elt), 0)
	case build == bytecode.OpPyBuildSet:
		f.emit(bytecode.OpPySetAdd, dst, f.expr(elt), 0)
	default:
		k := f.expr(elt)
		f.emit(bytecode.OpPySetItem, dst, k, f.expr(val))
	}
	f.next = mark
	for _, at := range skips {
		f.patch(at)
	}
	f.emitJump(bytecode.OpJump, top, 0, 0)
	restore()
	if !g.Async {
		f.patch(exit)
		f.dropIter(it)
		return
	}
	f.e.PatchTarget(push, f.here())
	mark = f.next
	m := f.tmp()
	f.emit(bytecode.OpPyExcMatch, m, exc, f.expr(&parser.Name{Id: "StopAsyncIteration"}))
	done := f.emitJump(bytecode.OpPyJumpIfTrue, 0, m, 0)
	f.next = mark
	f.emit(bytecode.OpThrow, exc, 0, 0)
	f.patch(done)
	f.dropIter(it)
}

// dropIter lets go of an exhausted loop's iterator, as END_FOR pops it: what the loop held dies there,
// before the code after it runs. A generator expression's iterator is its argument, which stays.
func (f *fc) dropIter(it uint16) {
	if r, ok := f.locals[".0"]; ok && r == it {
		return
	}
	f.loadConst(it, value.Value{})
}

// callEx compiles a call with *x or **x: the positional arguments gathered into a list and the
// keywords into a dict, then OpPyCallEx.
func (f *fc) callEx(e *parser.Call, dst uint16) {
	base := f.tmp()
	list, kw := f.tmp(), f.tmp()
	f.exprInto(e.Func, base)
	f.emit(bytecode.OpPyBuildList, list, 0, 0)
	for _, a := range e.Args {
		mark := f.next
		if s, ok := a.(*parser.Starred); ok {
			f.emit(bytecode.OpPyListExtend, list, f.expr(s.Value), 0)
		} else {
			f.emit(bytecode.OpPyListAppend, list, f.expr(a), 0)
		}
		f.next = mark
	}
	if len(e.Keywords) == 0 {
		f.loadConst(kw, value.Value{Kind: model.KNone, Payload: 0})
	} else {
		f.emit(bytecode.OpPyBuildDict, kw, 0, 0)
	}
	for _, k := range e.Keywords {
		mark := f.next
		if k.Arg == "" {
			f.emit(bytecode.OpPyDictMerge, kw, f.expr(k.Value), 0)
		} else {
			// One pair merged, so a name the ** arguments already gave is a TypeError.
			pair := f.next
			f.loadConst(f.tmp(), value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(k.Arg))})
			f.exprInto(k.Value, f.tmp())
			d := f.tmp()
			f.emit(bytecode.OpPyBuildDict, d, pair, 1)
			f.emit(bytecode.OpPyDictMerge, kw, d, 0)
		}
		f.next = mark
	}
	f.emit(bytecode.OpPyCallEx, dst, base, 0)
}

// formatted compiles one f-string replacement field into dst.
func (f *fc) formatted(v *parser.FormattedValue, dst uint16) {
	mark := f.next
	val := f.tmp()
	f.exprInto(v.Value, val)
	c := uint16(strings.IndexByte(" sra", v.Conv))
	if v.Conv == 0 {
		c = 0
	}
	if v.Spec != nil {
		f.exprInto(v.Spec, f.tmp())
		c |= 4
	}
	f.emit(bytecode.OpPyFormat, dst, val, c)
	f.next = mark
}

// sliceBounds evaluates a slice's lower, upper and step into three consecutive registers, None where
// a part is absent, and returns the first.
func (f *fc) sliceBounds(s *parser.Slice) uint16 {
	base := f.next
	for _, x := range []parser.Expr{s.Lower, s.Upper, s.Step} {
		r := f.tmp()
		if x == nil {
			f.loadConst(r, value.Value{Kind: model.KNone, Payload: 0})
		} else {
			f.exprInto(x, r)
		}
	}
	return base
}

func (f *fc) binop(op string, l, r parser.Expr, dst uint16) {
	vop, ok := binOps[op]
	if !ok {
		fail("binary operator "+op, l)
	}
	lr := f.operand(l, r)
	rr := f.expr(r)
	f.emit(vop, dst, lr, rr)
}

// builtinModules are the builtins a frozen module implements, which a program that names one
// compiles in as if it imported it: open is io.open (docs/56 §7.52).
var builtinModules = map[string]string{"open": "io"}

// compileImport compiles the module an import names, once, as a module function, then the modules
// it imports. A name no loader finds is left to the runtime (a Go module, or ModuleNotFoundError).
func (u *unit) compileImport(name string) {
	if _, done := u.modules[name]; done || name == "" {
		return
	}
	if parent, _, dotted := cutLast(name); dotted {
		u.compileImport(parent)
		if _, done := u.modules[name]; done {
			return // the parent's own imports compiled it
		}
	}
	if u.load == nil {
		return // compiled at run time: imports resolve when they run
	}
	// A package is the module its __init__ file defines (docs/56 §7.39).
	src, file, ok := u.load(name)
	pkg := false
	if !ok {
		if src, file, ok = u.load(name + ".__init__"); !ok {
			return
		}
		pkg = true
	}
	// A module that does not compile is left out: importing it compiles it at run time, which
	// raises its SyntaxError where the import runs, as CPython's import does (docs/56 §7.57).
	mod, err := parser.Parse(src)
	if err != nil {
		return
	}
	base := name
	if !pkg {
		base, _, _ = cutLast(name)
	}
	if err := resolveRelative(mod.Body, base); err != nil {
		return
	}
	nfuncs, before := len(u.art.Funcs), make(map[string]bool, len(u.modules))
	for n := range u.modules {
		before[n] = true
	}
	u.modules[name] = len(u.modules)
	saved := u.mod
	defer func() {
		if r := recover(); r != nil {
			switch r.(type) {
			case *Unsupported, *parser.SyntaxError:
			default:
				panic(r)
			}
			u.art.Funcs, u.art.PyFuncs, u.bodies = u.art.Funcs[:nfuncs], u.art.PyFuncs[:nfuncs], u.bodies[:nfuncs]
			for n := range u.modules {
				if !before[n] {
					delete(u.modules, n)
				}
			}
			u.mod = saved
		}
	}()
	for n, sc := range symtable(mod) {
		u.scopes[n] = sc
	}
	u.mod = u.modules[name]
	f := u.newFunc("<module "+name+">", nil, nil, nil)
	pf := &u.art.PyFuncs[f.fi]
	pf.Module, pf.FirstLine, pf.File, pf.Package = name, 1, file, pkg
	if frozen, ok := stdlib.FrozenSource(name); ok && frozen == src {
		pf.File = "<frozen " + frozenFile(name) + ">"
	} else {
		pf.Source = src
	}
	f.globals = map[string]bool{}
	moduleGlobals(mod.Body, f.globals)
	for _, s := range mod.Body {
		f.stmt(s)
	}
	f.implicitReturn()
	f.finish()
	u.mod = saved
	for _, n := range imports(mod.Body) {
		u.compileImport(n)
	}
}

func cutLast(name string) (string, string, bool) {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return "", name, false
	}
	return name[:i], name[i+1:], true
}

// resolveRelative rewrites a module's relative imports to absolute ones against its package base
// ("" for the program, which has none).
func resolveRelative(body []parser.Stmt, base string) error {
	var err error
	walkImports(body, func(s parser.Stmt) {
		f, ok := s.(*parser.ImportFrom)
		if !ok || f.Level == 0 || err != nil {
			return
		}
		if base == "" {
			return // no package known here: the import resolves against __package__ when it runs
		}
		pkg := base
		for i := 1; i < f.Level && pkg != ""; i++ {
			pkg, _, _ = cutLast(pkg)
		}
		if pkg == "" {
			err = fmt.Errorf("line %d: attempted relative import beyond top-level package", f.At)
			return
		}
		if f.Module == "" {
			f.Module = pkg
		} else {
			f.Module = pkg + "." + f.Module
		}
		f.Level = 0
	})
	return err
}

// imports lists the module names a body's import statements name, at any depth: from m import x
// also offers m.x, which is imported when it is a module.
func imports(body []parser.Stmt) []string {
	var out []string
	walkImports(body, func(s parser.Stmt) {
		switch s := s.(type) {
		case *parser.Import:
			for _, a := range s.Names {
				out = append(out, a.Name)
			}
		case *parser.ImportFrom:
			if s.Level > 0 {
				return // relative to a package known only when it runs
			}
			out = append(out, s.Module)
			for _, a := range s.Names {
				if a.Name != "*" && s.Module != "__future__" {
					out = append(out, s.Module+"."+a.Name)
				}
			}
		}
	})
	return out
}

// walkImports calls fn on each import statement in body, at any depth.
func walkImports(body []parser.Stmt, fn func(parser.Stmt)) {
	var walk func([]parser.Stmt)
	walk = func(ss []parser.Stmt) {
		for _, s := range ss {
			switch s := s.(type) {
			case *parser.Import, *parser.ImportFrom:
				fn(s)
			case *parser.FunctionDef:
				walk(s.Body)
			case *parser.ClassDef:
				walk(s.Body)
			case *parser.If:
				walk(s.Body)
				walk(s.Else)
			case *parser.For:
				walk(s.Body)
				walk(s.Else)
			case *parser.While:
				walk(s.Body)
				walk(s.Else)
			case *parser.With:
				walk(s.Body)
			case *parser.Try:
				walk(s.Body)
				for _, h := range s.Handlers {
					walk(h.Body)
				}
				walk(s.Else)
				walk(s.Finally)
			case *parser.Match:
				for _, c := range s.Cases {
					walk(c.Body)
				}
			}
		}
	}
	walk(body)
}

func b2u(b bool) int {
	if b {
		return 1
	}
	return 0
}

// bigConst is the index of the big integer constant of the decimal digits.
func (u *unit) bigConst(digits string) int {
	i, ok := u.bigs[digits]
	if !ok {
		i = len(u.art.BigInts)
		u.bigs[digits] = i
		u.art.BigInts = append(u.art.BigInts, digits)
	}
	return i
}

// complexConst is the pool value of the constant e.
func (u *unit) complexConst(e *parser.Complex) value.Value {
	b := binary.LittleEndian.AppendUint64(nil, math.Float64bits(e.Re))
	b = binary.LittleEndian.AppendUint64(b, math.Float64bits(e.Im))
	return value.Value{Kind: model.KComplexConst, Payload: uint64(u.str(string(b)))}
}

// zeroArgSuper reports whether e is super() with no arguments that reads the running code's first
// argument and its __class__ cell (the builtin super's zero-argument form, as the Call case compiles
// it), whose method call OpPySuperMethod makes.
func (f *fc) zeroArgSuper(e parser.Expr) bool {
	c, ok := e.(*parser.Call)
	if !ok || len(c.Args) != 0 || len(c.Keywords) != 0 {
		return false
	}
	if n, ok := c.Func.(*parser.Name); !ok || n.Id != "super" {
		return false
	}
	if _, local := f.locals["super"]; local || f.locals == nil || f.u.art.Funcs[f.fi].NumParams == 0 {
		return false
	}
	_, ok = f.frees["__class__"]
	return ok
}

// dictChunk is the most pairs a display builds at once (CPython's STACK_USE_GUIDELINE/2).
const dictChunk = 15

// dictDisplay is compiler_dict: the pairs in runs, a run cut at 17 pairs and at each **, the first
// run built as the display's dict and each later run and each ** merged into it (DICT_UPDATE). A run
// of up to dictChunk pairs is built at once (OpPyBuildDict, BUILD_MAP n); a longer one goes into an
// empty dict a pair at a time (MAP_ADD), each key stored right after its value is evaluated.
func (f *fc) dictDisplay(e *parser.Dict) uint16 {
	d := f.tmp()
	mark := f.next
	have := false
	sub := func(begin, end int) {
		f.next = mark
		s := d
		if have {
			s = f.tmp()
		}
		if n := end - begin; n > dictChunk {
			f.emit(bytecode.OpPyBuildDict, s, f.next, 0)
			for i := begin; i < end; i++ {
				at := f.next
				k := f.expr(e.Keys[i])
				f.emit(bytecode.OpPySetItem, s, k, f.expr(e.Values[i]))
				f.next = at
			}
		} else {
			base := f.next
			for i := begin; i < end; i++ {
				f.exprInto(e.Keys[i], f.tmp())
				f.exprInto(e.Values[i], f.tmp())
			}
			f.emit(bytecode.OpPyBuildDict, s, base, uint16(n))
		}
		if have {
			f.emit(bytecode.OpPyDictUpdate, d, s, 0)
		}
		have = true
		f.next = mark
	}
	elements := 0
	for i := range e.Keys {
		if e.Keys[i] == nil {
			if elements > 0 {
				sub(i-elements, i)
				elements = 0
			}
			if !have {
				f.emit(bytecode.OpPyBuildDict, d, f.next, 0)
				have = true
			}
			f.emit(bytecode.OpPyDictUpdate, d, f.expr(e.Values[i]), 0)
			f.next = mark
		} else if elements*2 > 2*dictChunk {
			sub(i-elements, i+1)
			elements = 0
		} else {
			elements++
		}
	}
	if elements > 0 {
		sub(len(e.Keys)-elements, len(e.Keys))
	}
	if !have {
		f.emit(bytecode.OpPyBuildDict, d, f.next, 0)
	}
	return d
}
