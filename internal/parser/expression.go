package parser

import (
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
	"github.com/samyfodil/warp/internal/parser/unistring"
)

// parseIdentifierName consumes the current identifier-shaped token and returns its text and start
// position, for plain NAME uses (labels, function/class names, `new.target`).
func (self *_parser) parseIdentifierName() (string, file.Idx) {
	name := self.parsedLiteral.String()
	idx := self.idx
	self.next()
	return name, idx
}

func (self *_parser) parsePrimaryExpression() ast.Expr {
	literal, parsedLiteral := self.literal, self.parsedLiteral
	idx := self.idx
	switch self.token {
	case token.IDENTIFIER:
		self.next()
		name := parsedLiteral.String()
		self.fniPush(name, fniVariable)
		return self.ident(name, ast.Pos(idx))
	case token.NULL:
		self.next()
		return &ast.NullLit{}
	case token.BOOLEAN:
		self.next()
		value := false
		switch parsedLiteral {
		case "true":
			value = true
		case "false":
			value = false
		default:
			self.error(idx, "Illegal boolean literal")
		}
		return &ast.BoolLit{Value: value}
	case token.STRING:
		self.next()
		return &ast.StringLit{Value: toUTF16(parsedLiteral), Raw: rawStringBody(literal), Pos: ast.Pos(idx), Octal: stringOctal(literal, idx)}
	case token.NUMBER:
		self.next()
		v, err := parseNumberLiteral(literal)
		if err != nil {
			self.error(idx, err.Error())
			v = numLit{kind: numInt, i: 0}
		}
		switch v.kind {
		case numInt:
			return &ast.NumberLit{Value: float64(v.i), Octal: numberOctal(literal, idx), Pos: ast.Pos(idx)}
		case numFloat:
			return &ast.NumberLit{Value: v.f, Octal: numberOctal(literal, idx), Pos: ast.Pos(idx)}
		case numBig:
			return &ast.BigIntLit{Value: v.big.String()}
		default:
			return &ast.NumberLit{}
		}
	case token.SLASH, token.QUOTIENT_ASSIGN:
		return self.parseRegExpLiteral()
	case token.LEFT_BRACE:
		return self.parseObjectLiteral()
	case token.LEFT_BRACKET:
		return self.parseArrayLiteral()
	case token.LEFT_PARENTHESIS:
		return self.parseParenthesisedExpression()
	case token.BACKTICK:
		return self.parseTemplateLiteral()
	case token.THIS:
		self.next()
		return &ast.ThisExpr{}
	case token.SUPER:
		return self.parseSuperProperty()
	case token.IMPORT:
		return self.parseImportExpression()
	case token.ASYNC:
		if f := self.parseMaybeAsyncFunction(false); f != nil {
			return f.(ast.Expr)
		}
	case token.FUNCTION:
		return self.parseFunction(false, false, idx).(ast.Expr)
	case token.CLASS:
		return self.parseClass(false, nil).(ast.Expr)
	case token.AT:
		decorators := self.parseDecoratorList()
		return self.parseClass(false, decorators).(ast.Expr)
	}

	if self.isBindingId(self.token) {
		self.next()
		name := parsedLiteral.String()
		self.fniPush(name, fniVariable)
		return self.ident(name, ast.Pos(idx))
	}

	self.errorUnexpectedToken(self.token)
	self.nextStatement()
	return &ast.InvalidExpr{}
}

// parseSuperProperty parses `super.x`, `super[e]` and `super(...)`.
func (self *_parser) parseSuperProperty() ast.Expr {
	idx := self.idx
	self.next()
	switch self.token {
	case token.PERIOD:
		self.next()
		if !token.IsId(self.token) {
			self.expect(token.IDENTIFIER)
			self.nextStatement()
			return &ast.InvalidExpr{}
		}
		keyIdx := self.idx
		name, _ := self.parseIdentifierName()
		self.fniPush(name, fniLiteral)
		return &ast.SuperMemberExpr{Key: name, Pos: ast.Pos(keyIdx), SuperPos: ast.Pos(idx)}
	case token.LEFT_BRACKET:
		bracketIdx := self.idx
		self.next()
		ke := self.parseExpression()
		self.expect(token.RIGHT_BRACKET)
		self.fniPushKey(ke)
		return &ast.SuperMemberExpr{KeyExpr: ke, Computed: true, Pos: ast.Pos(bracketIdx), SuperPos: ast.Pos(idx)}
	case token.LEFT_PARENTHESIS:
		args := self.parseArgumentList()
		self.fniRemoveLast()
		return &ast.SuperCallExpr{Args: args, Pos: ast.Pos(idx)}
	default:
		self.error(idx, "'super' keyword unexpected here")
		self.nextStatement()
		return &ast.InvalidExpr{}
	}
}

// parseParenthesisedExpression parses `( Expression )`. One element drops the parens; several build a
// SeqExpr, which parseAssignmentExpression reparses as parameters if `=>` follows.
func (self *_parser) parseParenthesisedExpression() ast.Expr {
	opening := self.idx
	self.expect(token.LEFT_PARENTHESIS)
	self.fniParen()
	var list []ast.Expr
	var pos []ast.Pos
	if self.token != token.RIGHT_PARENTHESIS {
		for {
			if self.token == token.ELLIPSIS {
				self.errorUnexpectedToken(token.ELLIPSIS)
				self.next()
				// V8 parses an arrow's rest parameter as a binding: its name stays pushed.
				if rest, ok := self.parseAssignmentExpression().(*ast.Ident); ok {
					self.fniPush(rest.Name, fniVariable)
				}
				list, pos = append(list, &ast.InvalidExpr{}), append(pos, 0)
			} else {
				start := self.idx
				e := self.parseAssignmentExpression()
				list, pos = append(list, e), append(pos, self.v8Pos(e, start))
			}
			if self.token != token.COMMA {
				break
			}
			self.next()
			if self.token == token.RIGHT_PARENTHESIS {
				self.errorUnexpectedToken(token.RIGHT_PARENTHESIS)
				break
			}
			self.fniCommaFunction()
		}
	}
	self.fniParenEnd()
	self.expect(token.RIGHT_PARENTHESIS)
	if len(list) == 1 && len(self.errors) == 0 {
		return list[0]
	}
	if len(list) == 0 {
		self.errorUnexpectedToken(token.RIGHT_PARENTHESIS)
		_ = opening
		return &ast.InvalidExpr{}
	}
	return &ast.SeqExpr{Exprs: list, OperandPos: pos}
}

