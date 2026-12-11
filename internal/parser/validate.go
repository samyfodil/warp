package parser

import (
	"fmt"

	"github.com/samyfodil/warp/internal/ast"
)

// Early-error checks the lenient vendored parser does not perform, reported at parse time:
//
//   - Lexical redeclaration: a let/const/class (and, in a block, a function declaration) name
//     declared twice in one scope, or also declared as a var in the same scope.
//   - const without an initializer.
//   - Declarations compared across a scope boundary: a catch Block against its CatchParameter
//     (checkCatchBody, 14.15.1 + Annex B B.3.4) and a loop body against its for head
//     (checkForBodyVarConflict, 14.7.4.1 / 14.7.5.1).
//   - `let` as the bound name of a let/const declaration (noLetBinding, 14.3.1.1).
//   - Strict-mode literal early errors: legacy octal number (12.9.3.1) and legacy octal escape in a
//     string (hasLegacyOctalEscape, 12.9.4.1).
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
func hasUseStrict(body []ast.Stmt) bool {
	for _, s := range body {
		es, ok := s.(*ast.ExprStmt)
		if !ok {
			return false
		}
		sl, ok := es.X.(*ast.StringLit)
		if !ok {
			return false
		}
		// A Use Strict Directive is the EXACT source text `use strict` (no escapes), so match the RAW
		// characters — `'use strict'` decodes to "use strict" but is NOT a directive.
		if sl.Raw == "use strict" {
			return true
		}
	}
	return false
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
			names := patternNames(b.Target)
			if lexical {
				if err := noLetBinding(names); err != nil {
					return err
				}
			}
			if strict {
				for _, name := range names {
					if strictBadBinding(name) {
						return strictBindErr(name)
					}
				}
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
			return fmt.Errorf("SyntaxError: 'with' statements are not allowed in strict mode")
		}
		if err := strictExpr(n.Obj, strict); err != nil {
			return err
		}
		return strictStmt(n.Body, strict)
	case *ast.FuncDecl:
		// A body's "use strict" makes the function's name strict mode code too.
		fnStrict := strict || hasUseStrict(n.Body)
		if fnStrict && strictBadBinding(n.Name) {
			return strictBindErr(n.Name)
		}
		return strictFunc(n.Params, n.Rest, n.Body, fnStrict, false)
	case *ast.ClassDecl:
		// NOT gated on `strict`: 11.2.2 makes ALL parts of a ClassDeclaration strict mode code, and the
		// BindingIdentifier is one of them — `class static {}` and `class eval {}` are Syntax Errors in a
		// sloppy script too. (strictClass repeats this for the expression form's own name.)
		if strictBadBinding(n.Name) {
			return strictBindErr(n.Name)
		}
		return strictClass(n.Class, strict) // class bodies are always strict
	case *ast.BlockStmt:
		if strict && n.IfFunction {
			return fmt.Errorf("SyntaxError: In strict mode code, functions can only be declared at top level or inside a block.")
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
		if err := noLetBinding(forDeclNames(n.Kind, n.Name, n.Pat)); err != nil {
			return err
		}
		if strict && n.Name != "" && strictBadBinding(n.Name) {
			return strictBindErr(n.Name)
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
			return fmt.Errorf("SyntaxError: for-in loop variable declaration may not have an initializer")
		}
		if err := noLetBinding(forDeclNames(n.Kind, n.Name, n.Pat)); err != nil {
			return err
		}
		if strict && n.Name != "" && strictBadBinding(n.Name) {
			return strictBindErr(n.Name)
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
			return strictLabelErr(n.Label)
		}
		return strictStmt(n.Body, strict)
	case *ast.BreakStmt:
		if strict && strictBadRef(n.Label) {
			return strictLabelErr(n.Label)
		}
	case *ast.ContinueStmt:
		if strict && strictBadRef(n.Label) {
			return strictLabelErr(n.Label)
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
			return strictBindErr(n.CatchParam)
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
			return strictRefErr(n.Name)
		}
	case *ast.AssignExpr:
		if strict && strictBadBinding(n.Name) {
			return strictAssignErr(n.Name)
		}
		return strictExpr(n.Value, strict)
	case *ast.UpdateExpr:
		if strict && strictBadBinding(n.Name) {
			return strictAssignErr(n.Name)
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
			if _, ok := n.X.(*ast.Ident); ok {
				return fmt.Errorf("SyntaxError: Delete of an unqualified identifier in strict mode")
			}
		}
		return strictExpr(n.X, strict)
	case *ast.FuncLit:
		fnStrict := strict || hasUseStrict(n.Body)
		if fnStrict && n.Name != "" && strictBadBinding(n.Name) {
			return strictBindErr(n.Name)
		}
		// Arrows and methods forbid duplicate params even in sloppy mode (so does a non-simple
		// list, handled inside checkParams).
		return strictFunc(n.Params, n.Rest, n.Body, fnStrict, n.IsArrow || n.IsMethod)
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
			if strict && p.KeyLegacyOctal {
				return errLegacyOctalStrict
			}
			if strict && p.KeyLegacyOctalEscape {
				return errLegacyOctalEscapeStrict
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
		if strict && n.LegacyOctal {
			return errLegacyOctalStrict
		}
	case *ast.StringLit:
		if strict && hasLegacyOctalEscape(n.Raw) {
			return errLegacyOctalEscapeStrict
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
		return strictBindErr(c.Name)
	}
	if err := strictExpr(c.Super, true); err != nil {
		return err
	}
	if err := strictExprs(c.Decorators, outerStrict); err != nil {
		return err
	}
	if c.HasCtor {
		if err := strictFunc(c.CtorParams, c.CtorRest, c.CtorBody, true, true); err != nil {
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
		if err := strictFunc(m.Params, m.Rest, m.Body, true, true); err != nil {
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
func strictFunc(params []ast.Param, rest string, body []ast.Stmt, strict, alwaysNoDup bool) error {
	if err := checkUseStrictParams(params, rest, body); err != nil {
		return err
	}
	if err := checkParams(params, rest, strict, alwaysNoDup); err != nil {
		return err
	}
	if err := checkParamBodyConflict(params, rest, body); err != nil {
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
// an explicit "use strict" directive in its body (a Syntax Error per the spec).
func checkUseStrictParams(params []ast.Param, rest string, body []ast.Stmt) error {
	if nonSimpleParams(params, rest) && hasUseStrict(body) {
		return fmt.Errorf("SyntaxError: Illegal 'use strict' directive in function with non-simple parameter list")
	}
	return nil
}

// checkParams enforces parameter early errors: duplicate names (when strict, an arrow/method,
// or a non-simple parameter list) and forbidden names (when strict).
func checkParams(params []ast.Param, rest string, strict, alwaysNoDup bool) error {
	nonSimple := rest != ""
	for _, p := range params {
		if p.Default != nil || p.Pat != nil {
			nonSimple = true
		}
	}
	dupCheck := strict || alwaysNoDup || nonSimple
	seen := map[string]bool{}
	check := func(name string) error {
		if strict && strictBadBinding(name) {
			return strictBindErr(name)
		}
		if dupCheck {
			if seen[name] {
				return fmt.Errorf("SyntaxError: Duplicate parameter name %q not allowed in this context", name)
			}
			seen[name] = true
		}
		return nil
	}
	for _, p := range params {
		if p.Pat != nil {
			var err error
			walkPatternNames(p.Pat, func(name string) {
				if err == nil {
					err = check(name)
				}
			})
			if err != nil {
				return err
			}
			continue
		}
		if err := check(p.Name); err != nil {
			return err
		}
	}
	if rest != "" {
		if err := check(rest); err != nil {
			return err
		}
	}
	return nil
}

// checkParamBodyConflict enforces the early error that a function parameter name must not also be a
// lexical declaration (let/const/class) at the top level of the function body — in any mode. (A var
// or a nested-block let does not conflict.) The BoundNames of FormalParameters and the
// LexicallyDeclaredNames of FunctionBody must be disjoint.
func checkParamBodyConflict(params []ast.Param, rest string, body []ast.Stmt) error {
	pnames := map[string]bool{}
	for _, p := range params {
		if p.Pat != nil {
			walkPatternNames(p.Pat, func(n string) { pnames[n] = true })
		} else {
			pnames[p.Name] = true
		}
	}
	if rest != "" {
		pnames[rest] = true
	}
	if len(pnames) == 0 {
		return nil
	}
	for _, s := range body {
		switch n := s.(type) {
		case *ast.VarDecl:
			if n.Kind == "let" || n.Kind == "const" {
				for _, b := range n.Bindings {
					var err error
					walkPatternNames(b.Target, func(name string) {
						if err == nil && pnames[name] {
							err = redeclared(name)
						}
					})
					if err != nil {
						return err
					}
				}
			}
		case *ast.ClassDecl:
			if pnames[n.Name] {
				return redeclared(n.Name)
			}
		}
	}
	return nil
}

func strictBindErr(name string) error {
	return fmt.Errorf("SyntaxError: %q cannot be used as a binding in strict mode", name)
}

func strictAssignErr(name string) error {
	return fmt.Errorf("SyntaxError: cannot assign to %q in strict mode", name)
}

// strictRefErr is 13.1.1's error for reading a future-reserved word in strict code; strictBindErr's
// "as a binding" wording would mislead.
func strictRefErr(name string) error {
	return fmt.Errorf("SyntaxError: %q cannot be used as an identifier in strict mode", name)
}

func strictLabelErr(name string) error {
	return fmt.Errorf("SyntaxError: %q cannot be used as a label in strict mode", name)
}

// errLegacyOctalStrict is the 12.9.3.1 early error for a legacy octal or non-octal decimal integer
// literal in strict code.
var errLegacyOctalStrict = fmt.Errorf("SyntaxError: octal literals are not allowed in strict mode")

// errLegacyOctalEscapeStrict is the 12.9.4.1 early error for a LegacyOctalEscapeSequence /
// NonOctalDecimalEscapeSequence inside a StringLiteral in strict code — a different production from
// errLegacyOctalStrict's numeric literals, hence a different message.
var errLegacyOctalEscapeStrict = fmt.Errorf("SyntaxError: octal escape sequences are not allowed in strict mode")

// hasLegacyOctalEscape reports whether a string literal's RAW source (escapes not decoded) contains
// a LegacyOctalEscapeSequence (`\7`, `\101`, `\08`) or a NonOctalDecimalEscapeSequence (`\8`, `\9`),
// a Syntax Error in strict code (12.9.4.1). Value cannot be used: `'\101'` and `'A'` decode alike.
//
// Per 12.9.4, `\0` is the legal NUL escape only when no decimal digit follows. The escaped character
// is consumed before testing so `'\\101'` and `'\x41'` do not match.
func hasLegacyOctalEscape(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw) {
			break // a literal cannot end mid-escape; the lexer has already rejected that source
		}
		if c := raw[i]; c >= '1' && c <= '9' {
			return true
		} else if c == '0' && i+1 < len(raw) && raw[i+1] >= '0' && raw[i+1] <= '9' {
			return true
		}
	}
	return false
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
			return strictBindErr(n.Name)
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
			return strictBindErr(n.Rest)
		}
		return strictPat(n.RestPat, strict)
	case *ast.ObjectPat:
		for _, pr := range n.Props {
			if strict && pr.KeyLegacyOctal {
				return errLegacyOctalStrict
			}
			if strict && pr.KeyLegacyOctalEscape {
				return errLegacyOctalEscapeStrict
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
			return strictBindErr(n.Rest)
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
func checkScopeBound(list []ast.Stmt, topLevel bool, bound []string) error {
	lex := map[string]bool{}
	for _, name := range bound {
		lex[name] = true
	}
	var lexOrder []string
	addLex := func(name string) error {
		if lex[name] {
			return redeclared(name)
		}
		lex[name] = true
		lexOrder = append(lexOrder, name)
		return nil
	}

	vars := map[string]bool{}
	collectVars(list, vars)
	plainFuncs := map[string]bool{} // the lexical names a plain function declaration bound

	for _, s := range list {
		switch n := s.(type) {
		case *ast.VarDecl:
			if n.Kind == "let" || n.Kind == "const" {
				for _, b := range n.Bindings {
					if n.Kind == "const" && b.Init == nil {
						return fmt.Errorf("SyntaxError: Missing initializer in const declaration")
					}
					var addLexErr error
					walkPatternNames(b.Target, func(name string) {
						if addLexErr == nil {
							addLexErr = addLex(name)
						}
					})
					if err := addLexErr; err != nil {
						return err
					}
				}
			}
		case *ast.UsingDecl:
			for _, b := range n.Bindings {
				var addLexErr error
				walkPatternNames(b.Target, func(name string) {
					if addLexErr == nil {
						addLexErr = addLex(name)
					}
				})
				if err := addLexErr; err != nil {
					return err
				}
			}
		case *ast.ClassDecl:
			if err := addLex(n.Name); err != nil {
				return err
			}
		case *ast.FuncDecl:
			plain := !n.IsGenerator && !n.IsAsync
			switch {
			case topLevel:
				vars[n.Name] = true // top-level function declarations are var-scoped
			case plain && plainFuncs[n.Name]:
				// Annex B (B.3.2.4, B.3.2.5): plain function declarations of one name may repeat in a block
				// of sloppy code; strictStmt rejects the repeat in strict code.
			default:
				if err := addLex(n.Name); err != nil {
					return err
				}
				plainFuncs[n.Name] = plain
			}
		}
	}
	// A lexical name may not also be a var name in the same scope.
	for _, name := range lexOrder {
		if vars[name] {
			return redeclared(name)
		}
	}

	for _, s := range list {
		if err := checkNested(s); err != nil {
			return err
		}
		if err := checkExprScopes(s); err != nil {
			return err
		}
	}
	return nil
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
		if err := checkNested(n.Then); err != nil {
			return err
		}
		if n.Else != nil {
			return checkNested(n.Else)
		}
	case *ast.WhileStmt:
		return checkNested(n.Body)
	case *ast.DoWhileStmt:
		return checkNested(n.Body)
	case *ast.ForStmt:
		head := forStmtHeadNames(n.Init)
		// 14.3.1.1: the BoundNames of a LexicalDeclaration's BindingList may not repeat. The compiler's
		// engine error is not a SyntaxError. (for-in/of heads: forHeadDupCheck.)
		seen := map[string]bool{}
		for _, name := range head {
			if seen[name] {
				return redeclared(name)
			}
			seen[name] = true
		}
		if err := checkForBodyVarConflict(head, n.Body); err != nil {
			return err
		}
		return checkNested(n.Body)
	case *ast.ForOfStmt:
		if err := forHeadDupCheck(n.Pat, n.Kind); err != nil {
			return err
		}
		if err := checkForBodyVarConflict(forDeclNames(n.Kind, n.Name, n.Pat), n.Body); err != nil {
			return err
		}
		return checkNested(n.Body)
	case *ast.ForInStmt:
		if err := forHeadDupCheck(n.Pat, n.Kind); err != nil {
			return err
		}
		if err := checkForBodyVarConflict(forDeclNames(n.Kind, n.Name, n.Pat), n.Body); err != nil {
			return err
		}
		return checkNested(n.Body)
	case *ast.LabeledStmt:
		return checkNested(n.Body)
	case *ast.SwitchStmt:
		var all []ast.Stmt // the whole switch body is one lexical scope
		for _, c := range n.Cases {
			all = append(all, c.Body...)
		}
		return checkScope(all, false)
	case *ast.TryStmt:
		// CatchParameter : BindingPattern — its BoundNames must not contain duplicates (`catch ([x, x])`).
		if n.CatchPat != nil {
			seen := map[string]bool{}
			var dupErr error
			walkPatternNames(n.CatchPat, func(name string) {
				if dupErr != nil {
					return
				}
				if seen[name] {
					dupErr = fmt.Errorf("SyntaxError: duplicate binding %q in catch parameter", name)
					return
				}
				seen[name] = true
			})
			if dupErr != nil {
				return dupErr
			}
		}
		if err := checkScope(n.Body, false); err != nil {
			return err
		}
		if n.HasCatch {
			if err := checkCatchBody(n); err != nil {
				return err
			}
		}
		if n.Finally != nil {
			return checkScope(n.Finally, false)
		}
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
// the catch Block's own declarations (14.15.1), then checks the Block as an ordinary scope.
//
//   - A lexical declaration in the Block may never redeclare a catch parameter (`catch (e) { let e; }`,
//     including a block-level function). Annex B B.3.4 retains this clause, so it holds in sloppy code.
//   - A `var` may redeclare the parameter only when it is `CatchParameter : BindingIdentifier`
//     (B.3.4). Var hoists out of nested blocks, so the whole Block's VarDeclaredNames count.
func checkCatchBody(n *ast.TryStmt) error {
	var names []string
	switch {
	case n.CatchPat != nil:
		names = patternNames(n.CatchPat)
		vars := map[string]bool{}
		collectVars(n.CatchBody, vars)
		for _, name := range names {
			if vars[name] {
				return redeclared(name)
			}
		}
	case n.CatchParam != "":
		names = []string{n.CatchParam}
	}
	return checkScopeBound(n.CatchBody, false, names)
}

// checkForBodyVarConflict enforces 14.7.4.1 / 14.7.5.1: a BoundName of the head's LexicalDeclaration
// may not occur in the VarDeclaredNames of the body. checkScope cannot see it because the head's
// scope encloses the body. Only var names collide (`for (let x of []) { let x; }` is legal); var
// hoists out of blocks but not into nested functions.
func checkForBodyVarConflict(names []string, body ast.Stmt) error {
	if len(names) == 0 || body == nil {
		return nil
	}
	vars := map[string]bool{}
	collectVarsStmt(body, vars)
	for _, name := range names {
		if vars[name] {
			return redeclared(name)
		}
	}
	return nil
}

// forDeclNames returns the BoundNames of a for-in/for-of ForDeclaration — the let/const head of
// `for (const [a, b] of …)`. A `var` head, or an assignment to an existing binding, declares nothing
// lexically and yields nil.
func forDeclNames(kind, name string, pat ast.Pat) []string {
	if kind != "let" && kind != "const" && kind != "using" && kind != "await using" {
		return nil
	}
	if pat != nil {
		return patternNames(pat)
	}
	if name == "" {
		return nil
	}
	return []string{name}
}

// forStmtHeadNames returns the BoundNames of a C-style for head's LexicalDeclaration
// (`for (let i = 0, j = 1; …)`), and nil for a `var` head, an expression head, or no head at all.
func forStmtHeadNames(init ast.Stmt) []string {
	d, ok := init.(*ast.VarDecl)
	if !ok || (d.Kind != "let" && d.Kind != "const") {
		return nil
	}
	var names []string
	for _, b := range d.Bindings {
		walkPatternNames(b.Target, func(name string) { names = append(names, name) })
	}
	return names
}

// noLetBinding enforces 14.3.1.1 and 14.7.5.1: `let` may not be a BoundName of a lexical declaration.
// Not gated on strict mode (`let let` is an error in sloppy code); `var let = 1`, `function let(){}`
// and `catch (let)` stay legal there.
//
// It hangs off strictCheck because that walk descends into function expressions, arrows and class
// methods, and this rule needs no scope context.
func noLetBinding(names []string) error {
	for _, name := range names {
		if name == "let" {
			return fmt.Errorf("SyntaxError: 'let' is disallowed as a lexically declared name")
		}
	}
	return nil
}

// forHeadDupCheck enforces the early error "the BoundNames of a for-in/for-of ForDeclaration (let/const)
// must not contain duplicate entries" — e.g. `for (let [x, x] of [])`. Only a destructuring head can
// duplicate; a single-name head cannot.
func forHeadDupCheck(pat ast.Pat, kind string) error {
	if (kind != "let" && kind != "const") || pat == nil {
		return nil
	}
	seen := map[string]bool{}
	var dupErr error
	walkPatternNames(pat, func(name string) {
		if dupErr != nil {
			return
		}
		if seen[name] {
			dupErr = fmt.Errorf("SyntaxError: duplicate binding %q in for-of/for-in declaration", name)
			return
		}
		seen[name] = true
	})
	if dupErr != nil {
		return dupErr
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

// collectVars gathers var-declared names reachable from list without crossing a function
// boundary (var hoists through blocks and control flow, but not into nested functions).
func collectVars(list []ast.Stmt, set map[string]bool) {
	for _, s := range list {
		collectVarsStmt(s, set)
	}
}

func collectVarsStmt(s ast.Stmt, set map[string]bool) {
	switch n := s.(type) {
	case *ast.VarDecl:
		if n.Kind == "var" {
			// One closure for the whole binding list, not one per binding.
			addName := func(name string) { set[name] = true }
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
		addVarHeadNames(n.Kind, n.Name, n.Pat, set)
		collectVarsStmt(n.Body, set)
	case *ast.ForInStmt:
		addVarHeadNames(n.Kind, n.Name, n.Pat, set)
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

// addVarHeadNames records the VarDeclaredNames of a for-in/for-of head into set. A DESTRUCTURING var
// head (`for (var [e] of …)`) binds every name in the pattern, not just Name — which is "" there.
func addVarHeadNames(kind, name string, pat ast.Pat, set map[string]bool) {
	if kind != "var" {
		return
	}
	if pat != nil {
		walkPatternNames(pat, func(n string) { set[n] = true })
		return
	}
	if name != "" {
		set[name] = true
	}
}

// patternNames returns the bound names of a binding pattern (identifier, array, or object).
// walkPatternNames calls yield, in order, for every BoundName in p without allocating a slice;
// prefer it when a caller only iterates once.
func walkPatternNames(p ast.Pat, yield func(name string)) {
	switch x := p.(type) {
	case *ast.IdentPat:
		yield(x.Name)
	case *ast.ArrayPat:
		for _, el := range x.Elems {
			if el.Pat != nil {
				walkPatternNames(el.Pat, yield)
			}
		}
		if x.Rest != "" {
			yield(x.Rest)
		}
		if x.RestPat != nil {
			walkPatternNames(x.RestPat, yield)
		}
	case *ast.ObjectPat:
		for _, pr := range x.Props {
			walkPatternNames(pr.Value, yield)
		}
		if x.Rest != "" {
			yield(x.Rest)
		}
	}
}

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

func redeclared(name string) error {
	return fmt.Errorf("SyntaxError: Identifier %q has already been declared", name)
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
				return redeclared(f.Name)
			}
			seen[f.Name] = true
		}
	}
	return nil
}
