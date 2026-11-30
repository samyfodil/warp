package compiler

import (
	"slices"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/value"
)

// PEP 695 (docs/56 §7.48): a generic def, a generic class and a type statement lower to annotation
// scopes, CPython's: functions the compiler makes (parser.AnnScope), whose locals are the type
// parameters and which, in a class body, read every other name from a snapshot of the class
// namespace first. The lowering is made once per node, by the scope walk, and the compiler
// compiles what it made.

// The names an annotation scope binds, none of which a program can spell.
const (
	typeParamsName  = ".type_params"
	genericBaseName = ".generic_base"
	classDictName   = ".classdict"
)

func nameAt(at parser.Pos, id string) *parser.Name { return &parser.Name{At: at, Id: id} }

func strAt(at parser.Pos, s string) parser.Expr { return &parser.Str{At: at, S: s} }

// typeParamStmts creates each type parameter, binding it in the scope, and binds .type_params.
func typeParamStmts(tps []*parser.TypeParam, inClass bool) []parser.Stmt {
	for _, tp := range tps {
		forbidDebug(tp.Name, tp, false)
	}
	var out []parser.Stmt
	names := make([]parser.Expr, len(tps))
	for i, tp := range tps {
		var v parser.Expr
		switch tp.Kind {
		case '*':
			v = &parser.Intrinsic{At: tp.At, Which: bytecode.PyIntrTypeVarTuple, Args: []parser.Expr{strAt(tp.At, tp.Src)}}
		case '%':
			v = &parser.Intrinsic{At: tp.At, Which: bytecode.PyIntrParamSpec, Args: []parser.Expr{strAt(tp.At, tp.Src)}}
		default:
			bound, constraints := parser.Expr(&parser.Const{At: tp.At, V: "None"}), parser.Expr(&parser.Const{At: tp.At, V: "None"})
			if tp.Bound != nil {
				// Evaluated lazily, in an annotation scope of its own.
				lazy := &parser.AnnScope{At: tp.At, Name: tp.Src, Body: []parser.Stmt{&parser.Return{At: tp.At, Value: tp.Bound}}, InClass: inClass}
				if _, ok := tp.Bound.(*parser.Tuple); ok {
					constraints = lazy
				} else {
					bound = lazy
				}
			}
			v = &parser.Intrinsic{At: tp.At, Which: bytecode.PyIntrTypeVar, Args: []parser.Expr{strAt(tp.At, tp.Src), bound, constraints}}
		}
		out = append(out, &parser.Assign{At: tp.At, Targets: []parser.Expr{nameAt(tp.At, tp.Name)}, Value: v})
		names[i] = nameAt(tp.At, tp.Name)
	}
	at := tps[0].At
	return append(out, &parser.Assign{At: at, Targets: []parser.Expr{nameAt(at, typeParamsName)}, Value: &parser.Tuple{At: at, Elts: names}})
}

// scopeParams adds .classdict to an annotation scope in a class body: the namespace snapshot, the
// first argument it is called with.
func scopeParams(s *parser.AnnScope) *parser.AnnScope {
	if s.InClass && s.Called {
		s.Params = append([]string{classDictName}, s.Params...)
	}
	return s
}

// lowerDef is a generic def's annotation scope: it creates the type parameters, defines the
// function (its defaults, evaluated outside, passed in) and sets its __type_params__.
func lowerDef(d *parser.FunctionDef, inClass bool) *parser.AnnScope {
	if d.Lowered != nil {
		return d.Lowered.(*parser.AnnScope)
	}
	s := &parser.AnnScope{At: d.At, Name: "<generic parameters of " + d.Name + ">", Called: true, InClass: inClass}
	inner := *d
	inner.TypeParams, inner.Decorators, inner.Lowered = nil, nil, nil
	args := *d.Args
	args.Defaults = make([]parser.Expr, len(d.Args.Defaults))
	args.KwDefaults = make([]parser.Expr, len(d.Args.KwDefaults))
	pass := func(e parser.Expr) parser.Expr {
		p := ".defaults" + strconv.Itoa(len(s.Params))
		s.Params = append(s.Params, p)
		s.Args = append(s.Args, e)
		return nameAt(d.At, p)
	}
	for i, e := range d.Args.Defaults {
		args.Defaults[i] = pass(e)
	}
	for i, e := range d.Args.KwDefaults {
		if e != nil {
			args.KwDefaults[i] = pass(e)
		}
	}
	inner.Args = &args
	bind := d.BindName()
	s.Body = append(typeParamStmts(d.TypeParams, inClass),
		&inner,
		&parser.Assign{At: d.At, Targets: []parser.Expr{&parser.Attribute{At: d.At, Value: nameAt(d.At, bind), Attr: "__type_params__"}}, Value: nameAt(d.At, typeParamsName)},
		&parser.Return{At: d.At, Value: nameAt(d.At, bind)})
	d.Lowered = scopeParams(s)
	return s
}

