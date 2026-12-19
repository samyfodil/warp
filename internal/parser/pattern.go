package parser

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
	"github.com/samyfodil/warp/internal/parser/unistring"
	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// patternMode selects which leaf shapes parsePattern accepts. bindingPattern (var/let/const,
// catch, function/arrow parameters) allows only identifiers and nested patterns —
// BindingIdentifier/BindingPattern has no member-expression production. assignmentPattern (a
// destructuring assignment target, reached only once a covering expression has been confirmed to
// need reinterpreting) additionally allows member, private-member, and super-member leaves, per
// DestructuringAssignmentTarget : LeftHandSideExpression.
type patternMode uint8

const (
	bindingPattern patternMode = iota
	assignmentPattern
)

// parsePattern parses one BindingPattern/AssignmentPattern, natively, directly against the token
// stream. It never returns a trailing `= default`; callers that allow one (an array/object pattern
// element) parse the ASSIGN themselves, since a rest target never takes a default.
//
// Neither BindingPattern nor AssignmentPattern carries an [In] parameter. A for-in/of head reparses its
// target here while self.scope.allowIn is still false from the C-style-for ambiguity check, so allowIn must
// be reset or a nested default containing `in` (`for ([x = 'x' in {}] of y)`) would be rejected.
func (self *_parser) parsePattern(mode patternMode) ast.Pat {
	allowIn := self.scope.allowIn
	self.scope.allowIn = true
	var p ast.Pat
	switch self.token {
	case token.LEFT_BRACKET:
		p = self.parseArrayOrMemberPattern(mode)
	case token.LEFT_BRACE:
		p = self.parseObjectOrMemberPattern(mode)
	default:
		p = self.parsePatternLeaf(mode)
	}
	self.scope.allowIn = allowIn
	return p
}

// parseArrayOrMemberPattern disambiguates a leading `[` in assignmentPattern mode: a nested array PATTERN
// (`[[a,b]] = x`) or an array LITERAL used as a member-expression base (`[[1,2].x] = y`). The expression
// grammar is tried first, since pattern grammar cannot parse arbitrary literal content. If no
// `.`/`[`/backtick follows, it was a pattern: restore() (dropping tentative errors such as
// CoverInitializedName) and commit to the pattern grammar; otherwise classify the parsed expression as a
// member leaf. bindingPattern mode never needs this.
func (self *_parser) parseArrayOrMemberPattern(mode patternMode) ast.Pat {
	if mode != assignmentPattern {
		return self.parseArrayPattern(mode)
	}
	startIdx := self.idx
	state := self.mark(nil)
	e := self.parseLeftHandSideExpressionAllowCall()
	if _, ok := e.(*ast.ArrayLit); ok {
		self.restore(state)
		self.fniReplay()
		p := self.parseArrayPattern(mode)
		self.fniEndReplay()
		return p
	}
	if p, ok := exprAsAssignPatLeaf(e); ok {
		return p
	}
	self.errorSpan(startIdx, self.prevEnd, "Invalid destructuring assignment target")
	return &ast.InvalidPat{}
}

// parseObjectOrMemberPattern is parseArrayOrMemberPattern's `{` counterpart (`[{}.x] = y`,
// `[{a:1}.a] = y`).
func (self *_parser) parseObjectOrMemberPattern(mode patternMode) ast.Pat {
	if mode != assignmentPattern {
		return self.parseObjectPattern(mode)
	}
	startIdx := self.idx
	state := self.mark(nil)
	e := self.parseLeftHandSideExpressionAllowCall()
	if _, ok := e.(*ast.ObjectLit); ok {
		self.restore(state)
		self.fniReplay()
		p := self.parseObjectPattern(mode)
		self.fniEndReplay()
		return p
	}
	if p, ok := exprAsAssignPatLeaf(e); ok {
		return p
	}
	self.errorSpan(startIdx, self.prevEnd, "Invalid destructuring assignment target")
	return &ast.InvalidPat{}
}

