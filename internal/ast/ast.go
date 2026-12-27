// Package ast is warp's abstract syntax tree, built directly by internal/parser's grammar.
package ast

//go:generate go run ./gen/cmd -src=ast.go -out=walk_generated.go

// Visitor receives the direct children of one AST node from a WalkChildren call: VisitNode for
// each child node (a Node or a Pat, hence the any-typed parameter) and VisitString for each
// direct string field, whether or not it is a resolvable name. Over-visiting a string is
// harmless to capture analysis; skipping one is not.
//
// It is one long-lived value rather than closures so WalkChildren never allocates for the caller.
type Visitor interface {
	VisitNode(child any)
	VisitString(s string)
}

// Node is any AST node.
//
// WalkChildren calls v.VisitNode/v.VisitString for each direct child (see Visitor). The
// implementations are generated into walk_generated.go; regenerate instead of hand-writing one,
// so a forgotten field cannot compile.
type Node interface {
	aNode()
	WalkChildren(v Visitor)
}

// Stmt is a statement node.
type Stmt interface {
	Node
	aStmt()
}

// Expr is an expression node.
type Expr interface {
	Node
	aExpr()
}

// Program is the root node: a sequence of statements.
type Program struct {
	Body []Stmt
	// Source is the text this program was parsed from and its file name, for stack traces. It
	// lives outside this file so the generated walker does not hand its strings to capture analysis.
	Source *SourceInfo
}

// ExprStmt is an expression evaluated for its side effects.
type ExprStmt struct {
	X   Expr
	Pos Pos
}

// VarDecl is a var/let/const declaration with one or more bindings.
type VarDecl struct {
	Kind     string // "var", "let", or "const"
	Bindings []Binding
	Pos      Pos
}

// UsingDecl is an explicit-resource-management declaration (`using x = e` / `await using x = e`):
// block-scoped like const, plus each resource's [Symbol.dispose] (or [Symbol.asyncDispose] when
// Await) is invoked at the end of the enclosing block, in reverse declaration order.
type UsingDecl struct {
	Await    bool
	Bindings []Binding
}

// Binding is a single target=initializer pair in a declaration. Init is nil when there is
// no initializer (e.g. `var x;`). Target is a pattern (a plain name, or an array/object
// destructuring pattern).
type Binding struct {
	Target Pat
	Init   Expr
	// InitPos is where Init begins, a parenthesis included.
	InitPos Pos
	// Pos and End are where Target begins and ends.
	Pos, End Pos
}

// Pat is a binding pattern: a leaf name, an array pattern, or an object pattern.
//
// Pat is sealed separately from Node but carries the same WalkChildren contract.
type Pat interface {
	aPat()
	WalkChildren(v Visitor)
}

// IdentPat binds a single name; Pos is the name's, 0 for one the parser wrote.
type IdentPat struct {
	Name string
	Pos  Pos
}

// MemberPat is a member-expression leaf in an assignment destructuring pattern (`[a.b] = x`,
// `({k: o.p} = y)`): the destructured value is assigned to the property rather than bound to a
// name. Valid only in assignment patterns (a binding pattern with a member leaf is a SyntaxError).
type MemberPat struct{ Member *MemberExpr }

// PrivateMemberPat is a private-field leaf in an assignment destructuring pattern (`[o.#x] = y`,
// `for (o.#x of …)`): the destructured value is stored to the private field via PrivateFieldSet.
// Like MemberPat, valid only in assignment patterns.
type PrivateMemberPat struct {
	Obj    Expr
	Name   string
	DotPos Pos // the `.`, where V8 reports a name no enclosing class declares
}

// SuperMemberPat is a super-property leaf in an assignment destructuring pattern (`[super.p] = x`,
// `for (super.p of …)`). DestructuringAssignmentTarget is a LeftHandSideExpression and SuperProperty
// is one, so the store is SuperMemberAssign's [[Set]]: lookup starts at the home object's prototype
// but the receiver is `this`, so an inherited setter fires. Like MemberPat, assignment patterns only.
type SuperMemberPat struct {
	Key      string
	KeyExpr  Expr
	Computed bool
	SuperPos Pos // the super keyword's
	Pos      Pos // the property's: where the store reports
}

// PatEl is one element of an array pattern. Pat is nil for an elision hole; Default is the
// element's optional default value.
type PatEl struct {
	Pat     Pat
	Default Expr
	// Pos is where the element begins, V8's position of the iterator step that feeds it; 0 for an
	// elision.
	Pos Pos
}

// ArrayPat destructures an array: `[Elems..., ...Rest]`. Rest is the simple identifier rest name
// ("" when absent or when the rest target is a nested pattern); RestPat holds a nested-pattern
// rest target (`[...[a,b]]`, `[...{x}]`) and is nil otherwise.
type ArrayPat struct {
	Elems   []PatEl
	Rest    string
	RestPat Pat
	// Pos and End are where the pattern's brackets are. Site is where a TypeError about a
	// non-iterable source points, as V8 puts it: the initializer of a declaration, the = of an
	// assignment, the ] of a for-of declaration head, the ( of a parameter list; 0 means Pos.
	Pos, End, Site Pos
	// RestPos is where Rest is.
	RestPos Pos
}

// ObjPatProp is one property of an object pattern: source key -> target sub-pattern, with
// an optional default.
type ObjPatProp struct {
	Key      string // static source key
	KeyExpr  Expr   // computed source key (when Computed)
	Computed bool
	Value    Pat
	Default  Expr
	// KeyOctal is a non-computed source key's spelling strict mode code may not have (`var {08.5: q} = o`,
	// `var {'\101': q} = o`): Key holds only the canonical string.
	KeyOctal Octal
	// Pos is where V8 puts the read of the source's property: the target, or the key expression when
	// the key is computed.
	Pos Pos
}

