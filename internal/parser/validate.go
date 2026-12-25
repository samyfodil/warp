package parser

import (
	"errors"

	"github.com/samyfodil/warp/internal/ast"
)

// Early-error checks the grammar alone does not make, reported as V8 reports them: its message, at
// the place it gives (see earlyError):
//
//   - Lexical redeclaration: a let/const/class (and, in a block, a function declaration) name
//     declared twice in one scope, or also declared as a var in the same scope, at the declaration
//     V8 reads second.
//   - Declarations compared across a scope boundary: a catch Block against its CatchParameter
//     (checkCatchBody, 14.15.1 + Annex B B.3.4) and a loop body against its for head
//     (checkForBodyVarConflict, 14.7.4.1 / 14.7.5.1).
//   - `let` as the bound name of a let/const declaration (noLetBinding, 14.3.1.1).
//   - Strict-mode literal early errors: a legacy octal number (12.9.3.1) or escape (12.9.4.1), the
//     Octal the parser records on the literal.
//   - Strict-mode reserved words as a REFERENCE (13.1.1, strictBadRef).
//
// checkScope's walk does not descend into function expression or class-expression method bodies,
// which keeps it conservative. strictCheck's walk does, so the checks needing no scope context hang
// off it.

// checkEarlyErrors validates a program body for the early errors above, plus the strict-mode
// early errors (gated on a strict context — see strictCheck).
func checkEarlyErrors(body []ast.Stmt, sawSuper, sawPrivate bool) error {
	if err := checkScope(body, true); err != nil {
		return err
	}
	if err := checkPrivateNames(body, sawPrivate); err != nil {
		return err
	}
	if err := checkSuperContext(body, false, sawSuper); err != nil { // a Script's top level has no [[HomeObject]]
		return err
	}
	return strictCheck(body, hasUseStrict(body))
}

// strictReserved are identifiers that may not be used as binding names in strict mode.
var strictReserved = map[string]bool{
	"implements": true, "interface": true, "let": true, "package": true,
	"private": true, "protected": true, "public": true, "static": true, "yield": true,
}

// strictBadBinding reports whether name is forbidden as a binding/assignment target in strict
// mode (the future-reserved words plus eval/arguments).
func strictBadBinding(name string) bool {
	return name == "eval" || name == "arguments" || strictReserved[name]
}

// strictBadRef reports whether name is forbidden as an IdentifierReference or a LabelIdentifier in
// strict mode (13.1.1: the nine future-reserved words). Not strictBadBinding: `eval` and `arguments`
// are forbidden only as bindings and assignment targets (13.15.1) and stay readable.
func strictBadRef(name string) bool {
	return strictReserved[name]
}

// hasUseStrict reports whether a body begins with a "use strict" directive prologue (a leading
// run of string-literal expression statements containing "use strict").
func hasUseStrict(body []ast.Stmt) bool { return useStrictDirective(body) != nil }

// useStrictDirective is the "use strict" directive in body's directive prologue, or nil.
func useStrictDirective(body []ast.Stmt) *ast.StringLit {
	for _, s := range body {
		es, ok := s.(*ast.ExprStmt)
		if !ok {
			return nil
		}
		sl, ok := es.X.(*ast.StringLit)
		if !ok {
			return nil
		}
		// A Use Strict Directive is the EXACT source text `use strict` (no escapes), so match the RAW
		// characters — `'use\u0020strict'` decodes to "use strict" but is NOT a directive.
		if sl.Raw == "use strict" {
			return sl
		}
	}
	return nil
}

func utf16ToRunes(u []uint16) []rune {
	r := make([]rune, 0, len(u))
	for _, c := range u {
		r = append(r, rune(c)) // BMP-only is fine for directive matching
	}
	return r
}

// strictCheck walks statements (and the expressions within them) enforcing the strict-mode early
// errors; the checks fire only when strict is true.
func strictCheck(list []ast.Stmt, strict bool) error {
	for _, s := range list {
		if err := strictStmt(s, strict); err != nil {
			return err
		}
	}
	return nil
}

