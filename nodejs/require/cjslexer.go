package require

// A Go port of cjs-module-lexer (https://github.com/nodejs/cjs-module-lexer, MIT License, Copyright
// (C) 2018-2020 Guy Bedford), the lexer node runs over a CommonJS module imported by an ES module to
// find the names it can offer as named exports: `exports.x =`, `module.exports = { a, b }`,
// Object.defineProperty(exports, ...), the reexports of `module.exports = require('x')` and the
// transpilers' __exportStar / Object.keys(...).forEach patterns. It is a lexer, not a parser: it
// tracks just enough (strings, comments, templates, regular expressions, bracket depth) to find
// those patterns at the top level, and it detects exactly what node's detects, which is the point.
//
// It works on UTF-16 code units, as the original's charCodeAt does; the identifier tables are
// Unicode's ID_Start / ID_Continue, which the original takes from acorn.

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/samyfodil/warp/internal/wtf8"
)

// cjsExports are the export names and reexport specifiers the lexer found, in the order found.
type cjsExports struct {
	exports   []string
	reexports []string
}

type orderedSet struct {
	list []string
	has  map[string]bool
}

func (s *orderedSet) add(v string, ok bool) {
	if !ok {
		return // the original adds `undefined` (an undecodable string) and filters it at the end
	}
	if s.has == nil {
		s.has = map[string]bool{}
	}
	if !s.has[v] {
		s.has[v] = true
		s.list = append(s.list, v)
	}
}

type cjsLexer struct {
	src                  []uint16
	pos, end             int
	openTokenDepth       int
	templateDepth        int
	lastTokenPos         int
	lastSlashWasDivision bool
	templateStack        []int
	tsd                  int // templateStackDepth
	openTokenPosStack    []int
	openClassPosStack    []bool
	nextBraceIsClass     bool
	starExportMap        map[string]string
	lastStarExportSpec   string
	lastStarExportSpecOK bool
	exports              orderedSet
	unsafeGetters        orderedSet
	reexports            orderedSet
	ch                   int // the original's implicit global `ch` (tryParseObjectHasOwnProperty)

	trace bool
	calls []LexCall
}

// A LexErrorKind is the kind of error node's lexer.js throws.
type LexErrorKind int

const (
	LexSyntax    LexErrorKind = iota // new Error(msg)
	LexESMSyntax                     // esmSyntaxErr(msg): an Error whose code is ERR_LEXER_ESM_SYNTAX
	// LexUndefined is the ReferenceError templateString throws for an unterminated template: it calls
	// syntaxError, which lexer.js does not define.
	LexUndefined
)

// A LexCall is a frame of lexer.js: the function, and the place in it of the call it is making, or
// of its throw.
type LexCall struct {
	Fn        string
	Line, Col int
}

// A LexError is what node's lexer.js throws for a source it cannot lex.
type LexError struct {
	Kind LexErrorKind
	Msg  string
	Pos  int // the lexer's position when it threw, in UTF-16 code units
	// Calls are lexer.js's frames when it threw, from parseSource's (which parseCJS calls) to the
	// thrower's; only TraceLexError fills them.
	Calls []LexCall
}

func (e *LexError) Error() string { return e.Msg }

// TraceLexError lexes src again, following its calls: the error LexCommonJS returned for it, with
// its Calls. nil for a source that lexes.
func TraceLexError(src string) *LexError {
	_, err := parseCJS(src, true)
	if err == nil {
		return nil
	}
	return err.(*LexError)
}

// parseCJS lexes source. An error, a *LexError, is what the original throws (an unterminated
// construct, or ES module syntax); node then offers no named exports at all. A traced lex records
// the error's Calls.
func parseCJS(source string, trace bool) (res cjsExports, err error) {
	l := &cjsLexer{
		src:               wtf8.Decode(source),
		templateDepth:     -1,
		lastTokenPos:      -1,
		templateStack:     make([]int, 1024),
		openTokenPosStack: make([]int, 1024),
		openClassPosStack: make([]bool, 1024),
		starExportMap:     map[string]string{},
		trace:             trace,
	}
	defer func() {
		if p := recover(); p != nil {
			if e, ok := p.(lexError); ok {
				err = e.err
				return
			}
			panic(p)
		}
	}()
	l.parseSource()
	for _, e := range l.exports.list {
		if !l.unsafeGetters.has[e] {
			res.exports = append(res.exports, e)
		}
	}
	res.reexports = l.reexports.list
	return res, nil
}

type lexError struct{ err *LexError }

// fail throws msg, of kind, from the lexer.js function fn at line:col.
func (l *cjsLexer) fail(kind LexErrorKind, msg, fn string, line, col int) {
	l.call(fn, line, col)
	panic(lexError{&LexError{Kind: kind, Msg: msg, Pos: l.pos, Calls: l.calls}})
}

// call enters, in a traced lex, the function that the lexer.js function fn calls at line:col.
func (l *cjsLexer) call(fn string, line, col int) {
	if l.trace {
		l.calls = append(l.calls, LexCall{fn, line, col})
	}
}

// ret returns from the function call entered.
func (l *cjsLexer) ret() {
	if l.trace {
		l.calls = l.calls[:len(l.calls)-1]
	}
}

// tryParseRequireAt is tryParseRequire, called by the lexer.js function fn at line:col.
func (l *cjsLexer) tryParseRequireAt(fn string, line, col, requireType int) bool {
	l.call(fn, line, col)
	ok := l.tryParseRequire(requireType)
	l.ret()
	return ok
}

// at is charCodeAt: -1 (NaN, which compares unequal to everything) out of range.
func (l *cjsLexer) at(i int) int {
	if i < 0 || i >= len(l.src) {
		return -1
	}
	return int(l.src[i])
}

// codePointAt is String.prototype.codePointAt; 0 (the original's falsy undefined) out of range.
func (l *cjsLexer) codePointAt(i int) int {
	c := l.at(i)
	if c < 0 {
		return 0
	}
	if c >= 0xD800 && c <= 0xDBFF {
		if d := l.at(i + 1); d >= 0xDC00 && d <= 0xDFFF {
			return (c-0xD800)<<10 + (d - 0xDC00) + 0x10000
		}
	}
	return c
}

func (l *cjsLexer) startsWith(s string, i int) bool {
	if i < 0 {
		return false
	}
	for k := 0; k < len(s); k++ {
		if l.at(i+k) != int(s[k]) {
			return false
		}
	}
	return true
}