// ObjectPat destructures an object: `{Props..., ...Rest}`. Rest is the simple identifier rest name
// ("" when absent or when the rest target is a member/private leaf); RestPat holds that member leaf
// (`{...o.x} = y`, assignment patterns only) — exactly one of Rest / RestPat is set.
type ObjectPat struct {
	Props   []ObjPatProp
	Rest    string
	RestPat Pat
	// Pos is where a TypeError about a null or undefined source points, as V8 puts it: the first
	// property's target, or its key when it has a default, the rest target when that comes first,
	// and the brace when there is no property or the first key is computed.
	Pos Pos
	// RestPos is where Rest is.
	RestPos Pos
}

func (*IdentPat) aPat()         {}
func (*MemberPat) aPat()        {}
func (*PrivateMemberPat) aPat() {}
func (*SuperMemberPat) aPat()   {}
func (*ArrayPat) aPat()         {}
func (*ObjectPat) aPat()        {}
func (*InvalidPat) aPat()       {}

// AssignExpr is a simple assignment to a named variable (x = value). Compound assignment
// operators and member/destructuring targets are not yet represented.
//
// LHSParen marks the target as having been written parenthesized — `(x) = v`. That is a
// CoverParenthesizedExpressionAndArrowParameterList, not a PrimaryExpression : IdentifierReference,
// so IsIdentifierRef of the LeftHandSideExpression is FALSE and the assignment performs no
// NamedEvaluation: `(f) = function(){}` leaves f.name as "". Nothing else observes it — the target
// resolves and the value is stored identically either way.
type AssignExpr struct {
	Name     string
	Value    Expr
	LHSParen bool
	// CompoundRead is the read of Name the parser inserted when desugaring `x op= y` into
	// `x = x op y`, identified by node identity. A compound assignment creates the target
	// Reference once (AssignmentExpression step 1); the written-out form creates two, which a
	// `with` object environment observes as two HasProperty calls instead of one. Nil for `x = y`.
	CompoundRead *Ident
	// Pos is the '=' of `x = y`, where V8 puts the store; 0 for a compound or synthesized one.
	Pos Pos
	// NamePos is where Name is.
	NamePos Pos
}

// CompoundMemberAssign is a compound or logical assignment to a member target: `o.k += v`,
// `o[k] *= v`, `o.k ||= v`, etc. The object and key are evaluated exactly once. Op is the binary
// operator ("+", "*", …) for arithmetic compound assignment, or the logical operator
// ("||", "&&", "??") when Logical is true (then the assignment short-circuits).
type CompoundMemberAssign struct {
	Obj      Expr
	Key      string
	KeyExpr  Expr
	Computed bool
	Op       string
	Logical  bool
	Value    Expr
	Pos      Pos // the operator's: where the store reports
}

// DestructureAssign is a destructuring assignment to existing bindings: `[a, b] = v` or
// `({x} = v)`. Unlike a VarDecl with a pattern, the targets are assigned (not declared),
// following ordinary assignment semantics (sloppy-mode implicit global for unknown names).
type DestructureAssign struct {
	Target Pat
	Value  Expr
	Pos    Pos // the =
}

// BlockStmt is a brace-delimited block. It introduces a lexical scope.
type BlockStmt struct {
	Body []Stmt
	// IfFunction marks the block Annex B (B.3.4) wraps a function declaration in when it is an if
	// statement's clause, which strict code does not allow.
	IfFunction bool
}

// IfStmt is `if (Cond) Then` with an optional `else Else` (nil when absent).
type IfStmt struct {
	Cond Expr
	Then Stmt
	Else Stmt
	Pos  Pos
}

// WhileStmt is `while (Cond) Body`.
type WhileStmt struct {
	Cond Expr
	Body Stmt
	Pos  Pos
}

// DoWhileStmt is `do Body while (Cond)` — the body runs at least once.
type DoWhileStmt struct {
	Body Stmt
	Cond Expr
	Pos  Pos
}

// SeqExpr is the comma operator: evaluate each in order, result is the last.
type SeqExpr struct {
	Exprs []Expr
	// OperandPos holds V8's position for each of Exprs, which the comma makes a statement position
	// for every operand after the first (SetExpressionAsStatementPosition); nil for a sequence the
	// parser wrote.
	OperandPos []Pos
}

// EmptyStmt is a lone semicolon.
type EmptyStmt struct{}

// InvalidExpr/InvalidStmt/InvalidPat are placeholders returned after the grammar reports a
// syntax error through self.error(), so parsing can continue. Nothing downstream inspects one.
type InvalidExpr struct{}
type InvalidStmt struct{}
type InvalidPat struct{}

// Param is a function parameter with an optional default value expression. A plain
// parameter sets Name; a destructured parameter (`[a]`, `{b}`) sets Pat instead (Name is
// then "") and is bound via the same machinery as declaration destructuring.
type Param struct {
	Name    string
	Pat     Pat  // non-nil for a destructured parameter; Name is "" then
	Default Expr // nil if no default
	Rest    bool // a destructured rest parameter `...[a,b]` / `...{x}` (Pat is set, no Default)
	Pos     Pos  // where Name or Pat begins
}

// FuncDecl is a hoisted function declaration statement. Rest is the rest-parameter name
// (e.g. "args" for `...args`), or "" if none. IsGenerator marks a `function*`.
type FuncDecl struct {
	Name        string
	Params      []Param
	Rest        string
	Body        []Stmt
	IsGenerator bool
	IsAsync     bool
	Source      string // the declaration's exact source text (Function.prototype.toString's [[SourceText]])
	StartPos    Pos    // V8's start_position: the '(' of the parameters
	Pos         Pos    // where the declaration begins: its function or async
	NamePos     Pos
	RestPos     Pos // where Rest is
	StarPos     Pos // a generator's *
}

