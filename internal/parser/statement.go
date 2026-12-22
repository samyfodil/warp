package parser

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
	"github.com/samyfodil/warp/internal/parser/unistring"
)

// parseBlockStatement parses `{ StatementList }`, returning the position just past the closing
// brace too (Function.prototype.toString's [[SourceText]] needs an end position to slice, and
// internal/ast carries none).
func (self *_parser) parseBlockStatement() ([]ast.Stmt, file.Idx) {
	self.expect(token.LEFT_BRACE)
	outerInCase := self.inCaseClause
	self.inCaseClause = false
	self.fniBlock()
	body := self.parseStatementList()
	self.fniBlockEnd()
	self.inCaseClause = outerInCase
	closeBrace := self.expect(token.RIGHT_BRACE)
	return body, closeBrace + 1
}

func (self *_parser) parseEmptyStatement() ast.Stmt {
	self.expect(token.SEMICOLON)
	return &ast.EmptyStmt{}
}

func (self *_parser) parseStatementList() []ast.Stmt {
	var list []ast.Stmt
	for self.token != token.RIGHT_BRACE && self.token != token.EOF {
		self.scope.allowLet = true
		list = append(list, self.parseStatement())
	}
	return list
}

// bodyKind is the statement a single-statement body belongs to.
type bodyKind uint8

const (
	ifBody bodyKind = iota
	loopBody
	withBody
	labelBody
)

// errSloppyFunction is V8's error for a function declaration a single-statement body may not hold.
const errSloppyFunction = "In non-strict mode code, functions can only be declared at top level, inside a block, or as the body of an if statement."

// bodyStmt checks s as the single-statement body of an if, a loop, a with or a label and reports the
// error itself, as V8 does: at the declaration's own token. A plain function declaration is allowed
// only as an if clause (Annex B, sloppy code, checked in strict code by strictStmt) or labelled; a
// labelled one is the body of a label only.
func (self *_parser) bodyStmt(idx file.Idx, s ast.Stmt, kind bodyKind) ast.Stmt {
	switch n := s.(type) {
	case *ast.FuncDecl:
		switch {
		case n.IsAsync:
			self.errorSpan(file.Idx(n.Pos), file.Idx(n.Pos)+file.Idx(len("async")), "Async functions can only be declared at the top level or inside a block.")
		case kind == loopBody || kind == withBody:
			self.errorToken(file.Idx(n.Pos), errSloppyFunction)
		case n.IsGenerator:
			self.errorToken(file.Idx(n.StarPos), "Generators can only be declared at the top level or inside a block.")
		default:
			return annexBIfClause(s)
		}
		return &ast.InvalidStmt{}
	case *ast.ClassDecl:
		self.errorToken(file.Idx(n.Pos), err_UnexpectedToken, "class")
		return &ast.InvalidStmt{}
	case *ast.VarDecl:
		if n.Kind == "let" || n.Kind == "const" {
			self.errorToken(file.Idx(n.Pos), "Lexical declaration cannot appear in a single-statement context")
			return &ast.InvalidStmt{}
		}
	case *ast.UsingDecl:
		self.error(idx, "Lexical declaration cannot appear in a single-statement context")
		return &ast.InvalidStmt{}
	}
	if kind != labelBody {
		if f := labelledFunction(s); f != nil {
			self.errorToken(file.Idx(f.Pos), errSloppyFunction)
			return &ast.InvalidStmt{}
		}
	}
	return s
}

func (self *_parser) parseStatement() ast.Stmt {
	if self.token == token.EOF {
		self.errorUnexpectedToken(self.token)
		return &ast.InvalidStmt{}
	}

	atTopLevel := self.topLevel
	run := self.labelRun
	self.labelRun = 0
	self.topLevel = false
	if run > 0 && (self.token == token.DO || self.token == token.WHILE || self.token == token.FOR) {
		loops := self.scope.loopLabels[len(self.scope.loopLabels)-run:]
		for i := range loops {
			loops[i] = true
		}
	}

	switch self.token {
	case token.SEMICOLON:
		return self.parseEmptyStatement()
	case token.LEFT_BRACE:
		body, _ := self.parseBlockStatement()
		return &ast.BlockStmt{Body: body}
	case token.IF:
		return self.parseIfStatement()
	case token.DO:
		return self.parseDoWhileStatement()
	case token.WHILE:
		return self.parseWhileStatement()
	case token.FOR:
		return self.parseForOrForInStatement()
	case token.BREAK:
		return self.parseBreakStatement()
	case token.CONTINUE:
		return self.parseContinueStatement()
	case token.DEBUGGER:
		return self.parseDebuggerStatement()
	case token.WITH:
		return self.parseWithStatement()
	case token.VAR:
		return self.parseVariableStatement()
	case token.LET:
		// V8 reads let followed by [, or on the same line by { or an identifier, as a declaration, which
		// parseLexicalDeclaration rejects in a single-statement context.
		tok, newline := self.peekLine()
		if tok == token.LEFT_BRACKET || self.scope.allowLet && (token.IsId(tok) || tok == token.LEFT_BRACE) ||
			!newline && (tok == token.IDENTIFIER || tok == token.LEFT_BRACE) {
			return self.parseLexicalDeclaration(self.token)
		}
		self.insertSemicolon = true
	case token.CONST:
		return self.parseLexicalDeclaration(self.token)
	case token.ASYNC:
		if f := self.parseMaybeAsyncFunction(true); f != nil {
			return f.(*ast.FuncDecl)
		}
	case token.FUNCTION:
		return self.parseFunction(true, false, self.idx).(*ast.FuncDecl)
	case token.CLASS:
		return self.parseClass(true, nil).(*ast.ClassDecl)
	case token.AT:
		decorators := self.parseDecoratorList()
		return self.parseClass(true, decorators).(*ast.ClassDecl)
	case token.SWITCH:
		return self.parseSwitchStatement()
	case token.RETURN:
		return self.parseReturnStatement()
	case token.THROW:
		return self.parseThrowStatement()
	case token.TRY:
		return self.parseTryStatement()
	case token.IMPORT:
		if next := self.peek(); next != token.LEFT_PARENTHESIS && next != token.PERIOD {
			if atTopLevel && self.isModule {
				return self.parseImportDeclaration()
			}
		}
	case token.EXPORT:
		if atTopLevel && self.isModule {
			return self.parseExportDeclaration()
		}
	}

	if self.token == token.IDENTIFIER && self.parsedLiteral == "using" && self.usingFollowedByBinding() {
		self.checkUsingContext(atTopLevel)
		return self.parseUsingDeclaration(false)
	}
	if self.token == token.AWAIT && self.scope.allowAwait && self.awaitUsingFollows() {
		self.checkUsingContext(atTopLevel)
		self.next()
		return self.parseUsingDeclaration(true)
	}

	exprIdx := self.idx
	expression := self.parseExpression()

	if id, isIdentifier := expression.(*ast.Ident); isIdentifier && self.token == token.COLON {
		self.next()
		label := id.Name
		for _, value := range self.scope.labels {
			if label == value.String() {
				self.errorToken(file.Idx(id.Pos), "Label '%s' has already been declared", label)
			}
		}
		self.scope.labels = append(self.scope.labels, unistring.String(label))
		self.scope.loopLabels = append(self.scope.loopLabels, false)
		self.scope.allowLet = false
		bodyIdx := self.idx
		self.labelRun = run + 1
		statement := self.parseStatement()
		self.scope.labels = self.scope.labels[:len(self.scope.labels)-1]
		self.scope.loopLabels = self.scope.loopLabels[:len(self.scope.loopLabels)-1]
		return &ast.LabeledStmt{Label: label, LabelPos: id.Pos, Body: self.bodyStmt(bodyIdx, statement, labelBody)}
	}

	self.optionalSemicolon()
	return &ast.ExprStmt{X: expression, Pos: ast.Pos(exprIdx)}
}

