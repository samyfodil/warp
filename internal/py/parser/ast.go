// Package parser reads Python source into an AST: an indentation-aware tokenizer and a recursive
// descent parser over the Python 3 grammar (docs/56 §7). It parses more than the compiler lowers; the
// compiler names what it refuses.
package parser

import (
	"math/big"
	"sort"
)

// Pos is a 1-based source line.
type Pos int

// NoLocation is the line of code lowering adds that CPython runs with no location at all, where
// the frame's f_lineno is None; a lowered statement at 0 instead takes the line of the code before.
const NoLocation Pos = -1

type Node interface{ Line() Pos }

type Stmt interface {
	Node
	stmt()
}

type Expr interface {
	Node
	expr()
}

type Module struct {
	Body []Stmt
	// TypeIgnores are the `# type: ignore` comments when type comments are read (PyCF_TYPE_COMMENTS).
	TypeIgnores []TypeIgnore
}

// TypeIgnore is a `# type: ignore[tag]` comment: its line and the text after "ignore".
type TypeIgnore struct {
	Line int
	Tag  string
}

// Span is a node's source extent (docs/56 §7.93): the byte offsets of its first byte and of the byte
// after its last. A node lowering made has none.
type Span struct{ Start, End int32 }

func (s *Span) span() *Span { return s }

// SpanOf is n's span; false for a node without one.
func SpanOf(n any) (Span, bool) {
	if h, ok := n.(interface{ span() *Span }); ok {
		return *h.span(), true
	}
	return Span{}, false
}

// SetSpan sets the node's span.
func (s *Span) SetSpan(start, end int32) { s.Start, s.End = start, end }

// Lines turns byte offsets into the positions CPython's ast reports: a 1-based line and the UTF-8
// byte offset from the line's start.
type Lines struct{ starts []int }

// NewLines indexes src's line starts.
func NewLines(src string) *Lines {
	l := &Lines{starts: []int{0}}
	for i := 0; i < len(src); i++ {
		if src[i] == '\n' {
			l.starts = append(l.starts, i+1)
		}
	}
	return l
}

// At is the line and column of byte offset off.
func (l *Lines) At(off int) (line, col int) {
	i := sort.Search(len(l.starts), func(i int) bool { return l.starts[i] > off }) - 1
	return i + 1, off - l.starts[i]
}