func (self *_parser) parseRegExpLiteral() ast.Expr {
	offset := self.chrOffset - 1 // opening slash already scanned
	if self.token == token.QUOTIENT_ASSIGN {
		offset--
	}
	idx := self.idxOf(offset)
	pattern, _, err := self.scanString(offset, false)
	if err == "" {
		pattern = pattern[1 : len(pattern)-1]
	}
	flags := ""
	if !isLineTerminator(self.chr) && !isLineWhiteSpace(self.chr) {
		self.next()
		if self.token == token.IDENTIFIER {
			flags = self.literal
			self.next()
		}
	} else {
		self.next()
	}
	if msg, overLiteral := validateRegExp(pattern, flags, regExpWithout(self.without)); msg != "" {
		end := idx + 1
		if overLiteral {
			end = idx + file.Idx(len(pattern)+2+len(flags))
		}
		self.errorSpan(idx, end, msg)
	}
	return &ast.RegExpLit{Pattern: pattern, Flags: flags}
}

func (self *_parser) awaitIsIdentifier() bool {
	return !self.scope.allowAwait && !self.isModule
}

func (self *_parser) isBindingId(tok token.Token) bool {
	if tok == token.IDENTIFIER {
		return true
	}
	if tok == token.AWAIT {
		return self.awaitIsIdentifier()
	}
	if tok == token.YIELD {
		return !self.scope.allowYield
	}
	return token.IsUnreservedWord(tok)
}

func (self *_parser) tokenToBindingId() {
	if self.isBindingId(self.token) {
		self.token = token.IDENTIFIER
	}
}

// parseCallExpression parses the Arguments of a call on left. The call's position is the one a stack
// frame suspended in it reports and the one a TypeError about the callee names: as V8 has it, the
// token before the `(` when that is an identifier (`a.b.c()` → `c`, `f()` → `f`), else the `(` itself
// (`o['f']()`, `f()()`, `(0, f)()`).
func (self *_parser) parseCallExpression(left ast.Expr, optional bool) ast.Expr {
	pos := ast.Pos(self.idx)
	if callableToken(self.prevToken) {
		pos = ast.Pos(self.prevIdx)
	}
	var args []ast.Expr
	if self.infer {
		args = self.fniArguments(left, optional)
	} else {
		args = self.parseArgumentList()
	}
	return &ast.CallExpr{Callee: left, Args: args, Optional: optional, Pos: pos}
}

// callableToken is V8's Token::IsCallable: an identifier, or a word that can be one.
func callableToken(tkn token.Token) bool {
	return tkn == token.IDENTIFIER || tkn == token.OF || tkn == token.SUPER || token.IsUnreservedWord(tkn)
}

// parseDotMember parses `.name` or `?.name` on left. A chain past its first call or `?.` (called) puts
// the member at its `.` or `?.`, before it at the name, as V8's parser does (ParseLeftHandSideContinuation
// against ParseMemberExpressionContinuation): what a read there reports.
func (self *_parser) parseDotMember(left ast.Expr, optional, called bool) ast.Expr {
	dotIdx := self.idx
	self.next() // consume `.` or `?.`
	if self.token == token.PRIVATE_IDENTIFIER {
		hashed, nameIdx := self.parsedLiteral.String(), self.idx
		self.next()
		self.fniPush(hashed, fniLiteral)
		return &ast.PrivateMemberExpr{Obj: left, Name: strings.TrimPrefix(hashed, "#"), Optional: optional,
			Pos: ast.Pos(nameIdx), DotPos: ast.Pos(dotIdx)}
	}
	if !token.IsId(self.token) {
		self.expect(token.IDENTIFIER)
		self.nextStatement()
		return &ast.InvalidExpr{}
	}
	pos := self.idx
	if called {
		pos = dotIdx
	}
	name, _ := self.parseIdentifierName()
	self.fniPush(name, fniLiteral)
	return &ast.MemberExpr{Obj: left, Key: name, Optional: optional, Pos: ast.Pos(pos)}
}

// parseBracketMember parses `[key]` on left. named pushes the key on the name inferrer's stack, as V8
// does in a member expression before its first call or `?.`.
func (self *_parser) parseBracketMember(left ast.Expr, optional, named bool) ast.Expr {
	bracketIdx := self.expect(token.LEFT_BRACKET)
	member := self.parseExpression()
	self.expect(token.RIGHT_BRACKET)
	if named {
		self.fniPushKey(member)
	}
	return &ast.MemberExpr{Obj: left, KeyExpr: member, Computed: true, Optional: optional, Pos: ast.Pos(bracketIdx)}
}

// importMetaFollows reports whether the IMPORT token at the cursor begins `import.meta`.
func (self *_parser) importMetaFollows() bool {
	st := self.mark(nil)
	defer self.restore(st)
	self.next()
	if self.token != token.PERIOD {
		return false
	}
	self.next()
	return self.literal == "meta"
}

func (self *_parser) parseNewExpression() ast.Expr {
	idx := self.expect(token.NEW)
	if self.token == token.PERIOD {
		self.next()
		if self.literal == "target" {
			targetIdx := self.idx
			self.next()
			return &ast.NewTargetExpr{Pos: ast.Pos(targetIdx)}
		}
		self.errorUnexpectedToken(token.IDENTIFIER)
	}
	if self.token == token.IMPORT && !self.importMetaFollows() {
		self.error(self.idx, "Cannot use new with import()")
		self.nextStatement()
		return &ast.InvalidExpr{}
	}
	callee := self.parseLeftHandSideExpression()
	if _, bad := callee.(*ast.InvalidExpr); bad {
		return callee
	}
	if self.token == token.QUESTION_DOT {
		e := self.error(self.idx, "Invalid optional chain from new expression")
		e.end = self.idxOf(self.chrOffset)
		self.nextStatement()
		return &ast.InvalidExpr{}
	}
	var args []ast.Expr
	if self.token == token.LEFT_PARENTHESIS {
		args = self.parseArgumentList()
	}
	return &ast.NewExpr{Callee: callee, Args: args, Pos: ast.Pos(idx)}
}

// parseLeftHandSideExpression parses a MemberExpression (member access + tagged templates, no
// call). Used for `new`'s callee, where a bare `(` starts the NewExpression's own arguments.
func (self *_parser) parseLeftHandSideExpression() ast.Expr {
	var left ast.Expr
	if self.token == token.NEW {
		left = self.parseNewExpression()
	} else {
		left = self.parsePrimaryExpression()
	}
	for {
		switch self.token {
		case token.PERIOD:
			left = self.parseDotMember(left, false, false)
		case token.LEFT_BRACKET:
			left = self.parseBracketMember(left, false, true)
		case token.BACKTICK:
			left = self.parseTaggedTemplateLiteral(left)
		default:
			return left
		}
	}
}