func strictStmt(s ast.Stmt, strict bool) error {
	switch n := s.(type) {
	case *ast.ExprStmt:
		return strictExpr(n.X, strict)
	case *ast.VarDecl:
		lexical := n.Kind == "let" || n.Kind == "const"
		for _, b := range n.Bindings {
			var err error
			walkPatternNames(b.Target, func(name string, pos ast.Pos) {
				switch {
				case err != nil:
				case lexical && name == "let":
					err = earlyAt(pos, "let is disallowed as a lexically bound name")
				case strict && strictBadBinding(name):
					err = strictBindErr(name, pos)
				}
			})
			if err != nil {
				return err
			}
			if err := strictPat(b.Target, strict); err != nil {
				return err
			}
			if b.Init != nil {
				if err := strictExpr(b.Init, strict); err != nil {
					return err
				}
			}
		}
	case *ast.WithStmt:
		if strict {
			return earlyAt(n.Pos, "Strict mode code may not include a with statement")
		}
		if err := strictExpr(n.Obj, strict); err != nil {
			return err
		}
		return strictStmt(n.Body, strict)
	case *ast.FuncDecl:
		// A body's "use strict" makes the function's name strict mode code too.
		fnStrict := strict || hasUseStrict(n.Body)
		if fnStrict && strictBadBinding(n.Name) {
			return strictBindErr(n.Name, n.NamePos)
		}
		return strictFunc(n.Params, n.Rest, n.RestPos, n.Body, fnStrict, false)
	case *ast.ClassDecl:
		// NOT gated on `strict`: 11.2.2 makes ALL parts of a ClassDeclaration strict mode code, and the
		// BindingIdentifier is one of them — `class static {}` and `class eval {}` are Syntax Errors in a
		// sloppy script too. (strictClass repeats this for the expression form's own name.)
		if strictBadBinding(n.Name) {
			return strictBindErr(n.Name, n.Class.NamePos)
		}
		return strictClass(n.Class, strict) // class bodies are always strict
	case *ast.BlockStmt:
		if strict && n.IfFunction {
			return earlyAt(n.Body[0].(*ast.FuncDecl).Pos, "In strict mode code, functions can only be declared at top level or inside a block.")
		}
		if err := strictRepeatedFuncs(n.Body, strict); err != nil {
			return err
		}
		return strictCheck(n.Body, strict)
	case *ast.IfStmt:
		if err := strictExpr(n.Cond, strict); err != nil {
			return err
		}
		if err := strictStmt(n.Then, strict); err != nil {
			return err
		}
		if n.Else != nil {
			return strictStmt(n.Else, strict)
		}
	case *ast.WhileStmt:
		if err := strictExpr(n.Cond, strict); err != nil {
			return err
		}
		return strictStmt(n.Body, strict)
	case *ast.DoWhileStmt:
		if err := strictStmt(n.Body, strict); err != nil {
			return err
		}
		return strictExpr(n.Cond, strict)
	case *ast.ForStmt:
		if n.Init != nil {
			if err := strictStmt(n.Init, strict); err != nil {
				return err
			}
		}
		if n.Test != nil {
			if err := strictExpr(n.Test, strict); err != nil {
				return err
			}
		}
		if n.Update != nil {
			if err := strictExpr(n.Update, strict); err != nil {
				return err
			}
		}
		return strictStmt(n.Body, strict)
	case *ast.ForOfStmt:
		if err := noLetBinding(forDecls(n.Kind, n.Name, n.NamePos, n.Pat)); err != nil {
			return err
		}
		if strict && n.Name != "" && strictBadBinding(n.Name) {
			return strictBindErr(n.Name, n.NamePos)
		}
		if err := strictPat(n.Pat, strict); err != nil {
			return err
		}
		if err := strictExpr(n.Source, strict); err != nil {
			return err
		}
		return strictStmt(n.Body, strict)
	case *ast.ForInStmt:
		if strict && n.InitAnnexB {
			return earlySpan(n.NamePos, n.InitEnd, "for-in loop variable declaration may not have an initializer.")
		}
		if err := noLetBinding(forDecls(n.Kind, n.Name, n.NamePos, n.Pat)); err != nil {
			return err
		}
		if strict && n.Name != "" && strictBadBinding(n.Name) {
			return strictBindErr(n.Name, n.NamePos)
		}
		if err := strictPat(n.Pat, strict); err != nil {
			return err
		}
		if err := strictExpr(n.Source, strict); err != nil {
			return err
		}
		return strictStmt(n.Body, strict)
	case *ast.LabeledStmt:
		// LabelIdentifier is an Identifier, so 13.1.1's strict clause reaches a label too: `static: ;`
		// is legal sloppy code and a Syntax Error under "use strict" or inside a class body.
		if strict && strictBadRef(n.Label) {
			return strictLabelErr(n.Label, n.LabelPos)
		}
		return strictStmt(n.Body, strict)
	case *ast.BreakStmt:
		if strict && strictBadRef(n.Label) {
			return strictLabelErr(n.Label, n.LabelPos)
		}
	case *ast.ContinueStmt:
		if strict && strictBadRef(n.Label) {
			return strictLabelErr(n.Label, n.LabelPos)
		}
	case *ast.SwitchStmt:
		if err := strictExpr(n.Disc, strict); err != nil {
			return err
		}
		var body []ast.Stmt
		for _, c := range n.Cases {
			body = append(body, c.Body...)
		}
		if err := strictRepeatedFuncs(body, strict); err != nil {
			return err
		}
		for _, c := range n.Cases {
			if c.Test != nil {
				if err := strictExpr(c.Test, strict); err != nil {
					return err
				}
			}
			if err := strictCheck(c.Body, strict); err != nil {
				return err
			}
		}
	case *ast.TryStmt:
		if strict && n.CatchParam != "" && strictBadBinding(n.CatchParam) {
			return strictBindErr(n.CatchParam, n.CatchParamPos)
		}
		if err := strictCheck(n.Body, strict); err != nil {
			return err
		}
		if err := strictCheck(n.CatchBody, strict); err != nil {
			return err
		}
		return strictCheck(n.Finally, strict)
	case *ast.ReturnStmt:
		if n.Value != nil {
			return strictExpr(n.Value, strict)
		}
	case *ast.ThrowStmt:
		return strictExpr(n.Value, strict)
	}
	return nil
}