// ReturnStmt is `return Value` (Value is nil for a bare `return`).
type ReturnStmt struct {
	Value Expr
	Pos   Pos
}

// FuncLit is a function expression (anonymous, or a named function expression whose
// name is in scope only within its own body). IsArrow marks an arrow function, which
// captures `this` lexically.
type FuncLit struct {
	Name        string // "" if anonymous
	Params      []Param
	Rest        string
	Body        []Stmt
	IsArrow     bool
	IsGenerator bool
	IsAsync     bool
	IsMethod    bool   // object-literal method shorthand (`{ m() {} }`): forbids duplicate params
	Source      string // the function's exact source text (Function.prototype.toString's [[SourceText]])
	StartPos    Pos    // V8's start_position: the '(' of the parameters, an arrow's first token
	NamePos     Pos
	RestPos     Pos // where Rest is
}

// AwaitExpr is `await Arg` inside an async function.
type AwaitExpr struct {
	Arg Expr
	Pos Pos // the await keyword's, where a frame parked on it is
}

// YieldExpr is `yield Arg` (Delegate=false) or `yield* Arg` (Delegate=true). Arg is nil
// for a bare `yield`.
type YieldExpr struct {
	Arg      Expr
	Delegate bool
	Pos      Pos
	ArgPos   Pos // a yield*'s: V8's position of Arg, where its iteration fails
}

// RegExpLit is a regular-expression literal `/Pattern/Flags`.
type RegExpLit struct {
	Pattern string
	Flags   string
}

// SpreadExpr is `...X` used as an array element or call argument.
type SpreadExpr struct {
	X   Expr
	Pos Pos // X's position, as a TypeError about a non-iterable X points to it
}

// ForOfStmt is `for (Kind Name of Source) Body`. Kind is "var"/"let"/"const", or "" for
// an assignment to an existing binding. Await marks `for await (… of …)` (async iteration).
type ForOfStmt struct {
	Kind   string
	Name   string // simple identifier binding; "" when Pat is set
	Pat    Pat    // destructuring binding (`for (const [a] of …)`), or nil
	Source Expr
	Body   Stmt
	Await  bool
	Pos    Pos
	// SourcePos is Source's position, as a TypeError about a non-iterable Source points to it.
	SourcePos Pos
	// EachPos is where the target begins: V8's position of each step's next() call.
	EachPos Pos
	// NamePos is where Name is.
	NamePos Pos
}

// ForInStmt is `for (Kind Name in Source) Body` (iterates enumerable keys).
type ForInStmt struct {
	Kind   string
	Name   string // simple identifier binding; "" when Pat is set
	Pat    Pat    // destructuring binding, or nil
	Source Expr
	Body   Stmt
	Pos    Pos
	// InitAnnexB marks `for (var x = init in o)` (Annex B, sloppy code only): Source is (x = init, o).
	InitAnnexB bool
	// NamePos is where Name is; InitEnd is where an Annex B initializer ends.
	NamePos, InitEnd Pos
}

// CallExpr is Callee(Args...). Optional marks an optional call `Callee?.(Args)`: if Callee is
// null/undefined the enclosing OptChainExpr short-circuits to undefined.
type CallExpr struct {
	Callee   Expr
	Args     []Expr
	Optional bool
	Pos      Pos
	// TargetError marks a call written as an assignment's, an update's or a for-in/of head's target
	// (Annex B, as V8 runs it): once the call has run, a ReferenceError with this message is thrown.
	TargetError string
}

// UnaryExpr is a prefix unary operation: "-", "+", "!", "typeof", or "void".
type UnaryExpr struct {
	Op  string
	X   Expr
	Pos Pos // the operator's
}

// TemplateToStringOp is a sentinel UnaryExpr.Op meaning "ToString(X) with the string hint", wrapping
// each `${expr}` substitution of an untagged template literal; the compiler lowers it to
// OpToString. The NUL prefix keeps it from colliding with a real operator.
const TemplateToStringOp = "\x00template-tostring"

// TemplateConcatOp is a sentinel UnaryExpr.Op wrapping the whole desugared `+`-chain of an untagged
// template literal with at least one substitution; the compiler emits one fused OpConcatTemplate
// for it, and evaluating X alone yields the identical string.
const TemplateConcatOp = "\x00template-concat"

// UpdateExpr is ++ or -- on a variable (Name), a member target (Target), or a private member target
// (PrivTarget), prefix or postfix.
//
// Target and PrivTarget are deliberately concrete pointer fields rather than one ast.Expr: the
// length-local and SRA scanners read a concrete *MemberExpr field as a write target and an
// ast.Expr field as a read, so widening Target would turn `s.length++` into a read.
type UpdateExpr struct {
	Op         string             // "++" or "--"
	Prefix     bool               // true for ++x / --x, false for x++ / x--
	Name       string             // identifier target ("" when Target/PrivTarget is set)
	Target     *MemberExpr        // member target (`obj.x++`, `a[i]--`); nil otherwise
	PrivTarget *PrivateMemberExpr // private member target (`this.#y++`); nil otherwise
	NamePos    Pos                // where Name is
	// Pos is V8's CountOperation position, where the store reports: a postfix operator's, and the
	// last token of a prefix one's operand.
	Pos Pos
}

// ForStmt is `for (Init; Test; Update) Body`. Init is a VarDecl or ExprStmt (or nil);
// Test (nil means always true) and Update (nil means none) are expressions.
type ForStmt struct {
	Init   Stmt
	Test   Expr
	Update Expr
	Body   Stmt
	Pos    Pos
}