// parseLeftHandSideExpressionAllowCall parses a full LeftHandSideExpression: member access, calls,
// and optional chains.
func (self *_parser) parseLeftHandSideExpressionAllowCall() ast.Expr {
	allowIn := self.scope.allowIn
	self.scope.allowIn = true

	start := self.idx
	var left ast.Expr
	if self.token == token.NEW {
		left = self.parseNewExpression()
	} else {
		left = self.parsePrimaryExpression()
	}

	// called marks the chain past its first call or `?.`, where V8 names no `[key]`.
	_, called := left.(*ast.SuperCallExpr)
	optionalChain := false
	for {
		switch self.token {
		case token.PERIOD:
			left = self.parseDotMember(left, false, called)
		case token.LEFT_BRACKET:
			left = self.parseBracketMember(left, false, !called)
		case token.LEFT_PARENTHESIS:
			left = self.parseCallExpression(left, false)
			called = true
			self.noteCall(start)
		case token.BACKTICK:
			if optionalChain {
				self.errorSpan(self.idx, self.templateHeadEnd(self.idx), errOptionalTemplate)
				self.nextStatement()
				self.scope.allowIn = allowIn
				return &ast.InvalidExpr{}
			}
			left = self.parseTaggedTemplateLiteral(left)
		case token.QUESTION_DOT:
			optionalChain, called = true, true
			switch self.peek() {
			case token.LEFT_BRACKET:
				self.next()
				left = self.parseBracketMember(left, true, false)
			case token.LEFT_PARENTHESIS:
				self.next()
				left = self.parseCallExpression(left, true)
				self.noteCall(start)
			case token.BACKTICK:
				self.next()
				self.errorSpan(self.idx, self.templateHeadEnd(self.idx), errOptionalTemplate)
				self.nextStatement()
				self.scope.allowIn = allowIn
				return &ast.InvalidExpr{}
			default:
				left = self.parseDotMember(left, true, true)
			}
		default:
			self.scope.allowIn = allowIn
			if optionalChain {
				return &ast.OptChainExpr{Expr: left}
			}
			return left
		}
	}
}

func (self *_parser) parseArgumentList() []ast.Expr {
	self.expect(token.LEFT_PARENTHESIS)
	var args []ast.Expr
	for self.token != token.RIGHT_PARENTHESIS && self.token != token.EOF {
		if self.token == token.ELLIPSIS {
			self.next()
			start := self.idx
			x := self.parseAssignmentExpression()
			args = append(args, &ast.SpreadExpr{X: x, Pos: self.v8Pos(x, start)})
		} else {
			args = append(args, self.parseAssignmentExpression())
		}
		if self.token != token.COMMA {
			break
		}
		self.next()
	}
	if self.token != token.RIGHT_PARENTHESIS && len(args) > 0 {
		self.errorAtPrevToken("missing ) after argument list")
		self.next()
		return args
	}
	self.expect(token.RIGHT_PARENTHESIS)
	return args
}

// validUpdateTarget reports whether operand, from start to end, is a legal ++/-- target, reporting
// V8's error over it otherwise. Legal shapes: a plain identifier, a member expression, a
// private-member expression, or a super-member expression.
func (self *_parser) validUpdateTarget(start, end file.Idx, operand ast.Expr, prefix bool) bool {
	switch t := operand.(type) {
	case *ast.Ident, *ast.MemberExpr, *ast.PrivateMemberExpr, *ast.SuperMemberExpr:
		return true
	case *ast.CallExpr:
		return !t.Optional
	}
	if prefix {
		self.errorSpan(start, end, "Invalid left-hand side expression in prefix operation")
	} else {
		self.errorSpan(start, end, "Invalid left-hand side expression in postfix operation")
	}
	self.nextStatement()
	return false
}

// updateExprFor's default is unreachable: validUpdateTarget already rejected other shapes; it exists
// because the operand is an interface the compiler cannot check for exhaustiveness.
func updateExprFor(op string, prefix bool, operand ast.Expr, pos ast.Pos) ast.Expr {
	switch t := operand.(type) {
	case *ast.CallExpr:
		if prefix {
			return callTarget(t, "Invalid left-hand side expression in prefix operation", nil)
		}
		return callTarget(t, "Invalid left-hand side expression in postfix operation", nil)
	case *ast.Ident:
		return &ast.UpdateExpr{Op: op, Prefix: prefix, Name: t.Name, NamePos: t.Pos, Pos: pos}
	case *ast.MemberExpr:
		return &ast.UpdateExpr{Op: op, Prefix: prefix, Target: t, Pos: pos}
	case *ast.PrivateMemberExpr:
		return &ast.UpdateExpr{Op: op, Prefix: prefix, PrivTarget: t, Pos: pos}
	case *ast.SuperMemberExpr:
		return &ast.SuperMemberUpdate{Key: t.Key, KeyExpr: t.KeyExpr, Computed: t.Computed, Op: op, Prefix: prefix, SuperPos: t.SuperPos, Pos: pos}
	}
	return &ast.InvalidExpr{}
}

func (self *_parser) parseUpdateExpression() ast.Expr {
	switch self.token {
	case token.INCREMENT, token.DECREMENT:
		tkn := self.token
		self.next()
		start := self.idx
		operand := self.parseUnaryExpression()
		if !self.validUpdateTarget(start, self.prevEnd, operand, true) {
			return &ast.InvalidExpr{}
		}
		return updateExprFor(tkn.String(), true, operand, ast.Pos(self.prevIdx))
	default:
		start := self.idx
		operand := self.parseLeftHandSideExpressionAllowCall()
		if self.token == token.INCREMENT || self.token == token.DECREMENT {
			if self.implicitSemicolon {
				return operand
			}
			tkn, end, at := self.token, self.prevEnd, self.idx
			self.next()
			if !self.validUpdateTarget(start, end, operand, false) {
				return &ast.InvalidExpr{}
			}
			return updateExprFor(tkn.String(), false, operand, ast.Pos(at))
		}
		return operand
	}
}

