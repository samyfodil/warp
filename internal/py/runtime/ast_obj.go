package runtime

import (
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/value"
)

// compile() of a tree (docs/56 §7.93): obj2ast reads the node objects into anodes as Python-ast.c
// does, with its errors; validate is Python/ast.c's PyAST_Validate over them; build makes the parser
// tree, which is lowered and compiled like source.

// anode is a node read from its object: its class, its fields in _fields order (an *anode, a
// []any of nodes, identifiers or nil, a string identifier, a Value constant or object, an int, or
// nil for an absent optional field), and its position attributes.
type anode struct {
	cls    string
	f      []any
	pos    [4]int
	hasPos bool
}

func (n *anode) field(name string) any {
	for i, f := range astClassOf(n.cls).fields {
		if f.name == name {
			return n.f[i]
		}
	}
	return nil
}

func (n *anode) node(name string) *anode {
	v, _ := n.field(name).(*anode)
	return v
}

func (n *anode) list(name string) []any {
	v, _ := n.field(name).([]any)
	return v
}

func (n *anode) ident(name string) (string, bool) {
	v, ok := n.field(name).(string)
	return v, ok
}

// astSum is each abstract node class's constructors, in definition order.
var astSum = map[string][]string{}

func lazyInit5() {
	for _, c := range astClasses {
		if c.base != "" && c.base != "AST" || c.base == "AST" && c.fields != nil && len(c.fields) == 0 && c.attributes != nil {
			astSum[c.base] = append(astSum[c.base], c.name)
		}
	}
	for _, c := range astClasses {
		if c.base != "AST" {
			continue
		}
		// A product type (arguments, arg, ...) has fields of its own and no constructors.
		if len(astSum[c.name]) == 0 {
			delete(astSum, c.name)
		}
	}
	delete(astSum, "AST")
}

// compileFromAST is compile() of a tree: it must be the mode's node class.
func (r *Runtime) compileFromAST(src Value, file string, mode compiler.Mode, optimize int) (Value, error) {
	want := map[compiler.Mode]string{compiler.ModeExec: "Module", compiler.ModeEval: "Expression", compiler.ModeSingle: "Interactive"}[mode]
	if is, err := r.isinstance(src, r.hostClasses["ast."+want]); err != nil || !is {
		if err != nil {
			return Value{}, err
		}
		return Value{}, raise("TypeError", "expected %s node, got %s", want, r.className(r.classOf(src)))
	}
	o := &obj2ast{r: r}
	root, err := o.read("mod", src)
	if err != nil {
		return Value{}, err
	}
	mod := root.(*anode)
	v := &astValidator{r: r}
	if err := v.mod(mod); err != nil {
		return Value{}, err
	}
	b := &astBuilder{r: r}
	var m *parser.Module
	switch mod.cls {
	case "Expression":
		e := b.expr(mod.node("body"))
		m = &parser.Module{Body: []parser.Stmt{&parser.Return{At: e.Line(), Value: e}}}
	default:
		m = &parser.Module{Body: b.stmts(mod.list("body"))}
		lmode := parser.LowerExec
		if mod.cls == "Interactive" {
			lmode = parser.LowerSingle
		}
		if _, err := parser.Lower(m, lmode); err != nil {
			return Value{}, r.syntaxErr(err, file, "", false)
		}
	}
	u, err := r.compileTree(m, file, mode, optimize, b.live)
	if err != nil {
		return Value{}, err
	}
	return r.codeObject(u.base)
}

type obj2ast struct{ r *Runtime }

// read is obj2ast_<typ>: a builtin type's value, or a node of an abstract or product class.
func (o *obj2ast) read(typ string, obj Value) (any, error) {
	r := o.r
	switch typ {
	case "identifier":
		if obj == None {
			return nil, nil
		}
		if obj.Kind != value.KindString {
			return nil, raise("TypeError", "AST identifier must be of type str")
		}
		s, _ := r.strValue(obj)
		return s, nil
	case "string":
		if obj.Kind != value.KindString && obj.Kind != model.KBytes {
			return nil, raise("TypeError", "AST string must be of type str")
		}
		if obj == None {
			return nil, nil
		}
		return obj, nil
	case "int":
		if !isIntLike(obj) {
			b, ok := r.baseOf(obj)
			if !ok || !isIntLike(b) {
				return nil, raise("ValueError", "invalid integer value: %s", r.repr(obj))
			}
			obj = b
		}
		n, err := r.clinicInt(obj)
		if err != nil {
			return nil, err
		}
		return n, nil
	case "constant":
		return obj, nil
	case "object":
		if obj == None {
			return nil, nil
		}
		return obj, nil
	}
	if obj == None {
		return nil, nil
	}
	ctors, sum := astSum[typ]
	c := astClassOf(typ)
	var pos [4]int
	hasPos := false
	if attrs := c.attributes; len(attrs) > 0 {
		hasPos = true
		for i, a := range attrs {
			v, ok, err := o.attr(obj, a)
			if err != nil {
				return nil, err
			}
			optional := i >= 2 && contains(c.none, a)
			switch {
			case !ok && !optional, ok && v == None && !optional && i < 2:
				if !ok {
					return nil, raise("TypeError", "required field \"%s\" missing from %s", a, typ)
				}
				fallthrough
			case ok && (v != None || !optional):
				if err := r.enterC(" while traversing '" + typ + "' node"); err != nil {
					return nil, err
				}
				n, err := o.read("int", v)
				r.leaveC()
				if err != nil {
					return nil, err
				}
				pos[i] = n.(int)
			default:
				pos[i] = pos[i-2] // end_lineno and end_col_offset default to the start
			}
		}
	}
	if !sum {
		n, err := o.fields(typ, obj)
		if n != nil {
			n.pos, n.hasPos = pos, hasPos
		}
		return n, err
	}
	for _, ctor := range ctors {
		is, err := r.isinstance(obj, r.hostClasses["ast."+ctor])
		if err != nil {
			return nil, err
		}
		if !is {
			continue
		}
		n, err := o.fields(ctor, obj)
		if n != nil {
			n.pos, n.hasPos = pos, hasPos
		}
		return n, err
	}
	return nil, raise("TypeError", "expected some sort of %s, but got %s", typ, r.repr(obj))
}

func contains(xs []string, x string) bool {
	for _, s := range xs {
		if s == x {
			return true
		}
	}
	return false
}

