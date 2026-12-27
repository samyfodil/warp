package runtime

import (
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/parser"
)

// The ast module (docs/56 §7.93): _ast's node classes, compile() with PyCF_ONLY_AST (the parser's
// tree as node objects, ast2obj) and compile() of a tree (obj2ast, validated, lowered, compiled).

type astField struct {
	name, typ string
	q         byte // 0, '?' or '*'
}

type astClass struct {
	name, base       string
	fields           []astField // nil: the class sets no _fields of its own
	attributes, none []string
	doc              string
	hasDoc           bool
}

var astMembers []member

func lazyInit3() {
	add := func(name string, id int) { astMembers = append(astMembers, member{name, id}) }
	add("__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		// PyType_GenericNew: an instance of the class, whatever the arguments (__init__ takes them).
		if len(args) == 0 || !isClass(args[0]) {
			return Value{}, raise("TypeError", "AST.__new__(X): X is not a type object")
		}
		newFn, _ := r.lookup(typeValue(tyObject), "__new__")
		return r.call(newFn, args[:1])
	}))
	add("__init__", methodKw("__init__", astInit))
	add("__reduce__", methodFn("__reduce__", func(r *Runtime, args []Value) (Value, error) {
		// ast_type_reduce: the type, no arguments, and the instance dict when there is one.
		cls := r.classOf(args[0])
		d, err := r.getAttr(args[0], "__dict__")
		if err != nil {
			if !r.errIs(err, "AttributeError") {
				return Value{}, err
			}
			empty, err := r.newTuple(nil)
			if err != nil {
				return Value{}, err
			}
			return r.newTuple([]Value{cls, empty})
		}
		empty, err := r.newTuple(nil)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{cls, empty, d})
	}))
	spec("_ast").consts = func(r *Runtime) ([]moduleConst, error) {
		if err := r.astInitTypes(); err != nil {
			return nil, err
		}
		var out []moduleConst
		for _, c := range astClasses {
			out = append(out, moduleConst{c.name, r.hostClasses["ast."+c.name]})
		}
		for _, c := range astConsts {
			out = append(out, moduleConst{c.name, Int(c.v)})
		}
		return out, nil
	}
}

// astInit is ast_type_init: the fields from the positional arguments in _fields order, then the
// keywords, any of which may name an attribute that is not a field.
func astInit(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
	self, pos := args[0], args[1:]
	cls := r.classOf(self)
	var names []Value
	fields, err := r.getAttr(cls, "_fields")
	switch {
	case err == nil:
		if names, err = r.items(fields); err != nil {
			return Value{}, err
		}
	case !r.errIs(err, "AttributeError"):
		return Value{}, err
	}
	if len(pos) > len(names) {
		return Value{}, raise("TypeError", "%s constructor takes at most %d positional argument%s", r.className(cls), len(names), plural(len(names)))
	}
	for i, v := range pos {
		if err := r.setAttrValue(self, names[i], v); err != nil {
			return Value{}, err
		}
	}
	for i, k := range kwn {
		for p, n := range names {
			if s, ok := r.strValue(n); ok && s == k && p < len(pos) {
				return Value{}, raise("TypeError", "%s got multiple values for argument '%s'", r.className(cls), k)
			}
		}
		if err := r.setAttr(self, k, kwv[i]); err != nil {
			return Value{}, err
		}
	}
	return None, nil
}

// setAttrValue is setattr with a name that must be a str.
func (r *Runtime) setAttrValue(obj, name, v Value) error {
	s, ok := r.strValue(name)
	if !ok {
		return raise("TypeError", "attribute name must be string, not '%s'", r.typeName(name))
	}
	return r.setAttr(obj, s, v)
}