func (self *_parser) parseUnaryExpression() ast.Expr {
	switch self.token {
	case token.PLUS, token.MINUS, token.NOT, token.BITWISE_NOT:
		fallthrough
	case token.DELETE, token.VOID, token.TYPEOF:
		tkn, opIdx := self.token, self.idx
		self.next()
		if tkn == token.NOT {
			self.fniNot()
		}
		operand := self.parseUnaryExpression()
		if tkn == token.DELETE {
			if _, isPriv := operand.(*ast.PrivateMemberExpr); isPriv {
				self.error(self.idx, "Delete of a private member is not allowed")
				return &ast.InvalidExpr{}
			}
		}
		return self.unary(tkn.String(), operand, ast.Pos(opIdx))
	case token.AWAIT:
		if self.scope.allowAwait {
			idx := self.idx
			self.next()
			if !self.scope.inAsync {
				self.errorUnexpectedToken(token.AWAIT)
				return &ast.InvalidExpr{}
			}
			if self.scope.inFuncParams {
				self.error(idx, "Illegal await-expression in formal parameters of async function")
			}
			operand := self.parseUnaryExpression()
			return &ast.AwaitExpr{Arg: operand, Pos: ast.Pos(idx)}
		}
	}
	return self.parseUpdateExpression()
}

func (self *_parser) parseExponentiationExpression() ast.Expr {
	parenthesis := self.token == token.LEFT_PARENTHESIS
	left := self.parseUnaryExpression()

	if self.token == token.EXPONENT {
		if !parenthesis {
			if u, ok := left.(*ast.UnaryExpr); ok && u.Op != "++" && u.Op != "--" {
				self.error(self.idx, "Unary operator used immediately before exponentiation expression. Parenthesis must be used to disambiguate operator precedence")
			}
		}
		for {
			opIdx := self.idx
			self.next()
			right := self.parseExponentiationExpression()
			left = self.binary(token.EXPONENT.String(), left, right, ast.Pos(opIdx))
			if self.token != token.EXPONENT {
				break
			}
		}
	}
	return left
}

// shiftAdditiveMultPrec is the precedence table (higher binds tighter) for the multiplicative, additive
// and shift levels. ok is false for any other token, which ends climbBinary.
func shiftAdditiveMultPrec(tok token.Token) (prec int, ok bool) {
	switch tok {
	case token.SHIFT_LEFT, token.SHIFT_RIGHT, token.UNSIGNED_SHIFT_RIGHT:
		return 1, true
	case token.PLUS, token.MINUS:
		return 2, true
	case token.MULTIPLY, token.SLASH, token.REMAINDER:
		return 3, true
	}
	return 0, false
}

// climbBinary is precedence climbing: minPrec is the lowest precedence folded in; the right operand is
// parsed with prec+1, which makes `a - b - c` group as `(a - b) - c`.
func (self *_parser) climbBinary(left ast.Expr, minPrec int) ast.Expr {
	for {
		prec, ok := shiftAdditiveMultPrec(self.token)
		if !ok || prec < minPrec {
			return left
		}
		tkn, opIdx := self.token, self.idx
		self.next()
		right := self.climbBinary(self.parseExponentiationExpression(), prec+1)
		left = self.binary(tkn.String(), left, right, ast.Pos(opIdx))
	}
}

// parseShiftExpression parses the shift/additive/multiplicative cluster via climbBinary.
func (self *_parser) parseShiftExpression() ast.Expr {
	return self.climbBinary(self.parseExponentiationExpression(), 0)
}

func (self *_parser) parseRelationalExpression() ast.Expr {
	allowIn := self.scope.allowIn

	var left ast.Expr
	if allowIn && self.token == token.PRIVATE_IDENTIFIER {
		name := strings.TrimPrefix(self.parsedLiteral.String(), "#")
		privIdx := self.idx
		self.next()
		if self.token != token.IN {
			self.error(privIdx, "Unexpected private name")
			self.nextStatement()
			return &ast.InvalidExpr{}
		}
		self.next()
		self.scope.allowIn = true
		right := self.parseShiftExpression()
		self.scope.allowIn = allowIn
		// `#x in o` is a RelationalExpression and may be the left operand of a further relational operator
		// (`#x in o in {false:1}`).
		left = &ast.PrivateInExpr{Name: name, Obj: right, Pos: ast.Pos(privIdx)}
	} else {
		left = self.parseShiftExpression()
	}

	self.scope.allowIn = true
	for {
		switch self.token {
		case token.LESS, token.LESS_OR_EQUAL, token.GREATER, token.GREATER_OR_EQUAL, token.INSTANCEOF:
			tkn, opIdx := self.token, self.idx
			self.next()
			right := self.parseShiftExpression()
			left = self.binary(tkn.String(), left, right, ast.Pos(opIdx))
		case token.IN:
			if !allowIn {
				self.scope.allowIn = allowIn
				return left
			}
			tkn, opIdx := self.token, self.idx
			self.next()
			right := self.parseShiftExpression()
			left = self.binary(tkn.String(), left, right, ast.Pos(opIdx))
		default:
			self.scope.allowIn = allowIn
			return left
		}
	}
}

// equalityBitwisePrec is shiftAdditiveMultPrec's counterpart for equality and the bitwise AND/XOR/OR levels.
func equalityBitwisePrec(tok token.Token) (prec int, ok bool) {
	switch tok {
	case token.OR:
		return 1, true
	case token.EXCLUSIVE_OR:
		return 2, true
	case token.AND:
		return 3, true
	case token.EQUAL, token.NOT_EQUAL, token.STRICT_EQUAL, token.STRICT_NOT_EQUAL:
		return 4, true
	}
	return 0, false
}

// climbEqualityBitwise is climbBinary's counterpart for the equality/bitwise cluster — see its doc
// comment for how precedence climbing works.
func (self *_parser) climbEqualityBitwise(left ast.Expr, minPrec int) ast.Expr {
	for {
		prec, ok := equalityBitwisePrec(self.token)
		if !ok || prec < minPrec {
			return left
		}
		tkn, opIdx := self.token, self.idx
		self.next()
		right := self.climbEqualityBitwise(self.parseRelationalExpression(), prec+1)
		left = self.binary(tkn.String(), left, right, ast.Pos(opIdx))
	}
}

// parseBitwiseOrExpression parses the equality/bitwise cluster via climbEqualityBitwise.
func (self *_parser) parseBitwiseOrExpression() ast.Expr {
	return self.climbEqualityBitwise(self.parseRelationalExpression(), 0)
}

func (self *_parser) parseLogicalAndExpression() ast.Expr {
	left := self.parseBitwiseOrExpression()
	for self.token == token.LOGICAL_AND {
		self.next()
		right := self.parseBitwiseOrExpression()
		left = self.binary(token.LOGICAL_AND.String(), left, right, 0)
	}
	return left
}

func isLogicalAndExpr(e ast.Expr) bool {
	b, ok := e.(*ast.BinaryExpr)
	return ok && b.Op == token.LOGICAL_AND.String()
}