// strictExpr walks an expression, checking strict assignment targets and descending into
// nested functions (each with its own strictness).
func strictExpr(e ast.Expr, strict bool) error {
	switch n := e.(type) {
	case *ast.Ident:
		// An IdentifierReference. Every other Ident-shaped position in this AST is a plain string
		// field (MemberExpr.Key, ClassMethod.Name, LabeledStmt.Label, a PrivateIdentifier's Name…),
		// so reaching an *ast.Ident here really is a reference, never a property or method name —
		// `o.static`, `class A { static(){} }` and `#static` all stay legal.
		if strict && strictBadRef(n.Name) {
			return strictRefErr(n.Name, n.Pos)
		}
	case *ast.AssignExpr:
		if strict && strictBadBinding(n.Name) {
			return strictAssignErr(n.Name, n.NamePos)
		}
		return strictExpr(n.Value, strict)
	case *ast.UpdateExpr:
		if strict && strictBadBinding(n.Name) {
			return strictAssignErr(n.Name, n.NamePos)
		}
		if n.Target != nil { // `o[static]++` — the member target is an ordinary expression
			return strictExpr(n.Target, strict)
		}
		if n.PrivTarget != nil {
			return strictExpr(n.PrivTarget, strict)
		}
	case *ast.UnaryExpr:
		// `delete x` where x is an unqualified identifier is a SyntaxError in strict mode.
		if strict && n.Op == "delete" {
			if id, ok := n.X.(*ast.Ident); ok {
				return earlyAt(id.Pos, "Delete of an unqualified identifier in strict mode.")
			}
		}
		return strictExpr(n.X, strict)
	case *ast.FuncLit:
		fnStrict := strict || hasUseStrict(n.Body)
		if fnStrict && n.Name != "" && strictBadBinding(n.Name) {
			return strictBindErr(n.Name, n.NamePos)
		}
		// Arrows and methods forbid duplicate params even in sloppy mode (so does a non-simple
		// list, handled inside checkParams).
		return strictFunc(n.Params, n.Rest, n.RestPos, n.Body, fnStrict, n.IsArrow || n.IsMethod)
	case *ast.BinaryExpr:
		if err := strictExpr(n.Left, strict); err != nil {
			return err
		}
		return strictExpr(n.Right, strict)
	case *ast.CondExpr:
		if err := strictExpr(n.Cond, strict); err != nil {
			return err
		}
		if err := strictExpr(n.Then, strict); err != nil {
			return err
		}
		return strictExpr(n.Else, strict)
	case *ast.SeqExpr:
		for _, x := range n.Exprs {
			if err := strictExpr(x, strict); err != nil {
				return err
			}
		}
	case *ast.CallExpr:
		if err := strictExpr(n.Callee, strict); err != nil {
			return err
		}
		return strictExprs(n.Args, strict)
	case *ast.NewExpr:
		if err := strictExpr(n.Callee, strict); err != nil {
			return err
		}
		return strictExprs(n.Args, strict)
	case *ast.MemberExpr:
		if err := strictExpr(n.Obj, strict); err != nil {
			return err
		}
		if n.Computed {
			return strictExpr(n.KeyExpr, strict)
		}
	case *ast.MemberAssignExpr:
		if err := strictExpr(n.Obj, strict); err != nil {
			return err
		}
		if n.Computed {
			if err := strictExpr(n.KeyExpr, strict); err != nil {
				return err
			}
		}
		return strictExpr(n.Value, strict)
	case *ast.CompoundMemberAssign:
		if err := strictExpr(n.Obj, strict); err != nil {
			return err
		}
		if n.Computed {
			if err := strictExpr(n.KeyExpr, strict); err != nil {
				return err
			}
		}
		return strictExpr(n.Value, strict)
	case *ast.OptChainExpr:
		return strictExpr(n.Expr, strict)
	case *ast.TaggedTemplateExpr:
		if err := strictExpr(n.Tag, strict); err != nil {
			return err
		}
		return strictExprs(n.Exprs, strict)
	case *ast.SuperCallExpr:
		return strictExprs(n.Args, strict)
	case *ast.SuperMemberExpr:
		if n.Computed {
			return strictExpr(n.KeyExpr, strict)
		}
	case *ast.SuperMemberAssign:
		if n.Computed {
			if err := strictExpr(n.KeyExpr, strict); err != nil {
				return err
			}
		}
		return strictExpr(n.Value, strict)
	case *ast.SuperMemberCompound:
		if n.Computed {
			if err := strictExpr(n.KeyExpr, strict); err != nil {
				return err
			}
		}
		return strictExpr(n.Value, strict)
	case *ast.SuperMemberUpdate:
		if n.Computed {
			return strictExpr(n.KeyExpr, strict)
		}
	case *ast.PrivateMemberExpr:
		return strictExpr(n.Obj, strict)
	case *ast.PrivateMemberAssign:
		if err := strictExpr(n.Obj, strict); err != nil {
			return err
		}
		return strictExpr(n.Value, strict)
	case *ast.PrivateInExpr:
		return strictExpr(n.Obj, strict)
	case *ast.ImportCall:
		if err := strictExpr(n.Arg, strict); err != nil {
			return err
		}
		return strictExpr(n.Options, strict)
	case *ast.SpreadExpr:
		return strictExpr(n.X, strict)
	case *ast.ObjectLit:
		for _, p := range n.Props {
			if strict && p.KeyOctal.Kind != ast.NoOctal {
				return octalErr(p.KeyOctal)
			}
			if p.Computed {
				if err := strictExpr(p.KeyExpr, strict); err != nil {
					return err
				}
			}
			if err := strictExpr(p.Value, strict); err != nil {
				return err
			}
		}
	case *ast.DestructureAssign:
		if err := strictPat(n.Target, strict); err != nil {
			return err
		}
		return strictExpr(n.Value, strict)
	case *ast.ArrayLit:
		return strictExprs(n.Elems, strict)
	case *ast.YieldExpr:
		if n.Arg != nil {
			return strictExpr(n.Arg, strict)
		}
	case *ast.AwaitExpr:
		return strictExpr(n.Arg, strict)
	case *ast.ClassExpr:
		return strictClass(n, strict)
	case *ast.NumberLit:
		if strict && n.Octal.Kind != ast.NoOctal {
			return octalErr(n.Octal)
		}
	case *ast.StringLit:
		if strict && n.Octal.Kind != ast.NoOctal {
			return octalErr(n.Octal)
		}
	}
	return nil
}