type (
	ExprStmt struct {
		At Pos
		Span
		Value Expr
		// Discard marks a lowering's evaluation for effect, which interactive mode never echoes.
		Discard bool
	}
	// SetupAnnotations is SETUP_ANNOTATIONS, which a module or class body that annotates a name begins
	// with: __annotations__ as a new dict unless its namespace holds one.
	SetupAnnotations struct {
		At Pos
		Span
	}
	// AnnDecl is what lowering leaves of a simple annotated name: it makes the name local, as
	// CPython's symtable does, and compiles to nothing.
	AnnDecl struct {
		At Pos
		Span
		Id string
	}
	Assign struct {
		At Pos
		Span
		Targets []Expr
		Value   Expr
		// Docstring marks the __doc__ assignment a module or class body's docstring becomes.
		Docstring bool
		// TypeComment is the statement's `# type:` comment when type comments are read, here and on
		// For, With and FunctionDef.
		TypeComment string
	}
	// AnnAssign is `target: annotation [= value]`; Simple marks a plain name target, not one in
	// parentheses (lowering makes it an assignment and an __annotations__ store).
	AnnAssign struct {
		At Pos
		Span
		Target     Expr
		Annotation Expr
		Value      Expr // nil without one
		Simple     bool
	}
	AugAssign struct {
		At Pos
		Span
		Target Expr
		Op     string
		Value  Expr
	}
	Return struct {
		At Pos
		Span
		Value Expr // nil: return None
	}
	Pass struct {
		At Pos
		Span
	}
	Break struct {
		At Pos
		Span
	}
	Continue struct {
		At Pos
		Span
	}
	If struct {
		At Pos
		Span
		Test       Expr
		Body, Else []Stmt
	}
	While struct {
		At Pos
		Span
		Test       Expr
		Body, Else []Stmt
	}
	For struct {
		At Pos
		Span
		Target      Expr
		Iter        Expr
		Body, Else  []Stmt
		Async       bool
		TypeComment string
	}
	// Bind is the name the definition binds when mangling changes it; Name stays its __name__.
	FunctionDef struct {
		At Pos
		Span
		Name        string
		Bind        string
		Args        *Arguments
		Body        []Stmt
		Decorators  []Expr
		Async       bool
		Returns     Expr // the -> annotation, nil when there is none
		TypeParams  []*TypeParam
		Lowered     Expr // the compiler's annotation scope for a generic def
		TypeComment string
	}
	// TypeParam is one PEP 695 type parameter: a TypeVar (Kind 0; Bound its bound, a Tuple of
	// constraints, or nil), a TypeVarTuple (Kind '*') or a ParamSpec (Kind '%' for **).
	TypeParam struct {
		At Pos
		Span
		Kind  byte
		Name  string // mangled in a class body; Src is the spelling the parameter is named by
		Src   string
		Bound Expr
	}
	// TypeAlias is `type Name[params] = Value`.
	TypeAlias struct {
		At Pos
		Span
		Name       *Name
		TypeParams []*TypeParam
		Value      Expr
		Lowered    Expr // the compiler's TypeAliasType expression
	}
	Global struct {
		At Pos
		Span
		Names []string
	}
	// ClassDef's Bases may hold Starred and its Keywords ** (an empty Arg), as a call's.
	ClassDef struct {
		At Pos
		Span
		Name       string
		Bind       string
		Bases      []Expr
		Keywords   []*Keyword
		Body       []Stmt
		Decorators []Expr
		TypeParams []*TypeParam
		Lowered    Expr // the compiler's annotation scope for a generic class
	}
	// With is one with statement's items, each `expr as target` (Vars nil without `as`).
	With struct {
		At Pos
		Span
		Items       []WithItem
		Body        []Stmt
		Async       bool
		TypeComment string
	}
	Delete struct {
		At Pos
		Span
		Targets []Expr
	}
	// Import is `import a as b, c`; ImportFrom is `from m import x as y` (Names[0].Name "*" for a
	// star import).
	Import struct {
		At Pos
		Span
		Names []Alias
	}
	ImportFrom struct {
		At Pos
		Span
		Module string // "" in from . import x
		Level  int    // the leading dots of a relative import
		Names  []Alias
	}
	// Match is a match statement: its cases tried in order.
	Match struct {
		At Pos
		Span
		Subject Expr
		Cases   []*MatchCase
	}
	Nonlocal struct {
		At Pos
		Span
		Names []string
	}
	// Try is try/except, or try/except* (TryStar) when Star is set, which lowering desugars.
	Try struct {
		At Pos
		Span
		Body     []Stmt
		Handlers []*ExceptHandler
		Else     []Stmt
		Finally  []Stmt
		Star     bool
		// Handles, set by lowering an except* clause, is the exception Body runs handling, with no
		// handlers: sys.exception() there and what a bare raise re-raises.
		Handles Expr
	}
	// Raise is `raise`, `raise Exc` or `raise Exc from Cause`; absent parts are nil.
	Raise struct {
		At Pos
		Span
		Exc, Cause Expr
	}
	Assert struct {
		At Pos
		Span
		Test, Msg Expr
	}
)

// ExceptHandler is one `except Type as Name:` clause; Type is nil for a bare except, Name "" without
// `as`.
type ExceptHandler struct {
	At Pos
	Span
	Type Expr
	Name string
	Body []Stmt
}