func (self *_parser) parseLogicalOrExpression() ast.Expr {
	var idx file.Idx
	parenthesis := self.token == token.LEFT_PARENTHESIS
	left := self.parseLogicalAndExpression()

	if self.token == token.LOGICAL_OR || !parenthesis && isLogicalAndExpr(left) {
		for {
			switch self.token {
			case token.LOGICAL_OR:
				self.next()
				right := self.parseLogicalAndExpression()
				left = self.binary(token.LOGICAL_OR.String(), left, right, 0)
			case token.COALESCE:
				idx = self.idx
				goto mixed
			default:
				return left
			}
		}
	} else {
		for {
			switch self.token {
			case token.COALESCE:
				idx = self.idx
				self.next()
				parenthesis := self.token == token.LEFT_PARENTHESIS
				right := self.parseLogicalAndExpression()
				if !parenthesis && isLogicalAndExpr(right) {
					goto mixed
				}
				left = self.binary(token.COALESCE.String(), left, right, 0)
			case token.LOGICAL_OR:
				idx = self.idx
				goto mixed
			default:
				return left
			}
		}
	}

mixed:
	self.error(idx, "Logical expressions and coalesce expressions cannot be mixed. Wrap either by parentheses")
	return left
}

func (self *_parser) parseConditionalExpression() ast.Expr {
	left := self.parseLogicalOrExpression()
	if self.token == token.QUESTION_MARK {
		self.next()
		allowIn := self.scope.allowIn
		self.scope.allowIn = true
		consequent := self.parseAssignmentExpression()
		self.scope.allowIn = allowIn
		self.expect(token.COLON)
		alternate := self.parseAssignmentExpression()
		return &ast.CondExpr{Cond: left, Then: consequent, Else: alternate}
	}
	return left
}

// parseArrowFunction parses an arrow's `=> body`, its parameters parsed in the name inferrer's open
// body (fniEnter).
func (self *_parser) parseArrowFunction(start file.Idx, async bool, params []ast.Param, restName string, restPos ast.Pos) ast.Expr {
	self.expect(token.ARROW)
	self.fniArrowBody(self.token == token.LEFT_BRACE)
	body, end := self.parseArrowFunctionBody(async)
	fl := &ast.FuncLit{IsArrow: true, Params: params, Rest: restName, RestPos: restPos, Body: body, IsAsync: async, Source: self.slice(start, end),
		StartPos: ast.Pos(start)}
	self.fniLeaveFunc(fl, true)
	return fl
}

func (self *_parser) parseSingleArgArrowFunction(start file.Idx, async bool) ast.Expr {
	allowAwait := self.scope.allowAwait
	self.scope.allowAwait = async
	self.tokenToBindingId()
	if self.token != token.IDENTIFIER {
		self.errorUnexpectedToken(self.token)
		self.next()
		self.scope.allowAwait = allowAwait
		return &ast.InvalidExpr{}
	}
	name, nameIdx := self.parsedLiteral.String(), self.idx
	self.next()
	self.fniEnter(fniArrow, false, 0)
	fn := self.parseArrowFunction(start, async, []ast.Param{{Name: name, Pos: ast.Pos(nameIdx)}}, "", 0)
	self.scope.allowAwait = allowAwait
	return fn
}

// parseAssignmentExpression parses an AssignmentExpression. Ambiguous `(...)`, `[...]` and `{...}` are
// parsed as expressions first, then restore()d and reparsed as parameters or a pattern when `=>` or `=`
// follows; restore() also drops tentative errors (see pattern.go). The name inferrer, when it runs,
// opens a State around it, as V8 does.
func (self *_parser) parseAssignmentExpression() ast.Expr { return self.parseAssignment(self.infer) }