func (self *_parser) parseTryStatement() ast.Stmt {
	tryIdx := self.expect(token.TRY)
	body, _ := self.parseBlockStatement()

	t := &ast.TryStmt{Body: body}
	haveCatch, haveFinally := false, false

	if self.token == token.CATCH {
		haveCatch = true
		self.next()
		t.HasCatch = true
		if self.token == token.LEFT_PARENTHESIS {
			self.next()
			// V8 pushes no name for a catch parameter; a pattern's live in States of their own.
			self.fniOpen()
			pat := self.parsePattern(bindingPattern)
			self.fniClose()
			if id, ok := pat.(*ast.IdentPat); ok {
				t.CatchParam, t.CatchParamPos = id.Name, id.Pos
			} else {
				t.CatchPat = pat
			}
			self.expect(token.RIGHT_PARENTHESIS)
		}
		t.CatchBody, _ = self.parseBlockStatement()
	}

	if self.token == token.FINALLY {
		haveFinally = true
		self.next()
		t.HasFinally = true
		t.Finally, _ = self.parseBlockStatement()
	}

	if !haveCatch && !haveFinally {
		self.error(tryIdx, "Missing catch or finally after try")
		return &ast.InvalidStmt{}
	}
	return t
}

// parseFunctionParameterList parses `(param, param, ...rest)`. A destructured rest (`...[a,b]`)
// becomes the LAST entry of params with Rest:true; a plain identifier rest is returned separately
// as restName — the two representations FuncDecl/FuncLit.Rest (a name) and a trailing Rest Param
// (a pattern) already carry.
func (self *_parser) parseFunctionParameterList() (params []ast.Param, restName string, restPos ast.Pos) {
	lparen := self.expect(token.LEFT_PARENTHESIS)
	inFuncParams := self.scope.inFuncParams
	self.scope.inFuncParams = true
	// V8 opens a State around each parameter, and names no function by the parameter it defaults.
	for self.token != token.RIGHT_PARENTHESIS && self.token != token.EOF {
		self.fniOpen()
		if self.token == token.ELLIPSIS {
			self.next()
			idx := self.idx
			pat := self.parsePattern(bindingPattern)
			self.fniClose()
			if id, ok := pat.(*ast.IdentPat); ok {
				restName, restPos = id.Name, id.Pos
			} else {
				params = append(params, ast.Param{Pat: pat, Rest: true, Pos: ast.Pos(idx)})
			}
			if self.token == token.COMMA {
				e := self.error(self.idx, "Rest parameter must be last formal parameter")
				e.end = self.idxOf(self.chrOffset)
				self.next()
			}
			break
		}
		idx := self.idx
		pat := self.parsePattern(bindingPattern)
		arraySite(pat, lparen)
		var def ast.Expr
		if self.token == token.ASSIGN {
			self.next()
			def = self.parseAssignmentExpression()
		}
		self.fniClose()
		if id, ok := pat.(*ast.IdentPat); ok {
			params = append(params, ast.Param{Name: id.Name, Default: def, Pos: ast.Pos(idx)})
		} else {
			params = append(params, ast.Param{Pat: pat, Default: def, Pos: ast.Pos(idx)})
		}
		if self.token != token.RIGHT_PARENTHESIS {
			self.expect(token.COMMA)
		}
	}
	self.expect(token.RIGHT_PARENTHESIS)
	self.scope.inFuncParams = inFuncParams
	return
}

// accessorParams reports a getter with parameters, or a setter without exactly one, as V8 does: at
// the parameter list, which starts at lparen and has just been parsed.
func (self *_parser) accessorParams(kind string, params []ast.Param, restName string, lparen file.Idx) {
	var msg string
	switch {
	case kind == "get" && (len(params) > 0 || restName != ""):
		msg = "Getter must not have any formal parameters."
	case kind == "set" && (restName != "" || len(params) == 1 && params[0].Rest):
		msg = "Setter function argument must not be a rest parameter"
	case kind == "set" && len(params) != 1:
		msg = "Setter must have exactly one formal parameter."
	default:
		return
	}
	e := self.error(lparen, msg)
	e.end = self.prevEnd
}

func (self *_parser) parseMaybeAsyncFunction(declaration bool) ast.Node {
	if self.peek() == token.FUNCTION {
		idx := self.idx
		self.next()
		return self.parseFunction(declaration, true, idx)
	}
	return nil
}

// funcLitToDecl/classExprToDecl re-wrap an anonymous-allowed FuncLit/ClassExpr (parsed with
// declaration=false, so a missing name isn't an error) as a Decl — needed by `export default
// function(){}`/`export default class{}`, which allow anonymous but still produce a declaration.
func funcLitToDecl(fl *ast.FuncLit) *ast.FuncDecl {
	return &ast.FuncDecl{
		Name: fl.Name, Params: fl.Params, Rest: fl.Rest, Body: fl.Body,
		IsGenerator: fl.IsGenerator, IsAsync: fl.IsAsync, Source: fl.Source, NamePos: fl.NamePos, RestPos: fl.RestPos,
	}
}

func classExprToDecl(ce *ast.ClassExpr) *ast.ClassDecl {
	return &ast.ClassDecl{Name: ce.Name, Class: ce, Pos: ce.Pos, End: ce.Pos + ast.Pos(len(ce.Source))}
}