type (
	// Name is an identifier, mangled inside a class body (__x is _Cls__x); Src is its spelling in
	// the source when that differs.
	Name struct {
		At Pos
		Span
		Id  string
		Src string
	}
	// Int is an integer literal; Big holds it when it does not fit an int64.
	Int struct {
		At Pos
		Span
		V   int64
		Big *big.Int
		// Live, here and on the other literals, is 1 + the index of the object a tree built from
		// node objects gave for the constant, whose identity compile() keeps; 0 for a literal.
		Live int32
	}
	Float struct {
		At Pos
		Span
		V float64
	}
	// Str is a string literal; U marks a u prefix on its first part (ast's Constant kind "u").
	Str struct {
		At Pos
		Span
		S    string
		U    bool
		Live int32
	}
	// Imag is an imaginary literal, the complex 0+Vj.
	Imag struct {
		At Pos
		Span
		V    float64
		Live int32
	}
	// Complex is the constant Re+Imj, which only a tree built from node objects holds.
	Complex struct {
		At Pos
		Span
		Re, Im float64
		Live   int32
	}
	// Bytes is a bytes literal; S holds the bytes.
	Bytes struct {
		At Pos
		Span
		S    string
		Live int32
	}
	// Const is None, True, False or Ellipsis; with V empty, a tree's constant of no literal form
	// (an empty frozenset), which Live names.
	Const struct {
		At Pos
		Span
		V    string
		Live int32
	}
	BinOp struct {
		At Pos
		Span
		Op          string
		Left, Right Expr
	}
	UnaryOp struct {
		At Pos
		Span
		Op      string // "-", "+", "~", "not"
		Operand Expr
	}
	BoolOp struct {
		At Pos
		Span
		Op     string // "and", "or"
		Values []Expr
	}
	// Compare is a chain: Left Ops[0] Comparators[0] Ops[1] Comparators[1] ...
	Compare struct {
		At Pos
		Span
		Left        Expr
		Ops         []string
		Comparators []Expr
	}
	IfExp struct {
		At Pos
		Span
		Test, Body, Else Expr
	}
	Call struct {
		At Pos
		Span
		Func     Expr
		Args     []Expr // a *x argument is a Starred
		Keywords []*Keyword
	}
	Lambda struct {
		At Pos
		Span
		Args *Arguments
		Body Expr
	}
	// AnnScope is a compiler-made annotation scope (PEP 695): a function named Name taking Params
	// and running Body. Called, it is called at once with Args, evaluated outside it; otherwise it
	// is the function itself (a lazy bound or alias value). InClass marks one in a class body,
	// which reads names through a snapshot of the class namespace first (.classdict).
	AnnScope struct {
		At Pos
		Span
		Name    string
		Params  []string
		Args    []Expr
		Body    []Stmt
		Called  bool
		InClass bool
	}
	// Intrinsic is a compiler-made call of a runtime helper (OpPyIntrinsic), Which naming it.
	Intrinsic struct {
		At Pos
		Span
		Which uint16
		Args  []Expr
	}
	// Await is `await value`, inside an async function.
	Await struct {
		At Pos
		Span
		Value Expr
	}
	// Yield is `yield` (Value nil) or `yield value`.
	Yield struct {
		At Pos
		Span
		Value Expr
	}
	YieldFrom struct {
		At Pos
		Span
		Value Expr
	}
	// NamedExpr is target := value.
	NamedExpr struct {
		At Pos
		Span
		Target *Name
		Value  Expr
	}
	// JoinedStr is an f-string: Str parts and FormattedValues, in order.
	JoinedStr struct {
		At Pos
		Span
		Values []Expr
	}
	// FormattedValue is one replacement field: Conv is 0, 's', 'r' or 'a'; Spec is nil without one.
	FormattedValue struct {
		At Pos
		Span
		Value Expr
		Conv  byte
		Spec  *JoinedStr
	}
	// Starred is *x in a call's arguments, a display, an expression list or an assignment target.
	Starred struct {
		At Pos
		Span
		Value Expr
	}
	Attribute struct {
		At Pos
		Span
		Value Expr
		Attr  string
		Src   string
	}
	Subscript struct {
		At Pos
		Span
		Value, Index Expr
	}
	List struct {
		At Pos
		Span
		Elts []Expr
	}
	Tuple struct {
		At Pos
		Span
		Elts []Expr
		Live int32 // a constant tuple of a tree built from node objects, as the literals' Live
	}
	// Dict is a dict display; a nil key marks **Values[i], a mapping merged in.
	Dict struct {
		At Pos
		Span
		Keys   []Expr
		Values []Expr
	}
	Set struct {
		At Pos
		Span
		Elts []Expr
	}
	ListComp struct {
		At Pos
		Span
		Elt        Expr
		Generators []*Comprehension
	}
	SetComp struct {
		At Pos
		Span
		Elt        Expr
		Generators []*Comprehension
	}
	DictComp struct {
		At Pos
		Span
		Key, Value Expr
		Generators []*Comprehension
	}
	GeneratorExp struct {
		At Pos
		Span
		Elt        Expr
		Generators []*Comprehension
	}
	// Slice is lower:upper:step inside a subscript; an absent part is nil.
	Slice struct {
		At Pos
		Span
		Lower, Upper, Step Expr
	}
)