// parseAssignment parses an AssignmentExpression, in a State of the name inferrer's when inState.
func (self *_parser) parseAssignment(inState bool) ast.Expr {
	if self.token == token.YIELD && self.scope.allowYield {
		return self.parseYieldExpression()
	}
	if inState {
		return self.parseAssignmentInState()
	}
	start := self.idx
	iife := self.fniIIFE(start) // an arrow here V8 guesses runs at once
	parenthesis := false
	async := false
	var state parserState
	self.mark(&state) // always mark: an array/object literal target may need restore()+reparse below
	switch self.token {
	case token.LEFT_PARENTHESIS:
		parenthesis = true
	case token.ASYNC:
		tok := self.peek()
		if self.isBindingId(tok) {
			self.next()
			return self.parseSingleArgArrowFunction(start, true)
		} else if tok == token.LEFT_PARENTHESIS {
			async = true
		}
	case token.YIELD:
		if self.scope.allowYield {
			return self.parseYieldExpression()
		}
		self.tokenToBindingId()
	default:
		self.tokenToBindingId()
	}

	left := self.parseConditionalExpression()

	var operator token.Token
	switch self.token {
	case token.ASSIGN:
		operator = self.token
	case token.ADD_ASSIGN:
		operator = token.PLUS
	case token.SUBTRACT_ASSIGN:
		operator = token.MINUS
	case token.MULTIPLY_ASSIGN:
		operator = token.MULTIPLY
	case token.EXPONENT_ASSIGN:
		operator = token.EXPONENT
	case token.QUOTIENT_ASSIGN:
		operator = token.SLASH
	case token.REMAINDER_ASSIGN:
		operator = token.REMAINDER
	case token.AND_ASSIGN:
		operator = token.AND
	case token.OR_ASSIGN:
		operator = token.OR
	case token.EXCLUSIVE_OR_ASSIGN:
		operator = token.EXCLUSIVE_OR
	case token.SHIFT_LEFT_ASSIGN:
		operator = token.SHIFT_LEFT
	case token.SHIFT_RIGHT_ASSIGN:
		operator = token.SHIFT_RIGHT
	case token.UNSIGNED_SHIFT_RIGHT_ASSIGN:
		operator = token.UNSIGNED_SHIFT_RIGHT
	case token.LOGICAL_AND_ASSIGN:
		operator = token.LOGICAL_AND
	case token.LOGICAL_OR_ASSIGN:
		operator = token.LOGICAL_OR
	case token.COALESCE_ASSIGN:
		operator = token.COALESCE
	case token.ARROW:
		// V8 pushes no name for an arrow's single parameter, nor for `async` before its parameters,
		// but keeps the name of a rest parameter in parentheses.
		if !parenthesis {
			self.fniReset()
		}
		kind := fniArrow
		if iife && !async {
			kind = fniEagerArrow
		}
		var params []ast.Param
		var restName string
		var restPos ast.Pos
		ok, reparse, awaits := false, false, false
		if id, isID := left.(*ast.Ident); isID {
			params, ok = []ast.Param{{Name: id.Name, Pos: id.Pos}}, true
		} else if parenthesis || async {
			if _, isCall := left.(*ast.CallExpr); parenthesis || isCall {
				// An async arrow's parameters and body may await: the scope allows it until the arrow ends.
				// Not a defer: parseAssignment's many returns would make every call of it pay one.
				if async && !self.scope.allowAwait {
					self.scope.allowAwait, awaits = true, true
				}
				self.restore(&state)
				if async {
					self.next() // skip "async"
				}
				ok, reparse = true, true
			}
		}
		if !ok {
			self.error(self.idx, "Malformed arrow function parameter list")
			return &ast.InvalidExpr{}
		}
		self.fniEnter(kind, false, 0)
		if reparse {
			self.fniArrowParams()
			params, restName, restPos = self.parseFunctionParameterList()
			self.fniArrowParamsEnd()
		}
		fn := self.parseArrowFunction(start, async, params, restName, restPos)
		if awaits {
			self.scope.allowAwait = false
		}
		return fn
	}

	if operator != 0 {
		idx, lhsEnd := self.idx, self.prevEnd
		self.next()

		if operator == token.ASSIGN {
			switch l := left.(type) {
			case *ast.Ident:
				val := self.parseAssignedValue()
				return &ast.AssignExpr{Name: l.Name, Value: val, LHSParen: parenthesis, Pos: ast.Pos(idx), NamePos: l.Pos}
			case *ast.MemberExpr:
				val := self.parseAssignedValue()
				return &ast.MemberAssignExpr{Obj: l.Obj, Key: l.Key, KeyExpr: l.KeyExpr, Computed: l.Computed, Value: val, Pos: ast.Pos(idx)}
			case *ast.SuperMemberExpr:
				val := self.parseAssignedValue()
				return &ast.SuperMemberAssign{Key: l.Key, KeyExpr: l.KeyExpr, Computed: l.Computed, Value: val, SuperPos: l.SuperPos, Pos: ast.Pos(idx)}
			case *ast.PrivateMemberExpr:
				val := self.parseAssignedValue()
				return &ast.PrivateMemberAssign{Obj: l.Obj, Name: l.Name, Value: val, Pos: ast.Pos(idx), DotPos: l.DotPos}
			case *ast.CallExpr:
				if !l.Optional {
					val := self.parseAssignedValue()
					return callTarget(l, errAssignTarget, val)
				}
			case *ast.ArrayLit, *ast.ObjectLit:
				if !parenthesis {
					self.restore(&state)
					self.fniReplay()
					target := self.parsePattern(assignmentPattern)
					self.fniEndReplay()
					eq := self.expect(token.ASSIGN)
					arraySite(target, eq)
					val := self.parseAssignedValue()
					return &ast.DestructureAssign{Target: target, Value: val, Pos: ast.Pos(eq)}
				}
			}
			self.errorSpan(start, lhsEnd, errAssignTarget)
			self.nextStatement()
			return &ast.InvalidExpr{}
		}

		// Compound / logical assignment.
		op := operator.String()
		logical := operator == token.LOGICAL_AND || operator == token.LOGICAL_OR || operator == token.COALESCE
		rhs := self.parseAssignmentExpression()
		self.fniCompound(rhs, logical)
		switch l := left.(type) {
		case *ast.Ident:
			if logical {
				return self.binary(op, self.ident(l.Name, 0), &ast.AssignExpr{Name: l.Name, Value: rhs, LHSParen: parenthesis, NamePos: l.Pos}, 0)
			}
			read := self.ident(l.Name, 0)
			return &ast.AssignExpr{Name: l.Name, CompoundRead: read, Value: self.binary(op, read, rhs, 0), NamePos: l.Pos}
		case *ast.MemberExpr:
			return &ast.CompoundMemberAssign{Obj: l.Obj, Key: l.Key, KeyExpr: l.KeyExpr, Computed: l.Computed, Op: op, Logical: logical, Value: rhs, Pos: ast.Pos(idx)}
		case *ast.SuperMemberExpr:
			return &ast.SuperMemberCompound{Key: l.Key, KeyExpr: l.KeyExpr, Computed: l.Computed, Op: op, Logical: logical, Value: rhs, SuperPos: l.SuperPos, Pos: ast.Pos(idx)}
		case *ast.PrivateMemberExpr:
			return &ast.PrivateMemberAssign{Obj: l.Obj, Name: l.Name, Op: op, Logical: logical, Value: rhs, Pos: l.DotPos, DotPos: l.DotPos, NamePos: l.Pos}
		case *ast.CallExpr:
			if !l.Optional && !logical {
				return callTarget(l, errAssignTarget, rhs)
			}
		}
		self.errorSpan(start, lhsEnd, errAssignTarget)
		self.nextStatement()
		return &ast.InvalidExpr{}
	}

	return left
}

func (self *_parser) parseYieldExpression() ast.Expr {
	idx := self.expect(token.YIELD)
	if self.scope.inFuncParams {
		self.error(idx, "Yield expression not allowed in formal parameter")
	}
	y := &ast.YieldExpr{Pos: ast.Pos(idx)}
	if !self.implicitSemicolon && self.token == token.MULTIPLY {
		y.Delegate = true
		self.next()
	}
	if !self.implicitSemicolon && self.token != token.SEMICOLON && self.token != token.RIGHT_BRACE && self.token != token.EOF {
		state := self.mark(nil)
		argIdx := self.idx
		arg := self.parseAssignmentExpression()
		if _, bad := arg.(*ast.InvalidExpr); bad {
			self.restore(state)
		} else {
			y.Arg = arg
			if y.Delegate {
				y.ArgPos = self.v8Pos(arg, argIdx)
			}
		}
	}
	return y
}

func (self *_parser) parseExpression() ast.Expr {
	left := self.parseAssignmentExpression()
	if self.token != token.COMMA {
		return left
	}
	exprs, pos := []ast.Expr{left}, []ast.Pos{0}
	for self.token == token.COMMA {
		self.next()
		self.fniCommaFunction()
		start := self.idx
		e := self.parseAssignmentExpression()
		exprs, pos = append(exprs, e), append(pos, self.v8Pos(e, start))
	}
	return &ast.SeqExpr{Exprs: exprs, OperandPos: pos}
}