// lowerClass is a generic class's annotation scope: it creates the type parameters, then the class,
// with Generic[*params] after its bases and __type_params__ in its namespace.
func lowerClass(d *parser.ClassDef, inClass bool) *parser.AnnScope {
	if d.Lowered != nil {
		return d.Lowered.(*parser.AnnScope)
	}
	s := &parser.AnnScope{At: d.At, Name: "<generic parameters of " + d.Name + ">", Called: true, InClass: inClass}
	inner := *d
	inner.TypeParams, inner.Decorators, inner.Lowered = nil, nil, nil
	inner.Bases = append(append([]parser.Expr(nil), d.Bases...), nameAt(d.At, genericBaseName))
	setParams := &parser.Assign{At: d.At, Targets: []parser.Expr{nameAt(d.At, "__type_params__")}, Value: nameAt(d.At, typeParamsName)}
	// After __module__ and __qualname__, which the class body stores first.
	inner.Body = append([]parser.Stmt{setParams}, d.Body...)
	s.Body = append(typeParamStmts(d.TypeParams, inClass),
		&parser.Assign{At: d.At, Targets: []parser.Expr{nameAt(d.At, genericBaseName)},
			Value: &parser.Intrinsic{At: d.At, Which: bytecode.PyIntrSubscriptGeneric, Args: []parser.Expr{nameAt(d.At, typeParamsName)}}},
		&inner,
		&parser.Return{At: d.At, Value: nameAt(d.At, d.BindName())})
	d.Lowered = scopeParams(s)
	return s
}

// lowerAlias is a type statement's value: a TypeAliasType whose value an annotation scope computes
// lazily, inside the annotation scope that creates its type parameters when it has some.
func lowerAlias(t *parser.TypeAlias, inClass bool) parser.Expr {
	if t.Lowered != nil {
		return t.Lowered
	}
	at := t.At
	src := t.Name.Id
	if t.Name.Src != "" {
		src = t.Name.Src
	}
	value := &parser.AnnScope{At: at, Name: src, Body: []parser.Stmt{&parser.Return{At: at, Value: t.Value}}, InClass: inClass}
	params := parser.Expr(&parser.Tuple{At: at})
	if len(t.TypeParams) > 0 {
		params = nameAt(at, typeParamsName)
	}
	alias := &parser.Intrinsic{At: at, Which: bytecode.PyIntrTypeAlias, Args: []parser.Expr{strAt(at, src), params, value}}
	if len(t.TypeParams) == 0 && !inClass {
		t.Lowered = alias
		return alias
	}
	// In a class body, a scope around it holds the namespace snapshot the value scope reads.
	var body []parser.Stmt
	if len(t.TypeParams) > 0 {
		body = typeParamStmts(t.TypeParams, inClass)
	}
	s := &parser.AnnScope{At: at, Name: "<generic parameters of " + src + ">", Called: true, InClass: inClass,
		Body: append(body, &parser.Return{At: at, Value: alias})}
	t.Lowered = scopeParams(s)
	return s
}

// annScope compiles an annotation scope into dst: the function, or, for one called at once, its
// result, called with the class namespace snapshot first when it is in a class body.
func (f *fc) annScope(a *parser.AnnScope, dst uint16) {
	child := f.u.newFunc(f.nestedName(a.Name), &parser.Arguments{Args: a.Params}, a.Body, f.u.scopes[a])
	child.annParent = f
	child.u.art.Funcs[child.fi].Upvalues = f.upvalues(child)
	child.prologue()
	child.block(a.Body)
	child.ret(nil)
	child.finish()
	mark := f.next
	fn := f.makeFunc(child, &parser.Arguments{})
	if !a.Called {
		f.emit(bytecode.OpMov, dst, fn, 0)
		f.next = mark
		return
	}
	base := f.tmp()
	f.emit(bytecode.OpMov, base, fn, 0)
	argc := uint16(0)
	if a.InClass {
		f.classSnapshot(f.tmp())
		argc++
	}
	for _, e := range a.Args {
		f.exprInto(e, f.tmp())
		argc++
	}
	f.emit(bytecode.OpPyCall, dst, base, argc)
	f.next = mark
}

// classSnapshot builds, in a class body, a dict of the names it has bound so far: what an
// annotation scope in it reads first.
func (f *fc) classSnapshot(dst uint16) {
	if f.ns {
		f.emit(bytecode.OpPyClassNS, dst, 0, 0)
		return
	}
	mark := f.next
	names := make([]string, 0, len(f.locals))
	for n := range f.locals {
		if !strings.HasPrefix(n, ".") {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	base := f.next
	for _, n := range names {
		k := f.tmp()
		f.loadConst(k, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(n))})
		f.emit(bytecode.OpMov, f.tmp(), f.locals[n], 0)
	}
	f.emit(bytecode.OpPyNamespace, dst, base, uint16(len(names)))
	f.next = mark
}

// classDictLoad reads name e in an annotation scope of a class body: from the class namespace
// snapshot when it has the name, else as the scope would otherwise read it (CPython's
// LOAD_FROM_DICT_OR_GLOBALS and LOAD_FROM_DICT_OR_DEREF).
func (f *fc) classDictLoad(e *parser.Name, dst uint16) {
	mark := f.next
	cd, key, has := f.tmp(), f.tmp(), f.tmp()
	f.exprInto(nameAt(e.At, classDictName), cd)
	f.loadConst(key, value.Value{Kind: value.KindStringConst, Payload: uint64(f.u.str(e.Id))})
	f.emit(bytecode.OpPyContains, has, key, cd)
	miss := f.emitJump(bytecode.OpPyJumpIfFalse, 0, has, 0)
	f.emit(bytecode.OpPyGetItem, dst, cd, key)
	done := f.emitJump(bytecode.OpJump, 0, 0, 0)
	f.patch(miss)
	f.next = mark
	f.annClass = false
	f.exprInto(e, dst)
	f.annClass = true
	f.patch(done)
}