// attr is a field or attribute of obj, false when it has none.
func (o *obj2ast) attr(obj Value, name string) (Value, bool, error) {
	v, err := o.r.getAttr(obj, name)
	if err != nil {
		if o.r.errIs(err, "AttributeError") {
			return Value{}, false, nil
		}
		return Value{}, false, err
	}
	return v, true, nil
}

// fields reads class cls's fields from obj, then makes the checks of its constructor function
// (_PyAST_<cls>): a required field that read as None.
func (o *obj2ast) fields(cls string, obj Value) (*anode, error) {
	r := o.r
	c := astClassOf(cls)
	n := &anode{cls: cls, f: make([]any, len(c.fields))}
	traverse := " while traversing '" + cls + "' node"
	for i, f := range c.fields {
		v, ok, err := o.attr(obj, f.name)
		if err != nil {
			return nil, err
		}
		switch f.q {
		case '*':
			if !ok {
				n.f[i] = []any{}
				continue
			}
			if v.Kind != model.KList && !r.isListInstance(v) {
				return nil, raise("TypeError", "%s field \"%s\" must be a list, not a %s", cls, f.name, r.className(r.classOf(v)))
			}
			list := r.unwrap(v)
			ref := mem.Ref(list.Payload)
			size := r.listLen(ref)
			out := make([]any, size)
			for k := 0; k < size; k++ {
				item := r.listAt(ref, k)
				if err := r.enterC(traverse); err != nil {
					return nil, err
				}
				x, err := o.read(f.typ, item)
				r.leaveC()
				if err != nil {
					return nil, err
				}
				if r.listLen(ref) != size {
					return nil, raise("RuntimeError", "%s field \"%s\" changed size during iteration", cls, f.name)
				}
				out[k] = x
			}
			n.f[i] = out
		case '?':
			if !ok || v == None && f.typ != "constant" {
				if f.typ == "int" {
					n.f[i] = 0 // ImportFrom's level
				}
				continue
			}
			if err := r.enterC(traverse); err != nil {
				return nil, err
			}
			x, err := o.read(f.typ, v)
			r.leaveC()
			if err != nil {
				return nil, err
			}
			n.f[i] = x
		default:
			if !ok {
				return nil, raise("TypeError", "required field \"%s\" missing from %s", f.name, cls)
			}
			if err := r.enterC(traverse); err != nil {
				return nil, err
			}
			x, err := o.read(f.typ, v)
			r.leaveC()
			if err != nil {
				return nil, err
			}
			n.f[i] = x
		}
	}
	for i, f := range c.fields {
		if f.q == 0 && f.typ != "int" && n.f[i] == nil {
			return nil, raise("ValueError", "field '%s' is required for %s", f.name, cls)
		}
	}
	return n, nil
}

// isListInstance reports an instance of a list subclass.
func (r *Runtime) isListInstance(v Value) bool {
	b, ok := r.baseOf(v)
	return ok && b.Kind == model.KList
}

// astValidator is Python/ast.c's validator, its checks and errors in its order.
type astValidator struct {
	r     *Runtime
	depth int
}

func (v *astValidator) enter() error {
	return v.r.enterC(" during compilation")
}

func (v *astValidator) mod(m *anode) error {
	switch m.cls {
	case "Module", "Interactive":
		return v.stmts(m.list("body"))
	case "Expression":
		return v.expr(m.node("body"), "Load")
	case "FunctionType":
		if err := v.exprs(m.list("argtypes"), "Load", false); err != nil {
			return err
		}
		return v.expr(m.node("returns"), "Load")
	}
	return raise("SystemError", "impossible module node")
}

func (v *astValidator) positions(n *anode) error {
	l, c, el, ec := n.pos[0], n.pos[1], n.pos[2], n.pos[3]
	switch {
	case l > el:
		return raise("ValueError", "AST node line range (%d, %d) is not valid", l, el)
	case l < 0 && el != l || c < 0 && c != ec:
		return raise("ValueError", "AST node column range (%d, %d) for line range (%d, %d) is not valid", c, ec, l, el)
	case l == el && c > ec:
		return raise("ValueError", "line %d, column %d-%d is not a valid range", l, c, ec)
	}
	return nil
}

func validateName(name string) error {
	for _, f := range []string{"None", "True", "False"} {
		if name == f {
			return raise("ValueError", "identifier field can't represent '%s' constant", f)
		}
	}
	return nil
}

func (v *astValidator) nonempty(seq []any, what, owner string) error {
	if len(seq) == 0 {
		return raise("ValueError", "empty %s on %s", what, owner)
	}
	return nil
}

func (v *astValidator) stmts(seq []any) error {
	for _, s := range seq {
		n, _ := s.(*anode)
		if n == nil {
			return raise("ValueError", "None disallowed in statement list")
		}
		if err := v.stmt(n); err != nil {
			return err
		}
	}
	return nil
}

func (v *astValidator) exprs(seq []any, ctx string, nullOK bool) error {
	for _, e := range seq {
		n, _ := e.(*anode)
		if n == nil {
			if !nullOK {
				return raise("ValueError", "None disallowed in expression list")
			}
			continue
		}
		if err := v.expr(n, ctx); err != nil {
			return err
		}
	}
	return nil
}

func (v *astValidator) body(seq []any, owner string) error {
	if err := v.nonempty(seq, "body", owner); err != nil {
		return err
	}
	return v.stmts(seq)
}

func (v *astValidator) optExpr(n *anode, ctx string) error {
	if n == nil {
		return nil
	}
	return v.expr(n, ctx)
}

func (v *astValidator) arguments(a *anode) error {
	args := func(seq []any) error {
		for _, x := range seq {
			arg := x.(*anode)
			if err := v.positions(arg); err != nil {
				return err
			}
			if err := v.optExpr(arg.node("annotation"), "Load"); err != nil {
				return err
			}
		}
		return nil
	}
	if err := args(a.list("posonlyargs")); err != nil {
		return err
	}
	if err := args(a.list("args")); err != nil {
		return err
	}
	if va := a.node("vararg"); va != nil {
		if err := v.optExpr(va.node("annotation"), "Load"); err != nil {
			return err
		}
	}
	if err := args(a.list("kwonlyargs")); err != nil {
		return err
	}
	if ka := a.node("kwarg"); ka != nil {
		if err := v.optExpr(ka.node("annotation"), "Load"); err != nil {
			return err
		}
	}
	if len(a.list("defaults")) > len(a.list("posonlyargs"))+len(a.list("args")) {
		return raise("ValueError", "more positional defaults than args on arguments")
	}
	if len(a.list("kw_defaults")) != len(a.list("kwonlyargs")) {
		return raise("ValueError", "length of kwonlyargs is not the same as kw_defaults on arguments")
	}
	if err := v.exprs(a.list("defaults"), "Load", false); err != nil {
		return err
	}
	return v.exprs(a.list("kw_defaults"), "Load", true)
}