// BreakStmt is `break` or `break label`. Label is "" when unlabeled.
type BreakStmt struct {
	Label string
	Pos   Pos
	// LabelPos is where Label is.
	LabelPos Pos
}

// ContinueStmt is `continue` or `continue label`. Label is "" when unlabeled.
type ContinueStmt struct {
	Label string
	Pos   Pos
	// LabelPos is where Label is.
	LabelPos Pos
}

// LabeledStmt is `Label: Body`. A labeled loop can be targeted by `continue Label`; any
// labeled statement can be exited by `break Label`.
type LabeledStmt struct {
	Label string
	Body  Stmt
	// LabelPos is where Label is.
	LabelPos Pos
}

// ThrowStmt is `throw Value`.
type ThrowStmt struct {
	Value Expr
	Pos   Pos
}

// WithStmt is `with (Obj) Body`: inside Body, an unqualified identifier that names a property of
// Obj (honoring Obj[Symbol.unscopables]) resolves to that property instead of a lexical binding.
type WithStmt struct {
	Obj  Expr
	Body Stmt
	Pos  Pos // the with keyword's
}

// SwitchCase is one case (or the default, when Test is nil) of a switch.
type SwitchCase struct {
	Test Expr // nil for `default:`
	Body []Stmt
}

// SwitchStmt is `switch (Disc) { cases }`.
type SwitchStmt struct {
	Disc  Expr
	Cases []SwitchCase
	Pos   Pos
}

// TryStmt is try/catch/finally. HasCatch distinguishes `catch {}` from no catch clause;
// CatchParam is "" for a binding-less `catch {}`. Finally is nil when absent.
type TryStmt struct {
	Body          []Stmt
	HasCatch      bool
	CatchParam    string // simple identifier binding ("" for `catch {}` or when CatchPat is set)
	CatchPat      Pat    // destructured catch binding (`catch ([a,b])` / `catch ({a})`), or nil
	CatchParamPos Pos    // where CatchParam is
	CatchBody     []Stmt
	HasFinally    bool // a `finally` clause is present (distinguishes an empty `finally {}` from no finally)
	Finally       []Stmt
}

// ThisExpr is the `this` keyword.
type ThisExpr struct{}

// Property is one key/value entry of an object literal. For a static key, Key holds the
// name; for a computed key (`[expr]:`), Computed is true and KeyExpr holds the expression.
type Property struct {
	Key         string
	KeyExpr     Expr
	Computed    bool
	Value       Expr
	Kind        string // "" for a data property, "get" or "set" for an accessor
	Spread      bool   // `...Value`: copy Value's own enumerable properties into the object
	ProtoSetter bool   // the `__proto__: value` colon form — sets [[Prototype]], not an own property
	// ValuePos is the value's position, V8's for it (a method's is the property's start); 0 for one
	// the parser wrote.
	ValuePos Pos
	// KeyOctal is a non-computed key's spelling strict mode code may not have (`{017: 1}`, `{08: 1}`,
	// `{'\101': 1}`, 12.9.3.1, 12.9.4.1): Key holds only the canonical string.
	KeyOctal Octal
}

// ObjectLit is an object literal: { k: v, ... }.
type ObjectLit struct {
	Props []Property
}

// ArrayLit is an array literal [e1, e2, ...]. A nil element is an elision hole.
type ArrayLit struct {
	Elems []Expr
}

// MemberExpr reads a property: Obj.Key (static) or Obj[KeyExpr] (computed). Optional marks an
// optional access `Obj?.Key`: if Obj is null/undefined the enclosing OptChainExpr short-circuits
// to undefined.
type MemberExpr struct {
	Obj      Expr
	Key      string
	KeyExpr  Expr
	Computed bool
	Optional bool
	Pos      Pos
}

// OptChainExpr is the boundary of an optional chain (`a?.b.c`, `a?.()`): it evaluates its inner
// chain and, if any Optional step's base is null/undefined, yields undefined instead of throwing.
type OptChainExpr struct {
	Expr Expr
}

// MemberAssignExpr assigns to a property: Obj.Key = Value (or Obj[KeyExpr] = Value).
type MemberAssignExpr struct {
	Obj      Expr
	Key      string
	KeyExpr  Expr
	Computed bool
	Value    Expr
	// NameHint drives Named Evaluation for a class field's anonymous-function initializer
	// (`x = function(){}` names it "x"); empty for an ordinary member assignment.
	NameHint string
	// Define makes this a DefineField (CreateDataPropertyOrThrow) instead of [[Set]], for a public
	// class field: inherited setters and non-writable shadowed properties are bypassed.
	Define bool
	Pos    Pos // the '=''s: where the store reports
}

// ClassMethod is one method of a class (prototype or static).
type ClassMethod struct {
	Name        string
	KeyExpr     Expr
	Computed    bool
	Static      bool
	Params      []Param
	Rest        string
	Body        []Stmt
	Kind        string // "" for a method, "get" or "set" for an accessor
	IsGenerator bool
	IsAsync     bool
	Private     bool   // `#m() {}` — a private method
	Source      string // exact source slice from the key (incl. `get`/`set`/`#`) to body end (Function.prototype.toString [[SourceText]])
	Elem        int    // the element's index in the class body, the order computed keys are evaluated in
	StartPos    Pos    // V8's start_position: the '(' of the parameters
	Last        Pos    // where the method's last token begins, V8's place for a private name declared again
	RestPos     Pos    // where Rest is
	// Decorators are the method's `@expr` list in source order, applied last-listed first at
	// class-definition time; a non-undefined return replaces the method. Only a public,
	// non-computed, non-accessor method is supported; the compiler bails on other combinations.
	Decorators []Expr
}