func (l *cjsLexer) slice(a, b int) string {
	if a < 0 {
		a = 0
	}
	if b > len(l.src) {
		b = len(l.src)
	}
	if a >= b {
		return ""
	}
	return wtf8.Encode(l.src[a:b])
}

const (
	reqImport = iota
	reqExportAssign
	reqExportStar
)

func (l *cjsLexer) parseSource() {
	l.pos = -1
	l.end = len(l.src) - 1
	ch := 0
	if l.at(0) == '#' && l.at(1) == '!' {
		if len(l.src) == 2 {
			return
		}
		l.pos += 2
		for {
			l.pos++
			if l.pos-1 >= l.end {
				break
			}
			ch = l.at(l.pos)
			if ch == '\n' || ch == '\r' {
				break
			}
		}
	}
	for {
		l.pos++
		if l.pos-1 >= l.end {
			break
		}
		ch = l.at(l.pos)
		if ch == 32 || ch < 14 && ch > 8 {
			continue
		}
		if l.openTokenDepth == 0 {
			switch ch {
			case 'i':
				if l.startsWith("mport", l.pos+1) && l.keywordStart(l.pos) {
					l.call("parseSource", 113, 13)
					l.throwIfImportStatement()
					l.ret()
				}
				l.lastTokenPos = l.pos
				continue
			case 'r':
				startPos := l.pos
				if l.tryParseRequireAt("parseSource", 118, 15, reqImport) && l.keywordStart(startPos) {
					l.tryBacktrackAddStarExportBinding(startPos - 1)
				}
				l.lastTokenPos = l.pos
				continue
			case '_':
				if l.startsWith("interopRequireWildcard", l.pos+1) && (l.keywordStart(l.pos) || l.at(l.pos-1) == '.') {
					startPos := l.pos
					l.pos += 23
					if l.at(l.pos) == '(' {
						l.pos++
						l.pushOpen(l.lastTokenPos)
						if l.tryParseRequireAt("parseSource", 129, 19, reqImport) && l.keywordStart(startPos) {
							l.tryBacktrackAddStarExportBinding(startPos - 1)
						}
					}
				} else if l.startsWith("_export", l.pos+1) && (l.keywordStart(l.pos) || l.at(l.pos-1) == '.') {
					l.pos += 8
					if l.startsWith("Star", l.pos) {
						l.pos += 4
					}
					if l.at(l.pos) == '(' {
						l.pushOpen(l.lastTokenPos)
						l.pos++
						if l.at(l.pos) == 'r' {
							l.tryParseRequireAt("parseSource", 141, 17, reqExportStar)
						}
					}
				}
				l.lastTokenPos = l.pos
				continue
			}
		}
		switch ch {
		case 'e':
			if l.startsWith("xport", l.pos+1) && l.keywordStart(l.pos) {
				if l.at(l.pos+6) == 's' {
					l.call("parseSource", 153, 13)
					l.tryParseExportsDotAssign(false)
					l.ret()
				} else if l.openTokenDepth == 0 {
					l.call("parseSource", 155, 13)
					l.throwIfExportStatement()
					l.ret()
				}
			}
		case 'c':
			if l.keywordStart(l.pos) && l.startsWith("lass", l.pos+1) && isBrOrWs(l.at(l.pos+5)) {
				l.nextBraceIsClass = true
			}
		case 'm':
			if l.startsWith("odule", l.pos+1) && l.keywordStart(l.pos) {
				l.call("parseSource", 164, 11)
				l.tryParseModuleExportsDotAssign()
				l.ret()
			}
		case 'O':
			if l.startsWith("bject", l.pos+1) && l.keywordStart(l.pos) {
				l.call("parseSource", 168, 11)
				l.tryParseObjectDefineOrKeys(l.openTokenDepth == 0)
				l.ret()
			}
		case '(':
			l.pushOpen(l.lastTokenPos)
		case ')':
			if l.openTokenDepth == 0 {
				l.fail(LexSyntax, "Unexpected closing bracket.", "parseSource", 175, 17)
			}
			l.openTokenDepth--
		case '{':
			l.setClass(l.openTokenDepth, l.nextBraceIsClass)
			l.nextBraceIsClass = false
			l.pushOpen(l.lastTokenPos)
		case '}':
			if l.openTokenDepth == 0 {
				l.fail(LexSyntax, "Unexpected closing brace.", "parseSource", 185, 17)
			}
			d := l.openTokenDepth
			l.openTokenDepth--
			if d == l.templateDepth {
				l.templateStackDepthPop()
				l.call("parseSource", 188, 11)
				l.templateString()
				l.ret()
			} else if l.templateDepth != -1 && l.openTokenDepth < l.templateDepth {
				l.fail(LexSyntax, "Unexpected closing brace.", "parseSource", 192, 19)
			}
		case '\'', '"':
			l.call("parseSource", 200, 9)
			l.stringLiteral(ch)
			l.ret()
		case '/':
			next := l.at(l.pos + 1)
			if next == '/' {
				l.lineComment()
				continue
			} else if next == '*' {
				l.blockComment()
				continue
			}
			lastToken := l.at(l.lastTokenPos)
			if isExpressionPunctuator(lastToken) &&
				!(lastToken == '.' && (l.at(l.lastTokenPos-1) >= '0' && l.at(l.lastTokenPos-1) <= '9')) &&
				!(lastToken == '+' && l.at(l.lastTokenPos-1) == '+') && !(lastToken == '-' && l.at(l.lastTokenPos-1) == '-') ||
				lastToken == ')' && l.isParenKeyword(l.openPos(l.openTokenDepth)) ||
				lastToken == '}' && (l.isExpressionTerminator(l.openPos(l.openTokenDepth)) || l.classAt(l.openTokenDepth)) ||
				lastToken == '/' && l.lastSlashWasDivision ||
				l.isExpressionKeyword(l.lastTokenPos) ||
				lastToken <= 0 {
				l.call("parseSource", 228, 13)
				l.regularExpression()
				l.ret()
				l.lastSlashWasDivision = false
			} else {
				l.lastSlashWasDivision = true
			}
		case '`':
			l.call("parseSource", 238, 9)
			l.templateString()
			l.ret()
		}
		l.lastTokenPos = l.pos
	}
	if l.templateDepth != -1 {
		l.fail(LexSyntax, "Unterminated template.", "parseSource", 245, 11)
	}
	if l.openTokenDepth != 0 {
		l.fail(LexSyntax, "Unterminated braces.", "parseSource", 248, 11)
	}
}