func strictExprs(list []ast.Expr, strict bool) error {
	for _, e := range list {
		if e == nil {
			continue
		}
		if err := strictExpr(e, strict); err != nil {
			return err
		}
	}
	return nil
}

// strictClass validates a class. 11.2.2: "All parts of a ClassDeclaration or a ClassExpression are
// strict mode code", so every part is walked with strict=true regardless of the enclosing mode:
// the class's BindingIdentifier, heritage, computed element names, constructor and method bodies and
// their parameter defaults, field initializers and `static { … }` blocks. Only field/method NAMES
// are exempt (IdentifierName, not a reference): `class A { static(){} }` and `#static` stay legal.
// `class A { x = yield; }` is a Syntax Error through strictBadRef.
//
// Decorators take outerStrict: a DecoratorList precedes `class` and is evaluated in the enclosing
// scope; test262's decorator-call-expr-identifier-reference-yield.js is [noStrict] and valid.
func strictClass(c *ast.ClassExpr, outerStrict bool) error {
	if c == nil {
		return nil
	}
	// A class EXPRESSION's own name binds inside the class, and the class is strict: `var C = class
	// static {}` is an error even in sloppy code. (The declaration form is checked by strictStmt,
	// which sees the name before Class may be nil.)
	if c.Name != "" && strictBadBinding(c.Name) {
		return strictBindErr(c.Name, c.NamePos)
	}
	if err := strictExpr(c.Super, true); err != nil {
		return err
	}
	if err := strictExprs(c.Decorators, outerStrict); err != nil {
		return err
	}
	if c.HasCtor {
		if err := strictFunc(c.CtorParams, c.CtorRest, c.CtorRestPos, c.CtorBody, true, true); err != nil {
			return err
		}
	}
	for i := range c.Methods {
		m := &c.Methods[i]
		if m.Computed {
			if err := strictExpr(m.KeyExpr, true); err != nil {
				return err
			}
		}
		if err := strictExprs(m.Decorators, outerStrict); err != nil {
			return err
		}
		if err := strictFunc(m.Params, m.Rest, m.RestPos, m.Body, true, true); err != nil {
			return err
		}
	}
	for i := range c.Fields {
		f := &c.Fields[i]
		if f.Computed {
			if err := strictExpr(f.KeyExpr, true); err != nil {
				return err
			}
		}
		if err := strictExprs(f.Decorators, outerStrict); err != nil {
			return err
		}
		if err := strictExpr(f.Init, true); err != nil {
			return err
		}
		if f.Block != nil { // a `static { … }` initializer block
			if err := strictCheck(f.Block, true); err != nil {
				return err
			}
		}
	}
	return nil
}

// strictFunc runs the whole per-function strict battery over one parameter list + body: the
// "use strict"-with-non-simple-params rule, the parameter name rules, the param/body lexical
// conflict, the parameter DEFAULTS (ordinary expressions, and the only place a reference can hide in
// a signature — `function f(a = static)`), and finally the body. alwaysNoDup is checkParams'
// arrow/method flag.
func strictFunc(params []ast.Param, rest string, restPos ast.Pos, body []ast.Stmt, strict, alwaysNoDup bool) error {
	if err := checkUseStrictParams(params, rest, body); err != nil {
		return err
	}
	if err := checkParams(params, rest, restPos, strict, alwaysNoDup); err != nil {
		return err
	}
	if err := checkParamBodyConflict(params, rest, restPos, body); err != nil {
		return err
	}
	for i := range params {
		p := &params[i]
		if err := strictPat(p.Pat, strict); err != nil {
			return err
		}
		if err := strictExpr(p.Default, strict); err != nil {
			return err
		}
	}
	return strictCheck(body, strict)
}

// nonSimpleParams reports whether a parameter list is non-simple (has a default, a
// destructuring pattern, or a rest parameter).
func nonSimpleParams(params []ast.Param, rest string) bool {
	if rest != "" {
		return true
	}
	for _, p := range params {
		if p.Default != nil || p.Pat != nil {
			return true
		}
	}
	return false
}

// checkUseStrictParams enforces that a function with a non-simple parameter list may not have
// an explicit "use strict" directive in its body (a Syntax Error per the spec), at the directive.
func checkUseStrictParams(params []ast.Param, rest string, body []ast.Stmt) error {
	if !nonSimpleParams(params, rest) {
		return nil
	}
	if d := useStrictDirective(body); d != nil {
		return earlyAt(d.Pos, "Illegal 'use strict' directive in function with non-simple parameter list")
	}
	return nil
}

// walkParams calls yield for each name a parameter list binds and where it is, in order.
func walkParams(params []ast.Param, rest string, restPos ast.Pos, yield func(name string, pos ast.Pos)) {
	for _, p := range params {
		if p.Pat != nil {
			walkPatternNames(p.Pat, yield)
		} else {
			yield(p.Name, p.Pos)
		}
	}
	if rest != "" {
		yield(rest, restPos)
	}
}

// checkParams enforces parameter early errors: duplicate names (when strict, an arrow/method,
// or a non-simple parameter list) and forbidden names (when strict).
func checkParams(params []ast.Param, rest string, restPos ast.Pos, strict, alwaysNoDup bool) error {
	dupCheck := strict || alwaysNoDup || nonSimpleParams(params, rest)
	seen := map[string]bool{}
	var err error
	walkParams(params, rest, restPos, func(name string, pos ast.Pos) {
		switch {
		case err != nil:
		case strict && strictBadBinding(name):
			err = strictBindErr(name, pos)
		case dupCheck && seen[name]:
			err = earlyAt(pos, "Duplicate parameter name not allowed in this context")
		default:
			seen[name] = true
		}
	})
	return err
}