// ClassExpr is a class expression. It lowers to a constructor function whose .prototype
// carries the instance methods and whose own properties carry the static methods.
type ClassExpr struct {
	Name    string // "" if anonymous
	NamePos Pos    // where Name is
	// Source is the class's exact source text, which ClassDefinitionEvaluation stores as the
	// constructor's [[SourceText]], including for an implicit default constructor.
	Source      string
	Super       Expr // the `extends` expression, or nil
	HasCtor     bool
	CtorParams  []Param
	CtorRest    string
	CtorRestPos Pos // where CtorRest is
	CtorBody    []Stmt
	// CtorPos is the '(' of an explicit constructor's parameters and CtorEnd the '}' closing its
	// body, V8's positions for the constructor and for its explicit returns; 0 without one.
	CtorPos, CtorEnd Pos
	// Pos is the class keyword, V8's position for an implicit constructor.
	Pos     Pos
	Methods []ClassMethod
	Fields  []ClassField
	// Decorators are the class's own `@expr` list, evaluated in the enclosing scope before the
	// class runs and applied last-listed first after static initialization. A non-undefined return
	// replaces the outer value; the inner self-reference binding keeps the original constructor.
	Decorators []Expr
}

// SuperCallExpr is `super(args)` inside a derived constructor: it invokes the parent constructor
// on the current `this`.
type SuperCallExpr struct {
	Args []Expr
	Pos  Pos
	// Forward is the default derived constructor's super(...args): its arguments passed on as they
	// came, with no iteration.
	Forward bool
}

// SuperMemberExpr is `super.Key` / `super[KeyExpr]`: a property lookup starting at the home
// object's prototype, with `this` as the receiver (so `super.m()` calls m with the current this).
type SuperMemberExpr struct {
	Key      string
	KeyExpr  Expr
	Computed bool
	// Pos is V8's position of the property: the name's, or the '[' of a computed one.
	Pos      Pos
	SuperPos Pos // the super keyword's
}

// SuperMemberAssign is `super.Key = Value` / `super[KeyExpr] = Value`: the [[Set]] uses the home
// object's prototype for lookup but `this` as the receiver (so it sets an own property on `this`
// or invokes an inherited setter with `this`).
type SuperMemberAssign struct {
	Key      string
	KeyExpr  Expr
	Computed bool
	SuperPos Pos // the super keyword's
	Value    Expr
	Pos      Pos // the '=''s: where the store reports
}

// SuperMemberCompound is `super.Key op= Value` / `super[KeyExpr] op= Value`, including the logical
// forms (`||=`, `&&=`, `??=` — Logical, with Op the bare operator). It is NOT a SuperMemberExpr plus
// a SuperMemberAssign: a compound assignment evaluates its LeftHandSideExpression once and then does
// GetValue and PutValue against that ONE Reference Record, so both halves share a single captured
// super base and a single ToPropertyKey of the computed key.
type SuperMemberCompound struct {
	Key      string
	KeyExpr  Expr
	Computed bool
	SuperPos Pos    // the super keyword's
	Op       string // the underlying binary operator ("+", "&&", …)
	Logical  bool   // ||= / &&= / ??=: short-circuits, and then stores nothing
	Value    Expr
	Pos      Pos // the operator's: where the store reports
}

// SuperMemberUpdate is `super.Key++` / `--super[KeyExpr]` — the same one-Reference rule as
// SuperMemberCompound, with the update operator's ToNumeric old value.
type SuperMemberUpdate struct {
	Key      string
	KeyExpr  Expr
	Computed bool
	SuperPos Pos    // the super keyword's
	Op       string // "++" or "--"
	Prefix   bool
	Pos      Pos // as UpdateExpr's
}

// ClassField is a class field declaration (`x = 1`, `static y`, `[k] = v`, `#p = 1`). Init is nil
// for a field with no initializer (initialized to undefined). A computed key is evaluated once,
// when the class is defined. Private fields (`#p`) set Private and store under Name (sans `#`).
type ClassField struct {
	Name     string
	KeyExpr  Expr
	Computed bool
	Static   bool
	Private  bool
	Init     Expr
	Block    []Stmt // non-nil for a `static { ... }` block (Static is true, Name/Init empty)
	Elem     int    // the element's index in the class body, the order computed keys are evaluated in
	Pos      Pos    // where the element starts, at its decorators or `static`: V8 starts a member initializer at its first element's
	Last     Pos    // where the field's last token begins, its semicolon's if it has one: V8's place for a private name declared again
	// Decorators are the field's `@expr` list in source order, called last-listed first with
	// (undefined, context); a returned function becomes a per-field initializer composer that
	// each construction threads the raw initial value through. Only public fields are supported;
	// the compiler bails on a decorated private or `accessor` field.
	Decorators []Expr
	// Accessor marks an `accessor x = v` auto-accessor field, desugared by the parser into a hidden
	// private backing field plus a public get/set pair. A decorated accessor is unsupported.
	Accessor bool
}

// PrecomputedKey loads a class field's computed property key that was evaluated ONCE at class-
// definition time (in the class's enclosing scope) and stashed in a boxed local the field-init /
// static-init closure captures as an upvalue. Local is the synthetic enclosing-scope binding name.
// Synthesized by compileClass when lowering a `[expr] = init` field; never produced by the parser.
type PrecomputedKey struct {
	Local string
}

// PrivateMemberExpr is `Obj.#Name` (read). Assigning to it is a CompoundMemberAssign/MemberAssign
// is not used; a dedicated PrivateMemberAssign handles writes.
type PrivateMemberExpr struct {
	Obj      Expr
	Name     string
	Optional bool // o?.#x — short-circuit the enclosing optional chain when Obj is nullish
	Pos      Pos  // the private name, where a failed read points (V8's Property position)
	DotPos   Pos  // the `.` or `?.`: an optional read's position, and a compound write's or update's
}