// fniCommaFunction is V8 passing the hint that a function is likely called on to the next function in
// a comma list (`!function () {}(), function () {}()`).
func (self *_parser) fniCommaFunction() {
	if self.infer && self.token == token.FUNCTION && self.fniPrev {
		self.fniNext = true
	}
}

// objKey is one PropertyName — an object-literal property, class element, or object-pattern
// property key. Shared by all three via parseObjectPropertyKey/staticPatternKey.
type objKey struct {
	tkn           token.Token // ILLEGAL when computed
	literal       string
	parsedLiteral unistring.String
	key           string
	keyExpr       ast.Expr
	computed      bool
	private       bool
	octal         ast.Octal
	ok            bool
}

func (self *_parser) parseObjectPropertyKey() objKey {
	if self.token == token.LEFT_BRACKET {
		self.next()
		e := self.parseAssignmentExpression()
		self.expect(token.RIGHT_BRACKET)
		return objKey{tkn: token.ILLEGAL, keyExpr: e, computed: true, ok: true}
	}
	tkn, literal, parsedLiteral, idx := self.token, self.literal, self.parsedLiteral, self.idx
	self.next()
	if tkn == token.PRIVATE_IDENTIFIER {
		return objKey{tkn: tkn, key: strings.TrimPrefix(parsedLiteral.String(), "#"), private: true, ok: true}
	}
	key, octal, ok := staticPatternKey(tkn, literal, parsedLiteral, idx)
	if !ok {
		self.errorUnexpectedToken(tkn)
	}
	return objKey{tkn: tkn, literal: literal, parsedLiteral: parsedLiteral, key: key, octal: octal, ok: ok}
}

func keyedProperty(k objKey, kind string, value ast.Expr) ast.Property {
	if k.computed {
		return ast.Property{KeyExpr: k.keyExpr, Computed: true, Value: value, Kind: kind}
	}
	return ast.Property{Key: k.key, Value: value, Kind: kind,
		KeyOctal: k.octal}
}

// parseObjectProperty parses one object-literal entry. ok is false for a malformed key that has
// already been reported (nothing to append).
func (self *_parser) parseObjectProperty() (ast.Property, bool) {
	if self.token == token.ELLIPSIS {
		self.next()
		start := self.idx
		v := self.parseAssignmentExpression()
		return ast.Property{Spread: true, Value: v, ValuePos: self.v8Pos(v, start)}, true
	}
	keyStart := self.idx
	p, ok := self.parseObjectPropertyAt(keyStart)
	if ok && p.ValuePos == 0 {
		p.ValuePos = ast.Pos(keyStart)
	}
	return p, ok
}

// parseObjectPropertyAt is parseObjectProperty for an entry other than a spread, starting at keyStart.
// It sets ValuePos only for the colon form: every other value is at the property's start.
func (self *_parser) parseObjectPropertyAt(keyStart file.Idx) (ast.Property, bool) {
	generator := false
	if self.token == token.MULTIPLY {
		generator = true
		self.next()
	}
	k := self.parseObjectPropertyKey()
	if !k.computed && !k.ok {
		return ast.Property{}, false
	}
	if k.private {
		// PropertyDefinition/MethodDefinition in OBJECT LITERAL position has no PrivateIdentifier
		// production at all — only a ClassElementName does. parseObjectPropertyKey is shared with
		// class-member parsing (see its doc comment), so the token itself scans fine; reject it
		// here instead, whichever shape follows (plain method, shorthand, or get/set/async).
		self.error(keyStart, "Unexpected private name")
	}
	{
		if generator {
			self.fniPushProp(k)
			fl := self.parseMethodDefinition(keyStart, "", true, false, k.computed)
			fl.IsMethod = true
			return keyedProperty(k, "", fl), true
		}
		switch {
		case self.token == token.LEFT_PARENTHESIS:
			self.fniPushProp(k)
			fl := self.parseMethodDefinition(keyStart, "", false, false, k.computed)
			fl.IsMethod = true
			return keyedProperty(k, "", fl), true
		case self.token == token.COMMA || self.token == token.RIGHT_BRACE || self.token == token.ASSIGN:
			if self.isBindingId(k.tkn) {
				name := k.parsedLiteral.String()
				self.fniPushProp(k)
				self.fniPush(name, fniVariable)
				var val ast.Expr = self.ident(name, ast.Pos(keyStart))
				if self.token == token.ASSIGN {
					// CoverInitializedName: a SyntaxError as a plain value, valid only when this whole
					// literal is reinterpreted as an assignment pattern (parseAssignmentExpression's
					// restore()+reparse). Report tentatively — restore() erases it if reinterpreted.
					self.error(self.idx, "Invalid shorthand property initializer")
					self.next()
					val = &ast.AssignExpr{Name: name, Value: self.parseAssignmentExpression(), NamePos: ast.Pos(keyStart)}
				}
				return ast.Property{Key: name, Value: val}, true
			}
			self.errorUnexpectedToken(self.token)
		case (k.literal == "get" || k.literal == "set" || k.tkn == token.ASYNC) && self.token != token.COLON:
			var async, gen bool
			var kind string
			if k.tkn == token.ASYNC {
				async = true
				if self.token == token.MULTIPLY {
					gen = true
					self.next()
				}
			} else if k.literal == "get" {
				kind = "get"
			} else {
				kind = "set"
			}
			k2 := self.parseObjectPropertyKey()
			if !k2.computed && !k2.ok {
				return ast.Property{}, false
			}
			if k2.private {
				self.error(keyStart, "Unexpected private name")
			}
			self.fniPushProp(k2)
			fl := self.parseMethodDefinition(keyStart, kind, gen, async, k2.computed)
			fl.IsMethod = true
			return keyedProperty(k2, kind, fl), true
		}
	}
	self.fniPushProp(k)
	self.expect(token.COLON)
	start := self.idx
	v := self.parseAssignmentExpression()
	p := keyedProperty(k, "", v)
	p.ValuePos = self.v8Pos(v, start)
	// Only the colon form sets [[Prototype]]; a method named __proto__ is an own property.
	p.ProtoSetter = !k.computed && k.key == "__proto__"
	return p, true
}

// parseMethodDefinition parses a method/accessor/generator/async body: `(params) { ... }`. V8 infers the
// name of a method with a computed key.
func (self *_parser) parseMethodDefinition(keyStart file.Idx, kind string, generator, async, computed bool) *ast.FuncLit {
	self.fniEnter(fniFunction, false, 0)
	idx1 := self.idx
	allowAwait, allowYield := self.scope.allowAwait, self.scope.allowYield
	self.scope.allowAwait, self.scope.allowYield = async, generator
	params, restName, restPos := self.parseFunctionParameterList()
	self.accessorParams(kind, params, restName, idx1)
	body, end := self.parseFunctionBody(async, async, generator)
	self.scope.allowAwait, self.scope.allowYield = allowAwait, allowYield
	fl := &ast.FuncLit{Params: params, Rest: restName, RestPos: restPos, Body: body, IsGenerator: generator, IsAsync: async,
		Source: self.slice(keyStart, end), StartPos: ast.Pos(idx1)}
	self.fniLeaveFunc(fl, computed)
	return fl
}