// parsePatternLeaf parses a non-container target: a plain identifier for bindingPattern, or a
// LeftHandSideExpression-shaped target for assignmentPattern.
func (self *_parser) parsePatternLeaf(mode patternMode) ast.Pat {
	if mode == bindingPattern {
		return self.parseBindingIdentifierLeaf()
	}
	// assignmentPattern: the target is a LeftHandSideExpression of arbitrary depth (`a.b.c`, `o.#x`,
	// `super.x`). MemberPat and friends wrap the Expr node, so the member-chain grammar is reused and
	// exprAsAssignPatLeaf classifies the result.
	startIdx := self.idx
	e := self.parseLeftHandSideExpressionAllowCall()
	if _, ok := e.(*ast.InvalidExpr); ok {
		return &ast.InvalidPat{}
	}
	if p, ok := exprAsAssignPatLeaf(e); ok {
		return p
	}
	self.errorSpan(startIdx, self.prevEnd, "Invalid destructuring assignment target")
	return &ast.InvalidPat{}
}

// parseBindingIdentifierLeaf consumes exactly one BindingIdentifier token and builds its IdentPat
// directly — no expression parse, nothing to classify or discard.
func (self *_parser) parseBindingIdentifierLeaf() ast.Pat {
	self.tokenToBindingId()
	if self.token != token.IDENTIFIER {
		self.expect(token.IDENTIFIER)
		self.nextStatement()
		return &ast.InvalidPat{}
	}
	name, idx := self.parsedLiteral.String(), self.idx
	self.next()
	self.fniPush(name, fniVariable)
	return &ast.IdentPat{Name: name, Pos: ast.Pos(idx)}
}

// exprAsAssignPatLeaf classifies an already-parsed expression as an assignment-pattern leaf — the
// four DestructuringAssignmentTarget shapes that aren't a container pattern. Shared by
// parsePatternLeaf and the for-in/of head disambiguation (statement.go), which both need to turn an
// already-parsed expression into a pattern once the head is confirmed to be a target, not a value.
func exprAsAssignPatLeaf(e ast.Expr) (ast.Pat, bool) {
	switch t := e.(type) {
	case *ast.Ident:
		return &ast.IdentPat{Name: t.Name, Pos: t.Pos}, true
	case *ast.MemberExpr:
		return &ast.MemberPat{Member: t}, true
	case *ast.PrivateMemberExpr:
		return &ast.PrivateMemberPat{Obj: t.Obj, Name: t.Name, DotPos: t.DotPos}, true
	case *ast.SuperMemberExpr:
		return &ast.SuperMemberPat{Key: t.Key, KeyExpr: t.KeyExpr, Computed: t.Computed, SuperPos: t.SuperPos, Pos: t.Pos}, true
	}
	return nil, false
}

// parsePatternElementValue parses one array-element or keyed-property VALUE: a target pattern,
// optionally followed by `= default`. V8 parses a binding pattern as the array or object literal it
// looks like (the name inferrer's operations follow that), where this is an assignment expression.
func (self *_parser) parsePatternElementValue(mode patternMode) (ast.Pat, ast.Expr) {
	self.fniOpen()
	target := self.parsePattern(mode)
	if self.token != token.ASSIGN {
		self.fniClose()
		return target, nil
	}
	self.next()
	def := self.parseAssignmentExpression()
	self.fniInferValue(def)
	self.fniClose()
	return target, def
}

// parseArrayPattern parses `[ elem, elem, ...rest ]`. Elision holes (`[a,,b]`) become a zero-value
// PatEl. A rest target may itself be a nested pattern (array/object) or — in assignmentPattern
// mode — a member/private/super leaf; only a BINDING rest is restricted to a plain identifier, and
// that restriction is enforced by parsePatternLeaf itself (via the *ast.IdentPat check).
func (self *_parser) parseArrayPattern(mode patternMode) ast.Pat {
	start := self.expect(token.LEFT_BRACKET)
	var elems []ast.PatEl
	var rest string
	var restPos ast.Pos
	var restPat ast.Pat
	for self.token != token.RIGHT_BRACKET && self.token != token.EOF {
		if self.token == token.COMMA {
			self.next()
			elems = append(elems, ast.PatEl{})
			continue
		}
		if self.token == token.ELLIPSIS {
			ellipsisIdx := self.idx
			self.next()
			rest, restPos, restPat = self.parseArrayRestTarget(mode)
			if self.token == token.COMMA {
				e := self.error(ellipsisIdx, "Rest element must be last element")
				e.end = self.prevEnd
				for self.token != token.RIGHT_BRACKET && self.token != token.EOF {
					if self.token == token.COMMA || self.token == token.ELLIPSIS {
						self.next()
						continue
					}
					self.parseAssignmentExpression()
				}
			}
			break
		}
		elems = append(elems, self.parsePatternElement(mode))
		if self.token != token.RIGHT_BRACKET {
			self.expect(token.COMMA)
		}
	}
	end := self.expect(token.RIGHT_BRACKET)
	return &ast.ArrayPat{Elems: elems, Rest: rest, RestPos: restPos, RestPat: restPat, Pos: ast.Pos(start), End: ast.Pos(end)}
}