func (n *ExprStmt) Line() Pos         { return n.At }
func (n *AnnDecl) Line() Pos          { return n.At }
func (n *SetupAnnotations) Line() Pos { return n.At }
func (n *TypeAlias) Line() Pos        { return n.At }
func (n *TypeParam) Line() Pos        { return n.At }
func (n *Assign) Line() Pos           { return n.At }
func (n *AugAssign) Line() Pos        { return n.At }
func (n *AnnAssign) Line() Pos        { return n.At }
func (n *Return) Line() Pos           { return n.At }
func (n *Pass) Line() Pos             { return n.At }
func (n *Break) Line() Pos            { return n.At }
func (n *Continue) Line() Pos         { return n.At }
func (n *If) Line() Pos               { return n.At }
func (n *While) Line() Pos            { return n.At }
func (n *For) Line() Pos              { return n.At }
func (n *FunctionDef) Line() Pos      { return n.At }
func (n *Global) Line() Pos           { return n.At }
func (n *Try) Line() Pos              { return n.At }
func (n *Match) Line() Pos            { return n.At }
func (n *Import) Line() Pos           { return n.At }
func (n *ImportFrom) Line() Pos       { return n.At }
func (n *With) Line() Pos             { return n.At }
func (n *Delete) Line() Pos           { return n.At }
func (n *NamedExpr) Line() Pos        { return n.At }
func (n *Nonlocal) Line() Pos         { return n.At }
func (n *Lambda) Line() Pos           { return n.At }
func (n *AnnScope) Line() Pos         { return n.At }
func (n *Intrinsic) Line() Pos        { return n.At }
func (n *ClassDef) Line() Pos         { return n.At }
func (n *Raise) Line() Pos            { return n.At }
func (n *Assert) Line() Pos           { return n.At }
func (n *Name) Line() Pos             { return n.At }
func (n *Int) Line() Pos              { return n.At }
func (n *Float) Line() Pos            { return n.At }
func (n *Str) Line() Pos              { return n.At }
func (n *Bytes) Line() Pos            { return n.At }
func (n *Imag) Line() Pos             { return n.At }
func (n *Complex) Line() Pos          { return n.At }
func (n *Const) Line() Pos            { return n.At }
func (n *BinOp) Line() Pos            { return n.At }
func (n *UnaryOp) Line() Pos          { return n.At }
func (n *BoolOp) Line() Pos           { return n.At }
func (n *Compare) Line() Pos          { return n.At }
func (n *IfExp) Line() Pos            { return n.At }
func (n *Call) Line() Pos             { return n.At }
func (n *Yield) Line() Pos            { return n.At }
func (n *Await) Line() Pos            { return n.At }
func (n *YieldFrom) Line() Pos        { return n.At }
func (n *JoinedStr) Line() Pos        { return n.At }
func (n *FormattedValue) Line() Pos   { return n.At }
func (n *Starred) Line() Pos          { return n.At }
func (n *Attribute) Line() Pos        { return n.At }
func (n *Subscript) Line() Pos        { return n.At }
func (n *List) Line() Pos             { return n.At }
func (n *Tuple) Line() Pos            { return n.At }
func (n *Dict) Line() Pos             { return n.At }
func (n *Slice) Line() Pos            { return n.At }
func (n *Set) Line() Pos              { return n.At }
func (n *ListComp) Line() Pos         { return n.At }
func (n *SetComp) Line() Pos          { return n.At }
func (n *DictComp) Line() Pos         { return n.At }
func (n *GeneratorExp) Line() Pos     { return n.At }

func (*ExprStmt) stmt()         {}
func (*AnnDecl) stmt()          {}
func (*SetupAnnotations) stmt() {}
func (*TypeAlias) stmt()        {}
func (*Assign) stmt()           {}
func (*AugAssign) stmt()        {}
func (*AnnAssign) stmt()        {}
func (*Return) stmt()           {}
func (*Pass) stmt()             {}
func (*Break) stmt()            {}
func (*Continue) stmt()         {}
func (*If) stmt()               {}
func (*While) stmt()            {}
func (*For) stmt()              {}
func (*FunctionDef) stmt()      {}
func (*Global) stmt()           {}
func (*Try) stmt()              {}
func (*Match) stmt()            {}
func (*Import) stmt()           {}
func (*ImportFrom) stmt()       {}
func (*With) stmt()             {}
func (*Delete) stmt()           {}
func (*Nonlocal) stmt()         {}
func (*ClassDef) stmt()         {}
func (*Raise) stmt()            {}
func (*Assert) stmt()           {}

func (*Name) expr()           {}
func (*Int) expr()            {}
func (*Float) expr()          {}
func (*Str) expr()            {}
func (*Bytes) expr()          {}
func (*Imag) expr()           {}
func (*Complex) expr()        {}
func (*Const) expr()          {}
func (*BinOp) expr()          {}
func (*UnaryOp) expr()        {}
func (*BoolOp) expr()         {}
func (*Compare) expr()        {}
func (*IfExp) expr()          {}
func (*Call) expr()           {}
func (*Yield) expr()          {}
func (*Await) expr()          {}
func (*YieldFrom) expr()      {}
func (*NamedExpr) expr()      {}
func (*JoinedStr) expr()      {}
func (*FormattedValue) expr() {}
func (*Lambda) expr()         {}
func (*AnnScope) expr()       {}
func (*Intrinsic) expr()      {}
func (*Starred) expr()        {}
func (*Attribute) expr()      {}
func (*Subscript) expr()      {}
func (*List) expr()           {}
func (*Tuple) expr()          {}
func (*Dict) expr()           {}
func (*Slice) expr()          {}
func (*Set) expr()            {}
func (*ListComp) expr()       {}
func (*SetComp) expr()        {}
func (*DictComp) expr()       {}
func (*GeneratorExp) expr()   {}