// ReadPos is where a failed read of the member points: the name, or the `?.` of an optional one.
func (n *PrivateMemberExpr) ReadPos() Pos {
	if n.Optional {
		return n.DotPos
	}
	return n.Pos
}

// PrivateInExpr is the ergonomic-brand-check `#Name in Obj`: true iff Obj carries the private
// field/method #Name (i.e. was constructed by the class that declares it).
type PrivateInExpr struct {
	Name string
	Obj  Expr
	Pos  Pos // the private name's
}

// PrivateMemberAssign is `Obj.#Name = Value`, or a compound/logical form (`Obj.#Name += v`,
// `Obj.#Name ||= v`). Op is "" for a plain assignment, a binary operator for a compound
// assignment, or a logical operator ("||"/"&&"/"??") when Logical is set. Obj is evaluated once.
type PrivateMemberAssign struct {
	Obj     Expr
	Name    string
	Value   Expr
	Op      string
	Logical bool
	Pos     Pos // where a failed access points: a plain assignment's `=`, a compound one's `.`
	DotPos  Pos // the `.`, where V8 reports a name no enclosing class declares
	NamePos Pos // the private name: where a compound one's store reports
}

// PrivateFieldInit is a COMPILER-SYNTHESIZED node (never produced by the parser): it installs a
// class private field `this.#Name = Value` at construction time, creating the element (unlike
// PrivateMemberAssign, which requires it to already exist — the brand check). Name omits the `#`.
type PrivateFieldInit struct {
	Name  string
	Value Expr
}

// PrivateMethodInstall is a COMPILER-SYNTHESIZED node (never produced by the parser): it installs a
// class instance private METHOD or ACCESSOR onto `this` during InitializeInstanceElements (run by the
// field-init closure, after super returns). The shared method value (or the getter/setter for an
// accessor) was captured into a boxed enclosing-scope local at class definition (privMethodValLocal);
// this node reads it from that upvalue and adds the per-instance private element. Name omits the `#`.
// Accessor is true for a get/set member (the getter+setter locals); otherwise it is a data method.
type PrivateMethodInstall struct {
	Name     string
	Accessor bool
}

// ClassDecl is a class declaration statement (binds Name to the class).
type ClassDecl struct {
	Name  string
	Class *ClassExpr
	// Pos and End are where the declaration begins and ends.
	Pos, End Pos
}

// NewExpr is `new Callee(Args...)`.
type NewExpr struct {
	Callee Expr
	Args   []Expr
	Pos    Pos
}

// CondExpr is the ternary `Cond ? Then : Else`.
type CondExpr struct {
	Cond Expr
	Then Expr
	Else Expr
}

// NumberLit is a numeric literal. JS numbers are IEEE-754 doubles.
type NumberLit struct {
	Value float64
	// Octal is a leading-zero integer literal's spelling (`017`, `08`), which strict mode code may
	// not have.
	Octal Octal
	Pos   Pos
}

// StringLit holds a string literal as UTF-16 code units, preserving lone surrogates the
// way JS strings can (a Go string could not represent them).
type StringLit struct {
	Value []uint16
	// Raw is the source characters between the quotes (no escape processing), or "" when not preserved
	// (synthesized literals). Used to recognize a Use Strict Directive, which must be the exact text
	// `use strict` with NO escape sequences or line continuations.
	Raw string
	Pos Pos // the opening quote's
	// Octal is the literal's last escape strict mode code may not have (`'\01'`, `'\8'`), which V8 reports.
	Octal Octal
}

// BoolLit is a true/false literal.
type BoolLit struct {
	Value bool
}

// BigIntLit is a BigInt literal (`123n`), holding its value as a decimal string.
type BigIntLit struct {
	Value string
}

// TaggedTemplateExpr is a tagged template `tag`a${x}b“: Tag is called with a frozen "strings"
// array (the Cooked segments, with a `raw` property holding the Raw segments) followed by the
// interpolated Exprs. len(Cooked) == len(Raw) == len(Exprs)+1.
type TaggedTemplateExpr struct {
	Tag    Expr
	Cooked [][]uint16
	Raw    [][]uint16
	// CookedValid[i] is false when segment i has an invalid escape (e.g. `\01`, `\xg`): its cooked
	// value is undefined (legal only in a TAGGED template; the raw segment is still present).
	CookedValid []bool
	Exprs       []Expr
	Pos         Pos
}

// ImportPhase is a ModuleRequest's [[Phase]]: how far along its lifecycle the imported module is
// carried before the binding is produced.
//
//	PhaseEvaluation  the ordinary import — the module is loaded, linked and evaluated
//	PhaseSource      `import source` — the module is only LOADED; the binding is its ModuleSource
//	PhaseDefer       `import defer` — the module is loaded and linked, and evaluation is delayed
//	                 until the first access to a property of the deferred namespace
type ImportPhase uint8

const (
	PhaseEvaluation ImportPhase = iota
	PhaseSource
	PhaseDefer
)