func (v *astValidator) keywords(seq []any) error {
	for _, k := range seq {
		if err := v.expr(k.(*anode).node("value"), "Load"); err != nil {
			return err
		}
	}
	return nil
}

func (v *astValidator) comprehension(gens []any) error {
	if len(gens) == 0 {
		return raise("ValueError", "comprehension with no generators")
	}
	for _, g := range gens {
		c := g.(*anode)
		if err := v.expr(c.node("target"), "Store"); err != nil {
			return err
		}
		if err := v.expr(c.node("iter"), "Load"); err != nil {
			return err
		}
		if err := v.exprs(c.list("ifs"), "Load", false); err != nil {
			return err
		}
	}
	return nil
}

func (v *astValidator) constant(c Value) error {
	r := v.r
	switch {
	case c == None || c.Kind == model.KEllipsis:
		return nil
	case c.Kind == model.KInt || c.Kind == value.KindBigInt || c.Kind == model.KFloat || c.Kind == model.KComplex ||
		c.Kind == model.KBool || c.Kind == value.KindString || c.Kind == model.KBytes:
		return nil
	case c.Kind == model.KTuple || c.Kind == model.KFrozenSet:
		if err := v.enter(); err != nil {
			return raise("RecursionError", "maximum recursion depth exceeded during compilation")
		}
		defer v.r.leaveC()
		items, err := r.items(c)
		if err != nil {
			return err
		}
		for _, it := range items {
			if err := v.constant(it); err != nil {
				return err
			}
		}
		return nil
	}
	return raise("TypeError", "got an invalid type in Constant: %s", r.className(r.classOf(c)))
}

func (v *astValidator) expr(e *anode, ctx string) error {
	if err := v.positions(e); err != nil {
		return err
	}
	if err := v.enter(); err != nil {
		return raise("RecursionError", "maximum recursion depth exceeded during compilation")
	}
	defer v.r.leaveC()
	actual := ""
	switch e.cls {
	case "Attribute", "Subscript", "Starred", "List", "Tuple":
		actual = e.node("ctx").cls
	case "Name":
		id, _ := e.ident("id")
		if err := validateName(id); err != nil {
			return err
		}
		actual = e.node("ctx").cls
	default:
		if ctx != "Load" {
			return raise("ValueError", "expression which can't be assigned to in %s context", ctx)
		}
	}
	if actual != "" && actual != ctx {
		return raise("ValueError", "expression must have %s context but has %s instead", ctx, actual)
	}
	switch e.cls {
	case "BoolOp":
		if len(e.list("values")) < 2 {
			return raise("ValueError", "BoolOp with less than 2 values")
		}
		return v.exprs(e.list("values"), "Load", false)
	case "BinOp":
		if err := v.expr(e.node("left"), "Load"); err != nil {
			return err
		}
		return v.expr(e.node("right"), "Load")
	case "UnaryOp":
		return v.expr(e.node("operand"), "Load")
	case "Lambda":
		if err := v.arguments(e.node("args")); err != nil {
			return err
		}
		return v.expr(e.node("body"), "Load")
	case "IfExp":
		for _, f := range []string{"test", "body", "orelse"} {
			if err := v.expr(e.node(f), "Load"); err != nil {
				return err
			}
		}
		return nil
	case "Dict":
		if len(e.list("keys")) != len(e.list("values")) {
			return raise("ValueError", "Dict doesn't have the same number of keys as values")
		}
		if err := v.exprs(e.list("keys"), "Load", true); err != nil {
			return err
		}
		return v.exprs(e.list("values"), "Load", false)
	case "Set":
		return v.exprs(e.list("elts"), "Load", false)
	case "ListComp", "SetComp", "GeneratorExp":
		if err := v.comprehension(e.list("generators")); err != nil {
			return err
		}
		return v.expr(e.node("elt"), "Load")
	case "DictComp":
		if err := v.comprehension(e.list("generators")); err != nil {
			return err
		}
		if err := v.expr(e.node("key"), "Load"); err != nil {
			return err
		}
		return v.expr(e.node("value"), "Load")
	case "Yield":
		return v.optExpr(e.node("value"), "Load")
	case "YieldFrom", "Await":
		return v.expr(e.node("value"), "Load")
	case "Compare":
		if len(e.list("comparators")) == 0 {
			return raise("ValueError", "Compare with no comparators")
		}
		if len(e.list("comparators")) != len(e.list("ops")) {
			return raise("ValueError", "Compare has a different number of comparators and operands")
		}
		if err := v.exprs(e.list("comparators"), "Load", false); err != nil {
			return err
		}
		return v.expr(e.node("left"), "Load")
	case "Call":
		if err := v.expr(e.node("func"), "Load"); err != nil {
			return err
		}
		if err := v.exprs(e.list("args"), "Load", false); err != nil {
			return err
		}
		return v.keywords(e.list("keywords"))
	case "Constant":
		c, _ := e.field("value").(Value)
		return v.constant(c)
	case "JoinedStr":
		return v.exprs(e.list("values"), "Load", false)
	case "FormattedValue":
		if err := v.expr(e.node("value"), "Load"); err != nil {
			return err
		}
		return v.optExpr(e.node("format_spec"), "Load")
	case "Attribute":
		return v.expr(e.node("value"), "Load")
	case "Subscript":
		if err := v.expr(e.node("slice"), "Load"); err != nil {
			return err
		}
		return v.expr(e.node("value"), "Load")
	case "Starred":
		return v.expr(e.node("value"), ctx)
	case "Slice":
		for _, f := range []string{"lower", "upper", "step"} {
			if err := v.optExpr(e.node(f), "Load"); err != nil {
				return err
			}
		}
		return nil
	case "List", "Tuple":
		return v.exprs(e.list("elts"), ctx, false)
	case "NamedExpr":
		if e.node("target").cls != "Name" {
			return raise("TypeError", "NamedExpr target must be a Name")
		}
		return v.expr(e.node("value"), "Load")
	case "Name":
		return nil
	}
	return raise("SystemError", "unexpected expression")
}