// checkParamBodyConflict enforces the early error that a function parameter name must not also be a
// lexical declaration (let/const/class) at the top level of the function body — in any mode. (A var
// or a nested-block let does not conflict.) The BoundNames of FormalParameters and the
// LexicallyDeclaredNames of FunctionBody must be disjoint.
func checkParamBodyConflict(params []ast.Param, rest string, restPos ast.Pos, body []ast.Stmt) error {
	pnames := map[string]bool{}
	walkParams(params, rest, restPos, func(name string, _ ast.Pos) { pnames[name] = true })
	if len(pnames) == 0 {
		return nil
	}
	for _, s := range body {
		switch n := s.(type) {
		case *ast.VarDecl:
			if n.Kind == "let" || n.Kind == "const" {
				for _, b := range n.Bindings {
					var err error
					walkPatternNames(b.Target, func(name string, pos ast.Pos) {
						if err == nil && pnames[name] {
							err = nameDecl(name, pos).redeclared()
						}
					})
					if err != nil {
						return err
					}
				}
			}
		case *ast.ClassDecl:
			if pnames[n.Name] {
				return classDecl(n).redeclared()
			}
		}
	}
	return nil
}

// strictBindErr is the error of binding name, at pos, in strict code: eval and arguments, or a
// strict mode reserved word.
func strictBindErr(name string, pos ast.Pos) error {
	if name == "eval" || name == "arguments" {
		return earlyAt(pos, "Unexpected eval or arguments in strict mode")
	}
	return earlyAt(pos, "Unexpected strict mode reserved word")
}

// strictAssignErr is the error of assigning eval or arguments, at pos, in strict code.
func strictAssignErr(name string, pos ast.Pos) error { return strictBindErr(name, pos) }

// strictRefErr is 13.1.1's error for reading a future-reserved word, at pos, in strict code.
func strictRefErr(_ string, pos ast.Pos) error {
	return earlyAt(pos, "Unexpected strict mode reserved word")
}

// strictLabelErr is the error of a future-reserved word as a label, at pos, in strict code.
func strictLabelErr(_ string, pos ast.Pos) error {
	return earlyAt(pos, "Unexpected strict mode reserved word")
}

// strictPat walks a destructuring pattern for the strict-mode early errors that live in it. A
// pattern is not made only of binding names: an object pattern carries SOURCE KEYS, and a numeric
// key spelled `08` / `08.5` is the same strict Syntax Error there as in expression position
// (`var {08.5: q} = o`). Defaults are ordinary expressions and are walked as such.
func strictPat(p ast.Pat, strict bool) error {
	switch n := p.(type) {
	case *ast.IdentPat:
		// A binding or an assignment target: eval and arguments are as forbidden as the reserved
		// words (13.15.1 for an assignment pattern's leaf).
		if strict && strictBadBinding(n.Name) {
			return strictBindErr(n.Name, n.Pos)
		}
	case *ast.MemberPat:
		if n.Member != nil {
			return strictExpr(n.Member, strict)
		}
	case *ast.PrivateMemberPat:
		return strictExpr(n.Obj, strict)
	case *ast.SuperMemberPat:
		return strictExpr(n.KeyExpr, strict)
	case *ast.ArrayPat:
		for _, el := range n.Elems {
			if err := strictPat(el.Pat, strict); err != nil {
				return err
			}
			if err := strictExpr(el.Default, strict); err != nil {
				return err
			}
		}
		if strict && n.Rest != "" && strictBadBinding(n.Rest) {
			return strictBindErr(n.Rest, n.RestPos)
		}
		return strictPat(n.RestPat, strict)
	case *ast.ObjectPat:
		for _, pr := range n.Props {
			if strict && pr.KeyOctal.Kind != ast.NoOctal {
				return octalErr(pr.KeyOctal)
			}
			if pr.Computed {
				if err := strictExpr(pr.KeyExpr, strict); err != nil {
					return err
				}
			}
			if err := strictPat(pr.Value, strict); err != nil {
				return err
			}
			if err := strictExpr(pr.Default, strict); err != nil {
				return err
			}
		}
		if strict && n.Rest != "" && strictBadBinding(n.Rest) {
			return strictBindErr(n.Rest, n.RestPos)
		}
		return strictPat(n.RestPat, strict)
	}
	return nil
}

// checkScope validates the declarations directly in one scope (list) and recurses into nested
// scopes. topLevel is true for a script or function body, where function declarations are
// var-scoped; false for a block or switch body, where they are lexical.
func checkScope(list []ast.Stmt, topLevel bool) error {
	return checkScopeBound(list, topLevel, nil)
}