// parseFunction parses a function declaration/expression. declaration controls whether a missing
// name is an error (true) or anonymous is allowed (false) — NOT the return shape: it always builds
// the same field set, returned as *ast.FuncDecl when declaration is true, *ast.FuncLit otherwise
// (a caller that needs a Decl from an anonymous-allowed parse, e.g. `export default function(){}`,
// uses funcLitToDecl instead of declaration=true).
func (self *_parser) parseFunction(declaration, async bool, start file.Idx) ast.Node {
	self.expect(token.FUNCTION)
	generator, starIdx := false, self.idx
	if self.token == token.MULTIPLY {
		generator = true
		self.next()
	}

	// An expression's name is in its own scope, a declaration's in the scope around.
	allowAwait, allowYield := self.scope.allowAwait, self.scope.allowYield
	if !declaration {
		self.scope.allowAwait, self.scope.allowYield = async, generator
	}

	self.tokenToBindingId()
	name, namePos := "", ast.Pos(self.idx)
	if self.token == token.IDENTIFIER {
		name, _ = self.parseIdentifierName()
	} else if declaration && self.token == token.LEFT_PARENTHESIS {
		self.errorAtPrevToken("Function statements require a function name")
	} else if declaration {
		self.expect(token.IDENTIFIER)
	}

	if declaration {
		self.scope.allowAwait, self.scope.allowYield = async, generator
	}

	// V8 compiles a function it guesses runs at once with the code around it. Around a declaration it
	// opens a State with the declaration's name, which the body of a function it parses there sees.
	kind := fniFunction
	if self.fniEagerHint() {
		kind = fniEagerFunction
	}
	if declaration {
		self.fniOpen()
		self.fniPushEnclosing(name)
	}
	self.fniEnter(kind, !declaration, 0)
	paramsAt := ast.Pos(self.idx)
	params, restName, restPos := self.parseFunctionParameterList()
	body, end := self.parseFunctionBody(async, async, self.scope.allowYield)
	source := self.slice(start, end)
	self.scope.allowAwait, self.scope.allowYield = allowAwait, allowYield
	if declaration {
		self.fniLeave()
		self.fniClose()
		return &ast.FuncDecl{Name: name, Params: params, Rest: restName, Body: body, IsGenerator: generator, IsAsync: async, Source: source,
			StartPos: paramsAt, Pos: ast.Pos(start), NamePos: namePos, RestPos: restPos, StarPos: ast.Pos(starIdx)}
	}
	fl := &ast.FuncLit{Name: name, Params: params, Rest: restName, Body: body, IsGenerator: generator, IsAsync: async, Source: source,
		StartPos: paramsAt, NamePos: namePos, RestPos: restPos}
	self.fniLeaveFunc(fl, name == "")
	return fl
}

// parseFunctionBody parses `{ StatementList }` under the given async/await/yield scope, returning
// the position just past the closing brace too (for Source slicing).
func (self *_parser) parseFunctionBody(async, allowAwait, allowYield bool) ([]ast.Stmt, file.Idx) {
	self.openScope()
	self.scope.inFunction = true
	self.scope.inAsync = async
	self.scope.allowAwait = allowAwait
	self.scope.allowYield = allowYield
	body, end := self.parseBlockStatement()
	self.closeScope()
	return body, end
}

// parseClassFieldInitializer parses the `= …` of a FieldDefinition — its own function boundary:
// [Yield]/[Await] are dropped unconditionally (ClassFieldDefinitionEvaluation makes it a synthetic
// non-async, non-generator method body), and it's an AssignmentExpression, not an Expression (a
// comma does not continue it — class elements are separated by `;`/ASI). initFrame is the class body's
// name-inferrer frame, whose parse names the initializer's functions.
func (self *_parser) parseClassFieldInitializer(initFrame int) ast.Expr {
	inAsync, allowAwait, allowYield := self.scope.inAsync, self.scope.allowAwait, self.scope.allowYield
	self.scope.inAsync, self.scope.allowAwait, self.scope.allowYield = false, false, false
	self.fniEnter(fniInitializer, false, initFrame)
	init := self.parseAssignmentExpression()
	self.fniLeave()
	self.scope.inAsync, self.scope.allowAwait, self.scope.allowYield = inAsync, allowAwait, allowYield
	return init
}

// parseArrowFunctionBody parses an arrow function's body: a block, or `=> expr` lowered to
// `return expr`. [Yield] is unconditionally dropped (only an async arrow re-enables [Await]).
// Returns the position just past the body too (for Source slicing) — the closing brace for a
// block body, or just past the expression for a concise body.
func (self *_parser) parseArrowFunctionBody(async bool) ([]ast.Stmt, file.Idx) {
	if self.token == token.LEFT_BRACE {
		return self.parseFunctionBody(async, async, false)
	}
	inAsync, allowAwait, allowYield := self.scope.inAsync, self.scope.allowAwait, self.scope.allowYield
	self.scope.inAsync = async
	self.scope.allowAwait = async
	self.scope.allowYield = false
	vIdx := self.idx
	v := self.parseAssignmentExpression()
	self.scope.inAsync, self.scope.allowAwait, self.scope.allowYield = inAsync, allowAwait, allowYield
	// prevEnd, NOT self.idx: parseAssignmentExpression has already advanced past the body expression,
	// so self.idx is the START of the following token and the slice would swallow the trivia between
	// them. `x => 0/* after */` must stringify as `x => 0` — Function.prototype.toString is specified
	// to return the exact source text, so a leaked trailing comment is an observable spec violation
	// (test262 built-ins/Function/prototype/toString/{arrow,async-arrow}-function.js). A block body is
	// unaffected: its `}` ends it, and parseBlockStatement returns closeBrace+1 directly.
	return []ast.Stmt{&ast.ReturnStmt{Value: v, Pos: self.v8Pos(v, vIdx)}}, self.prevEnd
}

// parseDecoratorMemberExpression parses an IdentifierReference followed by zero or more
// `.IdentifierName` steps — the restricted member-access grammar a decorator's non-parenthesized
// form is built from (no computed access, no calls except the single trailing Arguments a
// DecoratorCallExpression allows).
func (self *_parser) parseDecoratorMemberExpression() ast.Expr {
	if !self.isBindingId(self.token) {
		self.errorUnexpectedToken(self.token)
		self.nextStatement()
		return &ast.InvalidExpr{}
	}
	name, _ := self.parseIdentifierName()
	var left ast.Expr = &ast.Ident{Name: name}
	for self.token == token.PERIOD {
		left = self.parseDotMember(left, false, false)
	}
	return left
}

func (self *_parser) parseDecorator() ast.Expr {
	self.expect(token.AT)
	if self.token == token.LEFT_PARENTHESIS {
		self.next()
		allowIn := self.scope.allowIn
		self.scope.allowIn = true
		e := self.parseExpression()
		self.scope.allowIn = allowIn
		self.expect(token.RIGHT_PARENTHESIS)
		return e
	}
	e := self.parseDecoratorMemberExpression()
	if self.token == token.LEFT_PARENTHESIS {
		e = self.parseCallExpression(e, false)
	}
	return e
}

func (self *_parser) parseDecoratorList() []ast.Expr {
	var list []ast.Expr
	for self.token == token.AT {
		list = append(list, self.parseDecorator())
	}
	return list
}

// accessorFollowedByElementName reports whether the token after the current `accessor` identifier
// starts a ClassElementName on the SAME line — the condition for `accessor` to begin an
// auto-accessor FieldDefinition rather than be an ordinary field/method named "accessor".
func (self *_parser) accessorFollowedByElementName() bool {
	implicitSemicolon, insertSemicolon, chr, chrOffset, offset := self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset
	tok, _, _, _ := self.scan()
	lineBreak := self.implicitSemicolon
	self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset = implicitSemicolon, insertSemicolon, chr, chrOffset, offset
	if lineBreak {
		return false
	}
	switch tok {
	case token.LEFT_BRACKET, token.STRING, token.NUMBER, token.PRIVATE_IDENTIFIER:
		return true
	default:
		return token.IsId(tok)
	}
}