// Comprehension is one `for target in iter if ...` clause.
type Comprehension struct {
	Target, Iter Expr
	Ifs          []Expr
	Async        bool // async for
}

// Arguments is a def's parameter list, as CPython's ast.arguments: Defaults belong to the last
// len(Defaults) of PosOnly+Args, KwDefaults pairs with KwOnly (nil where there is none).
type Arguments struct {
	PosOnly, Args []string
	VarArg        string
	KwOnly        []string
	KwDefaults    []Expr
	KwArg         string
	Defaults      []Expr
	// Annotations are the annotated parameters in signature order (a Str under
	// `from __future__ import annotations`).
	Annotations []ArgAnnotation
	// Spans are the parameters' spans, by name: each parameter's name and annotation.
	Spans map[string]Span
	// TypeComments are the parameters' `# type:` comments, by name, when type comments are read.
	TypeComments map[string]string
}

// span records parameter name's span.
func (a *Arguments) span(name string, start, end int32) {
	if a.Spans == nil {
		a.Spans = map[string]Span{}
	}
	a.Spans[name] = Span{start, end}
}

// ArgAnnotation is a parameter's annotation.
type ArgAnnotation struct {
	Name string
	Ann  Expr
}

// Keyword is name=value in a call, or **value when Arg is "".
type Keyword struct {
	Arg   string
	Value Expr
	Span
}

// WithItem is `Context as Vars`.
type WithItem struct {
	Context, Vars Expr
}

// Alias is one imported name and the name it is bound to ("" for the same).
type Alias struct {
	Name, AsName string
	Span
}

// MatchCase is `case pattern if guard: body`; Guard is nil without one.
type MatchCase struct {
	Pattern Pattern
	Guard   Expr
	Body    []Stmt
}

// Pattern is a match pattern, shaped as CPython's ast.
type Pattern interface {
	Node
	pattern()
}

type (
	MatchValue struct {
		At Pos
		Span
		Value Expr
	}
	// MatchSingleton is None, True or False, compared with is.
	MatchSingleton struct {
		At Pos
		Span
		Value string
	}
	MatchSequence struct {
		At Pos
		Span
		Patterns []Pattern
	}
	// MatchMapping is {key: pattern, ..., **Rest}; Rest is "" without one.
	MatchMapping struct {
		At Pos
		Span
		Keys     []Expr
		Patterns []Pattern
		Rest     string
	}
	MatchClass struct {
		At Pos
		Span
		Cls         Expr
		Patterns    []Pattern
		KwdAttrs    []string
		KwdPatterns []Pattern
	}
	// MatchStar is *name in a sequence pattern; Name is "" for *_.
	MatchStar struct {
		At Pos
		Span
		Name string
	}
	// MatchAs is `pattern as name`, a capture (Pattern nil), or the wildcard _ (both empty).
	MatchAs struct {
		At Pos
		Span
		Pattern Pattern
		Name    string
	}
	MatchOr struct {
		At Pos
		Span
		Patterns []Pattern
	}
)

func (n *MatchValue) Line() Pos     { return n.At }
func (n *MatchSingleton) Line() Pos { return n.At }
func (n *MatchSequence) Line() Pos  { return n.At }
func (n *MatchMapping) Line() Pos   { return n.At }
func (n *MatchClass) Line() Pos     { return n.At }
func (n *MatchStar) Line() Pos      { return n.At }
func (n *MatchAs) Line() Pos        { return n.At }
func (n *MatchOr) Line() Pos        { return n.At }

func (*MatchValue) pattern()     {}
func (*MatchSingleton) pattern() {}
func (*MatchSequence) pattern()  {}
func (*MatchMapping) pattern()   {}
func (*MatchClass) pattern()     {}
func (*MatchStar) pattern()      {}
func (*MatchAs) pattern()        {}
func (*MatchOr) pattern()        {}

// BindName is the name a def binds.
func (d *FunctionDef) BindName() string {
	if d.Bind != "" {
		return d.Bind
	}
	return d.Name
}

// BindName is the name a class statement binds.
func (d *ClassDef) BindName() string {
	if d.Bind != "" {
		return d.Bind
	}
	return d.Name
}