// The stacks are JS arrays in the original: 1024 slots to begin with, growing as they are written
// past; a slot never written reads as undefined, which as a position is 0.
func (l *cjsLexer) pushOpen(v int) {
	l.openTokenPosStack = setSlot(l.openTokenPosStack, l.openTokenDepth, v)
	l.openTokenDepth++
}

func setSlot[T any](s []T, i int, v T) []T {
	for i >= len(s) {
		var zero T
		s = append(s, zero)
	}
	s[i] = v
	return s
}

func (l *cjsLexer) openPos(d int) int {
	if d < 0 || d >= len(l.openTokenPosStack) {
		return 0
	}
	return l.openTokenPosStack[d]
}

func (l *cjsLexer) setClass(d int, v bool) {
	if d >= 0 {
		l.openClassPosStack = setSlot(l.openClassPosStack, d, v)
	}
}

func (l *cjsLexer) classAt(d int) bool {
	return d >= 0 && d < len(l.openClassPosStack) && l.openClassPosStack[d]
}

func (l *cjsLexer) templateStackDepthPop() {
	l.tsd--
	l.templateDepth = l.templateStack[l.tsd]
}

func (l *cjsLexer) tryBacktrackAddStarExportBinding(bPos int) {
	for l.at(bPos) == ' ' && bPos >= 0 {
		bPos--
	}
	if l.at(bPos) != '=' {
		return
	}
	bPos--
	for l.at(bPos) == ' ' && bPos >= 0 {
		bPos--
	}
	idEnd := bPos
	identifierStart := false
	for {
		cp := l.codePointAtLast(bPos)
		if cp <= 0 || bPos < 0 {
			break
		}
		if cp == '\\' {
			return
		}
		if !isIdentifierChar(cp) {
			break
		}
		identifierStart = isIdentifierStart(cp)
		bPos -= codePointLen(cp)
	}
	if identifierStart && l.at(bPos) == ' ' {
		id := l.slice(bPos+1, idEnd+1)
		for l.at(bPos) == ' ' && bPos >= 0 {
			bPos--
		}
		switch l.at(bPos) {
		case 'r':
			if !l.startsWith("va", bPos-2) {
				return
			}
		case 't':
			if !l.startsWith("le", bPos-2) && !l.startsWith("cons", bPos-4) {
				return
			}
		default:
			return
		}
		if l.lastStarExportSpecOK {
			l.starExportMap[id] = l.lastStarExportSpec
		} else {
			delete(l.starExportMap, id)
		}
	}
}

// `Object.` `prototype.`? hasOwnProperty.call(`  IDENTIFIER `, ` IDENTIFIER$2 `)`
func (l *cjsLexer) tryParseObjectHasOwnProperty(itID string) bool {
	l.ch = l.commentWhitespace()
	if l.ch != 'O' || !l.startsWith("bject", l.pos+1) {
		return false
	}
	l.pos += 6
	l.ch = l.commentWhitespace()
	if l.ch != '.' {
		return false
	}
	l.pos++
	l.ch = l.commentWhitespace()
	if l.ch == 'p' {
		if !l.startsWith("rototype", l.pos+1) {
			return false
		}
		l.pos += 9
		l.ch = l.commentWhitespace()
		if l.ch != '.' {
			return false
		}
		l.pos++
		l.ch = l.commentWhitespace()
	}
	if l.ch != 'h' || !l.startsWith("asOwnProperty", l.pos+1) {
		return false
	}
	l.pos += 14
	l.ch = l.commentWhitespace()
	if l.ch != '.' {
		return false
	}
	l.pos++
	l.ch = l.commentWhitespace()
	if l.ch != 'c' || !l.startsWith("all", l.pos+1) {
		return false
	}
	l.pos += 4
	l.ch = l.commentWhitespace()
	if l.ch != '(' {
		return false
	}
	l.pos++
	l.ch = l.commentWhitespace()
	if !l.identifier() {
		return false
	}
	l.ch = l.commentWhitespace()
	if l.ch != ',' {
		return false
	}
	l.pos++
	l.ch = l.commentWhitespace()
	if !l.startsWith(itID, l.pos) {
		return false
	}
	l.pos += len16(itID)
	l.ch = l.commentWhitespace()
	if l.ch != ')' {
		return false
	}
	l.pos++
	return true
}

func len16(s string) int { return len(wtf8.Decode(s)) }

// startsWith16 is startsWith for a string that may hold non-ASCII (an identifier read from source).
func (l *cjsLexer) startsWith16(s string, i int) bool {
	u := wtf8.Decode(s)
	for k, c := range u {
		if l.at(i+k) != int(c) {
			return false
		}
	}
	return true
}