// checkScopeBound is checkScope plus `bound`: names already lexically bound in this same scope from
// OUTSIDE the statement list — a catch Block's CatchParameter, which 14.15.1 forbids the Block's own
// LexicallyDeclaredNames from containing. They seed the duplicate set but deliberately NOT lexOrder,
// so the lexical-vs-var loop below does not fire for them: Annex B B.3.4 keeps `catch (e) { var e; }`
// legal, and checkCatchBody applies the var half of the rule itself, gated the way B.3.4 gates it.
func checkScopeBound(list []ast.Stmt, topLevel bool, bound []decl) error {
	lex := map[string]bool{}
	for _, d := range bound {
		lex[d.name] = true
	}
	// V8 reads declarations in order, so of all the conflicts here and in the scopes nested here it
	// reports the one whose second declaration comes first.
	var first error
	var lexOrder []decl
	addLex := func(d decl) {
		if lex[d.name] {
			first = earlier(first, d.redeclared())
			return
		}
		lex[d.name] = true
		lexOrder = append(lexOrder, d)
	}
	addPat := func(name string, pos ast.Pos) { addLex(nameDecl(name, pos)) }

	vars := map[string]decl{}
	collectVars(list, vars)
	plainFuncs := map[string]bool{} // the lexical names a plain function declaration bound

	for _, s := range list {
		switch n := s.(type) {
		case *ast.VarDecl:
			if n.Kind == "let" || n.Kind == "const" {
				for _, b := range n.Bindings {
					walkPatternNames(b.Target, addPat)
				}
			}
		case *ast.UsingDecl:
			for _, b := range n.Bindings {
				walkPatternNames(b.Target, addPat)
			}
		case *ast.ClassDecl:
			addLex(classDecl(n))
		case *ast.FuncDecl:
			plain := !n.IsGenerator && !n.IsAsync
			switch {
			case topLevel:
				addVar(vars, funcDecl(n)) // top-level function declarations are var-scoped
			case plain && plainFuncs[n.Name]:
				// Annex B (B.3.2.4, B.3.2.5): plain function declarations of one name may repeat in a block
				// of sloppy code; strictStmt rejects the repeat in strict code.
			default:
				addLex(funcDecl(n))
				plainFuncs[n.Name] = plain
			}
		}
	}
	// A lexical name may not also be a var name in the same scope.
	for _, d := range lexOrder {
		if v, ok := vars[d.name]; ok {
			first = earlier(first, later(d, v).redeclared())
		}
	}

	for _, s := range list {
		first = earlier(first, checkNested(s))
		first = earlier(first, checkExprScopes(s))
	}
	return first
}

// earlier is the one of two errors V8 reports first: the one placed first in the source.
func earlier(a, b error) error {
	if a == nil {
		return b
	}
	if b == nil {
		return a
	}
	var ea, eb *earlyError
	if errors.As(a, &ea) && errors.As(b, &eb) && eb.pos < ea.pos {
		return b
	}
	return a
}

// checkExprScopes checks the scopes of the functions and classes held in a node's own expressions:
// a function expression, an arrow, an object-literal method, a class expression. Its nested
// statements are checkNested's.
func checkExprScopes(n ast.Node) error {
	f := &exprScopes{}
	n.WalkChildren(f)
	return f.err
}

type exprScopes struct{ err error }

func (f *exprScopes) VisitNode(child any) {
	if f.err != nil {
		return
	}
	switch n := child.(type) {
	case ast.Stmt:
		return
	case *ast.FuncLit:
		f.err = checkScope(n.Body, true)
		return
	case *ast.ClassExpr:
		f.err = checkClass(n)
		return
	}
	if w, ok := child.(interface{ WalkChildren(ast.Visitor) }); ok {
		w.WalkChildren(f)
	}
}

func (f *exprScopes) VisitString(string) {}

// checkNested recurses into the nested lexical scopes a statement introduces.
func checkNested(s ast.Stmt) error {
	switch n := s.(type) {
	case *ast.BlockStmt:
		return checkScope(n.Body, false)
	case *ast.IfStmt:
		if n.Else != nil {
			return earlier(checkNested(n.Then), checkNested(n.Else))
		}
		return checkNested(n.Then)
	case *ast.WhileStmt:
		return checkNested(n.Body)
	case *ast.DoWhileStmt:
		return checkNested(n.Body)
	case *ast.ForStmt:
		// 14.3.1.1: the BoundNames of a LexicalDeclaration's BindingList may not repeat.
		head := forStmtHeadDecls(n.Init)
		return earlier(earlier(dupDecl(head), checkForBodyVarConflict(head, n.Body)), checkNested(n.Body))
	case *ast.ForOfStmt:
		head := forDecls(n.Kind, n.Name, n.NamePos, n.Pat)
		return earlier(earlier(dupDecl(head), checkForBodyVarConflict(head, n.Body)), checkNested(n.Body))
	case *ast.ForInStmt:
		head := forDecls(n.Kind, n.Name, n.NamePos, n.Pat)
		return earlier(earlier(dupDecl(head), checkForBodyVarConflict(head, n.Body)), checkNested(n.Body))
	case *ast.LabeledStmt:
		return checkNested(n.Body)
	case *ast.SwitchStmt:
		var all []ast.Stmt // the whole switch body is one lexical scope
		for _, c := range n.Cases {
			all = append(all, c.Body...)
		}
		return checkScope(all, false)
	case *ast.TryStmt:
		first := checkScope(n.Body, false)
		if n.HasCatch {
			first = earlier(first, checkCatchBody(n))
		}
		if n.Finally != nil {
			first = earlier(first, checkScope(n.Finally, false))
		}
		return first
	case *ast.FuncDecl:
		return checkScope(n.Body, true)
	case *ast.ClassDecl:
		if n.Class != nil {
			return checkClass(n.Class)
		}
	}
	return nil
}

// checkCatchBody applies the Catch early errors that compare the CatchParameter's bound names with
// each other and with the catch Block's own declarations (14.15.1), then checks the Block as an
// ordinary scope.
//
//   - A CatchParameter : BindingPattern's BoundNames may not repeat (`catch ([x, x])`).
//   - A lexical declaration in the Block may never redeclare a catch parameter (`catch (e) { let e; }`,
//     including a block-level function). Annex B B.3.4 retains this clause, so it holds in sloppy code.
//   - A `var` may redeclare the parameter only when it is `CatchParameter : BindingIdentifier`
//     (B.3.4). Var hoists out of nested blocks, so the whole Block's VarDeclaredNames count.
func checkCatchBody(n *ast.TryStmt) error {
	var params []decl
	var first error
	switch {
	case n.CatchPat != nil:
		walkPatternNames(n.CatchPat, func(name string, pos ast.Pos) { params = append(params, nameDecl(name, pos)) })
		first = dupDecl(params)
		vars := map[string]decl{}
		collectVars(n.CatchBody, vars)
		for _, d := range params {
			if v, ok := vars[d.name]; ok {
				first = earlier(first, later(d, v).redeclared())
			}
		}
	case n.CatchParam != "":
		params = []decl{nameDecl(n.CatchParam, n.CatchParamPos)}
	}
	return earlier(first, checkScopeBound(n.CatchBody, false, params))
}