func (self *_parser) parsePatternElement(mode patternMode) ast.PatEl {
	idx := self.idx
	target, def := self.parsePatternElementValue(mode)
	return ast.PatEl{Pat: target, Default: def, Pos: ast.Pos(idx)}
}

func (self *_parser) parseArrayRestTarget(mode patternMode) (string, ast.Pos, ast.Pat) {
	self.fniOpen()
	p := self.parsePattern(mode)
	self.fniClose()
	if id, ok := p.(*ast.IdentPat); ok {
		return id.Name, id.Pos, nil
	}
	return "", 0, p
}

// parseObjectPattern parses `{ key: target, ...shorthand, ...rest }`. Unlike an array pattern, the
// rest target (AssignmentRestProperty / BindingRestProperty) is never a nested pattern — only a
// plain identifier (bindingPattern) or, in assignmentPattern mode, a member/private/super leaf.
func (self *_parser) parseObjectPattern(mode patternMode) ast.Pat {
	pos := ast.Pos(self.expect(token.LEFT_BRACE))
	var props []ast.ObjPatProp
	var rest string
	var restPos ast.Pos
	var restPat ast.Pat
	for self.token != token.RIGHT_BRACE && self.token != token.EOF {
		self.fniOpen()
		if self.token == token.ELLIPSIS {
			self.next()
			targetIdx := self.idx
			if len(props) == 0 {
				pos = ast.Pos(targetIdx)
			}
			self.fniOpen()
			rest, restPos, restPat = self.parseObjectRestTarget(mode)
			self.fniClose()
			self.fniInfer()
			self.fniClose()
			if self.token == token.COMMA {
				e := self.error(targetIdx, "Rest element must be last element")
				e.end = self.prevEnd
			}
			break
		}
		keyIdx := self.idx
		prop, valueIdx := self.parseObjectPatternProperty(mode)
		self.fniInfer()
		self.fniClose()
		if len(props) == 0 && !prop.Computed {
			pos = ast.Pos(valueIdx)
			if prop.Default != nil {
				pos = ast.Pos(keyIdx)
			}
		}
		props = append(props, prop)
		if self.token != token.RIGHT_BRACE {
			self.expect(token.COMMA)
		}
	}
	self.expect(token.RIGHT_BRACE)
	return &ast.ObjectPat{Props: props, Rest: rest, RestPos: restPos, RestPat: restPat, Pos: pos}
}

func (self *_parser) parseObjectRestTarget(mode patternMode) (string, ast.Pos, ast.Pat) {
	if mode == bindingPattern {
		p := self.parseBindingIdentifierLeaf()
		if id, ok := p.(*ast.IdentPat); ok {
			return id.Name, id.Pos, nil
		}
		return "", 0, p
	}
	startIdx := self.idx
	e := self.parseLeftHandSideExpressionAllowCall()
	if _, ok := e.(*ast.InvalidExpr); ok {
		return "", 0, &ast.InvalidPat{}
	}
	if p, ok := exprAsAssignPatLeaf(e); ok {
		if id, ok := p.(*ast.IdentPat); ok {
			return id.Name, id.Pos, nil
		}
		return "", 0, p
	}
	self.errorSpan(startIdx, self.prevEnd, "Invalid destructuring assignment target")
	return "", 0, &ast.InvalidPat{}
}