func constIs(e *anode, kinds ...uint64) bool {
	c, _ := e.field("value").(Value)
	for _, k := range kinds {
		if c.Kind == k {
			return true
		}
	}
	return false
}

func literalNegative(e *anode, real, imag bool) bool {
	if e.node("op").cls != "USub" {
		return false
	}
	op := e.node("operand")
	if op.cls != "Constant" {
		return false
	}
	return literalNumber(op, real, imag)
}

func literalNumber(e *anode, real, imag bool) bool {
	return real && constIs(e, model.KFloat, model.KInt, value.KindBigInt) || imag && constIs(e, model.KComplex)
}

func literalComplex(e *anode) bool {
	if op := e.node("op").cls; op != "Add" && op != "Sub" {
		return false
	}
	left, right := e.node("left"), e.node("right")
	switch left.cls {
	case "Constant":
		if !literalNumber(left, true, false) {
			return false
		}
	case "UnaryOp":
		if !literalNegative(left, true, false) {
			return false
		}
	default:
		return false
	}
	return right.cls == "Constant" && literalNumber(right, false, true)
}

func (v *astValidator) matchValue(e *anode) error {
	if err := v.expr(e, "Load"); err != nil {
		return err
	}
	switch e.cls {
	case "Constant":
		if constIs(e, model.KInt, value.KindBigInt, model.KFloat, model.KBytes, model.KComplex, value.KindString) {
			return nil
		}
		return raise("ValueError", "unexpected constant inside of a literal pattern")
	case "Attribute", "JoinedStr":
		return nil
	case "UnaryOp":
		if literalNegative(e, true, true) {
			return nil
		}
	case "BinOp":
		if literalComplex(e) {
			return nil
		}
	}
	return raise("ValueError", "patterns may only match literals and attribute lookups")
}

func validateCapture(name string) error {
	if name == "_" {
		return raise("ValueError", "can't capture name '_' in patterns")
	}
	return validateName(name)
}

func (v *astValidator) patterns(seq []any, starOK bool) error {
	for _, p := range seq {
		if err := v.pattern(p.(*anode), starOK); err != nil {
			return err
		}
	}
	return nil
}

func (v *astValidator) pattern(p *anode, starOK bool) error {
	if err := v.positions(p); err != nil {
		return err
	}
	if err := v.enter(); err != nil {
		return raise("RecursionError", "maximum recursion depth exceeded during compilation")
	}
	defer v.r.leaveC()
	switch p.cls {
	case "MatchValue":
		return v.matchValue(p.node("value"))
	case "MatchSingleton":
		c, _ := p.field("value").(Value)
		if c != None && c.Kind != model.KBool {
			return raise("ValueError", "MatchSingleton can only contain True, False and None")
		}
		return nil
	case "MatchSequence":
		return v.patterns(p.list("patterns"), true)
	case "MatchMapping":
		keys := p.list("keys")
		if len(keys) != len(p.list("patterns")) {
			return raise("ValueError", "MatchMapping doesn't have the same number of keys as patterns")
		}
		if rest, ok := p.ident("rest"); ok {
			if err := validateCapture(rest); err != nil {
				return err
			}
		}
		for _, k := range keys {
			key := k.(*anode)
			if key.cls == "Constant" {
				if c, _ := key.field("value").(Value); c == None || c.Kind == model.KBool {
					continue
				}
			}
			if err := v.matchValue(key); err != nil {
				return err
			}
		}
		return v.patterns(p.list("patterns"), false)
	case "MatchClass":
		if len(p.list("kwd_attrs")) != len(p.list("kwd_patterns")) {
			return raise("ValueError", "MatchClass doesn't have the same number of keyword attributes as patterns")
		}
		if err := v.expr(p.node("cls"), "Load"); err != nil {
			return err
		}
		for cls := p.node("cls"); cls.cls != "Name"; cls = cls.node("value") {
			if cls.cls != "Attribute" {
				return raise("ValueError", "MatchClass cls field can only contain Name or Attribute nodes.")
			}
		}
		for _, a := range p.list("kwd_attrs") {
			if err := validateName(a.(string)); err != nil {
				return err
			}
		}
		if err := v.patterns(p.list("patterns"), false); err != nil {
			return err
		}
		return v.patterns(p.list("kwd_patterns"), false)
	case "MatchStar":
		if !starOK {
			return raise("ValueError", "can't use MatchStar here")
		}
		if name, ok := p.ident("name"); ok {
			return validateCapture(name)
		}
		return nil
	case "MatchAs":
		name, hasName := p.ident("name")
		if hasName {
			if err := validateCapture(name); err != nil {
				return err
			}
		}
		switch {
		case p.node("pattern") == nil:
			return nil
		case !hasName:
			return raise("ValueError", "MatchAs must specify a target name if a pattern is given")
		}
		return v.pattern(p.node("pattern"), false)
	case "MatchOr":
		if len(p.list("patterns")) < 2 {
			return raise("ValueError", "MatchOr requires at least 2 patterns")
		}
		return v.patterns(p.list("patterns"), false)
	}
	return raise("SystemError", "unexpected pattern")
}