func (l *cjsLexer) tryParseObjectDefineOrKeys(keys bool) {
	l.pos += 6
	revertPos := l.pos - 1
	ch := l.commentWhitespace()
	if ch == '.' {
		l.pos++
		ch = l.commentWhitespace()
		if ch == 'd' && l.startsWith("efineProperty", l.pos+1) {
			var expt string
			haveExpt := false
			for {
				l.pos += 14
				revertPos = l.pos - 1
				ch = l.commentWhitespace()
				if ch != '(' {
					break
				}
				l.pos++
				ch = l.commentWhitespace()
				if !l.readExportsOrModuleDotExports(ch) {
					break
				}
				ch = l.commentWhitespace()
				if ch != ',' {
					break
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch != '\'' && ch != '"' {
					break
				}
				exportPos := l.pos
				l.call("tryParseObjectDefineOrKeys", 354, 9)
				l.stringLiteral(ch)
				l.ret()
				l.pos++
				expt, haveExpt = l.slice(exportPos, l.pos), true
				ch = l.commentWhitespace()
				if ch != ',' {
					break
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch != '{' {
					break
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch == 'e' {
					if !l.startsWith("numerable", l.pos+1) {
						break
					}
					l.pos += 10
					ch = l.commentWhitespace()
					if ch != ':' {
						break
					}
					l.pos++
					ch = l.commentWhitespace()
					if ch != 't' || !l.startsWith("rue", l.pos+1) {
						break
					}
					l.pos += 4
					ch = l.commentWhitespace()
					if ch != ',' {
						break
					}
					l.pos++
					ch = l.commentWhitespace()
				}
				if ch == 'v' {
					if !l.startsWith("alue", l.pos+1) {
						break
					}
					l.pos += 5
					ch = l.commentWhitespace()
					if ch != ':' {
						break
					}
					l.exports.add(decodeJSString(expt))
					l.pos = revertPos
					return
				} else if ch == 'g' {
					if !l.startsWith("et", l.pos+1) {
						break
					}
					l.pos += 3
					ch = l.commentWhitespace()
					if ch == ':' {
						l.pos++
						ch = l.commentWhitespace()
						if ch != 'f' {
							break
						}
						if !l.startsWith("unction", l.pos+1) {
							break
						}
						l.pos += 8
						lastPos := l.pos
						ch = l.commentWhitespace()
						if ch != '(' && (lastPos == l.pos || !l.identifier()) {
							break
						}
						ch = l.commentWhitespace()
					}
					if ch != '(' {
						break
					}
					l.pos++
					ch = l.commentWhitespace()
					if ch != ')' {
						break
					}
					l.pos++
					ch = l.commentWhitespace()
					if ch != '{' {
						break
					}
					l.pos++
					ch = l.commentWhitespace()
					if ch != 'r' {
						break
					}
					if !l.startsWith("eturn", l.pos+1) {
						break
					}
					l.pos += 6
					ch = l.commentWhitespace()
					if !l.identifier() {
						break
					}
					ch = l.commentWhitespace()
					if ch == '.' {
						l.pos++
						l.commentWhitespace()
						if !l.identifier() {
							break
						}
						ch = l.commentWhitespace()
					} else if ch == '[' {
						l.pos++
						ch = l.commentWhitespace()
						if ch == '\'' || ch == '"' {
							l.call("tryParseObjectDefineOrKeys", 425, 51)
							l.stringLiteral(ch)
							l.ret()
						} else {
							break
						}
						l.pos++
						ch = l.commentWhitespace()
						if ch != ']' {
							break
						}
						l.pos++
						ch = l.commentWhitespace()
					}
					if ch == ';' {
						l.pos++
						ch = l.commentWhitespace()
					}
					if ch != '}' {
						break
					}
					l.pos++
					ch = l.commentWhitespace()
					if ch == ',' {
						l.pos++
						ch = l.commentWhitespace()
					}
					if ch != '}' {
						break
					}
					l.pos++
					ch = l.commentWhitespace()
					if ch != ')' {
						break
					}
					l.exports.add(decodeJSString(expt))
					return
				}
				break
			}
			if haveExpt && expt != "" {
				l.unsafeGetters.add(decodeJSString(expt))
			}
		} else if keys && ch == 'k' && l.startsWith("eys", l.pos+1) {
			if l.tryParseKeysForEach(&revertPos) {
				return
			}
		}
	}
	l.pos = revertPos
}

// tryParseKeysForEach is the Object.keys(x).forEach(function (k) { ... exports[k] = x[k] }) arm of
// tryParseObjectDefineOrKeys (the original's `while (true)` with its breaks). It returns true where
// the original returns without restoring pos.
func (l *cjsLexer) tryParseKeysForEach(revertPos *int) bool {
	ch := 0
	l.pos += 4
	*revertPos = l.pos - 1
	ch = l.commentWhitespace()
	if ch != '(' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	idStart := l.pos
	if !l.identifier() {
		return false
	}
	id := l.slice(idStart, l.pos)
	ch = l.commentWhitespace()
	if ch != ')' {
		return false
	}
	*revertPos = l.pos
	l.pos++
	ch = l.commentWhitespace()
	if ch != '.' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	if ch != 'f' || !l.startsWith("orEach", l.pos+1) {
		return false
	}
	l.pos += 7
	ch = l.commentWhitespace()
	*revertPos = l.pos - 1
	if ch != '(' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	if ch != 'f' || !l.startsWith("unction", l.pos+1) {
		return false
	}
	l.pos += 8
	ch = l.commentWhitespace()
	if ch != '(' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	itStart := l.pos
	if !l.identifier() {
		return false
	}
	itID := l.slice(itStart, l.pos)
	itLen := len16(itID)
	idLen := len16(id)
	ch = l.commentWhitespace()
	if ch != ')' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	if ch != '{' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	if ch != 'i' || l.at(l.pos+1) != 'f' {
		return false
	}
	l.pos += 2
	ch = l.commentWhitespace()
	if ch != '(' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	if !l.startsWith16(itID, l.pos) {
		return false
	}
	l.pos += itLen
	ch = l.commentWhitespace()
	if ch == '=' {
		if !l.startsWith("==", l.pos+1) {
			return false
		}
		l.pos += 3
		ch = l.commentWhitespace()
		if ch != '"' && ch != '\'' {
			return false
		}
		quot := ch
		if !l.startsWith("default", l.pos+1) {
			return false
		}
		l.pos += 8
		ch = l.commentWhitespace()
		if ch != quot {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != '|' || l.at(l.pos+1) != '|' {
			return false
		}
		l.pos += 2
		ch = l.commentWhitespace()
		if l.slice(l.pos, l.pos+itLen) != itID {
			return false
		}
		l.pos += itLen
		ch = l.commentWhitespace()
		if ch != '=' || l.slice(l.pos+1, l.pos+3) != "==" {
			return false
		}
		l.pos += 3
		ch = l.commentWhitespace()
		if ch != '"' && ch != '\'' {
			return false
		}
		quot = ch
		if !l.startsWith("__esModule", l.pos+1) {
			return false
		}
		l.pos += 11
		ch = l.commentWhitespace()
		if ch != quot {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != ')' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != 'r' || !l.startsWith("eturn", l.pos+1) {
			return false
		}
		l.pos += 6
		ch = l.commentWhitespace()
		if ch == ';' {
			l.pos++
		}
		ch = l.commentWhitespace()
		if ch == 'i' && l.at(l.pos+1) == 'f' {
			inIf := true
			l.pos += 2
			ch = l.commentWhitespace()
			if ch != '(' {
				return false
			}
			l.pos++
			ifInnerPos := l.pos
			if l.tryParseObjectHasOwnProperty(itID) {
				ch = l.commentWhitespace()
				if ch != ')' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch != 'r' || !l.startsWith("eturn", l.pos+1) {
					return false
				}
				l.pos += 6
				ch = l.commentWhitespace()
				if ch == ';' {
					l.pos++
				}
				ch = l.commentWhitespace()
				if ch == 'i' && l.at(l.pos+1) == 'f' {
					l.pos += 2
					ch = l.commentWhitespace()
					if ch != '(' {
						return false
					}
					l.pos++
				} else {
					inIf = false
				}
			} else {
				l.pos = ifInnerPos
			}
			if inIf {
				if !l.startsWith16(itID, l.pos) {
					return false
				}
				l.pos += itLen
				ch = l.commentWhitespace()
				if ch != 'i' || !l.startsWith("n ", l.pos+1) {
					return false
				}
				l.pos += 3
				ch = l.commentWhitespace()
				if !l.readExportsOrModuleDotExports(ch) {
					return false
				}
				ch = l.commentWhitespace()
				if ch != '&' || l.at(l.pos+1) != '&' {
					return false
				}
				l.pos += 2
				ch = l.commentWhitespace()
				if !l.readExportsOrModuleDotExports(ch) {
					return false
				}
				ch = l.commentWhitespace()
				if ch != '[' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if !l.startsWith16(itID, l.pos) {
					return false
				}
				l.pos += itLen
				ch = l.commentWhitespace()
				if ch != ']' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch != '=' || !l.startsWith("==", l.pos+1) {
					return false
				}
				l.pos += 3
				ch = l.commentWhitespace()
				if !l.startsWith16(id, l.pos) {
					return false
				}
				l.pos += idLen
				ch = l.commentWhitespace()
				if ch != '[' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if !l.startsWith16(itID, l.pos) {
					return false
				}
				l.pos += itLen
				ch = l.commentWhitespace()
				if ch != ']' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch != ')' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch != 'r' || !l.startsWith("eturn", l.pos+1) {
					return false
				}
				l.pos += 6
				ch = l.commentWhitespace()
				if ch == ';' {
					l.pos++
				}
				ch = l.commentWhitespace()
			}
		}
	} else if ch == '!' {
		if !l.startsWith("==", l.pos+1) {
			return false
		}
		l.pos += 3
		ch = l.commentWhitespace()
		if ch != '"' && ch != '\'' {
			return false
		}
		quot := ch
		if !l.startsWith("default", l.pos+1) {
			return false
		}
		l.pos += 8
		ch = l.commentWhitespace()
		if ch != quot {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch == '&' {
			if l.at(l.pos+1) != '&' {
				return false
			}
			l.pos += 2
			ch = l.commentWhitespace()
			if ch != '!' {
				return false
			}
			l.pos++
			ch = l.commentWhitespace()
			if ch == 'O' && l.startsWith("bject", l.pos+1) && l.at(l.pos+6) == '.' {
				if !l.tryParseObjectHasOwnProperty(itID) {
					return false
				}
			} else if l.identifier() {
				ch = l.commentWhitespace()
				if ch != '.' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if ch != 'h' || !l.startsWith("asOwnProperty", l.pos+1) {
					return false
				}
				l.pos += 14
				ch = l.commentWhitespace()
				if ch != '(' {
					return false
				}
				l.pos++
				ch = l.commentWhitespace()
				if !l.startsWith16(itID, l.pos) {
					return false
				}
				l.pos += itLen
				ch = l.commentWhitespace()
				if ch != ')' {
					return false
				}
				l.pos++
			} else {
				return false
			}
			ch = l.commentWhitespace()
		}
		if ch != ')' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
	} else {
		return false
	}

	if l.readExportsOrModuleDotExports(ch) {
		// EXPORTS_IDENTIFIER `[` IDENTIFIER$2 `] =` IDENTIFIER$1 `[` IDENTIFIER$2 `]`
		ch = l.commentWhitespace()
		if ch != '[' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if l.slice(l.pos, l.pos+itLen) != itID {
			return false
		}
		l.pos += itLen
		ch = l.commentWhitespace()
		if ch != ']' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != '=' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if l.slice(l.pos, l.pos+idLen) != id {
			return false
		}
		l.pos += idLen
		ch = l.commentWhitespace()
		if ch != '[' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if l.slice(l.pos, l.pos+itLen) != itID {
			return false
		}
		l.pos += itLen
		ch = l.commentWhitespace()
		if ch != ']' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch == ';' {
			l.pos++
			ch = l.commentWhitespace()
		}
	} else if ch == 'O' {
		// `Object.defineProperty(` EXPORTS_IDENTIFIER `, ` IDENTIFIER$2 `, { enumerable: true, get: function () { return ` IDENTIFIER$1 `[` IDENTIFIER$2 `]; } })`
		if l.slice(l.pos+1, l.pos+6) != "bject" {
			return false
		}
		l.pos += 6
		ch = l.commentWhitespace()
		if ch != '.' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != 'd' || !l.startsWith("efineProperty", l.pos+1) {
			return false
		}
		l.pos += 14
		ch = l.commentWhitespace()
		if ch != '(' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if !l.readExportsOrModuleDotExports(ch) {
			return false
		}
		ch = l.commentWhitespace()
		if ch != ',' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if !l.startsWith16(itID, l.pos) {
			return false
		}
		l.pos += itLen
		ch = l.commentWhitespace()
		if ch != ',' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != '{' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != 'e' || !l.startsWith("numerable", l.pos+1) {
			return false
		}
		l.pos += 10
		ch = l.commentWhitespace()
		if ch != ':' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != 't' && !l.startsWith("rue", l.pos+1) {
			return false
		}
		l.pos += 4
		ch = l.commentWhitespace()
		if ch != ',' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != 'g' || !l.startsWith("et", l.pos+1) {
			return false
		}
		l.pos += 3
		ch = l.commentWhitespace()
		if ch == ':' {
			l.pos++
			ch = l.commentWhitespace()
			if ch != 'f' {
				return false
			}
			if !l.startsWith("unction", l.pos+1) {
				return false
			}
			l.pos += 8
			lastPos := l.pos
			ch = l.commentWhitespace()
			if ch != '(' && (lastPos == l.pos || !l.identifier()) {
				return false
			}
			ch = l.commentWhitespace()
		}
		if ch != '(' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != ')' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != '{' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != 'r' || !l.startsWith("eturn", l.pos+1) {
			return false
		}
		l.pos += 6
		ch = l.commentWhitespace()
		if !l.startsWith16(id, l.pos) {
			return false
		}
		l.pos += idLen
		ch = l.commentWhitespace()
		if ch != '[' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if !l.startsWith16(itID, l.pos) {
			return false
		}
		l.pos += itLen
		ch = l.commentWhitespace()
		if ch != ']' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch == ';' {
			l.pos++
			ch = l.commentWhitespace()
		}
		if ch != '}' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch == ',' {
			l.pos++
			ch = l.commentWhitespace()
		}
		if ch != '}' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch != ')' {
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
		if ch == ';' {
			l.pos++
			ch = l.commentWhitespace()
		}
	} else {
		return false
	}
	if ch != '}' {
		return false
	}
	l.pos++
	ch = l.commentWhitespace()
	if ch != ')' {
		return false
	}
	if spec, ok := l.starExportMap[id]; ok && spec != "" {
		l.reexports.add(spec, true)
		l.pos = *revertPos
		return true
	}
	return true
}

func (l *cjsLexer) readExportsOrModuleDotExports(ch int) bool {
	revertPos := l.pos
	if ch == 'm' && l.startsWith("odule", l.pos+1) {
		l.pos += 6
		ch = l.commentWhitespace()
		if ch != '.' {
			l.pos = revertPos
			return false
		}
		l.pos++
		ch = l.commentWhitespace()
	}
	if ch == 'e' && l.startsWith("xports", l.pos+1) {
		l.pos += 7
		return true
	}
	l.pos = revertPos
	return false
}

func (l *cjsLexer) tryParseModuleExportsDotAssign() {
	l.pos += 6
	revertPos := l.pos - 1
	ch := l.commentWhitespace()
	if ch == '.' {
		l.pos++
		ch = l.commentWhitespace()
		if ch == 'e' && l.startsWith("xports", l.pos+1) {
			l.call("tryParseModuleExportsDotAssign", 865, 7)
			l.tryParseExportsDotAssign(true)
			l.ret()
			return
		}
	}
	l.pos = revertPos
}

func (l *cjsLexer) tryParseExportsDotAssign(assign bool) {
	l.pos += 7
	revertPos := l.pos - 1
	ch := l.commentWhitespace()
	switch ch {
	case '.': // exports.asdf
		l.pos++
		ch = l.commentWhitespace()
		startPos := l.pos
		if l.identifier() {
			endPos := l.pos
			ch = l.commentWhitespace()
			if ch == '=' {
				l.exports.add(decodeJSString(l.slice(startPos, endPos)))
				return
			}
		}
	case '[': // exports['asdf']
		l.pos++
		ch = l.commentWhitespace()
		if ch == '\'' || ch == '"' {
			startPos := l.pos
			l.call("tryParseExportsDotAssign", 898, 9)
			l.stringLiteral(ch)
			l.ret()
			l.pos++
			endPos := l.pos
			ch = l.commentWhitespace()
			if ch != ']' {
				break
			}
			l.pos++
			ch = l.commentWhitespace()
			if ch != '=' {
				break
			}
			l.exports.add(decodeJSString(l.slice(startPos, endPos)))
		}
	case '=': // module.exports =
		if assign {
			if len(l.reexports.list) > 0 {
				l.reexports = orderedSet{}
			}
			l.pos++
			ch = l.commentWhitespace()
			if ch == '{' {
				l.call("tryParseExportsDotAssign", 918, 11)
				l.tryParseLiteralExports()
				l.ret()
				return
			}
			if ch == 'r' {
				l.tryParseRequireAt("tryParseExportsDotAssign", 924, 11, reqExportAssign)
			}
		}
	}
	l.pos = revertPos
}

func (l *cjsLexer) tryParseRequire(requireType int) bool {
	revertPos := l.pos
	if l.startsWith("equire", l.pos+1) {
		l.pos += 7
		ch := l.commentWhitespace()
		if ch == '(' {
			l.pos++
			ch = l.commentWhitespace()
			start := l.pos
			if ch == '\'' || ch == '"' {
				l.call("tryParseRequire", 942, 9)
				l.stringLiteral(ch)
				l.ret()
				l.pos++
				end := l.pos
				ch = l.commentWhitespace()
				if ch == ')' {
					spec, ok := decodeJSString(l.slice(start, end))
					switch requireType {
					case reqExportAssign, reqExportStar:
						l.reexports.add(spec, ok)
					default:
						l.lastStarExportSpec, l.lastStarExportSpecOK = spec, ok
					}
					return true
				}
			}
		}
		l.pos = revertPos
	}
	return false
}

func (l *cjsLexer) tryParseLiteralExports() {
	revertPos := l.pos - 1
	for {
		l.pos++
		if l.pos-1 >= l.end {
			return
		}
		ch := l.commentWhitespace()
		startPos := l.pos
		if l.identifier() {
			endPos := l.pos
			ch = l.commentWhitespace()
			if ch == ':' {
				l.pos++
				ch = l.commentWhitespace()
				if !l.identifier() {
					l.pos = revertPos
					return
				}
				ch = l.at(l.pos)
			}
			l.exports.add(decodeJSString(l.slice(startPos, endPos)))
		} else if ch == '.' && l.startsWith("..", l.pos+1) {
			l.pos += 3
			if l.at(l.pos) == 'r' && l.tryParseRequireAt("tryParseLiteralExports", 987, 50, reqExportAssign) {
				l.pos++
			} else if !l.identifier() {
				l.pos = revertPos
				return
			}
			ch = l.commentWhitespace()
		} else if ch == '\'' || ch == '"' {
			startPos := l.pos
			l.call("tryParseLiteralExports", 998, 7)
			l.stringLiteral(ch)
			l.ret()
			l.pos++
			endPos := l.pos
			ch = l.commentWhitespace()
			if ch == ':' {
				l.pos++
				ch = l.commentWhitespace()
				if !l.identifier() {
					l.pos = revertPos
					return
				}
				ch = l.at(l.pos)
				l.exports.add(decodeJSString(l.slice(startPos, endPos)))
			}
		} else {
			l.pos = revertPos
			return
		}
		if ch == '}' {
			return
		}
		if ch != ',' {
			l.pos = revertPos
			return
		}
	}
}

func (l *cjsLexer) identifier() bool {
	ch := l.codePointAt(l.pos)
	if !isIdentifierStart(ch) || ch == '\\' {
		return false
	}
	l.pos += codePointLen(ch)
	for {
		ch = l.codePointAt(l.pos)
		if ch == 0 {
			break
		}
		if isIdentifierChar(ch) {
			l.pos += codePointLen(ch)
		} else if ch == '\\' {
			return false
		} else {
			break
		}
	}
	return true
}

func codePointLen(ch int) int {
	if ch < 0x10000 {
		return 1
	}
	return 2
}

func (l *cjsLexer) codePointAtLast(bPos int) int {
	ch := l.at(bPos)
	if ch >= 0 && ch&0xFC00 == 0xDC00 {
		return ((l.at(bPos-1)&0x3FF)<<10 | ch&0x3FF) + 0x10000
	}
	return ch
}

func (l *cjsLexer) throwIfImportStatement() {
	startPos := l.pos
	l.pos += 6
	ch := l.commentWhitespace()
	switch ch {
	case '(': // dynamic import
		l.pushOpen(startPos)
		return
	case '.': // import.meta
		l.call("throwIfImportStatement", 1167, 13)
		l.fail(LexESMSyntax, "Unexpected import.meta in CJS module.", "esmSyntaxErr", 1153, 24)
	case '"', '\'', '{', '*':
	default:
		if l.pos == startPos+6 { // no space after "import": not the keyword
			return
		}
	}
	if l.openTokenDepth != 0 {
		l.pos--
		return
	}
	l.call("throwIfImportStatement", 1183, 13)
	l.fail(LexESMSyntax, "Unexpected import statement in CJS module.", "esmSyntaxErr", 1153, 24)
}

func (l *cjsLexer) throwIfExportStatement() {
	l.pos += 6
	curPos := l.pos
	ch := l.commentWhitespace()
	if l.pos == curPos && !isPunctuator(ch) {
		return
	}
	l.call("throwIfExportStatement", 1193, 9)
	l.fail(LexESMSyntax, "Unexpected export statement in CJS module.", "esmSyntaxErr", 1153, 24)
}

func (l *cjsLexer) commentWhitespace() int {
	var ch int
	for {
		ch = l.at(l.pos)
		if ch == '/' {
			next := l.at(l.pos + 1)
			if next == '/' {
				l.lineComment()
			} else if next == '*' {
				l.blockComment()
			} else {
				return ch
			}
		} else if !isBrOrWs(ch) {
			return ch
		}
		l.pos++
		if l.pos-1 >= l.end {
			break
		}
	}
	return ch
}

func (l *cjsLexer) templateString() {
	for {
		l.pos++
		if l.pos-1 >= l.end {
			break
		}
		ch := l.at(l.pos)
		if ch == '$' && l.at(l.pos+1) == '{' {
			l.pos++
			l.templateStack = setSlot(l.templateStack, l.tsd, l.templateDepth)
			l.tsd++
			l.openTokenDepth++
			l.templateDepth = l.openTokenDepth
			return
		}
		if ch == '`' {
			return
		}
		if ch == '\\' {
			l.pos++
		}
	}
	l.fail(LexUndefined, "syntaxError is not defined", "templateString", 1230, 3)
}

func (l *cjsLexer) blockComment() {
	l.pos++
	for {
		l.pos++
		if l.pos-1 >= l.end {
			return
		}
		if l.at(l.pos) == '*' && l.at(l.pos+1) == '/' {
			l.pos++
			return
		}
	}
}

func (l *cjsLexer) lineComment() {
	for {
		l.pos++
		if l.pos-1 >= l.end {
			return
		}
		ch := l.at(l.pos)
		if ch == '\n' || ch == '\r' {
			return
		}
	}
}

func (l *cjsLexer) stringLiteral(quote int) {
	for {
		l.pos++
		if l.pos-1 >= l.end {
			break
		}
		ch := l.at(l.pos)
		if ch == quote {
			return
		}
		if ch == '\\' {
			l.pos++
			ch = l.at(l.pos)
			if ch == '\r' && l.at(l.pos+1) == '\n' {
				l.pos++
			}
		} else if ch == '\r' || ch == '\n' {
			break
		}
	}
	l.fail(LexSyntax, "Unterminated string.", "stringLiteral", 1265, 9)
}

func (l *cjsLexer) regexCharacterClass() int {
	for {
		l.pos++
		if l.pos-1 >= l.end {
			break
		}
		ch := l.at(l.pos)
		if ch == ']' {
			return ch
		}
		if ch == '\\' {
			l.pos++
		} else if ch == '\n' || ch == '\r' {
			break
		}
	}
	l.fail(LexSyntax, "Syntax error reading regular expression class.", "regexCharacterClass", 1278, 9)
	return 0
}

func (l *cjsLexer) regularExpression() {
	for {
		l.pos++
		if l.pos-1 >= l.end {
			break
		}
		ch := l.at(l.pos)
		if ch == '/' {
			return
		}
		if ch == '[' {
			l.call("regularExpression", 1287, 12)
			l.regexCharacterClass()
			l.ret()
		} else if ch == '\\' {
			l.pos++
		} else if ch == '\n' || ch == '\r' {
			break
		}
	}
	l.fail(LexSyntax, "Syntax error reading regular expression.", "regularExpression", 1293, 9)
}

func isBrOrWs(c int) bool { return c > 8 && c < 14 || c == 32 || c == 160 }

func isBrOrWsOrPunctuatorNotDot(c int) bool {
	return c > 8 && c < 14 || c == 32 || c == 160 || isPunctuator(c) && c != '.'
}

func (l *cjsLexer) keywordStart(p int) bool {
	return p == 0 || isBrOrWsOrPunctuatorNotDot(l.at(p-1))
}

func (l *cjsLexer) readPrecedingKeyword(p int, match string) bool {
	if p < len(match)-1 {
		return false
	}
	return l.startsWith(match, p-len(match)+1) && (p == 0 || isBrOrWsOrPunctuatorNotDot(l.at(p-len(match))))
}

func (l *cjsLexer) readPrecedingKeyword1(p, ch int) bool {
	return l.at(p) == ch && (p == 0 || isBrOrWsOrPunctuatorNotDot(l.at(p-1)))
}

// isExpressionKeyword: case, debugger, delete, do, else, in, instanceof, new, return, throw, typeof,
// void, yield, await.
func (l *cjsLexer) isExpressionKeyword(p int) bool {
	switch l.at(p) {
	case 'd':
		switch l.at(p - 1) {
		case 'i':
			return l.readPrecedingKeyword(p-2, "vo")
		case 'l':
			return l.readPrecedingKeyword(p-2, "yie")
		}
		return false
	case 'e':
		switch l.at(p - 1) {
		case 's':
			switch l.at(p - 2) {
			case 'l':
				return l.readPrecedingKeyword1(p-3, 'e')
			case 'a':
				return l.readPrecedingKeyword1(p-3, 'c')
			}
			return false
		case 't':
			return l.readPrecedingKeyword(p-2, "dele")
		}
		return false
	case 'f':
		if l.at(p-1) != 'o' || l.at(p-2) != 'e' {
			return false
		}
		switch l.at(p - 3) {
		case 'c':
			return l.readPrecedingKeyword(p-4, "instan")
		case 'p':
			return l.readPrecedingKeyword(p-4, "ty")
		}
		return false
	case 'n':
		return l.readPrecedingKeyword1(p-1, 'i') || l.readPrecedingKeyword(p-1, "retur")
	case 'o':
		return l.readPrecedingKeyword1(p-1, 'd')
	case 'r':
		return l.readPrecedingKeyword(p-1, "debugge")
	case 't':
		return l.readPrecedingKeyword(p-1, "awai")
	case 'w':
		switch l.at(p - 1) {
		case 'e':
			return l.readPrecedingKeyword1(p-2, 'n')
		case 'o':
			return l.readPrecedingKeyword(p-2, "thr")
		}
		return false
	}
	return false
}

func (l *cjsLexer) isParenKeyword(p int) bool {
	return l.at(p) == 'e' && l.startsWith("whil", p-4) ||
		l.at(p) == 'r' && l.startsWith("fo", p-2) ||
		l.at(p-1) == 'i' && l.at(p) == 'f'
}

func isPunctuator(ch int) bool {
	return ch == '!' || ch == '%' || ch == '&' ||
		ch > 39 && ch < 48 || ch > 57 && ch < 64 ||
		ch == '[' || ch == ']' || ch == '^' ||
		ch > 122 && ch < 127
}

func isExpressionPunctuator(ch int) bool {
	return ch == '!' || ch == '%' || ch == '&' ||
		ch > 39 && ch < 47 && ch != 41 || ch > 57 && ch < 64 ||
		ch == '[' || ch == '^' || ch > 122 && ch < 127 && ch != '}'
}

// isExpressionTerminator: => ; ) finally catch else — each, followed by {, opens a statement block.
func (l *cjsLexer) isExpressionTerminator(p int) bool {
	switch l.at(p) {
	case '>':
		return l.at(p-1) == '='
	case ';', ')':
		return true
	case 'h':
		return l.startsWith("catc", p-4)
	case 'y':
		return l.startsWith("finall", p-6)
	case 'e':
		return l.startsWith("els", p-3)
	}
	return false
}

// isIdentifierStart / isIdentifierChar are acorn's: ID_Start (plus $ and _) and ID_Continue (plus $,
// ZWNJ and ZWJ).
func isIdentifierStart(c int) bool {
	switch {
	case c < 65:
		return c == '$'
	case c < 91:
		return true
	case c < 97:
		return c == '_'
	case c < 123:
		return true
	case c < 0xaa:
		return false
	}
	r := rune(c)
	return unicode.In(r, unicode.L, unicode.Nl, unicode.Other_ID_Start) && !unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}

func isIdentifierChar(c int) bool {
	switch {
	case c < 48:
		return c == '$'
	case c < 58:
		return true
	case c < 65:
		return false
	case c < 91:
		return true
	case c < 97:
		return c == '_'
	case c < 123:
		return true
	case c == 0x200c || c == 0x200d:
		return true
	case c < 0xaa:
		return false
	}
	r := rune(c)
	if isIdentifierStart(c) {
		return true
	}
	return unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue) && !unicode.In(r, unicode.Pattern_Syntax, unicode.Pattern_White_Space)
}

// decodeJSString is the original's decode(): a quoted string literal is evaluated, as the sloppy
// indirect eval it runs does (Annex B's octal escapes, \8 and \9 included), and one that holds a
// lone surrogate or does not evaluate is dropped (ok false); anything else (an identifier) is itself.
func decodeJSString(s string) (string, bool) {
	if s == "" || (s[0] != '"' && s[0] != '\'') {
		return s, true
	}
	if len(s) < 2 || s[len(s)-1] != s[0] {
		return "", false
	}
	body := s[1 : len(s)-1]
	var units []uint16
	for i := 0; i < len(body); {
		if body[i] != '\\' {
			r, n := wtf8.DecodeRuneInString(body[i:])
			units = appendUnits(units, r)
			i += n
			continue
		}
		i++
		if i >= len(body) {
			return "", false
		}
		e, n := wtf8.DecodeRuneInString(body[i:])
		i += n
		switch e {
		case 'n':
			units = append(units, '\n')
		case 't':
			units = append(units, '\t')
		case 'r':
			units = append(units, '\r')
		case 'b':
			units = append(units, '\b')
		case 'f':
			units = append(units, '\f')
		case 'v':
			units = append(units, '\v')
		case '\r':
			if i < len(body) && body[i] == '\n' {
				i++
			}
		case '\n', ' ', ' ':
		case 'x':
			if i+2 > len(body) {
				return "", false
			}
			n, err := strconv.ParseUint(body[i:i+2], 16, 8)
			if err != nil {
				return "", false
			}
			units = append(units, uint16(n))
			i += 2
		case 'u':
			if i < len(body) && body[i] == '{' {
				j := strings.IndexByte(body[i:], '}')
				if j < 0 {
					return "", false
				}
				n, err := strconv.ParseUint(body[i+1:i+j], 16, 32)
				if err != nil || n > 0x10FFFF {
					return "", false
				}
				units = appendUnits(units, rune(n))
				i += j + 1
			} else {
				if i+4 > len(body) {
					return "", false
				}
				n, err := strconv.ParseUint(body[i:i+4], 16, 16)
				if err != nil {
					return "", false
				}
				units = append(units, uint16(n))
				i += 4
			}
		case '0', '1', '2', '3', '4', '5', '6', '7':
			// LegacyOctalEscapeSequence: up to three digits, the first of a three 0-3; \0 alone is NUL.
			v := int(e - '0')
			for k := 0; k < 2 && i < len(body) && body[i] >= '0' && body[i] <= '7' && (k == 0 || e <= '3'); k++ {
				v = v*8 + int(body[i]-'0')
				i++
			}
			units = append(units, uint16(v))
		default: // \8, \9 and the identity escapes of any other character
			units = appendUnits(units, e)
		}
	}
	for k := 0; k < len(units); k++ {
		switch units[k] & 0xFC00 {
		case 0xD800:
			k++
			if k >= len(units) || units[k]&0xFC00 != 0xDC00 {
				return "", false
			}
		case 0xDC00:
			return "", false
		}
	}
	return wtf8.Encode(units), true
}

// appendUnits appends the UTF-16 code units of r, a surrogate as itself.
func appendUnits(units []uint16, r rune) []uint16 {
	if r < 0x10000 {
		return append(units, uint16(r))
	}
	r -= 0x10000
	return append(units, uint16(0xD800+r>>10), uint16(0xDC00+r&0x3FF))
}