func (self *_parser) parseObjectLiteral() ast.Expr {
	self.expect(token.LEFT_BRACE)
	var props []ast.Property
	proto := false
	for self.token != token.RIGHT_BRACE && self.token != token.EOF {
		start := self.idx
		self.fniOpen()
		p, ok := self.parseObjectProperty()
		self.fniInfer()
		self.fniClose()
		if ok {
			if p.ProtoSetter {
				if proto {
					// An early error for a value, not for a literal reinterpreted as an assignment
					// pattern: tentative, like CoverInitializedName.
					self.error(start, "Duplicate __proto__ fields are not allowed in object literals")
				}
				proto = true
			}
			props = append(props, p)
		}
		if self.token != token.RIGHT_BRACE {
			self.expect(token.COMMA)
		} else {
			break
		}
	}
	self.expect(token.RIGHT_BRACE)
	return &ast.ObjectLit{Props: props}
}

func (self *_parser) parseArrayLiteral() ast.Expr {
	self.expect(token.LEFT_BRACKET)
	var elems []ast.Expr
	for self.token != token.RIGHT_BRACKET && self.token != token.EOF {
		if self.token == token.COMMA {
			self.next()
			elems = append(elems, nil)
			continue
		}
		if self.token == token.ELLIPSIS {
			self.next()
			start := self.idx
			x := self.parseAssignmentExpression()
			elems = append(elems, &ast.SpreadExpr{X: x, Pos: self.v8Pos(x, start)})
		} else {
			elems = append(elems, self.parseAssignmentExpression())
		}
		if self.token != token.RIGHT_BRACKET {
			self.expect(token.COMMA)
		}
	}
	self.expect(token.RIGHT_BRACKET)
	return &ast.ArrayLit{Elems: elems}
}

// templatePart is one cooked/raw segment of a template literal.
type templatePart struct {
	literal string
	parsed  unistring.String
	valid   bool
}

// parseTemplateLiteral parses “ `...${expr}...` “ and desugars it immediately into string
// concatenation (an untagged template). A tagged template is parsed by parseTaggedTemplateLiteral,
// which shares the scanning loop via parseTemplateLiteralParts instead of calling this.
func (self *_parser) parseTemplateLiteral() ast.Expr {
	parts, subs := self.parseTemplateLiteralParts(false)
	return self.desugarTemplate(parts, subs)
}

// parseTemplateLiteralParts scans a template literal's segments and substitutions, shared by the
// untagged desugaring path (parseTemplateLiteral) and the tagged-template path
// (parseTaggedTemplateLiteral). tagged suppresses the immediate error report for an invalid cooked
// escape (a bad escape in a TAGGED template is not a SyntaxError — the cooked value is simply
// undefined for that segment — matching the old parser's tagged/untagged split).
func (self *_parser) parseTemplateLiteralParts(tagged bool) ([]templatePart, []ast.Expr) {
	var parts []templatePart
	var subs []ast.Expr
	for {
		literal, parsed, finished, bad, err := self.parseTemplateCharacters()
		if err != "" {
			self.error(self.offset, "%s", err)
		}
		parts = append(parts, templatePart{literal: literal, parsed: parsed, valid: bad.msg == ""})
		if !tagged && bad.msg != "" {
			self.errorSpan(self.idxOf(bad.start), self.idxOf(bad.end), bad.msg)
		}
		self.next()
		if finished {
			break
		}
		subs = append(subs, self.parseExpression())
		if self.token != token.RIGHT_BRACE {
			self.errorUnexpectedToken(self.token)
		}
	}
	return parts, subs
}

func (self *_parser) parseTaggedTemplateLiteral(tag ast.Expr) ast.Expr {
	tickIdx := self.idx
	parts, subs := self.parseTemplateLiteralParts(true)
	cooked := make([][]uint16, len(parts))
	rawSeg := make([][]uint16, len(parts))
	cookedValid := make([]bool, len(parts))
	for i, p := range parts {
		cooked[i] = toUTF16(p.parsed)
		rawSeg[i] = toUTF16Str(p.literal)
		cookedValid[i] = p.valid
	}
	return &ast.TaggedTemplateExpr{Tag: tag, Cooked: cooked, Raw: rawSeg, CookedValid: cookedValid, Exprs: subs, Pos: ast.Pos(tickIdx)}
}

// desugarTemplate lowers an untagged template into string concatenation: "a" + x + "b".
func (self *_parser) desugarTemplate(parts []templatePart, subs []ast.Expr) ast.Expr {
	var result ast.Expr = &ast.StringLit{Value: toUTF16(parts[0].parsed)}
	for i, e := range subs {
		result = self.binary("+", result, self.unary(ast.TemplateToStringOp, e, 0), 0)
		result = self.binary("+", result, &ast.StringLit{Value: toUTF16(parts[i+1].parsed)}, 0)
	}
	if len(subs) == 0 {
		return result
	}
	return self.unary(ast.TemplateConcatOp, result, 0)
}

// errAssignTarget is V8's ReferenceError for an assignment to a call.
const errAssignTarget = "Invalid left-hand side in assignment"

// callTarget is a call written as a target (Annex B, as V8 runs it): the call runs, then the
// ReferenceError msg is thrown, before an assignment's value would be. The value stays in the tree,
// never run, so its early errors are still reported.
func callTarget(call *ast.CallExpr, msg string, value ast.Expr) ast.Expr {
	call.TargetError = msg
	if value == nil {
		return call
	}
	return &ast.SeqExpr{Exprs: []ast.Expr{call, value}}
}

const errOptionalTemplate = "Invalid tagged template on optional chain"

// templateHeadEnd is where the template token V8 scans at the backtick at idx ends: past its closing
// backtick, or past the ${ of its first substitution.
func (self *_parser) templateHeadEnd(idx file.Idx) file.Idx {
	s := self.str
	for i := int(idx) - self.base + 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '`':
			return self.idxOf(i + 1)
		case '$':
			if i+1 < len(s) && s[i+1] == '{' {
				return self.idxOf(i + 2)
			}
		}
	}
	return self.idxOf(len(s))
}