func (v *astValidator) typeParams(seq []any) error {
	for _, t := range seq {
		tp, _ := t.(*anode)
		if tp == nil {
			continue
		}
		if err := v.positions(tp); err != nil {
			return err
		}
		name, _ := tp.ident("name")
		if err := validateName(name); err != nil {
			return err
		}
		if tp.cls == "TypeVar" {
			if err := v.optExpr(tp.node("bound"), "Load"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *astValidator) withItems(s *anode) error {
	if err := v.nonempty(s.list("items"), "items", s.cls); err != nil {
		return err
	}
	for _, it := range s.list("items") {
		item := it.(*anode)
		if err := v.expr(item.node("context_expr"), "Load"); err != nil {
			return err
		}
		if err := v.optExpr(item.node("optional_vars"), "Store"); err != nil {
			return err
		}
	}
	return v.body(s.list("body"), s.cls)
}

func (v *astValidator) stmt(s *anode) error {
	if err := v.positions(s); err != nil {
		return err
	}
	if err := v.enter(); err != nil {
		return raise("RecursionError", "maximum recursion depth exceeded during compilation")
	}
	defer v.r.leaveC()
	switch s.cls {
	case "FunctionDef", "AsyncFunctionDef":
		if err := v.body(s.list("body"), s.cls); err != nil {
			return err
		}
		if err := v.typeParams(s.list("type_params")); err != nil {
			return err
		}
		if err := v.arguments(s.node("args")); err != nil {
			return err
		}
		if err := v.exprs(s.list("decorator_list"), "Load", false); err != nil {
			return err
		}
		return v.optExpr(s.node("returns"), "Load")
	case "ClassDef":
		if err := v.body(s.list("body"), "ClassDef"); err != nil {
			return err
		}
		if err := v.typeParams(s.list("type_params")); err != nil {
			return err
		}
		if err := v.exprs(s.list("bases"), "Load", false); err != nil {
			return err
		}
		if err := v.keywords(s.list("keywords")); err != nil {
			return err
		}
		return v.exprs(s.list("decorator_list"), "Load", false)
	case "Return":
		return v.optExpr(s.node("value"), "Load")
	case "Delete":
		if err := v.nonempty(s.list("targets"), "targets", "Delete"); err != nil {
			return err
		}
		return v.exprs(s.list("targets"), "Del", false)
	case "Assign":
		if err := v.nonempty(s.list("targets"), "targets", "Assign"); err != nil {
			return err
		}
		if err := v.exprs(s.list("targets"), "Store", false); err != nil {
			return err
		}
		return v.expr(s.node("value"), "Load")
	case "AugAssign":
		if err := v.expr(s.node("target"), "Store"); err != nil {
			return err
		}
		return v.expr(s.node("value"), "Load")
	case "AnnAssign":
		if s.node("target").cls != "Name" && s.field("simple").(int) != 0 {
			return raise("TypeError", "AnnAssign with simple non-Name target")
		}
		if err := v.expr(s.node("target"), "Store"); err != nil {
			return err
		}
		if err := v.optExpr(s.node("value"), "Load"); err != nil {
			return err
		}
		return v.expr(s.node("annotation"), "Load")
	case "TypeAlias":
		if s.node("name").cls != "Name" {
			return raise("TypeError", "TypeAlias with non-Name name")
		}
		if err := v.expr(s.node("name"), "Store"); err != nil {
			return err
		}
		if err := v.typeParams(s.list("type_params")); err != nil {
			return err
		}
		return v.expr(s.node("value"), "Load")
	case "For", "AsyncFor":
		if err := v.expr(s.node("target"), "Store"); err != nil {
			return err
		}
		if err := v.expr(s.node("iter"), "Load"); err != nil {
			return err
		}
		if err := v.body(s.list("body"), s.cls); err != nil {
			return err
		}
		return v.stmts(s.list("orelse"))
	case "While", "If":
		if err := v.expr(s.node("test"), "Load"); err != nil {
			return err
		}
		if err := v.body(s.list("body"), s.cls); err != nil {
			return err
		}
		return v.stmts(s.list("orelse"))
	case "With", "AsyncWith":
		return v.withItems(s)
	case "Match":
		if err := v.expr(s.node("subject"), "Load"); err != nil {
			return err
		}
		if err := v.nonempty(s.list("cases"), "cases", "Match"); err != nil {
			return err
		}
		for _, c := range s.list("cases") {
			m := c.(*anode)
			if err := v.pattern(m.node("pattern"), false); err != nil {
				return err
			}
			if err := v.optExpr(m.node("guard"), "Load"); err != nil {
				return err
			}
			if err := v.body(m.list("body"), "match_case"); err != nil {
				return err
			}
		}
		return nil
	case "Raise":
		if exc := s.node("exc"); exc != nil {
			if err := v.expr(exc, "Load"); err != nil {
				return err
			}
			return v.optExpr(s.node("cause"), "Load")
		}
		if s.node("cause") != nil {
			return raise("ValueError", "Raise with cause but no exception")
		}
		return nil
	case "Try", "TryStar":
		if err := v.body(s.list("body"), s.cls); err != nil {
			return err
		}
		handlers, final, orelse := s.list("handlers"), s.list("finalbody"), s.list("orelse")
		if len(handlers) == 0 && len(final) == 0 {
			return raise("ValueError", "%s has neither except handlers nor finalbody", s.cls)
		}
		if len(handlers) == 0 && len(orelse) > 0 {
			return raise("ValueError", "%s has orelse but no except handlers", s.cls)
		}
		for _, x := range handlers {
			h := x.(*anode)
			if s.cls == "Try" {
				if err := v.positions(h); err != nil {
					return err
				}
			}
			if err := v.optExpr(h.node("type"), "Load"); err != nil {
				return err
			}
			if err := v.body(h.list("body"), "ExceptHandler"); err != nil {
				return err
			}
		}
		if err := v.stmts(final); err != nil {
			return err
		}
		return v.stmts(orelse)
	case "Assert":
		if err := v.expr(s.node("test"), "Load"); err != nil {
			return err
		}
		return v.optExpr(s.node("msg"), "Load")
	case "Import":
		return v.nonempty(s.list("names"), "names", "Import")
	case "ImportFrom":
		if s.field("level").(int) < 0 {
			return raise("ValueError", "Negative ImportFrom level")
		}
		return v.nonempty(s.list("names"), "names", "ImportFrom")
	case "Global", "Nonlocal":
		return v.nonempty(s.list("names"), "names", s.cls)
	case "Expr":
		return v.expr(s.node("value"), "Load")
	case "Pass", "Break", "Continue":
		return nil
	}
	return raise("SystemError", "unexpected statement")
}

// astBuilder makes the parser tree of a validated anode tree; each node's line is its lineno and
// its span its column offsets plus one, the offsets an error reports. live collects the constant
// objects the code keeps as they are.
type astBuilder struct {
	r    *Runtime
	live []Value
}

// keep is the Live index of constant object c.
func (b *astBuilder) keep(c Value) int32 {
	b.live = append(b.live, c)
	return int32(len(b.live))
}

func spanned[N any](n N, a *anode) N {
	if s, ok := any(n).(interface{ SetSpan(int32, int32) }); ok {
		s.SetSpan(int32(a.pos[1]+1), int32(a.pos[3]+1))
	}
	return n
}

func (b *astBuilder) stmt(s *anode) parser.Stmt {
	return spanned(b.stmtNode(s), s)
}

// constKeepsIdentity reports whether merge_consts_recursive keeps constant c as it is: a tuple
// remakes itself when an item does, and a non-empty frozenset always does.
func (r *Runtime) constKeepsIdentity(c Value) bool {
	if c.Kind != model.KTuple && c.Kind != model.KFrozenSet {
		return true
	}
	items, _ := r.items(c)
	if c.Kind == model.KFrozenSet {
		return len(items) == 0
	}
	for _, it := range items {
		if !r.constKeepsIdentity(it) {
			return false
		}
	}
	return true
}

func (b *astBuilder) expr(e *anode) parser.Expr {
	return spanned(b.exprNode(e), e)
}

var astOpStrings = func() map[string]string {
	m := map[string]string{}
	for _, t := range []map[string]string{astBinOps, astUnaryOps, astCmpOps} {
		for k, v := range t {
			m[v] = k
		}
	}
	return m
}()

func (b *astBuilder) stmts(seq []any) []parser.Stmt {
	out := make([]parser.Stmt, 0, len(seq))
	for _, s := range seq {
		out = append(out, b.stmt(s.(*anode)))
	}
	return out
}

func (b *astBuilder) exprs(seq []any) []parser.Expr {
	out := make([]parser.Expr, len(seq))
	for i, e := range seq {
		if n, _ := e.(*anode); n != nil {
			out[i] = b.expr(n)
		}
	}
	return out
}

func (b *astBuilder) optExpr(n *anode) parser.Expr {
	if n == nil {
		return nil
	}
	return b.expr(n)
}

func identOr(n *anode, field string) string {
	s, _ := n.ident(field)
	return s
}

func identList(seq []any) []string {
	out := make([]string, len(seq))
	for i, x := range seq {
		out[i], _ = x.(string)
	}
	return out
}

func (b *astBuilder) arguments(n *anode) *parser.Arguments {
	a := &parser.Arguments{}
	names := func(seq []any) []string {
		out := make([]string, len(seq))
		for i, x := range seq {
			arg := x.(*anode)
			out[i] = identOr(arg, "arg")
			if ann := arg.node("annotation"); ann != nil {
				a.Annotations = append(a.Annotations, parser.ArgAnnotation{Name: out[i], Ann: b.expr(ann)})
			}
		}
		return out
	}
	a.PosOnly = names(n.list("posonlyargs"))
	a.Args = names(n.list("args"))
	if va := n.node("vararg"); va != nil {
		a.VarArg = names([]any{va})[0]
	}
	a.KwOnly = names(n.list("kwonlyargs"))
	if ka := n.node("kwarg"); ka != nil {
		a.KwArg = names([]any{ka})[0]
	}
	a.KwDefaults = b.exprs(n.list("kw_defaults"))
	a.Defaults = b.exprs(n.list("defaults"))
	return a
}

func (b *astBuilder) keywords(seq []any) []*parser.Keyword {
	out := make([]*parser.Keyword, len(seq))
	for i, x := range seq {
		k := x.(*anode)
		out[i] = &parser.Keyword{Arg: identOr(k, "arg"), Value: b.expr(k.node("value"))}
	}
	return out
}

func (b *astBuilder) aliases(seq []any) []parser.Alias {
	out := make([]parser.Alias, len(seq))
	for i, x := range seq {
		a := x.(*anode)
		out[i] = parser.Alias{Name: identOr(a, "name"), AsName: identOr(a, "asname"), Span: parser.Span{Start: int32(a.pos[1] + 1), End: int32(a.pos[3] + 1)}}
	}
	return out
}

func (b *astBuilder) typeParams(seq []any) []*parser.TypeParam {
	out := make([]*parser.TypeParam, 0, len(seq))
	for _, x := range seq {
		t, _ := x.(*anode)
		if t == nil {
			continue
		}
		name := identOr(t, "name")
		tp := &parser.TypeParam{At: parser.Pos(t.pos[0]), Name: name, Src: name}
		switch t.cls {
		case "TypeVarTuple":
			tp.Kind = '*'
		case "ParamSpec":
			tp.Kind = '%'
		default:
			tp.Bound = b.optExpr(t.node("bound"))
		}
		out = append(out, tp)
	}
	return out
}

func (b *astBuilder) stmtNode(s *anode) parser.Stmt {
	at := parser.Pos(s.pos[0])
	switch s.cls {
	case "Expr":
		return &parser.ExprStmt{At: at, Value: b.expr(s.node("value"))}
	case "Assign":
		return &parser.Assign{At: at, Targets: b.exprs(s.list("targets")), Value: b.expr(s.node("value"))}
	case "AugAssign":
		return &parser.AugAssign{At: at, Target: b.expr(s.node("target")), Op: astOpStrings[s.node("op").cls], Value: b.expr(s.node("value"))}
	case "AnnAssign":
		return &parser.AnnAssign{At: at, Target: b.expr(s.node("target")), Annotation: b.expr(s.node("annotation")),
			Value: b.optExpr(s.node("value")), Simple: s.field("simple").(int) != 0}
	case "Return":
		return &parser.Return{At: at, Value: b.optExpr(s.node("value"))}
	case "Pass":
		return &parser.Pass{At: at}
	case "Break":
		return &parser.Break{At: at}
	case "Continue":
		return &parser.Continue{At: at}
	case "If":
		return &parser.If{At: at, Test: b.expr(s.node("test")), Body: b.stmts(s.list("body")), Else: b.stmts(s.list("orelse"))}
	case "While":
		return &parser.While{At: at, Test: b.expr(s.node("test")), Body: b.stmts(s.list("body")), Else: b.stmts(s.list("orelse"))}
	case "For", "AsyncFor":
		return &parser.For{At: at, Target: b.expr(s.node("target")), Iter: b.expr(s.node("iter")),
			Body: b.stmts(s.list("body")), Else: b.stmts(s.list("orelse")), Async: s.cls == "AsyncFor"}
	case "FunctionDef", "AsyncFunctionDef":
		return &parser.FunctionDef{At: at, Name: identOr(s, "name"), Args: b.arguments(s.node("args")), Body: b.stmts(s.list("body")),
			Decorators: b.exprs(s.list("decorator_list")), Async: s.cls == "AsyncFunctionDef", Returns: b.optExpr(s.node("returns")),
			TypeParams: b.typeParams(s.list("type_params"))}
	case "ClassDef":
		return &parser.ClassDef{At: at, Name: identOr(s, "name"), Bases: b.exprs(s.list("bases")), Keywords: b.keywords(s.list("keywords")),
			Body: b.stmts(s.list("body")), Decorators: b.exprs(s.list("decorator_list")), TypeParams: b.typeParams(s.list("type_params"))}
	case "TypeAlias":
		return &parser.TypeAlias{At: at, Name: b.expr(s.node("name")).(*parser.Name), TypeParams: b.typeParams(s.list("type_params")),
			Value: b.expr(s.node("value"))}
	case "Global":
		return &parser.Global{At: at, Names: identList(s.list("names"))}
	case "Nonlocal":
		return &parser.Nonlocal{At: at, Names: identList(s.list("names"))}
	case "With", "AsyncWith":
		var items []parser.WithItem
		for _, x := range s.list("items") {
			it := x.(*anode)
			items = append(items, parser.WithItem{Context: b.expr(it.node("context_expr")), Vars: b.optExpr(it.node("optional_vars"))})
		}
		return &parser.With{At: at, Items: items, Body: b.stmts(s.list("body")), Async: s.cls == "AsyncWith"}
	case "Delete":
		return &parser.Delete{At: at, Targets: b.exprs(s.list("targets"))}
	case "Import":
		return &parser.Import{At: at, Names: b.aliases(s.list("names"))}
	case "ImportFrom":
		return &parser.ImportFrom{At: at, Module: identOr(s, "module"), Names: b.aliases(s.list("names")), Level: s.field("level").(int)}
	case "Match":
		m := &parser.Match{At: at, Subject: b.expr(s.node("subject"))}
		for _, x := range s.list("cases") {
			c := x.(*anode)
			m.Cases = append(m.Cases, &parser.MatchCase{Pattern: b.pattern(c.node("pattern")), Guard: b.optExpr(c.node("guard")), Body: b.stmts(c.list("body"))})
		}
		return m
	case "Try", "TryStar":
		t := &parser.Try{At: at, Body: b.stmts(s.list("body")), Else: b.stmts(s.list("orelse")), Finally: b.stmts(s.list("finalbody")), Star: s.cls == "TryStar"}
		for _, x := range s.list("handlers") {
			h := x.(*anode)
			t.Handlers = append(t.Handlers, &parser.ExceptHandler{At: parser.Pos(h.pos[0]), Type: b.optExpr(h.node("type")), Name: identOr(h, "name"), Body: b.stmts(h.list("body"))})
		}
		return t
	case "Raise":
		return &parser.Raise{At: at, Exc: b.optExpr(s.node("exc")), Cause: b.optExpr(s.node("cause"))}
	case "Assert":
		return &parser.Assert{At: at, Test: b.expr(s.node("test")), Msg: b.optExpr(s.node("msg"))}
	}
	return &parser.Pass{At: at}
}

// constant is a Constant's value as the parser tree holds it: a literal, a tuple of literals, a
// complex constant, or a frozenset built from its items.
func (b *astBuilder) constant(c Value, kind any, at parser.Pos) parser.Expr {
	r := b.r
	switch c.Kind {
	case model.KNone:
		return &parser.Const{At: at, V: "None"}
	case model.KEllipsis:
		return &parser.Const{At: at, V: "Ellipsis"}
	case model.KBool:
		if c.Payload != 0 {
			return &parser.Const{At: at, V: "True"}
		}
		return &parser.Const{At: at, V: "False"}
	case model.KInt, value.KindBigInt:
		n := r.bigOf(c)
		lit := &parser.Int{At: at, Big: n}
		if n.IsInt64() {
			lit = &parser.Int{At: at, V: n.Int64()}
		}
		if c.Kind == value.KindBigInt {
			lit.Live = b.keep(c)
		}
		return lit
	case model.KFloat:
		return &parser.Float{At: at, V: math.Float64frombits(c.Payload)}
	case model.KComplex:
		z := r.cplxOf(c)
		if z.re == 0 && !math.Signbit(z.re) {
			return &parser.Imag{At: at, V: z.im, Live: b.keep(c)}
		}
		return &parser.Complex{At: at, Re: z.re, Im: z.im, Live: b.keep(c)}
	case value.KindString:
		s, _ := r.strValue(c)
		u := false
		if k, ok := kind.(Value); ok {
			ks, _ := r.strValue(k)
			u = strings.HasPrefix(ks, "u")
		}
		return &parser.Str{At: at, S: s, U: u, Live: b.keep(c)}
	case model.KBytes:
		return &parser.Bytes{At: at, S: r.bytesOf(c), Live: b.keep(c)}
	case model.KTuple, model.KFrozenSet:
		items, _ := r.items(c)
		elts := make([]parser.Expr, len(items))
		for i, it := range items {
			elts[i] = b.constant(it, nil, at)
		}
		if c.Kind == model.KTuple {
			tu := &parser.Tuple{At: at, Elts: elts}
			if r.constKeepsIdentity(c) {
				tu.Live = b.keep(c)
			}
			return tu
		}
		if len(items) == 0 {
			// merge_consts_recursive keeps an empty frozenset as it is.
			return &parser.Const{At: at, Live: b.keep(c)}
		}
		return &parser.Intrinsic{At: at, Which: bytecode.PyIntrFrozenSet, Args: []parser.Expr{&parser.Set{At: at, Elts: elts}}}
	}
	return &parser.Const{At: at, V: "None"}
}

func (b *astBuilder) exprNode(e *anode) parser.Expr {
	at := parser.Pos(e.pos[0])
	switch e.cls {
	case "Name":
		return &parser.Name{At: at, Id: identOr(e, "id")}
	case "Constant":
		c, _ := e.field("value").(Value)
		return b.constant(c, e.field("kind"), at)
	case "BinOp":
		return &parser.BinOp{At: at, Op: astOpStrings[e.node("op").cls], Left: b.expr(e.node("left")), Right: b.expr(e.node("right"))}
	case "UnaryOp":
		return &parser.UnaryOp{At: at, Op: astOpStrings[e.node("op").cls], Operand: b.expr(e.node("operand"))}
	case "BoolOp":
		op := "and"
		if e.node("op").cls == "Or" {
			op = "or"
		}
		return &parser.BoolOp{At: at, Op: op, Values: b.exprs(e.list("values"))}
	case "Compare":
		c := &parser.Compare{At: at, Left: b.expr(e.node("left")), Comparators: b.exprs(e.list("comparators"))}
		for _, o := range e.list("ops") {
			c.Ops = append(c.Ops, astOpStrings[o.(*anode).cls])
		}
		return c
	case "IfExp":
		return &parser.IfExp{At: at, Test: b.expr(e.node("test")), Body: b.expr(e.node("body")), Else: b.expr(e.node("orelse"))}
	case "Call":
		return &parser.Call{At: at, Func: b.expr(e.node("func")), Args: b.exprs(e.list("args")), Keywords: b.keywords(e.list("keywords"))}
	case "Lambda":
		return &parser.Lambda{At: at, Args: b.arguments(e.node("args")), Body: b.expr(e.node("body"))}
	case "Await":
		return &parser.Await{At: at, Value: b.expr(e.node("value"))}
	case "Yield":
		return &parser.Yield{At: at, Value: b.optExpr(e.node("value"))}
	case "YieldFrom":
		return &parser.YieldFrom{At: at, Value: b.expr(e.node("value"))}
	case "NamedExpr":
		return &parser.NamedExpr{At: at, Target: b.expr(e.node("target")).(*parser.Name), Value: b.expr(e.node("value"))}
	case "JoinedStr":
		return &parser.JoinedStr{At: at, Values: b.exprs(e.list("values"))}
	case "FormattedValue":
		fv := &parser.FormattedValue{At: at, Value: b.expr(e.node("value"))}
		if c := e.field("conversion").(int); c > 0 {
			fv.Conv = byte(c)
		}
		if spec := e.node("format_spec"); spec != nil {
			if js, ok := b.expr(spec).(*parser.JoinedStr); ok {
				fv.Spec = js
			} else {
				fv.Spec = &parser.JoinedStr{At: at, Values: []parser.Expr{b.expr(spec)}}
			}
		}
		return fv
	case "Starred":
		return &parser.Starred{At: at, Value: b.expr(e.node("value"))}
	case "Attribute":
		return &parser.Attribute{At: at, Value: b.expr(e.node("value")), Attr: identOr(e, "attr")}
	case "Subscript":
		return &parser.Subscript{At: at, Value: b.expr(e.node("value")), Index: b.expr(e.node("slice"))}
	case "List":
		return &parser.List{At: at, Elts: b.exprs(e.list("elts"))}
	case "Tuple":
		return &parser.Tuple{At: at, Elts: b.exprs(e.list("elts"))}
	case "Set":
		return &parser.Set{At: at, Elts: b.exprs(e.list("elts"))}
	case "Dict":
		return &parser.Dict{At: at, Keys: b.exprs(e.list("keys")), Values: b.exprs(e.list("values"))}
	case "ListComp":
		return &parser.ListComp{At: at, Elt: b.expr(e.node("elt")), Generators: b.comprehensions(e.list("generators"))}
	case "SetComp":
		return &parser.SetComp{At: at, Elt: b.expr(e.node("elt")), Generators: b.comprehensions(e.list("generators"))}
	case "GeneratorExp":
		return &parser.GeneratorExp{At: at, Elt: b.expr(e.node("elt")), Generators: b.comprehensions(e.list("generators"))}
	case "DictComp":
		return &parser.DictComp{At: at, Key: b.expr(e.node("key")), Value: b.expr(e.node("value")), Generators: b.comprehensions(e.list("generators"))}
	case "Slice":
		return &parser.Slice{At: at, Lower: b.optExpr(e.node("lower")), Upper: b.optExpr(e.node("upper")), Step: b.optExpr(e.node("step"))}
	}
	return &parser.Const{At: at, V: "None"}
}

func (b *astBuilder) comprehensions(seq []any) []*parser.Comprehension {
	out := make([]*parser.Comprehension, len(seq))
	for i, x := range seq {
		c := x.(*anode)
		out[i] = &parser.Comprehension{Target: b.expr(c.node("target")), Iter: b.expr(c.node("iter")), Ifs: b.exprs(c.list("ifs")),
			Async: c.field("is_async").(int) != 0}
	}
	return out
}

func (b *astBuilder) patterns(seq []any) []parser.Pattern {
	out := make([]parser.Pattern, len(seq))
	for i, x := range seq {
		out[i] = b.pattern(x.(*anode))
	}
	return out
}

func (b *astBuilder) pattern(p *anode) parser.Pattern {
	at := parser.Pos(p.pos[0])
	switch p.cls {
	case "MatchValue":
		return &parser.MatchValue{At: at, Value: b.expr(p.node("value"))}
	case "MatchSingleton":
		c, _ := p.field("value").(Value)
		v := "None"
		if c.Kind == model.KBool {
			v = map[bool]string{true: "True", false: "False"}[c.Payload != 0]
		}
		return &parser.MatchSingleton{At: at, Value: v}
	case "MatchSequence":
		return &parser.MatchSequence{At: at, Patterns: b.patterns(p.list("patterns"))}
	case "MatchMapping":
		return &parser.MatchMapping{At: at, Keys: b.exprs(p.list("keys")), Patterns: b.patterns(p.list("patterns")), Rest: identOr(p, "rest")}
	case "MatchClass":
		return &parser.MatchClass{At: at, Cls: b.expr(p.node("cls")), Patterns: b.patterns(p.list("patterns")),
			KwdAttrs: identList(p.list("kwd_attrs")), KwdPatterns: b.patterns(p.list("kwd_patterns"))}
	case "MatchStar":
		return &parser.MatchStar{At: at, Name: identOr(p, "name")}
	case "MatchAs":
		var pat parser.Pattern
		if sub := p.node("pattern"); sub != nil {
			pat = b.pattern(sub)
		}
		return &parser.MatchAs{At: at, Pattern: pat, Name: identOr(p, "name")}
	case "MatchOr":
		return &parser.MatchOr{At: at, Patterns: b.patterns(p.list("patterns"))}
	}
	return &parser.MatchAs{At: at}
}

func init() { lazyInits = append(lazyInits, lazyInit5) }