// ImportDecl is an ES module import declaration. It binds local names in the module scope to
// bindings exported by the module identified by Source (a relative or bare specifier).
//
//	import "mod";                    // side-effect only (no bindings)
//	import d from "mod";             // Default = "d"
//	import * as ns from "mod";       // Namespace = "ns"
//	import { a, b as c } from "mod"; // Named = [{a,a},{b,c}]
//	import source s from "mod";      // PhaseSource, Default = "s"
//	import defer * as ns from "mod"; // PhaseDefer, Namespace = "ns"
type ImportDecl struct {
	Source       string
	Default      string       // local name for the default import ("" if none)
	DefaultPos   Pos          // where Default is
	DefaultEnd   Pos          // where it ends
	Pos          Pos          // the import keyword's
	NamespacePos Pos          // where Namespace is
	Namespace    string       // local name for `* as ns` ("" if none)
	Named        []ImportSpec // named imports
	// Phase is the declaration's ModuleRequest [[Phase]]: PhaseSource binds the module's
	// ModuleSource object (local name in Default), PhaseDefer binds a deferred namespace.
	Phase ImportPhase
	// Attributes is the `with { key: "value" }` clause in source order. The parser checks only the
	// shape; the compiler's validateImportAttrs rejects an unrecognized "type" value and leaves
	// unknown keys alone, as which keys a host honors is host-defined. A re-export's WithClause
	// is parsed but not kept: ExportDecl has no Attributes field.
	Attributes []ImportAttribute
}

// ImportSpec is one named import: the source module's Imported export bound to the local name.
type ImportSpec struct {
	Imported string
	Local    string
	Pos      Pos // the imported name, where a link error about it points
	End      Pos // where the imported name ends
	LocalPos Pos // where Local is
}

// ImportAttribute is one `key: "value"` entry of an ImportDecl's WithClause.
type ImportAttribute struct {
	Key   string
	Value string
}

// ExportDecl is an ES module export declaration in any form.
//
//	export const a = 1;          // Decl set, IsDefault false  -> exports "a"
//	export default <expr>;       // Default set, IsDefault true -> exports "default"
//	export default function f(){} // Decl (FuncDecl), IsDefault true
//	export { a, b as c };        // Named = [{a,a},{b,c}]
//	export { a } from "mod";     // Named + Source (re-export)
//	export * from "mod";         // Star + Source
//	export * as ns from "mod";   // Star + StarAs + Source
type ExportDecl struct {
	Decl      Stmt         // wrapped declaration (`export <decl>` / `export default fn|class`); nil otherwise
	Default   Expr         // `export default <expr>`; nil otherwise
	IsDefault bool         // an `export default` form
	Named     []ExportSpec // `export { ... }` (with Source set, a re-export)
	Star      bool         // `export * [as ns] from ...`
	StarAs    string       // `export * as ns` ("" for a plain star)
	Source    string       // re-export / star source specifier ("" for a local export)
	// Pos and End are the extent of what follows `export` that V8 reports a conflict at: the declaration
	// (its semicolon included), the default keyword through its expression or declaration, or the name
	// a star export exports.
	Pos, End Pos
}

// ExportSpec is one named export: the Local name (in the source module for a re-export)
// surfaced under the Exported name.
type ExportSpec struct {
	Local    string
	Exported string
	Pos      Pos // the local name (the source module's export, for a re-export)
	End      Pos // where the exported name ends
}

// ImportCall is a dynamic `import(Arg)` expression: it evaluates to a promise for the module
// namespace object of the resolved specifier.
type ImportCall struct {
	Arg     Expr
	Options Expr // the optional second argument (import attributes / options object), or nil
	// Phase is the call's [[Phase]]. PhaseSource (`import.source(Arg)`) settles the promise with the
	// module's ModuleSource object and never evaluates it; PhaseDefer (`import.defer(Arg)`) settles it
	// with the module's DEFERRED namespace, whose first property access evaluates the module.
	Phase ImportPhase
}

// ImportMeta is the `import.meta` meta-property (an object holding host metadata about the
// current module).
type ImportMeta struct{}

// NewTargetExpr is the `new.target` meta-property: the constructor invoked by `new` in the
// current function, or undefined for an ordinary call.
type NewTargetExpr struct{ Pos Pos } // Pos is the target name's

// NullLit is the null literal.
type NullLit struct{}

// Ident is an identifier reference.
type Ident struct {
	Name string
	Pos  Pos // where it is read; 0 for one the parser wrote
}

// BinaryExpr is a binary operation. Op is the operator text ("+", "-", "*", ...).
type BinaryExpr struct {
	Op    string
	Left  Expr
	Right Expr
	Pos   Pos // the operator's; 0 for one the parser wrote (a template's joins, a compound assignment's)
}