// checkForBodyVarConflict enforces 14.7.4.1 / 14.7.5.1: a BoundName of the head's LexicalDeclaration
// may not occur in the VarDeclaredNames of the body. checkScope cannot see it because the head's
// scope encloses the body. Only var names collide (`for (let x of []) { let x; }` is legal); var
// hoists out of blocks but not into nested functions.
func checkForBodyVarConflict(head []decl, body ast.Stmt) error {
	if len(head) == 0 || body == nil {
		return nil
	}
	vars := map[string]decl{}
	collectVarsStmt(body, vars)
	var first error
	for _, d := range head {
		if v, ok := vars[d.name]; ok {
			first = earlier(first, later(d, v).redeclared())
		}
	}
	return first
}

// forDecls is the declarations of a for-in/for-of ForDeclaration — the let/const head of
// `for (const [a, b] of …)`. A `var` head, or an assignment to an existing binding, declares nothing
// lexically and yields nil.
func forDecls(kind, name string, namePos ast.Pos, pat ast.Pat) []decl {
	if kind != "let" && kind != "const" && kind != "using" && kind != "await using" {
		return nil
	}
	var ds []decl
	walkForHead(name, namePos, pat, func(name string, pos ast.Pos) { ds = append(ds, nameDecl(name, pos)) })
	return ds
}

// forStmtHeadDecls is the declarations of a C-style for head's LexicalDeclaration
// (`for (let i = 0, j = 1; …)`), and nil for a `var` head, an expression head, or no head at all.
func forStmtHeadDecls(init ast.Stmt) []decl {
	d, ok := init.(*ast.VarDecl)
	if !ok || (d.Kind != "let" && d.Kind != "const") {
		return nil
	}
	var ds []decl
	for _, b := range d.Bindings {
		walkPatternNames(b.Target, func(name string, pos ast.Pos) { ds = append(ds, nameDecl(name, pos)) })
	}
	return ds
}

// noLetBinding enforces 14.3.1.1 and 14.7.5.1: `let` may not be a BoundName of a lexical declaration.
// Not gated on strict mode (`let let` is an error in sloppy code); `var let = 1`, `function let(){}`
// and `catch (let)` stay legal there.
//
// It hangs off strictCheck because that walk descends into function expressions, arrows and class
// methods, and this rule needs no scope context.
func noLetBinding(ds []decl) error {
	for _, d := range ds {
		if d.name == "let" {
			return earlyAt(d.pos, "let is disallowed as a lexically bound name")
		}
	}
	return nil
}

// dupDecl is the error of the first of ds that declares a name one before it did: a binding list's
// own repeat (`for (let [x, x] of [])`, `catch ([x, x])`).
func dupDecl(ds []decl) error {
	if len(ds) < 2 {
		return nil
	}
	seen := make(map[string]bool, len(ds))
	for _, d := range ds {
		if seen[d.name] {
			return d.redeclared()
		}
		seen[d.name] = true
	}
	return nil
}