// astInitTypes makes the run's node classes once, each over its base, with _fields,
// __match_args__, _attributes, the None defaults and the documentation _ast gives it.
func (r *Runtime) astInitTypes() error {
	if _, ok := r.hostClasses["ast.AST"]; ok {
		return nil
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	for _, c := range astClasses {
		var extra []moduleConst
		if c.fields != nil {
			names := make([]Value, len(c.fields))
			for i, f := range c.fields {
				s, err := r.newStr(f.name)
				if err != nil {
					return err
				}
				names[i] = s
			}
			t, err := r.newTuple(names)
			if err != nil {
				return err
			}
			extra = append(extra, moduleConst{"_fields", t})
			if c.name != "AST" {
				extra = append(extra, moduleConst{"__match_args__", t})
			}
		}
		if c.attributes != nil {
			names := make([]Value, len(c.attributes))
			for i, a := range c.attributes {
				s, err := r.newStr(a)
				if err != nil {
					return err
				}
				names[i] = s
			}
			t, err := r.newTuple(names)
			if err != nil {
				return err
			}
			extra = append(extra, moduleConst{"_attributes", t})
		}
		for _, n := range c.none {
			extra = append(extra, moduleConst{n, None})
		}
		doc := None
		if c.hasDoc {
			s, err := r.newStr(c.doc)
			if err != nil {
				return err
			}
			doc = s
		}
		extra = append(extra, moduleConst{"__doc__", doc})
		var cls Value
		var err error
		if c.base == "" {
			cls, err = r.goClass("ast", c.name, typeValue(tyObject), astMembers, extra...)
		} else {
			cls, err = r.goClass("ast", c.name, r.hostClasses["ast."+c.base], nil, extra...)
		}
		if err != nil {
			return err
		}
		r.forever(cls)
		r.hostClasses["ast."+c.name] = cls
	}
	return nil
}

// isASTNode reports an instance of ast.AST.
func (r *Runtime) isASTNode(v Value) bool {
	cls, ok := r.hostClasses["ast.AST"]
	if !ok || !isInstance(v) {
		return false
	}
	is, err := r.isinstance(v, cls)
	return err == nil && is
}

// astSingle is the shared instance of a context or operator class, as CPython's singletons are.
func (r *Runtime) astSingle(name string) (Value, error) {
	key := "ast:" + name
	if v, ok := r.hostClasses[key]; ok {
		return v, nil
	}
	v, err := r.newObject(r.hostClasses["ast."+name])
	if err != nil {
		return Value{}, err
	}
	r.forever(v)
	r.hostClasses[key] = v
	return v, nil
}

// compileAST is compile() with PyCF_ONLY_AST: the source's tree as node objects.
func (r *Runtime) compileAST(src Value, file string, mode compiler.Mode, funcType bool, opts parser.Options) (Value, error) {
	text, err := r.sourceText(src, "compile", file)
	if err != nil {
		if r.errIs(err, "TypeError") {
			return Value{}, raise("TypeError", "compile() arg 1 must be a string, bytes or AST object")
		}
		return Value{}, err
	}
	if strings.IndexByte(text, 0) >= 0 {
		return Value{}, nullBytesErr()
	}
	if err := r.astInitTypes(); err != nil {
		return Value{}, err
	}
	a := &ast2obj{r: r, lines: parser.NewLines(text)}
	switch {
	case funcType:
		args, ret, perr := parser.ParseFuncType(text, opts)
		if perr != nil {
			return Value{}, r.syntaxErr(perr, file, text, true)
		}
		return a.node("FunctionType", []Value{a.exprs(args, ""), a.expr(ret, "")}, nil)
	case mode == compiler.ModeEval:
		e, perr := parser.ParseExpressionWith(text, opts)
		if perr != nil {
			return Value{}, r.syntaxErr(perr, file, text, true)
		}
		return a.node("Expression", []Value{a.expr(e, "")}, nil)
	}
	m, perr := parser.ParseTree(text, opts)
	if perr != nil {
		return Value{}, r.syntaxErr(perr, file, text, false)
	}
	body := a.stmts(m.Body)
	if a.err != nil {
		return Value{}, a.err
	}
	if mode == compiler.ModeSingle {
		return a.node("Interactive", []Value{body}, nil)
	}
	ignores := make([]Value, len(m.TypeIgnores))
	for i, ti := range m.TypeIgnores {
		ignores[i] = a.obj("TypeIgnore", []Value{Int(int64(ti.Line)), a.str(ti.Tag)}, nil)
	}
	if a.err != nil {
		return Value{}, a.err
	}
	return a.node("Module", []Value{body, a.list(ignores)}, nil)
}

// ast2obj builds node objects from a parser tree. The first error stops it: every later call
// returns a zero Value.
type ast2obj struct {
	r     *Runtime
	lines *parser.Lines
	err   error
}

func (a *ast2obj) fail(err error) Value {
	if a.err == nil {
		a.err = err
	}
	return Value{}
}

// node makes an instance of class name with fields (in _fields order) and, for a node that has
// them, the four position attributes from its span.
func (a *ast2obj) node(name string, fields []Value, at any) (Value, error) {
	v := a.obj(name, fields, at)
	return v, a.err
}

func (a *ast2obj) obj(name string, fields []Value, at any) Value {
	if a.err != nil {
		return Value{}
	}
	r := a.r
	cls := r.hostClasses["ast."+name]
	o, err := r.newObject(cls)
	if err != nil {
		return a.fail(err)
	}
	r.hold(o)
	c := astClassOf(name)
	for i, f := range c.fields {
		if fields[i].Kind == 0 {
			return a.fail(raise("SystemError", "ast2obj: %s.%s unset", name, f.name))
		}
		if err := r.setAttr(o, f.name, fields[i]); err != nil {
			return a.fail(err)
		}
	}
	if at != nil {
		if sp, ok := parser.SpanOf(at); ok {
			l, c := a.lines.At(int(sp.Start))
			el, ec := a.lines.At(int(sp.End))
			for _, kv := range []struct {
				k string
				v int
			}{{"lineno", l}, {"col_offset", c}, {"end_lineno", el}, {"end_col_offset", ec}} {
				if err := r.setAttr(o, kv.k, Int(int64(kv.v))); err != nil {
					return a.fail(err)
				}
			}
		}
	}
	return o
}

var astClassIndex = map[string]int{}

func lazyInit4() {
	for i, c := range astClasses {
		astClassIndex[c.name] = i
	}
}

func astClassOf(name string) *astClass { return &astClasses[astClassIndex[name]] }

func (a *ast2obj) single(name string) Value {
	if a.err != nil {
		return Value{}
	}
	v, err := a.r.astSingle(name)
	if err != nil {
		return a.fail(err)
	}
	return v
}

func (a *ast2obj) str(s string) Value {
	if a.err != nil {
		return Value{}
	}
	v, err := a.r.newStr(s)
	if err != nil {
		return a.fail(err)
	}
	return a.r.held(v)
}

// optStr is an identifier field that may be absent: None for "".
func (a *ast2obj) optStr(s string) Value {
	if s == "" {
		return None
	}
	return a.str(s)
}

func (a *ast2obj) list(vs []Value) Value {
	if a.err != nil {
		return Value{}
	}
	l, err := a.r.newList(vs)
	if err != nil {
		return a.fail(err)
	}
	return a.r.held(l)
}

func (a *ast2obj) stmts(ss []parser.Stmt) Value {
	out := make([]Value, 0, len(ss))
	for _, s := range ss {
		out = append(out, a.stmt(s))
	}
	return a.list(out)
}

func (a *ast2obj) exprs(es []parser.Expr, ctx string) Value {
	out := make([]Value, 0, len(es))
	for _, e := range es {
		out = append(out, a.expr(e, ctx))
	}
	return a.list(out)
}

func (a *ast2obj) optExpr(e parser.Expr, ctx string) Value {
	if e == nil {
		return None
	}
	return a.expr(e, ctx)
}

func (a *ast2obj) names(ns []string) Value {
	out := make([]Value, len(ns))
	for i, n := range ns {
		out[i] = a.str(n)
	}
	return a.list(out)
}

var astBinOps = map[string]string{"+": "Add", "-": "Sub", "*": "Mult", "@": "MatMult", "/": "Div", "%": "Mod",
	"**": "Pow", "<<": "LShift", ">>": "RShift", "|": "BitOr", "^": "BitXor", "&": "BitAnd", "//": "FloorDiv"}

var astUnaryOps = map[string]string{"not": "Not", "-": "USub", "+": "UAdd", "~": "Invert"}

var astCmpOps = map[string]string{"==": "Eq", "!=": "NotEq", "<": "Lt", "<=": "LtE", ">": "Gt", ">=": "GtE",
	"is": "Is", "is not": "IsNot", "in": "In", "not in": "NotIn"}

func (a *ast2obj) stmt(s parser.Stmt) Value {
	switch s := s.(type) {
	case *parser.ExprStmt:
		return a.obj("Expr", []Value{a.expr(s.Value, "")}, s)
	case *parser.Assign:
		return a.obj("Assign", []Value{a.exprs(s.Targets, "Store"), a.expr(s.Value, ""), a.typeComment(s.TypeComment)}, s)
	case *parser.AugAssign:
		return a.obj("AugAssign", []Value{a.expr(s.Target, "Store"), a.single(astBinOps[s.Op]), a.expr(s.Value, "")}, s)
	case *parser.AnnAssign:
		simple := Int(0)
		if s.Simple {
			simple = Int(1)
		}
		return a.obj("AnnAssign", []Value{a.expr(s.Target, "Store"), a.expr(s.Annotation, ""), a.optExpr(s.Value, ""), simple}, s)
	case *parser.Return:
		return a.obj("Return", []Value{a.optExpr(s.Value, "")}, s)
	case *parser.Pass:
		return a.obj("Pass", nil, s)
	case *parser.Break:
		return a.obj("Break", nil, s)
	case *parser.Continue:
		return a.obj("Continue", nil, s)
	case *parser.If:
		return a.obj("If", []Value{a.expr(s.Test, ""), a.stmts(s.Body), a.stmts(s.Else)}, s)
	case *parser.While:
		return a.obj("While", []Value{a.expr(s.Test, ""), a.stmts(s.Body), a.stmts(s.Else)}, s)
	case *parser.For:
		name := "For"
		if s.Async {
			name = "AsyncFor"
		}
		return a.obj(name, []Value{a.expr(s.Target, "Store"), a.expr(s.Iter, ""), a.stmts(s.Body), a.stmts(s.Else), a.typeComment(s.TypeComment)}, s)
	case *parser.FunctionDef:
		name := "FunctionDef"
		if s.Async {
			name = "AsyncFunctionDef"
		}
		return a.obj(name, []Value{a.str(s.Name), a.arguments(s.Args), a.stmts(s.Body), a.exprs(s.Decorators, ""),
			a.optExpr(s.Returns, ""), a.typeComment(s.TypeComment), a.typeParams(s.TypeParams)}, s)
	case *parser.ClassDef:
		return a.obj("ClassDef", []Value{a.str(s.Name), a.exprs(s.Bases, ""), a.keywords(s.Keywords), a.stmts(s.Body),
			a.exprs(s.Decorators, ""), a.typeParams(s.TypeParams)}, s)
	case *parser.TypeAlias:
		return a.obj("TypeAlias", []Value{a.expr(s.Name, "Store"), a.typeParams(s.TypeParams), a.expr(s.Value, "")}, s)
	case *parser.Global:
		return a.obj("Global", []Value{a.names(s.Names)}, s)
	case *parser.Nonlocal:
		return a.obj("Nonlocal", []Value{a.names(s.Names)}, s)
	case *parser.With:
		name := "With"
		if s.Async {
			name = "AsyncWith"
		}
		items := make([]Value, len(s.Items))
		for i, it := range s.Items {
			items[i] = a.obj("withitem", []Value{a.expr(it.Context, ""), a.optExpr(it.Vars, "Store")}, nil)
		}
		return a.obj(name, []Value{a.list(items), a.stmts(s.Body), a.typeComment(s.TypeComment)}, s)
	case *parser.Delete:
		return a.obj("Delete", []Value{a.exprs(s.Targets, "Del")}, s)
	case *parser.Import:
		return a.obj("Import", []Value{a.aliases(s.Names)}, s)
	case *parser.ImportFrom:
		return a.obj("ImportFrom", []Value{a.optStr(s.Module), a.aliases(s.Names), Int(int64(s.Level))}, s)
	case *parser.Match:
		cases := make([]Value, len(s.Cases))
		for i, c := range s.Cases {
			cases[i] = a.obj("match_case", []Value{a.pattern(c.Pattern), a.optExpr(c.Guard, ""), a.stmts(c.Body)}, nil)
		}
		return a.obj("Match", []Value{a.expr(s.Subject, ""), a.list(cases)}, s)
	case *parser.Try:
		name := "Try"
		if s.Star {
			name = "TryStar"
		}
		handlers := make([]Value, len(s.Handlers))
		for i, h := range s.Handlers {
			handlers[i] = a.obj("ExceptHandler", []Value{a.optExpr(h.Type, ""), a.optStr(h.Name), a.stmts(h.Body)}, h)
		}
		return a.obj(name, []Value{a.stmts(s.Body), a.list(handlers), a.stmts(s.Else), a.stmts(s.Finally)}, s)
	case *parser.Raise:
		return a.obj("Raise", []Value{a.optExpr(s.Exc, ""), a.optExpr(s.Cause, "")}, s)
	case *parser.Assert:
		return a.obj("Assert", []Value{a.expr(s.Test, ""), a.optExpr(s.Msg, "")}, s)
	}
	return a.fail(raise("SystemError", "ast2obj: unexpected statement %T", s))
}

func (a *ast2obj) aliases(as []parser.Alias) Value {
	out := make([]Value, len(as))
	for i := range as {
		out[i] = a.obj("alias", []Value{a.str(as[i].Name), a.optStr(as[i].AsName)}, &as[i])
	}
	return a.list(out)
}

func (a *ast2obj) keywords(ks []*parser.Keyword) Value {
	out := make([]Value, len(ks))
	for i, k := range ks {
		out[i] = a.obj("keyword", []Value{a.optStr(k.Arg), a.expr(k.Value, "")}, k)
	}
	return a.list(out)
}

func (a *ast2obj) typeParams(tps []*parser.TypeParam) Value {
	out := make([]Value, len(tps))
	for i, tp := range tps {
		switch tp.Kind {
		case '*':
			out[i] = a.obj("TypeVarTuple", []Value{a.str(tp.Src)}, tp)
		case '%':
			out[i] = a.obj("ParamSpec", []Value{a.str(tp.Src)}, tp)
		default:
			out[i] = a.obj("TypeVar", []Value{a.str(tp.Src), a.optExpr(tp.Bound, "")}, tp)
		}
	}
	return a.list(out)
}

// typeComment is a node's type_comment: None without one.
func (a *ast2obj) typeComment(tc string) Value {
	if tc == "" {
		return None
	}
	return a.str(tc)
}

// arguments is ast.arguments; each parameter an ast.arg spanning its name and annotation.
func (a *ast2obj) arguments(args *parser.Arguments) Value {
	if args == nil {
		args = &parser.Arguments{}
	}
	ann := map[string]parser.Expr{}
	for _, an := range args.Annotations {
		ann[an.Name] = an.Ann
	}
	arg := func(name string) Value {
		sp := args.Spans[name]
		tc, ok := args.TypeComments[name]
		tcv := None
		if ok {
			tcv = a.str(tc)
		}
		return a.obj("arg", []Value{a.str(name), a.optExpr(ann[name], ""), tcv}, &sp)
	}
	list := func(names []string) Value {
		out := make([]Value, len(names))
		for i, n := range names {
			out[i] = arg(n)
		}
		return a.list(out)
	}
	opt := func(name string) Value {
		if name == "" {
			return None
		}
		return arg(name)
	}
	kwDefaults := make([]Value, len(args.KwDefaults))
	for i, d := range args.KwDefaults {
		kwDefaults[i] = a.optExpr(d, "")
	}
	return a.obj("arguments", []Value{list(args.PosOnly), list(args.Args), opt(args.VarArg), list(args.KwOnly),
		a.list(kwDefaults), opt(args.KwArg), a.exprs(args.Defaults, "")}, nil)
}

func (a *ast2obj) comprehensions(gens []*parser.Comprehension) Value {
	out := make([]Value, len(gens))
	for i, g := range gens {
		async := Int(0)
		if g.Async {
			async = Int(1)
		}
		out[i] = a.obj("comprehension", []Value{a.expr(g.Target, "Store"), a.expr(g.Iter, ""), a.exprs(g.Ifs, ""), async}, nil)
	}
	return a.list(out)
}

// ctxOf is the context instance for ctx ("" is Load).
func (a *ast2obj) ctxOf(ctx string) Value {
	if ctx == "" {
		ctx = "Load"
	}
	return a.single(ctx)
}

func (a *ast2obj) constant(v Value, e parser.Expr, kind Value) Value {
	if a.err != nil {
		return Value{}
	}
	return a.obj("Constant", []Value{a.r.held(v), kind}, e)
}

func (a *ast2obj) expr(e parser.Expr, ctx string) Value {
	r := a.r
	switch e := e.(type) {
	case *parser.Name:
		return a.obj("Name", []Value{a.str(e.Id), a.ctxOf(ctx)}, e)
	case *parser.Int:
		var v Value
		switch {
		case e.Big != nil:
			b, err := r.newBig(e.Big)
			if err != nil {
				return a.fail(err)
			}
			v = b
		default:
			b, err := r.newBig(big.NewInt(e.V))
			if err != nil {
				return a.fail(err)
			}
			v = b
		}
		return a.constant(v, e, None)
	case *parser.Float:
		return a.constant(Float(e.V), e, None)
	case *parser.Imag:
		c, err := r.newComplex(cplx{0, e.V})
		if err != nil {
			return a.fail(err)
		}
		return a.constant(c, e, None)
	case *parser.Str:
		kind := None
		if e.U {
			kind = a.str("u")
		}
		return a.constant(a.str(e.S), e, kind)
	case *parser.Bytes:
		b, err := r.newBytes(e.S)
		if err != nil {
			return a.fail(err)
		}
		return a.constant(b, e, None)
	case *parser.Const:
		v := map[string]Value{"None": None, "True": Bool(true), "False": Bool(false), "Ellipsis": {Kind: model.KEllipsis, Payload: 0}}[e.V]
		return a.constant(v, e, None)
	case *parser.BinOp:
		return a.obj("BinOp", []Value{a.expr(e.Left, ""), a.single(astBinOps[e.Op]), a.expr(e.Right, "")}, e)
	case *parser.UnaryOp:
		return a.obj("UnaryOp", []Value{a.single(astUnaryOps[e.Op]), a.expr(e.Operand, "")}, e)
	case *parser.BoolOp:
		op := "And"
		if e.Op == "or" {
			op = "Or"
		}
		return a.obj("BoolOp", []Value{a.single(op), a.exprs(e.Values, "")}, e)
	case *parser.Compare:
		ops := make([]Value, len(e.Ops))
		for i, o := range e.Ops {
			ops[i] = a.single(astCmpOps[o])
		}
		return a.obj("Compare", []Value{a.expr(e.Left, ""), a.list(ops), a.exprs(e.Comparators, "")}, e)
	case *parser.IfExp:
		return a.obj("IfExp", []Value{a.expr(e.Test, ""), a.expr(e.Body, ""), a.expr(e.Else, "")}, e)
	case *parser.Call:
		return a.obj("Call", []Value{a.expr(e.Func, ""), a.exprs(e.Args, ""), a.keywords(e.Keywords)}, e)
	case *parser.Lambda:
		return a.obj("Lambda", []Value{a.arguments(e.Args), a.expr(e.Body, "")}, e)
	case *parser.Await:
		return a.obj("Await", []Value{a.expr(e.Value, "")}, e)
	case *parser.Yield:
		return a.obj("Yield", []Value{a.optExpr(e.Value, "")}, e)
	case *parser.YieldFrom:
		return a.obj("YieldFrom", []Value{a.expr(e.Value, "")}, e)
	case *parser.NamedExpr:
		return a.obj("NamedExpr", []Value{a.expr(e.Target, "Store"), a.expr(e.Value, "")}, e)
	case *parser.JoinedStr:
		return a.obj("JoinedStr", []Value{a.exprs(e.Values, "")}, e)
	case *parser.FormattedValue:
		conv := Int(-1)
		if e.Conv != 0 {
			conv = Int(int64(e.Conv))
		}
		spec := None
		if js := e.Spec; js != nil {
			// CPython's spec ends in an empty constant after a trailing replacement field.
			if n := len(js.Values); n > 0 {
				if _, ok := js.Values[n-1].(*parser.FormattedValue); ok {
					c := *js
					c.Values = append(js.Values[:n:n], &parser.Str{At: js.At, Span: parser.Span{Start: js.End, End: js.End}})
					js = &c
				}
			}
			spec = a.expr(js, "")
		}
		return a.obj("FormattedValue", []Value{a.expr(e.Value, ""), conv, spec}, e)
	case *parser.Starred:
		return a.obj("Starred", []Value{a.expr(e.Value, ctx), a.ctxOf(ctx)}, e)
	case *parser.Attribute:
		return a.obj("Attribute", []Value{a.expr(e.Value, ""), a.str(e.Attr), a.ctxOf(ctx)}, e)
	case *parser.Subscript:
		return a.obj("Subscript", []Value{a.expr(e.Value, ""), a.expr(e.Index, ""), a.ctxOf(ctx)}, e)
	case *parser.List:
		return a.obj("List", []Value{a.exprs(e.Elts, ctx), a.ctxOf(ctx)}, e)
	case *parser.Tuple:
		return a.obj("Tuple", []Value{a.exprs(e.Elts, ctx), a.ctxOf(ctx)}, e)
	case *parser.Set:
		return a.obj("Set", []Value{a.exprs(e.Elts, "")}, e)
	case *parser.Dict:
		keys := make([]Value, len(e.Keys))
		for i, k := range e.Keys {
			keys[i] = a.optExpr(k, "")
		}
		return a.obj("Dict", []Value{a.list(keys), a.exprs(e.Values, "")}, e)
	case *parser.ListComp:
		return a.obj("ListComp", []Value{a.expr(e.Elt, ""), a.comprehensions(e.Generators)}, e)
	case *parser.SetComp:
		return a.obj("SetComp", []Value{a.expr(e.Elt, ""), a.comprehensions(e.Generators)}, e)
	case *parser.GeneratorExp:
		return a.obj("GeneratorExp", []Value{a.expr(e.Elt, ""), a.comprehensions(e.Generators)}, e)
	case *parser.DictComp:
		return a.obj("DictComp", []Value{a.expr(e.Key, ""), a.expr(e.Value, ""), a.comprehensions(e.Generators)}, e)
	case *parser.Slice:
		return a.obj("Slice", []Value{a.optExpr(e.Lower, ""), a.optExpr(e.Upper, ""), a.optExpr(e.Step, "")}, e)
	}
	return a.fail(raise("SystemError", "ast2obj: unexpected expression %T", e))
}

func (a *ast2obj) patterns(ps []parser.Pattern) Value {
	out := make([]Value, len(ps))
	for i, p := range ps {
		out[i] = a.pattern(p)
	}
	return a.list(out)
}

func (a *ast2obj) pattern(p parser.Pattern) Value {
	switch p := p.(type) {
	case *parser.MatchValue:
		return a.obj("MatchValue", []Value{a.expr(p.Value, "")}, p)
	case *parser.MatchSingleton:
		v := map[string]Value{"None": None, "True": Bool(true), "False": Bool(false)}[p.Value]
		return a.obj("MatchSingleton", []Value{v}, p)
	case *parser.MatchSequence:
		return a.obj("MatchSequence", []Value{a.patterns(p.Patterns)}, p)
	case *parser.MatchMapping:
		return a.obj("MatchMapping", []Value{a.exprs(p.Keys, ""), a.patterns(p.Patterns), a.optStr(p.Rest)}, p)
	case *parser.MatchClass:
		return a.obj("MatchClass", []Value{a.expr(p.Cls, ""), a.patterns(p.Patterns), a.names(p.KwdAttrs), a.patterns(p.KwdPatterns)}, p)
	case *parser.MatchStar:
		return a.obj("MatchStar", []Value{a.optStr(p.Name)}, p)
	case *parser.MatchAs:
		pat := None
		if p.Pattern != nil {
			pat = a.pattern(p.Pattern)
		}
		return a.obj("MatchAs", []Value{pat, a.optStr(p.Name)}, p)
	case *parser.MatchOr:
		return a.obj("MatchOr", []Value{a.patterns(p.Patterns)}, p)
	}
	return a.fail(raise("SystemError", "ast2obj: unexpected pattern %T", p))
}

func init() { lazyInits = append(lazyInits, lazyInit3, lazyInit4) }