func (*Program) aNode()              {}
func (*ExprStmt) aNode()             {}
func (*ImportDecl) aNode()           {}
func (*ExportDecl) aNode()           {}
func (*ImportCall) aNode()           {}
func (*ImportMeta) aNode()           {}
func (*NewTargetExpr) aNode()        {}
func (*OptChainExpr) aNode()         {}
func (*VarDecl) aNode()              {}
func (*UsingDecl) aNode()            {}
func (*BlockStmt) aNode()            {}
func (*IfStmt) aNode()               {}
func (*WhileStmt) aNode()            {}
func (*DoWhileStmt) aNode()          {}
func (*SeqExpr) aNode()              {}
func (*EmptyStmt) aNode()            {}
func (*FuncDecl) aNode()             {}
func (*ReturnStmt) aNode()           {}
func (*ForStmt) aNode()              {}
func (*BreakStmt) aNode()            {}
func (*ContinueStmt) aNode()         {}
func (*ThrowStmt) aNode()            {}
func (*WithStmt) aNode()             {}
func (*TryStmt) aNode()              {}
func (*SwitchStmt) aNode()           {}
func (*ThisExpr) aNode()             {}
func (*ObjectLit) aNode()            {}
func (*ArrayLit) aNode()             {}
func (*MemberExpr) aNode()           {}
func (*MemberAssignExpr) aNode()     {}
func (*NewExpr) aNode()              {}
func (*ClassExpr) aNode()            {}
func (*SuperCallExpr) aNode()        {}
func (*SuperMemberExpr) aNode()      {}
func (*SuperMemberAssign) aNode()    {}
func (*SuperMemberCompound) aNode()  {}
func (*SuperMemberUpdate) aNode()    {}
func (*PrivateMemberExpr) aNode()    {}
func (*PrecomputedKey) aNode()       {}
func (*PrivateInExpr) aNode()        {}
func (*PrivateMemberAssign) aNode()  {}
func (*PrivateFieldInit) aNode()     {}
func (*PrivateMethodInstall) aNode() {}
func (*ClassDecl) aNode()            {}
func (*DestructureAssign) aNode()    {}
func (*CompoundMemberAssign) aNode() {}
func (*LabeledStmt) aNode()          {}
func (*YieldExpr) aNode()            {}
func (*RegExpLit) aNode()            {}
func (*AwaitExpr) aNode()            {}
func (*CondExpr) aNode()             {}
func (*UnaryExpr) aNode()            {}
func (*UpdateExpr) aNode()           {}
func (*NumberLit) aNode()            {}
func (*StringLit) aNode()            {}
func (*BigIntLit) aNode()            {}
func (*TaggedTemplateExpr) aNode()   {}
func (*BoolLit) aNode()              {}
func (*NullLit) aNode()              {}
func (*Ident) aNode()                {}
func (*BinaryExpr) aNode()           {}
func (*AssignExpr) aNode()           {}
func (*FuncLit) aNode()              {}
func (*CallExpr) aNode()             {}
func (*SpreadExpr) aNode()           {}
func (*ForOfStmt) aNode()            {}
func (*ForInStmt) aNode()            {}
func (*InvalidExpr) aNode()          {}
func (*InvalidStmt) aNode()          {}

func (*ExprStmt) aStmt()     {}
func (*ImportDecl) aStmt()   {}
func (*ExportDecl) aStmt()   {}
func (*VarDecl) aStmt()      {}
func (*UsingDecl) aStmt()    {}
func (*BlockStmt) aStmt()    {}
func (*IfStmt) aStmt()       {}
func (*WhileStmt) aStmt()    {}
func (*DoWhileStmt) aStmt()  {}
func (*EmptyStmt) aStmt()    {}
func (*FuncDecl) aStmt()     {}
func (*ReturnStmt) aStmt()   {}
func (*ForStmt) aStmt()      {}
func (*BreakStmt) aStmt()    {}
func (*ContinueStmt) aStmt() {}
func (*ThrowStmt) aStmt()    {}
func (*WithStmt) aStmt()     {}
func (*TryStmt) aStmt()      {}
func (*SwitchStmt) aStmt()   {}
func (*ClassDecl) aStmt()    {}
func (*LabeledStmt) aStmt()  {}
func (*ForOfStmt) aStmt()    {}
func (*ForInStmt) aStmt()    {}
func (*InvalidStmt) aStmt()  {}

func (*NumberLit) aExpr()            {}
func (*StringLit) aExpr()            {}
func (*ImportCall) aExpr()           {}
func (*ImportMeta) aExpr()           {}
func (*NewTargetExpr) aExpr()        {}
func (*OptChainExpr) aExpr()         {}
func (*BigIntLit) aExpr()            {}
func (*TaggedTemplateExpr) aExpr()   {}
func (*BoolLit) aExpr()              {}
func (*NullLit) aExpr()              {}
func (*Ident) aExpr()                {}
func (*BinaryExpr) aExpr()           {}
func (*AssignExpr) aExpr()           {}
func (*FuncLit) aExpr()              {}
func (*CallExpr) aExpr()             {}
func (*SeqExpr) aExpr()              {}
func (*SpreadExpr) aExpr()           {}
func (*UnaryExpr) aExpr()            {}
func (*UpdateExpr) aExpr()           {}
func (*ThisExpr) aExpr()             {}
func (*ObjectLit) aExpr()            {}
func (*ArrayLit) aExpr()             {}
func (*MemberExpr) aExpr()           {}
func (*MemberAssignExpr) aExpr()     {}
func (*NewExpr) aExpr()              {}
func (*ClassExpr) aExpr()            {}
func (*SuperCallExpr) aExpr()        {}
func (*SuperMemberExpr) aExpr()      {}
func (*SuperMemberAssign) aExpr()    {}
func (*SuperMemberCompound) aExpr()  {}
func (*SuperMemberUpdate) aExpr()    {}
func (*PrivateMemberExpr) aExpr()    {}
func (*PrecomputedKey) aExpr()       {}
func (*PrivateInExpr) aExpr()        {}
func (*PrivateMemberAssign) aExpr()  {}
func (*PrivateFieldInit) aExpr()     {}
func (*PrivateMethodInstall) aExpr() {}
func (*DestructureAssign) aExpr()    {}
func (*CompoundMemberAssign) aExpr() {}
func (*YieldExpr) aExpr()            {}
func (*RegExpLit) aExpr()            {}
func (*AwaitExpr) aExpr()            {}
func (*CondExpr) aExpr()             {}
func (*InvalidExpr) aExpr()          {}

// Octal is a literal's spelling strict mode code may not have, and the extent V8 reports it at; the
// zero Octal is none.
type Octal struct {
	Kind     OctalKind
	Pos, End Pos
}

// OctalKind is which spelling an Octal is.
type OctalKind uint8

const (
	NoOctal            OctalKind = iota
	OctalLiteral                 // a LegacyOctalIntegerLiteral, `017`
	LeadingZeroDecimal           // a NonOctalDecimalIntegerLiteral, `08`, `09.5`
	OctalEscape                  // a LegacyOctalEscapeSequence, `\01`, `\7`
	Escape8Or9                   // a NonOctalDecimalEscapeSequence, `\8`
)