// checkClass recurses into a class's constructor, method bodies, and `static { … }` blocks (each its
// own scope: a static block's top-level lexical declarations may not collide — `static { let x; let x }`).
func checkClass(c *ast.ClassExpr) error {
	exprs := []ast.Expr{c.Super}
	for i := range c.Methods {
		exprs = append(exprs, c.Methods[i].KeyExpr)
	}
	for i := range c.Fields {
		exprs = append(exprs, c.Fields[i].KeyExpr, c.Fields[i].Init)
	}
	for _, e := range exprs {
		if e == nil {
			continue
		}
		if err := checkExprScopes(&ast.ExprStmt{X: e}); err != nil {
			return err
		}
	}
	if c.HasCtor {
		if err := checkScope(c.CtorBody, true); err != nil {
			return err
		}
	}
	for i := range c.Methods {
		if err := checkScope(c.Methods[i].Body, true); err != nil {
			return err
		}
	}
	for i := range c.Fields {
		if c.Fields[i].Block != nil { // a `static { … }` initializer block
			if err := checkScope(c.Fields[i].Block, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// collectVars gathers the var declarations reachable from list without crossing a function
// boundary (var hoists through blocks and control flow, but not into nested functions), each name's
// first.
func collectVars(list []ast.Stmt, set map[string]decl) {
	for _, s := range list {
		collectVarsStmt(s, set)
	}
}

// addVar notes d among the var declarations in set, unless one of its name comes before it.
func addVar(set map[string]decl, d decl) {
	if v, ok := set[d.name]; !ok || d.pos < v.pos {
		set[d.name] = d
	}
}

func collectVarsStmt(s ast.Stmt, set map[string]decl) {
	switch n := s.(type) {
	case *ast.VarDecl:
		if n.Kind == "var" {
			// One closure for the whole binding list, not one per binding.
			addName := func(name string, pos ast.Pos) { addVar(set, nameDecl(name, pos)) }
			for _, b := range n.Bindings {
				walkPatternNames(b.Target, addName)
			}
		}
	case *ast.BlockStmt:
		collectVars(n.Body, set)
	case *ast.IfStmt:
		collectVarsStmt(n.Then, set)
		if n.Else != nil {
			collectVarsStmt(n.Else, set)
		}
	case *ast.WhileStmt:
		collectVarsStmt(n.Body, set)
	case *ast.DoWhileStmt:
		collectVarsStmt(n.Body, set)
	case *ast.ForStmt:
		if n.Init != nil {
			collectVarsStmt(n.Init, set)
		}
		collectVarsStmt(n.Body, set)
	case *ast.ForOfStmt:
		if n.Kind == "var" {
			walkForHead(n.Name, n.NamePos, n.Pat, func(name string, pos ast.Pos) { addVar(set, nameDecl(name, pos)) })
		}
		collectVarsStmt(n.Body, set)
	case *ast.ForInStmt:
		if n.Kind == "var" {
			walkForHead(n.Name, n.NamePos, n.Pat, func(name string, pos ast.Pos) { addVar(set, nameDecl(name, pos)) })
		}
		collectVarsStmt(n.Body, set)
	case *ast.WithStmt:
		collectVarsStmt(n.Body, set) // `with` is not a var scope — a var in its body hoists straight through
	case *ast.LabeledStmt:
		collectVarsStmt(n.Body, set)
	case *ast.SwitchStmt:
		for _, c := range n.Cases {
			collectVars(c.Body, set)
		}
	case *ast.TryStmt:
		collectVars(n.Body, set)
		collectVars(n.CatchBody, set)
		collectVars(n.Finally, set)
		// Function declarations are intentionally not descended into.
	}
}

// walkForHead calls yield for each name a for-in/for-of head binds and where it is: the pattern's,
// or the one name at namePos. A DESTRUCTURING head (`for (var [e] of …)`) binds every name in the
// pattern, not just name — which is "" there.
func walkForHead(name string, namePos ast.Pos, pat ast.Pat, yield func(name string, pos ast.Pos)) {
	if pat != nil {
		walkPatternNames(pat, yield)
	} else if name != "" {
		yield(name, namePos)
	}
}

// walkPatternNames calls yield, in order, for every BoundName in p and where it is, without
// allocating a slice; prefer it to patternNames when a caller only iterates once.
func walkPatternNames(p ast.Pat, yield func(name string, pos ast.Pos)) {
	switch x := p.(type) {
	case *ast.IdentPat:
		yield(x.Name, x.Pos)
	case *ast.ArrayPat:
		for _, el := range x.Elems {
			if el.Pat != nil {
				walkPatternNames(el.Pat, yield)
			}
		}
		if x.Rest != "" {
			yield(x.Rest, x.RestPos)
		}
		if x.RestPat != nil {
			walkPatternNames(x.RestPat, yield)
		}
	case *ast.ObjectPat:
		for _, pr := range x.Props {
			walkPatternNames(pr.Value, yield)
		}
		if x.Rest != "" {
			yield(x.Rest, x.RestPos)
		}
	}
}

// patternNames returns the bound names of a binding pattern (identifier, array, or object).
func patternNames(p ast.Pat) []string {
	var names []string
	appendPatternNames(p, &names)
	return names
}

// PatternNames is the BoundNames of binding pattern p, in order.
func PatternNames(p ast.Pat) []string { return patternNames(p) }

// appendPatternNames is patternNames' direct recursive walk, without a func value, so no closure is
// allocated per call.
func appendPatternNames(p ast.Pat, names *[]string) {
	switch x := p.(type) {
	case *ast.IdentPat:
		*names = append(*names, x.Name)
	case *ast.ArrayPat:
		for _, el := range x.Elems {
			if el.Pat != nil {
				appendPatternNames(el.Pat, names)
			}
		}
		if x.Rest != "" {
			*names = append(*names, x.Rest)
		}
		if x.RestPat != nil {
			appendPatternNames(x.RestPat, names)
		}
	case *ast.ObjectPat:
		for _, pr := range x.Props {
			appendPatternNames(pr.Value, names)
		}
		if x.Rest != "" {
			*names = append(*names, x.Rest)
		}
	}
}

// decl is a declared name and the place V8 reports when another declaration of it conflicts: from
// pos to end, or through the token at last where end is 0 (pos's own token where last is 0 too).
type decl struct {
	name           string
	pos, last, end ast.Pos
}

// nameDecl is a name declared by the identifier at pos.
func nameDecl(name string, pos ast.Pos) decl { return decl{name: name, pos: pos} }

// funcDecl is the declaration a function declaration makes: V8 places it at the first column of
// its keyword.
func funcDecl(f *ast.FuncDecl) decl { return decl{name: f.Name, pos: f.Pos, end: f.Pos + 1} }

// classDecl is the declaration a class declaration makes, the whole class.
func classDecl(c *ast.ClassDecl) decl { return decl{name: c.Name, pos: c.Pos, end: c.End} }

// redeclared is the error of declaring d again.
func (d decl) redeclared() error {
	return &earlyError{msg: "Identifier '" + d.name + "' has already been declared", pos: d.pos, last: d.last, end: d.end}
}

// later is the one of two conflicting declarations V8 reports: the one it reads second.
func later(a, b decl) decl {
	if b.pos > a.pos {
		return b
	}
	return a
}

// strictRepeatedFuncs rejects, in strict code, the repeated function declarations Annex B lets a block
// of sloppy code have.
func strictRepeatedFuncs(list []ast.Stmt, strict bool) error {
	if !strict {
		return nil
	}
	seen := map[string]bool{}
	for _, s := range list {
		if f, ok := s.(*ast.FuncDecl); ok {
			if seen[f.Name] {
				return funcDecl(f).redeclared()
			}
			seen[f.Name] = true
		}
	}
	return nil
}