// parseObjectPatternProperty parses one `key: target[=default]`, `[computed]: target[=default]`,
// or shorthand `name[=default]` property, and returns where its target begins.
func (self *_parser) parseObjectPatternProperty(mode patternMode) (ast.ObjPatProp, file.Idx) {
	if self.token == token.LEFT_BRACKET {
		self.next()
		keyStart := self.idx
		keyExpr := self.parseAssignmentExpression()
		self.expect(token.RIGHT_BRACKET)
		self.expect(token.COLON)
		valueIdx := self.idx
		target, def := self.parsePatternElementValue(mode)
		return ast.ObjPatProp{KeyExpr: keyExpr, Computed: true, Value: target, Default: def, Pos: self.v8Pos(keyExpr, keyStart)}, valueIdx
	}

	tkn, literal, parsedLiteral, keyIdx := self.token, self.literal, self.parsedLiteral, self.idx
	self.next()

	if self.token == token.COLON {
		self.next()
		key, octal, ok := staticPatternKey(tkn, literal, parsedLiteral, keyIdx)
		if !ok {
			self.errorUnexpectedToken(tkn)
		}
		self.fniPush(key, fniLiteral)
		valueIdx := self.idx
		target, def := self.parsePatternElementValue(mode)
		return ast.ObjPatProp{
			Key: key, KeyOctal: octal,
			Value: target, Default: def, Pos: ast.Pos(valueIdx),
		}, valueIdx
	}

	// Shorthand: `{a}` or `{a = default}` — the key token itself must be a valid BindingIdentifier.
	if !self.isBindingId(tkn) {
		self.errorUnexpectedToken(tkn)
	}
	name := parsedLiteral.String()
	self.fniPush(name, fniLiteral)
	self.fniPush(name, fniVariable)
	prop := ast.ObjPatProp{Key: name, Value: &ast.IdentPat{Name: name, Pos: ast.Pos(keyIdx)}, Pos: ast.Pos(keyIdx)}
	if self.token == token.ASSIGN {
		self.next()
		prop.Default = self.parseAssignmentExpression()
	}
	return prop, keyIdx
}

// arraySite sets where a TypeError about a non-iterable source of p points, when p is an array
// pattern.
func arraySite(p ast.Pat, site file.Idx) {
	if a, ok := p.(*ast.ArrayPat); ok {
		a.Site = ast.Pos(site)
	}
}

// v8Pos is the position V8 gives the expression e that begins at start: a member access, a call or a
// new is at its own position, anything else where it begins inside its parentheses.
func (self *_parser) v8Pos(e ast.Expr, start file.Idx) ast.Pos {
	switch n := e.(type) {
	case *ast.MemberExpr:
		if n.Pos != 0 {
			return n.Pos
		}
	case *ast.SuperMemberExpr:
		return n.Pos
	case *ast.CallExpr:
		return n.Pos
	case *ast.NewExpr:
		return n.Pos
	case *ast.TaggedTemplateExpr:
		return n.Pos
	case *ast.OptChainExpr:
		return self.v8Pos(n.Expr, start)
	}
	off := int(start) - self.base
	for off >= 0 && off < len(self.str) && strings.IndexByte("( \t\r\n", self.str[off]) >= 0 {
		off++
	}
	return ast.Pos(self.idxOf(off))
}

// staticPatternKey is the key a static property name token spells, and its spelling strict mode
// code may not have, working directly off the raw token at idx instead of a throwaway node.
func staticPatternKey(tkn token.Token, literal string, parsedLiteral unistring.String, idx file.Idx) (key string, octal ast.Octal, ok bool) {
	switch tkn {
	case token.STRING:
		// A property key is an engine string: WTF-8, so a lone surrogate stays itself.
		return wtf8.Encode(toUTF16(parsedLiteral)), stringOctal(literal, idx), true
	case token.IDENTIFIER, token.KEYWORD, token.ESCAPED_RESERVED_WORD:
		return parsedLiteral.String(), ast.Octal{}, true
	case token.NUMBER:
		num, err := parseNumberLiteral(literal)
		if err != nil {
			return "", ast.Octal{}, false
		}
		switch num.kind {
		case numInt:
			return strconv.FormatInt(num.i, 10), numberOctal(literal, idx), true
		case numFloat:
			return value.NumberToString(num.f), numberOctal(literal, idx), true
		case numBig:
			return num.big.String(), ast.Octal{}, true
		}
		return "", ast.Octal{}, false
	default:
		if token.IsId(tkn) {
			return literal, ast.Octal{}, true
		}
		return "", ast.Octal{}, false
	}
}