// accessorBackingName mints a private-field name for an `accessor` auto-field's hidden backing
// slot. The NUL prefix can never appear in a source PrivateIdentifier.
func accessorBackingName(idx int, publicName string) string {
	return "\x00accessor\x00" + itoa(idx) + "\x00" + publicName
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// parseClass parses a class declaration/expression. Returns *ast.ClassDecl when declaration is true,
// *ast.ClassExpr otherwise. Decorator+computed/private/accessor combinations the compiler does not implement
// are reported inline via self.errorUnsupported as an early SyntaxError.
func (self *_parser) parseClass(declaration bool, decorators []ast.Expr) ast.Node {
	classIdx := self.idx
	if declaration && !self.scope.allowLet && self.token == token.CLASS {
		self.errorUnexpectedToken(token.CLASS)
	}
	self.expect(token.CLASS)

	self.tokenToBindingId()
	name, namePos := "", ast.Pos(self.idx)
	if self.token == token.IDENTIFIER {
		name, _ = self.parseIdentifierName()
	} else if declaration {
		self.expect(token.IDENTIFIER)
	}

	ce := &ast.ClassExpr{Name: name, NamePos: namePos, Decorators: decorators, Pos: ast.Pos(classIdx)}
	// Accumulated in chunks, see chunklist.go; flattened into ce.Fields/ce.Methods once, before checkClassErrors.
	var fields chunkedList[ast.ClassField]
	var methods chunkedList[ast.ClassMethod]

	// The class's scope holds its heritage and body; V8 opens a State around the heritage and around each
	// member but a static block, and names the member's functions at its end.
	self.fniBlock()
	if self.token != token.LEFT_BRACE {
		self.expect(token.EXTENDS)
		self.fniOpen()
		ce.Super = self.parseLeftHandSideExpressionAllowCall()
		self.fniClose()
	}

	self.expect(token.LEFT_BRACE)
	initFrame := self.fniEnterClass()
	member := false

	for i := 0; self.token != token.RIGHT_BRACE && self.token != token.EOF; i++ {
		member = self.fniEndMember(member)
		if self.token == token.SEMICOLON {
			self.next()
			i--
			continue
		}
		elemStart := self.idx
		var elDecorators []ast.Expr
		if self.token == token.AT {
			elDecorators = self.parseDecoratorList()
		}
		static := false
		if self.token == token.STATIC {
			switch self.peek() {
			case token.ASSIGN, token.SEMICOLON, token.RIGHT_BRACE, token.LEFT_PARENTHESIS:
			default:
				self.next()
				if self.token == token.LEFT_BRACE {
					if len(elDecorators) > 0 {
						self.error(elemStart, "A static initialization block may not be decorated")
					}
					self.fniEnter(fniInitializer, false, initFrame)
					block, _ := self.parseFunctionBody(false, true, false)
					self.fniLeave()
					fields.append(ast.ClassField{Static: true, Block: block, Elem: i, Pos: ast.Pos(elemStart)})
					continue
				}
				static = true
			}
		}
		member = self.fniMember()

		// methodBodyStart excludes decorators/`static` from a method's own [[SourceText]], which
		// Function.prototype.toString returns; elemStart's broader span is used for error positions.
		methodBodyStart := self.idx
		kind := ""
		var async bool
		if self.literal == "get" || self.literal == "set" {
			if tok := self.peek(); tok != token.SEMICOLON && tok != token.LEFT_PARENTHESIS &&
				tok != token.MULTIPLY && tok != token.ASSIGN && tok != token.RIGHT_BRACE {
				if self.literal == "get" {
					kind = "get"
				} else {
					kind = "set"
				}
				self.next()
			}
		} else if self.token == token.ASYNC {
			if tok := self.peek(); tok != token.SEMICOLON && tok != token.LEFT_PARENTHESIS {
				async = true
				self.next()
			}
		}
		generator := false
		if self.token == token.MULTIPLY && (kind == "" || async) {
			generator = true
			self.next()
		}

		accessor := false
		if kind == "" && !generator && !async && self.token == token.IDENTIFIER && self.literal == "accessor" &&
			self.accessorFollowedByElementName() {
			accessor = true
			self.next()
		}

		prefixed := self.idx != methodBodyStart || static
		keyIdx := self.idx
		k := self.parseObjectPropertyKey()
		keyEnd := self.prevEnd
		if !k.computed && !k.ok {
			continue
		}
		// V8 pushes no name for a member named `static`, unless something came before the name.
		if prefixed || k.tkn != token.STATIC {
			self.fniPushProp(k)
		}
		computed := k.computed
		private := k.private
		keyName := k.key

		if k.octal.Kind != ast.NoOctal {
			// A class body is always strict, so a key spelled with a legacy octal (field or method) is an
			// unconditional SyntaxError.
			self.reportEarly(keyIdx, octalErr(k.octal))
		}

		if static && !private && !computed && keyName == "prototype" {
			self.errorSpan(keyIdx, keyEnd, "Classes may not have a static property named 'prototype'")
		}

		isMethod := kind != "" || async || generator || self.token == token.LEFT_PARENTHESIS
		if accessor && isMethod {
			self.error(elemStart, "'accessor' may not precede a method")
		}

		if isMethod {
			if keyName == "constructor" && !computed {
				switch {
				case private:
					self.errorSpan(keyIdx, keyEnd, "Class constructor may not be a private method")
				case static:
				case kind != "":
					self.errorSpan(keyIdx, keyEnd, "Class constructor may not be an accessor")
				case async:
					self.errorSpan(keyIdx, keyEnd, "Class constructor may not be an async method")
				case generator:
					self.errorSpan(keyIdx, keyEnd, "Class constructor may not be a generator")
				}
			}
			// The parameter list is UniqueFormalParameters[?Yield, ?Await] for this specific method, not the
			// enclosing async/generator context, and it is parsed before parseFunctionBody sets the scope (as in
			// parseMethodDefinition); otherwise `await` in an async method's parameters would be accepted. Restored
			// explicitly, not via defer: a defer would fire only when parseClass returns, leaving later members under
			// the wrong scope.
			savedAllowAwait, savedAllowYield := self.scope.allowAwait, self.scope.allowYield
			self.scope.allowAwait, self.scope.allowYield = async, generator
			self.fniEnter(fniFunction, false, 0)
			paramsAt := self.idx
			params, restName, restPos := self.parseFunctionParameterList()
			self.scope.allowAwait, self.scope.allowYield = savedAllowAwait, savedAllowYield
			self.accessorParams(kind, params, restName, paramsAt)
			body, bodyEnd := self.parseFunctionBody(async, async, generator)
			self.fniLeave()
			methodSource := self.slice(methodBodyStart, bodyEnd)

			var methodDecs []ast.Expr
			if len(elDecorators) > 0 {
				if computed {
					self.errorUnsupported(elemStart, "decorated computed method is not supported")
				} else if private {
					self.errorUnsupported(elemStart, "decorated private method is not supported")
				} else if kind != "" {
					self.errorUnsupported(elemStart, "decorated accessor method is not supported")
				} else {
					methodDecs = elDecorators
				}
			}

			if !static && !computed && !private && keyName == "constructor" && kind == "" && !generator && !async {
				if ce.HasCtor {
					self.error(elemStart, "A class may only have one constructor")
				}
				if len(methodDecs) > 0 {
					self.errorUnsupported(elemStart, "decorated constructor is not supported")
				}
				ce.HasCtor, ce.CtorParams, ce.CtorRest, ce.CtorRestPos, ce.CtorBody = true, params, restName, restPos, body
				ce.CtorPos, ce.CtorEnd = ast.Pos(paramsAt), ast.Pos(bodyEnd-1)
				continue
			}
			var keyExpr ast.Expr
			if computed {
				keyExpr = k.keyExpr
				self.fniMakeClass(methodSource)
			}
			methods.append(ast.ClassMethod{
				Name: keyName, KeyExpr: keyExpr, Computed: computed, Static: static,
				Params: params, Rest: restName, RestPos: restPos, Body: body, Kind: kind,
				IsGenerator: generator, IsAsync: async, Private: private, Decorators: methodDecs,
				Source: methodSource, Elem: i, StartPos: ast.Pos(paramsAt), Last: ast.Pos(self.prevIdx),
			})
			continue
		}

		// field
		isCtor := !computed && keyName == "constructor"
		if isCtor {
			self.errorSpan(keyIdx, keyEnd, "Classes may not have a field named 'constructor'")
		}

		if accessor {
			if len(elDecorators) > 0 {
				self.errorUnsupported(elemStart, "decorated accessor field is not supported")
			}
			if computed {
				self.errorUnsupported(elemStart, "computed accessor field key is not supported")
			}
			if private {
				self.errorUnsupported(elemStart, "private accessor field is not supported")
			}
			var init ast.Expr
			if self.token == token.ASSIGN {
				self.next()
				init = self.parseClassFieldInitializer(initFrame)
			}
			if !self.implicitSemicolon && self.token != token.SEMICOLON && self.token != token.RIGHT_BRACE {
				self.errorUnexpectedToken(self.token)
				break
			}
			backing := accessorBackingName(i, keyName)
			fields.append(ast.ClassField{Name: backing, Private: true, Static: static, Init: init, Elem: i, Pos: ast.Pos(elemStart)})
			methods.append2(
				ast.ClassMethod{
					Name: keyName, Static: static, Kind: "get", Elem: i,
					Body: []ast.Stmt{&ast.ReturnStmt{Value: &ast.PrivateMemberExpr{Obj: &ast.ThisExpr{}, Name: backing}}},
				},
				ast.ClassMethod{
					Name: keyName, Static: static, Kind: "set", Elem: i,
					Params: []ast.Param{{Name: "\x00v"}},
					Body: []ast.Stmt{&ast.ExprStmt{X: &ast.PrivateMemberAssign{
						Obj: &ast.ThisExpr{}, Name: backing, Value: &ast.Ident{Name: "\x00v"},
					}}},
				},
			)
			continue
		}

		field := ast.ClassField{Name: keyName, Computed: computed, Static: static, Private: private, Elem: i, Pos: ast.Pos(elemStart)}
		if computed {
			field.KeyExpr = k.keyExpr
		}
		if len(elDecorators) > 0 {
			if computed {
				self.errorUnsupported(elemStart, "decorated computed field is not supported")
			} else if private {
				self.errorUnsupported(elemStart, "decorated private field is not supported")
			} else {
				field.Decorators = elDecorators
			}
		}
		if self.token == token.ASSIGN {
			self.next()
			field.Init = self.parseClassFieldInitializer(initFrame)
		}
		if !self.implicitSemicolon && self.token != token.SEMICOLON && self.token != token.RIGHT_BRACE {
			self.errorUnexpectedToken(self.token)
			break
		}
		field.Last = ast.Pos(self.prevIdx)
		if self.token == token.SEMICOLON {
			field.Last = ast.Pos(self.idx)
		}
		fields.append(field)
	}

	self.fniEndMember(member)
	self.fniLeaveClass(initFrame)
	closeBrace := self.expect(token.RIGHT_BRACE)
	ce.Source = self.slice(classIdx, closeBrace+1)
	self.fniMakeClass(ce.Source)
	self.fniBlockEnd()
	ce.Fields, ce.Methods = fields.finish(), methods.finish()
	if err := checkClassErrors(ce); err != nil {
		self.reportEarly(classIdx, err)
	}

	if declaration {
		return &ast.ClassDecl{Name: name, Class: ce, Pos: ast.Pos(classIdx), End: ast.Pos(closeBrace + 1)}
	}
	return ce
}

func (self *_parser) parseDebuggerStatement() ast.Stmt {
	self.expect(token.DEBUGGER)
	self.semicolon()
	return &ast.EmptyStmt{}
}

func (self *_parser) parseReturnStatement() ast.Stmt {
	idx := self.expect(token.RETURN)
	if !self.scope.inFunction {
		self.errorToken(idx, "Illegal return statement")
		self.nextStatement()
		return &ast.InvalidStmt{}
	}
	var v ast.Expr
	if !self.implicitSemicolon && self.token != token.SEMICOLON && self.token != token.RIGHT_BRACE && self.token != token.EOF {
		v = self.parseExpression()
	}
	self.semicolon()
	return &ast.ReturnStmt{Value: v, Pos: ast.Pos(idx)}
}

func (self *_parser) parseThrowStatement() ast.Stmt {
	idx := self.expect(token.THROW)
	if self.implicitSemicolon {
		if self.chr == -1 {
			self.error(idx, "Unexpected end of input")
		} else {
			self.error(idx, "Illegal newline after throw")
		}
		self.nextStatement()
		return &ast.InvalidStmt{}
	}
	v := self.parseExpression()
	self.semicolon()
	return &ast.ThrowStmt{Value: v, Pos: ast.Pos(idx)}
}

func (self *_parser) parseSwitchStatement() ast.Stmt {
	switchIdx := self.expect(token.SWITCH)
	self.expect(token.LEFT_PARENTHESIS)
	disc := self.parseExpression()
	self.expect(token.RIGHT_PARENTHESIS)
	self.expect(token.LEFT_BRACE)

	inSwitch := self.scope.inSwitch
	self.scope.inSwitch = true
	self.fniBlock()
	defer func() { self.scope.inSwitch = inSwitch; self.fniBlockEnd() }()

	haveDefault := false
	var cases []ast.SwitchCase
	for self.token != token.EOF {
		if self.token == token.RIGHT_BRACE {
			self.next()
			break
		}
		caseIdx := self.idx
		var test ast.Expr
		if self.token == token.DEFAULT {
			self.next()
			if haveDefault {
				self.error(caseIdx, "Already saw a default in switch")
			}
			haveDefault = true
		} else {
			self.expect(token.CASE)
			test = self.parseExpression()
		}
		self.expect(token.COLON)

		outerInCase := self.inCaseClause
		self.inCaseClause = true
		var body []ast.Stmt
		for self.token != token.EOF && self.token != token.RIGHT_BRACE && self.token != token.CASE && self.token != token.DEFAULT {
			self.scope.allowLet = true
			body = append(body, self.parseStatement())
		}
		self.inCaseClause = outerInCase

		cases = append(cases, ast.SwitchCase{Test: test, Body: body})
	}
	return &ast.SwitchStmt{Disc: disc, Cases: cases, Pos: ast.Pos(switchIdx)}
}

func (self *_parser) parseWithStatement() ast.Stmt {
	withIdx := self.expect(token.WITH)
	self.expect(token.LEFT_PARENTHESIS)
	obj := self.parseExpression()
	self.expect(token.RIGHT_PARENTHESIS)
	self.scope.allowLet = false
	bodyIdx := self.idx
	body := self.parseStatement()
	return &ast.WithStmt{Obj: obj, Body: self.bodyStmt(bodyIdx, body, withBody), Pos: ast.Pos(withIdx)}
}

func (self *_parser) parseIterationStatement() ast.Stmt {
	inIteration := self.scope.inIteration
	self.scope.inIteration = true
	defer func() { self.scope.inIteration = inIteration }()
	self.scope.allowLet = false
	return self.parseStatement()
}

// identOrPat splits a parsed pattern into (name, nil) for a plain identifier or ("", pat) for
// anything else, matching ForOfStmt/ForInStmt's Name/Pat convention.
func identOrPat(p ast.Pat) (string, ast.Pat) {
	if id, ok := p.(*ast.IdentPat); ok {
		return id.Name, nil
	}
	return "", p
}

func (self *_parser) parseForOrForInStatement() ast.Stmt {
	forIdx := self.expect(token.FOR)
	forAwait := false
	if self.token == token.AWAIT {
		forAwait = true
		self.next()
	}
	self.expect(token.LEFT_PARENTHESIS)

	var initStmt ast.Stmt
	forIn, forOf := false, false
	var kind, name string
	var pat ast.Pat
	var callHead ast.Expr          // a call as the target: the throw that begins the body
	var annexBInit *ast.AssignExpr // `for (var x = init in o)`'s x = init
	var annexBEnd file.Idx
	var eachIdx file.Idx // where the loop's target begins
	lexical := false

	if self.token != token.SEMICOLON {
		allowIn := self.scope.allowIn
		self.scope.allowIn = false
		tok := self.token
		if tok == token.LET {
			switch self.peek() {
			case token.IDENTIFIER, token.LEFT_BRACKET, token.LEFT_BRACE:
			default:
				tok = token.IDENTIFIER
			}
		}

		usingHead, usingAwait := false, false
		if tok == token.IDENTIFIER && self.parsedLiteral == "using" && self.usingForBindingFollows() {
			usingHead = true
		} else if tok == token.AWAIT && self.scope.allowAwait && self.awaitUsingFollows() {
			usingHead, usingAwait = true, true
			self.next()
		}
		// A lexical declaration gives the loop a scope of its own, to its body's end.
		if lexical = usingHead || tok == token.LET || tok == token.CONST; lexical {
			self.fniBlock()
		}

		if usingHead {
			uIdx := self.idx
			self.next() // consume `using`
			bindings := self.parseBindingList()
			if len(bindings) == 1 && self.token == token.IDENTIFIER && self.literal == "of" {
				self.next()
				forOf = true
				if bindings[0].Init != nil {
					self.error(uIdx, "for-of loop variable declaration may not have an initializer")
				}
				kind = "using"
				if usingAwait {
					kind = "await using"
				}
				name, pat = identOrPat(bindings[0].Target)
			} else {
				if len(bindings) == 1 && self.token == token.IN {
					self.error(uIdx, "'using' declarations may not appear in the head of a for-in loop")
				}
				initStmt = &ast.UsingDecl{Await: usingAwait, Bindings: bindings}
			}
		} else if tok == token.VAR || tok == token.LET || tok == token.CONST {
			declIdx := self.idx
			self.next()
			eachIdx = self.idx
			self.fniOpen()
			first := self.parsePattern(bindingPattern)
			firstEnd := self.prevEnd
			var firstInit ast.Expr
			var firstInitPos, initEnd file.Idx
			if self.token == token.ASSIGN {
				self.next()
				firstInitPos = self.idx
				firstInit = self.parseAssignmentExpression()
				initEnd = self.prevEnd
				self.fniDeclarator(first, firstInit)
			}
			self.fniClose()
			if self.token == token.IN {
				self.next()
				forIn = true
			} else if self.token == token.IDENTIFIER && self.literal == "of" {
				self.next()
				forOf = true
			}
			if forIn || forOf {
				kind = tok.String()
				name, pat = identOrPat(first)
				if firstInit != nil {
					if forIn && tok == token.VAR && pat == nil { // Annex B: a var's initializer runs before the object
						annexBInit = &ast.AssignExpr{Name: name, Value: firstInit, NamePos: ast.Pos(eachIdx)}
						annexBEnd = initEnd
					} else if forOf {
						self.errorSpan(eachIdx, initEnd, "for-of loop variable declaration may not have an initializer.")
					} else {
						self.errorSpan(eachIdx, initEnd, "for-in loop variable declaration may not have an initializer.")
					}
				}
				if a, ok := pat.(*ast.ArrayPat); ok && forOf {
					a.Site = a.End
				}
			} else {
				if firstInit != nil {
					arraySite(first, firstInitPos)
				}
				bindings := []ast.Binding{{Target: first, Init: firstInit, InitPos: ast.Pos(firstInitPos), Pos: ast.Pos(eachIdx), End: ast.Pos(firstEnd)}}
				for self.token == token.COMMA {
					self.next()
					self.fniOpen()
					tIdx := self.idx
					t := self.parsePattern(bindingPattern)
					tEnd := self.prevEnd
					var init ast.Expr
					var initPos file.Idx
					if self.token == token.ASSIGN {
						self.next()
						initPos = self.idx
						arraySite(t, initPos)
						init = self.parseAssignmentExpression()
						self.fniDeclarator(t, init)
					}
					self.fniClose()
					bindings = append(bindings, ast.Binding{Target: t, Init: init, InitPos: ast.Pos(initPos), Pos: ast.Pos(tIdx), End: ast.Pos(tEnd)})
				}
				self.ensureInits(bindings, tok)
				initStmt = &ast.VarDecl{Kind: tok.String(), Bindings: bindings, Pos: ast.Pos(declIdx)}
			}
		} else {
			if forAwait && tok == token.ASYNC && self.peekIsOf() {
				self.token = token.IDENTIFIER
			}
			headState := self.mark(nil)
			headIdx := self.idx
			eachIdx = headIdx
			e := self.parseExpression()
			headEnd := self.prevEnd
			if self.token == token.IN {
				self.next()
				forIn = true
			} else if self.token == token.IDENTIFIER && self.literal == "of" {
				self.next()
				forOf = true
			}
			if forIn || forOf {
				switch e.(type) {
				case *ast.ArrayLit, *ast.ObjectLit:
					self.restore(headState)
					self.fniReplay()
					pat = self.parsePattern(assignmentPattern)
					self.fniEndReplay()
					if self.token == token.IN {
						self.next()
					} else if self.token == token.IDENTIFIER && self.literal == "of" {
						self.next()
					}
				default:
					if p, ok := exprAsAssignPatLeaf(e); ok {
						name, pat = identOrPat(p)
					} else if call, ok := e.(*ast.CallExpr); ok && !call.Optional {
						// A call as the target (Annex B, as V8 runs it): each value goes to a binding no source
						// can name, and the body begins by running the call and throwing.
						kind, name = "let", callTargetBinding
						callHead = callTarget(call, "Invalid left-hand side in for-loop", nil)
					} else {
						self.errorSpan(headIdx, headEnd, "Invalid left-hand side in for-loop")
						self.nextStatement()
						if lexical {
							self.fniBlockEnd()
						}
						return &ast.InvalidStmt{}
					}
				}
			} else {
				initStmt = &ast.ExprStmt{X: e, Pos: ast.Pos(headIdx)}
			}
		}
		self.scope.allowIn = allowIn
	}

	if forIn {
		src := self.parseExpression()
		self.expect(token.RIGHT_PARENTHESIS)
		body := self.parseIterationStatement()
		if lexical {
			self.fniBlockEnd()
		}
		bodyStmt := withCallHead(callHead, self.bodyStmt(forIdx, body, loopBody))
		if annexBInit != nil {
			src = &ast.SeqExpr{Exprs: []ast.Expr{annexBInit, src}}
		}
		return &ast.ForInStmt{Kind: kind, Name: name, Pat: pat, Source: src, Body: bodyStmt, Pos: ast.Pos(forIdx), InitAnnexB: annexBInit != nil,
			NamePos: ast.Pos(eachIdx), InitEnd: ast.Pos(annexBEnd)}
	}
	if forOf {
		srcIdx := self.idx
		src := self.parseAssignmentExpression()
		self.expect(token.RIGHT_PARENTHESIS)
		body := self.parseIterationStatement()
		if lexical {
			self.fniBlockEnd()
		}
		bodyStmt := withCallHead(callHead, self.bodyStmt(forIdx, body, loopBody))
		return &ast.ForOfStmt{Kind: kind, Name: name, Pat: pat, Source: src, Body: bodyStmt, Await: forAwait, Pos: ast.Pos(forIdx), SourcePos: self.v8Pos(src, srcIdx),
			EachPos: ast.Pos(eachIdx), NamePos: ast.Pos(eachIdx)}
	}
	if forAwait {
		self.error(forIdx, "for await must be used with for-of")
	}

	self.expect(token.SEMICOLON)
	var test, update ast.Expr
	if self.token != token.SEMICOLON {
		test = self.parseExpression()
	}
	self.expect(token.SEMICOLON)
	if self.token != token.RIGHT_PARENTHESIS {
		update = self.parseExpression()
	}
	self.expect(token.RIGHT_PARENTHESIS)
	body := self.parseIterationStatement()
	if lexical {
		self.fniBlockEnd()
	}
	return &ast.ForStmt{Init: initStmt, Test: test, Update: update, Body: self.bodyStmt(forIdx, body, loopBody), Pos: ast.Pos(forIdx)}
}

// ensureInits reports the first binding of a kind declaration that lacks the initializer it needs,
// as V8 does: at its target.
func (self *_parser) ensureInits(list []ast.Binding, kind token.Token) {
	for _, b := range list {
		if b.Init != nil {
			continue
		}
		if _, ok := b.Target.(*ast.IdentPat); !ok {
			self.errorSpan(file.Idx(b.Pos), file.Idx(b.End), "Missing initializer in destructuring declaration")
			return
		}
		if kind == token.CONST {
			self.errorSpan(file.Idx(b.Pos), file.Idx(b.End), "Missing initializer in const declaration")
			return
		}
	}
}

// parseBindingList parses one or more comma-separated `target [= init]` bindings — the body of a
// var/let/const/using declaration, after the keyword has been consumed.
func (self *_parser) parseBindingList() []ast.Binding {
	var list []ast.Binding
	for {
		self.fniOpen()
		targetIdx := self.idx
		target := self.parsePattern(bindingPattern)
		targetEnd := self.prevEnd
		var init ast.Expr
		var initPos file.Idx
		if self.token == token.ASSIGN {
			self.next()
			initPos = self.idx
			arraySite(target, initPos)
			init = self.parseAssignmentExpression()
			self.fniDeclarator(target, init)
		}
		self.fniClose()
		list = append(list, ast.Binding{Target: target, Init: init, InitPos: ast.Pos(initPos), Pos: ast.Pos(targetIdx), End: ast.Pos(targetEnd)})
		if self.token != token.COMMA {
			break
		}
		self.next()
	}
	return list
}

func (self *_parser) parseVariableStatement() ast.Stmt {
	varIdx := self.expect(token.VAR)
	list := self.parseBindingList()
	self.ensureInits(list, token.VAR)
	self.semicolon()
	return &ast.VarDecl{Kind: "var", Bindings: list, Pos: ast.Pos(varIdx)}
}

// usingFollowedByBinding reports whether the token after `using` is a binding identifier on the
// SAME line — the condition for `using` to begin a declaration rather than be an ordinary
// identifier.
func (self *_parser) usingFollowedByBinding() bool {
	if self.without&ast.SyntaxUsing != 0 {
		return false
	}
	implicitSemicolon, insertSemicolon, chr, chrOffset, offset := self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset
	tok, _, _, _ := self.scan()
	lineBreak := self.implicitSemicolon
	self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset = implicitSemicolon, insertSemicolon, chr, chrOffset, offset
	return token.IsId(tok) && !lineBreak
}

func (self *_parser) usingForBindingFollows() bool {
	if self.without&ast.SyntaxUsing != 0 {
		return false
	}
	implicitSemicolon, insertSemicolon, chr, chrOffset, offset := self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset
	tok, _, lit, _ := self.scan()
	lineBreak := self.implicitSemicolon
	ok := token.IsId(tok) && !lineBreak
	if ok && lit.String() == "of" {
		tok2, _, _, _ := self.scan()
		ok = tok2 == token.ASSIGN
	}
	self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset = implicitSemicolon, insertSemicolon, chr, chrOffset, offset
	return ok
}

func (self *_parser) peekIsOf() bool {
	implicitSemicolon, insertSemicolon, chr, chrOffset, offset := self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset
	tok, _, lit, _ := self.scan()
	self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset = implicitSemicolon, insertSemicolon, chr, chrOffset, offset
	return tok == token.IDENTIFIER && lit.String() == "of"
}

func (self *_parser) awaitUsingFollows() bool {
	if self.without&ast.SyntaxUsing != 0 {
		return false
	}
	implicitSemicolon, insertSemicolon, chr, chrOffset, offset := self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset
	tok1, _, lit1, _ := self.scan()
	lb1 := self.implicitSemicolon
	tok2, _, _, _ := self.scan()
	lb2 := self.implicitSemicolon
	self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset = implicitSemicolon, insertSemicolon, chr, chrOffset, offset
	return tok1 == token.IDENTIFIER && lit1.String() == "using" && !lb1 && token.IsId(tok2) && !lb2
}

func (self *_parser) checkUsingContext(atTopLevel bool) {
	if self.inCaseClause {
		self.error(self.idx, "'using' declarations may not appear directly within a switch case clause")
	} else if atTopLevel && !self.isModule {
		self.error(self.idx, "'using' declarations may not appear at the top level of a script")
	}
}

func (self *_parser) parseUsingDeclaration(await bool) ast.Stmt {
	self.next() // consume `using`
	list := self.parseBindingList()
	self.semicolon()
	for _, b := range list {
		if _, ok := b.Target.(*ast.IdentPat); !ok {
			self.error(self.idx, "'using' declaration may not have a binding pattern")
		}
		if b.Init == nil {
			self.error(self.idx, "'using' declaration must have an initializer")
		}
	}
	return &ast.UsingDecl{Await: await, Bindings: list}
}

func (self *_parser) parseLexicalDeclaration(tok token.Token) ast.Stmt {
	idx := self.expect(tok)
	switch {
	case self.scope.allowLet:
	case tok == token.CONST: // V8 reads a const there as an expression
		self.errorToken(idx, err_UnexpectedToken, "const")
	default:
		self.errorToken(idx, "Lexical declaration cannot appear in a single-statement context")
	}
	list := self.parseBindingList()
	self.ensureInits(list, tok)
	self.semicolon()
	return &ast.VarDecl{Kind: tok.String(), Bindings: list, Pos: ast.Pos(idx)}
}

func (self *_parser) parseDoWhileStatement() ast.Stmt {
	inIteration := self.scope.inIteration
	self.scope.inIteration = true
	defer func() { self.scope.inIteration = inIteration }()

	doIdx := self.expect(token.DO)
	var body ast.Stmt
	if self.token == token.LEFT_BRACE {
		blockBody, _ := self.parseBlockStatement()
		body = &ast.BlockStmt{Body: blockBody}
	} else {
		self.scope.allowLet = false
		body = self.parseStatement()
	}

	self.expect(token.WHILE)
	self.expect(token.LEFT_PARENTHESIS)
	test := self.parseExpression()
	self.expect(token.RIGHT_PARENTHESIS)
	if self.token == token.SEMICOLON {
		self.next()
	}
	return &ast.DoWhileStmt{Body: self.bodyStmt(doIdx, body, loopBody), Cond: test, Pos: ast.Pos(doIdx)}
}

func (self *_parser) parseWhileStatement() ast.Stmt {
	whileIdx := self.expect(token.WHILE)
	self.expect(token.LEFT_PARENTHESIS)
	test := self.parseExpression()
	self.expect(token.RIGHT_PARENTHESIS)
	body := self.parseIterationStatement()
	return &ast.WhileStmt{Cond: test, Body: self.bodyStmt(whileIdx, body, loopBody), Pos: ast.Pos(whileIdx)}
}

func (self *_parser) parseIfStatement() ast.Stmt {
	ifIdx := self.expect(token.IF)
	self.expect(token.LEFT_PARENTHESIS)
	test := self.parseExpression()
	self.expect(token.RIGHT_PARENTHESIS)

	var consequent ast.Stmt
	if self.token == token.LEFT_BRACE {
		blockBody, _ := self.parseBlockStatement()
		consequent = &ast.BlockStmt{Body: blockBody}
	} else {
		self.scope.allowLet = false
		consequent = self.parseStatement()
	}
	then := self.bodyStmt(ifIdx, consequent, ifBody)

	var els ast.Stmt
	if self.token == token.ELSE {
		self.next()
		self.scope.allowLet = false
		alt := self.parseStatement()
		els = self.bodyStmt(ifIdx, alt, ifBody)
	}
	return &ast.IfStmt{Cond: test, Then: then, Else: els, Pos: ast.Pos(ifIdx)}
}

func (self *_parser) parseSourceElements() []ast.Stmt {
	var body []ast.Stmt
	prologue := self.eval && self.infer
	for self.token != token.EOF {
		self.scope.allowLet = true
		self.topLevel = true
		body = append(body, self.parseStatement())
		if prologue {
			// V8 preparses no arrow at the top level of eval code a Use Strict Directive makes strict.
			if hasUseStrict(body) {
				self.fniScript, prologue = false, false
			} else {
				prologue = isDirective(body[len(body)-1])
			}
		}
	}
	return body
}

func isDirective(s ast.Stmt) bool {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	_, ok = es.X.(*ast.StringLit)
	return ok
}

func (self *_parser) parseProgram() *ast.Program {
	return &ast.Program{Body: self.parseSourceElements()}
}

func (self *_parser) parseBreakStatement() ast.Stmt {
	idx := self.expect(token.BREAK)
	semicolon := self.implicitSemicolon
	if self.token == token.SEMICOLON {
		semicolon = true
		self.next()
	}

	if semicolon || self.token == token.RIGHT_BRACE || self.token == token.EOF {
		self.implicitSemicolon = false
		if !self.scope.inIteration && !self.scope.inSwitch {
			self.errorToken(idx, "Illegal break statement")
			self.nextStatement()
			return &ast.InvalidStmt{}
		}
		return &ast.BreakStmt{Pos: ast.Pos(idx)}
	}

	self.tokenToBindingId()
	if self.token == token.IDENTIFIER {
		labelIdx := self.idx
		name, _ := self.parseIdentifierName()
		if found, _ := self.scope.label(unistring.String(name)); !found {
			self.errorToken(labelIdx, "Undefined label '%s'", name)
			return &ast.InvalidStmt{}
		}
		self.semicolon()
		return &ast.BreakStmt{Label: name, Pos: ast.Pos(idx), LabelPos: ast.Pos(labelIdx)}
	}

	self.expect(token.IDENTIFIER)
	self.nextStatement()
	return &ast.InvalidStmt{}
}

func (self *_parser) parseContinueStatement() ast.Stmt {
	idx := self.expect(token.CONTINUE)
	semicolon := self.implicitSemicolon
	if self.token == token.SEMICOLON {
		semicolon = true
		self.next()
	}

	if semicolon || self.token == token.RIGHT_BRACE || self.token == token.EOF {
		self.implicitSemicolon = false
		if !self.scope.inIteration {
			self.errorToken(idx, "Illegal continue statement: no surrounding iteration statement")
			self.nextStatement()
			return &ast.InvalidStmt{}
		}
		return &ast.ContinueStmt{Pos: ast.Pos(idx)}
	}

	self.tokenToBindingId()
	if self.token == token.IDENTIFIER {
		labelIdx := self.idx
		name, _ := self.parseIdentifierName()
		found, loop := self.scope.label(unistring.String(name))
		switch {
		case !found:
			self.errorToken(labelIdx, "Undefined label '%s'", name)
			return &ast.InvalidStmt{}
		case !loop:
			self.errorToken(labelIdx, "Illegal continue statement: '%s' does not denote an iteration statement", name)
			return &ast.InvalidStmt{}
		}
		self.semicolon()
		return &ast.ContinueStmt{Label: name, Pos: ast.Pos(idx), LabelPos: ast.Pos(labelIdx)}
	}

	self.expect(token.IDENTIFIER)
	self.nextStatement()
	return &ast.InvalidStmt{}
}

// Find the next statement after an error (recover)
func (self *_parser) nextStatement() {
	for {
		switch self.token {
		case token.BREAK, token.CONTINUE,
			token.FOR, token.IF, token.RETURN, token.SWITCH,
			token.VAR, token.DO, token.TRY, token.WITH,
			token.WHILE, token.THROW, token.CATCH, token.FINALLY:
			if self.idx == self.recover.idx && self.recover.count < 10 {
				self.recover.count++
				return
			}
			if self.idx > self.recover.idx {
				self.recover.idx = self.idx
				self.recover.count = 0
				return
			}
		case token.EOF:
			return
		}
		self.next()
	}
}

// callTargetBinding is the binding a for-in/of head whose target is a call assigns each value to: a
// name no source can spell.
const callTargetBinding = "%callTarget"

// withCallHead puts a call target's throw at the start of a for-in/of body.
func withCallHead(head ast.Expr, body ast.Stmt) ast.Stmt {
	if head == nil {
		return body
	}
	return &ast.BlockStmt{Body: []ast.Stmt{&ast.ExprStmt{X: head}, body}}
}
