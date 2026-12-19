package parser

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"

	"github.com/samyfodil/warp/internal/regexp2/syntax"

	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
	"github.com/samyfodil/warp/internal/parser/unistring"
	"github.com/samyfodil/warp/internal/value"
)

func isDecimalDigit(chr rune) bool {
	return '0' <= chr && chr <= '9'
}

func IsIdentifier(s string) bool {
	if s == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(s)
	if !isIdentifierStart(r) {
		return false
	}
	for _, r := range s[size:] {
		if !isIdentifierPart(r) {
			return false
		}
	}
	return true
}

func digitValue(chr rune) int {
	switch {
	case '0' <= chr && chr <= '9':
		return int(chr - '0')
	case 'a' <= chr && chr <= 'f':
		return int(chr - 'a' + 10)
	case 'A' <= chr && chr <= 'F':
		return int(chr - 'A' + 10)
	}
	return 16 // Larger than any legal digit value
}

func isDigit(chr rune, base int) bool {
	return digitValue(chr) < base
}

func isIdStartUnicode(r rune) bool {
	return unicode.Is(syntax.IDStart, r)
}

func isIdPartUnicode(r rune) bool {
	return unicode.Is(syntax.IDContinue, r) || r == '\u200C' || r == '\u200D'
}

func isIdentifierStart(chr rune) bool {
	return chr == '$' || chr == '_' || chr == '\\' ||
		'a' <= chr && chr <= 'z' || 'A' <= chr && chr <= 'Z' ||
		chr >= utf8.RuneSelf && isIdStartUnicode(chr)
}

func isIdentifierPart(chr rune) bool {
	return chr == '$' || chr == '_' || chr == '\\' ||
		'a' <= chr && chr <= 'z' || 'A' <= chr && chr <= 'Z' ||
		'0' <= chr && chr <= '9' ||
		chr >= utf8.RuneSelf && isIdPartUnicode(chr)
}

// identPartASCII is the ASCII subset of isIdentifierPart, deliberately excluding '\\' so scanIdentifier's
// fast path stops at a backslash and the escape loop takes over. [256]bool, not [128]: the loop indexes it
// with raw source bytes without checking for <0x80 first.
var identPartASCII = func() (t [256]bool) {
	for c := byte('a'); c <= 'z'; c++ {
		t[c] = true
	}
	for c := byte('A'); c <= 'Z'; c++ {
		t[c] = true
	}
	for c := byte('0'); c <= '9'; c++ {
		t[c] = true
	}
	t['$'] = true
	t['_'] = true
	return
}()

// scanIdentifier's fast path bulk-scans a run of plain ASCII identifier bytes; on a backslash or a
// non-ASCII byte it falls back to the general loop from the same position.
func (self *_parser) scanIdentifier() (string, unistring.String, bool, string) {
	offset := self.chrOffset
	if self.chr < utf8.RuneSelf && identPartASCII[byte(self.chr)] {
		i := self.offset
		for i < self.length && identPartASCII[self.str[i]] {
			i++
		}
		if i >= self.length || self.str[i] != '\\' && self.str[i] < utf8.RuneSelf {
			// The whole identifier was plain ASCII; offset = i lands read() on the first non-identifier byte.
			self.offset = i
			self.read()
			literal := self.str[offset:self.chrOffset]
			return literal, unistring.String(literal), false, ""
		}
		// A backslash or non-ASCII byte follows; chr/offset are untouched, so the general loop below runs as if
		// the fast path had not.
	}
	return self.scanIdentifierGeneral(offset)
}

func (self *_parser) scanIdentifierGeneral(offset int) (string, unistring.String, bool, string) {
	hasEscape := false
	isUnicode := false
	length := 0
	for isIdentifierPart(self.chr) {
		r := self.chr
		length++
		if r == '\\' {
			hasEscape = true
			distance := self.chrOffset - offset
			self.read()
			if self.chr != 'u' {
				return "", "", false, fmt.Sprintf("Invalid identifier escape character: %c (%s)", self.chr, string(self.chr))
			}
			var value rune
			if self._peek() == '{' {
				self.read()
				value = -1
				for value <= utf8.MaxRune {
					self.read()
					if self.chr == '}' {
						break
					}
					decimal, ok := hex2decimal(byte(self.chr))
					if !ok {
						return "", "", false, "Invalid Unicode escape sequence"
					}
					if value == -1 {
						value = decimal
					} else {
						value = value<<4 | decimal
					}
				}
				if value == -1 {
					return "", "", false, "Invalid Unicode escape sequence"
				}
			} else {
				for j := 0; j < 4; j++ {
					self.read()
					decimal, ok := hex2decimal(byte(self.chr))
					if !ok {
						return "", "", false, fmt.Sprintf("Invalid identifier escape character: %c (%s)", self.chr, string(self.chr))
					}
					value = value<<4 | decimal
				}
			}
			if value == '\\' {
				return "", "", false, fmt.Sprintf("Invalid identifier escape value: %c (%s)", value, string(value))
			} else if distance == 0 {
				if !isIdentifierStart(value) {
					return "", "", false, fmt.Sprintf("Invalid identifier escape value: %c (%s)", value, string(value))
				}
			} else if distance > 0 {
				if !isIdentifierPart(value) {
					return "", "", false, fmt.Sprintf("Invalid identifier escape value: %c (%s)", value, string(value))
				}
			}
			r = value
		}
		if r >= utf8.RuneSelf {
			isUnicode = true
			if r > 0xFFFF {
				length++
			}
		}
		self.read()
	}

	literal := self.str[offset:self.chrOffset]
	var parsed unistring.String
	if hasEscape || isUnicode {
		var err string
		parsed, err = parseStringLiteral(literal, length, isUnicode, false)
		if err != "" {
			return "", "", false, err
		}
	} else {
		parsed = unistring.String(literal)
	}

	return literal, parsed, hasEscape, ""
}

// 7.2
func isLineWhiteSpace(chr rune) bool {
	switch chr {
	case '\u0009', '\u000b', '\u000c', '\u0020', '\u00a0', '\ufeff':
		return true
	case '\u000a', '\u000d', '\u2028', '\u2029':
		return false
	case '\u0085':
		return false
	}
	return unicode.IsSpace(chr)
}

// 7.3
func isLineTerminator(chr rune) bool {
	switch chr {
	case '\u000a', '\u000d', '\u2028', '\u2029':
		return true
	}
	return false
}

type parserState struct {
	idx                                file.Idx
	tok                                token.Token
	literal                            string
	parsedLiteral                      unistring.String
	implicitSemicolon, insertSemicolon bool
	chr                                rune
	chrOffset, offset                  int
	errorCount                         int
	prevToken                          token.Token
	prevIdx                            file.Idx
}

func (self *_parser) mark(state *parserState) *parserState {
	if state == nil {
		state = &parserState{}
	}
	state.idx, state.tok, state.literal, state.parsedLiteral, state.implicitSemicolon, state.insertSemicolon, state.chr, state.chrOffset, state.offset =
		self.idx, self.token, self.literal, self.parsedLiteral, self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset

	state.errorCount = len(self.errors)
	state.prevToken, state.prevIdx = self.prevToken, self.prevIdx
	return state
}

func (self *_parser) restore(state *parserState) {
	self.idx, self.token, self.literal, self.parsedLiteral, self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset =
		state.idx, state.tok, state.literal, state.parsedLiteral, state.implicitSemicolon, state.insertSemicolon, state.chr, state.chrOffset, state.offset
	self.errors = self.errors[:state.errorCount]
	self.prevToken, self.prevIdx = state.prevToken, state.prevIdx
}

func (self *_parser) peek() token.Token {
	implicitSemicolon, insertSemicolon, chr, chrOffset, offset := self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset
	tok, _, _, _ := self.scan()
	self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset = implicitSemicolon, insertSemicolon, chr, chrOffset, offset
	return tok
}

// peekLine is peek, and whether a line terminator comes before that token.
func (self *_parser) peekLine() (token.Token, bool) {
	implicitSemicolon, insertSemicolon, chr, chrOffset, offset := self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset
	tok, _, _, _ := self.scan()
	newline := self.implicitSemicolon || self.lineBreakSeen
	self.implicitSemicolon, self.insertSemicolon, self.chr, self.chrOffset, self.offset = implicitSemicolon, insertSemicolon, chr, chrOffset, offset
	return tok, newline
}

func (self *_parser) scan() (tkn token.Token, literal string, parsedLiteral unistring.String, idx file.Idx) {

	self.implicitSemicolon = false
	self.lineBreakSeen = false

	for {
		self.skipWhiteSpace()

		idx = self.idxOf(self.chrOffset)
		insertSemicolon := false

		switch chr := self.chr; {
		case isIdentifierStart(chr):
			var err string
			var hasEscape bool
			literal, parsedLiteral, hasEscape, err = self.scanIdentifier()
			if err != "" {
				tkn = token.ILLEGAL
				break
			}
			if len(parsedLiteral) > 1 {
				// Keywords are longer than 1 character, avoid lookup otherwise
				var strict bool
				tkn, strict = token.IsKeyword(string(parsedLiteral))
				if tkn == token.SUPER {
					self.sawSuper = true
				}
				if hasEscape {
					self.insertSemicolon = true
					if tkn == 0 || self.isBindingId(tkn) {
						tkn = token.IDENTIFIER
					} else {
						tkn = token.ESCAPED_RESERVED_WORD
					}
					return
				}
				switch tkn {
				case 0: // Not a keyword
				case token.KEYWORD:
					if strict {
						break
					}
					return

				case
					token.BOOLEAN,
					token.NULL,
					token.THIS,
					token.BREAK,
					token.THROW, // A newline after a throw is not allowed, but we need to detect it
					token.YIELD,
					token.RETURN,
					token.CONTINUE,
					token.DEBUGGER:
					self.insertSemicolon = true
					return

				case token.ASYNC:
					// async only has special meaning if not followed by a LineTerminator
					if self.skipWhiteSpaceCheckLineTerminator() {
						self.insertSemicolon = true
						tkn = token.IDENTIFIER
					}
					return
				default:
					return

				}
			}
			self.insertSemicolon = true
			tkn = token.IDENTIFIER
			return
		case '0' <= chr && chr <= '9':
			self.insertSemicolon = true
			tkn, literal = self.scanNumericLiteral(false)
			return
		default:
			self.read()
			switch chr {
			case -1:
				if self.insertSemicolon {
					self.insertSemicolon = false
					self.implicitSemicolon = true
				}
				tkn = token.EOF
			case '\r', '\n', '\u2028', '\u2029':
				self.insertSemicolon = false
				self.implicitSemicolon = true
				self.lineBreakSeen = true
				continue
			case ':':
				tkn = token.COLON
			case '.':
				if digitValue(self.chr) < 10 {
					insertSemicolon = true
					tkn, literal = self.scanNumericLiteral(true)
				} else {
					if self.chr == '.' {
						self.read()
						if self.chr == '.' {
							self.read()
							tkn = token.ELLIPSIS
						} else {
							tkn = token.ILLEGAL
						}
					} else {
						tkn = token.PERIOD
					}
				}
			case ',':
				tkn = token.COMMA
			case ';':
				tkn = token.SEMICOLON
			case '(':
				tkn = token.LEFT_PARENTHESIS
			case ')':
				tkn = token.RIGHT_PARENTHESIS
				insertSemicolon = true
			case '[':
				tkn = token.LEFT_BRACKET
			case ']':
				tkn = token.RIGHT_BRACKET
				insertSemicolon = true
			case '{':
				tkn = token.LEFT_BRACE
			case '}':
				tkn = token.RIGHT_BRACE
				insertSemicolon = true
			case '+':
				tkn = self.switch3(token.PLUS, token.ADD_ASSIGN, '+', token.INCREMENT)
				if tkn == token.INCREMENT {
					insertSemicolon = true
				}
			case '-':
				// Annex B's SingleLineHTMLCloseComment: in a script, --> at the start of a line (nothing but
				// whitespace and comments before it since the line break, or the input's start) is a comment.
				if self.chr == '-' && (self.lineBreakSeen || !self.scannedAny) && strings.HasPrefix(self.str[self.chrOffset:], "->") {
					self.htmlComment(idx, len("-->"))
					continue
				}
				tkn = self.switch3(token.MINUS, token.SUBTRACT_ASSIGN, '-', token.DECREMENT)
				if tkn == token.DECREMENT {
					insertSemicolon = true
				}
			case '*':
				if self.chr == '*' {
					self.read()
					tkn = self.switch2(token.EXPONENT, token.EXPONENT_ASSIGN)
				} else {
					tkn = self.switch2(token.MULTIPLY, token.MULTIPLY_ASSIGN)
				}
			case '/':
				if self.chr == '/' {
					if self.offset < self.length && (self.str[self.offset] == '#' || self.str[self.offset] == '@') {
						self.magicComment(self.offset + 1)
					}
					self.skipSingleLineComment()
					continue
				} else if self.chr == '*' {
					if self.skipMultiLineComment() {
						self.insertSemicolon = false
						self.implicitSemicolon = true
						self.lineBreakSeen = true
					}
					continue
				} else {
					// Could be division, could be RegExp literal
					tkn = self.switch2(token.SLASH, token.QUOTIENT_ASSIGN)
					insertSemicolon = true
				}
			case '%':
				tkn = self.switch2(token.REMAINDER, token.REMAINDER_ASSIGN)
			case '^':
				tkn = self.switch2(token.EXCLUSIVE_OR, token.EXCLUSIVE_OR_ASSIGN)
			case '<':
				if self.chr == '!' && strings.HasPrefix(self.str[self.chrOffset:], "!--") { // Annex B's SingleLineHTMLOpenComment
					self.htmlComment(idx, len("<!--"))
					continue
				}
				tkn = self.switch4(token.LESS, token.LESS_OR_EQUAL, '<', token.SHIFT_LEFT, token.SHIFT_LEFT_ASSIGN)
			case '>':
				tkn = self.switch6(token.GREATER, token.GREATER_OR_EQUAL, '>', token.SHIFT_RIGHT, token.SHIFT_RIGHT_ASSIGN, '>', token.UNSIGNED_SHIFT_RIGHT, token.UNSIGNED_SHIFT_RIGHT_ASSIGN)
			case '=':
				if self.chr == '>' {
					self.read()
					if self.implicitSemicolon {
						tkn = token.ILLEGAL
					} else {
						tkn = token.ARROW
					}
				} else {
					tkn = self.switch2(token.ASSIGN, token.EQUAL)
					if tkn == token.EQUAL && self.chr == '=' {
						self.read()
						tkn = token.STRICT_EQUAL
					}
				}
			case '!':
				tkn = self.switch2(token.NOT, token.NOT_EQUAL)
				if tkn == token.NOT_EQUAL && self.chr == '=' {
					self.read()
					tkn = token.STRICT_NOT_EQUAL
				}
			case '&':
				tkn = self.switch4(token.AND, token.AND_ASSIGN, '&', token.LOGICAL_AND, token.LOGICAL_AND_ASSIGN)
			case '|':
				tkn = self.switch4(token.OR, token.OR_ASSIGN, '|', token.LOGICAL_OR, token.LOGICAL_OR_ASSIGN)
			case '~':
				tkn = token.BITWISE_NOT
			case '?':
				if self.chr == '.' && !isDecimalDigit(self._peek()) {
					self.read()
					tkn = token.QUESTION_DOT
				} else if self.chr == '?' {
					self.read()
					if self.chr == '=' {
						self.read()
						tkn = token.COALESCE_ASSIGN
					} else {
						tkn = token.COALESCE
					}
				} else {
					tkn = token.QUESTION_MARK
				}
			case '"', '\'':
				insertSemicolon = true
				tkn = token.STRING
				var err string
				literal, parsedLiteral, err = self.scanString(self.chrOffset-1, true)
				if err != "" {
					tkn = token.ILLEGAL
				}
			case '`':
				tkn = token.BACKTICK
			case '@':
				tkn = token.AT
			case '#':
				if self.chrOffset == 1 && self.chr == '!' {
					self.skipSingleLineComment()
					continue
				}

				var err string
				literal, parsedLiteral, _, err = self.scanIdentifier()
				if err != "" || literal == "" {
					tkn = token.ILLEGAL
					break
				}
				self.insertSemicolon = true
				self.sawPrivate = true
				tkn = token.PRIVATE_IDENTIFIER
				return
			default:
				self.errorUnexpected(idx, chr)
				tkn = token.ILLEGAL
			}
		}
		self.insertSemicolon = insertSemicolon
		return
	}
}

func (self *_parser) switch2(tkn0, tkn1 token.Token) token.Token {
	if self.chr == '=' {
		self.read()
		return tkn1
	}
	return tkn0
}

func (self *_parser) switch3(tkn0, tkn1 token.Token, chr2 rune, tkn2 token.Token) token.Token {
	if self.chr == '=' {
		self.read()
		return tkn1
	}
	if self.chr == chr2 {
		self.read()
		return tkn2
	}
	return tkn0
}

func (self *_parser) switch4(tkn0, tkn1 token.Token, chr2 rune, tkn2, tkn3 token.Token) token.Token {
	if self.chr == '=' {
		self.read()
		return tkn1
	}
	if self.chr == chr2 {
		self.read()
		if self.chr == '=' {
			self.read()
			return tkn3
		}
		return tkn2
	}
	return tkn0
}

func (self *_parser) switch6(tkn0, tkn1 token.Token, chr2 rune, tkn2, tkn3 token.Token, chr3 rune, tkn4, tkn5 token.Token) token.Token {
	if self.chr == '=' {
		self.read()
		return tkn1
	}
	if self.chr == chr2 {
		self.read()
		if self.chr == '=' {
			self.read()
			return tkn3
		}
		if self.chr == chr3 {
			self.read()
			if self.chr == '=' {
				self.read()
				return tkn5
			}
			return tkn4
		}
		return tkn2
	}
	return tkn0
}

func (self *_parser) _peek() rune {
	if self.offset < self.length {
		return rune(self.str[self.offset])
	}
	return -1
}

func (self *_parser) read() {
	if self.offset < self.length {
		self.chrOffset = self.offset
		chr, width := rune(self.str[self.offset]), 1
		if chr >= utf8.RuneSelf { // !ASCII
			// wtf8, not utf8: source handed to eval() is a JS string, i.e. UTF-16 code units, so a
			// lone surrogate is a legal SourceCharacter. It decodes to U+D800..U+DFFF here and is
			// then rejected wherever the grammar actually requires a meaningful character, since no
			// surrogate is an IdentifierStart/Part.
			chr, width = wtf8.DecodeRuneInString(self.str[self.offset:])
			if chr == utf8.RuneError && width == 1 {
				self.error(self.chrOffset, "Invalid UTF-8 character")
			}
		}
		self.offset += width
		self.chr = chr
	} else {
		self.chrOffset = self.length
		self.chr = -1 // EOF
	}
}

// A magicURL is the value of the last magic comment of its kind, and the offset of its '='.
type magicURL struct {
	value string
	at    int
}

// set records value, read at offset at, unless a later comment was read before: a rescan of the
// text ahead of it changes nothing.
func (m *magicURL) set(at int, value string) {
	if at >= m.at {
		m.at, m.value = at, value
	}
}

// magicComment reads a `//#` or `//@` comment, its text after the sign starting at i, as V8's
// Scanner::TryToParseMagicComment does: whitespace, then `sourceURL=` or `sourceMappingURL=`, then
// the value, which ends at whitespace. Whitespace may follow it; anything else clears it.
func (self *_parser) magicComment(i int) {
	s := self.str
	r, w := magicRune(s, i)
	if !isLineWhiteSpace(r) {
		return
	}
	for isLineWhiteSpace(r) {
		i += w
		r, w = magicRune(s, i)
	}
	name := i
	for r >= 0 && r != '=' && !isLineWhiteSpace(r) && !isLineTerminator(r) {
		i += w
		r, w = magicRune(s, i)
	}
	var m *magicURL
	switch s[name:i] {
	case "sourceURL":
		m = &self.sourceURL
	case "sourceMappingURL":
		m = &self.sourceMappingURL
	default:
		return
	}
	if r != '=' {
		return
	}
	at := i
	i += w
	r, w = magicRune(s, i)
	for isLineWhiteSpace(r) {
		i += w
		r, w = magicRune(s, i)
	}
	start := i
	for r >= 0 && !isLineWhiteSpace(r) && !isLineTerminator(r) {
		i += w
		r, w = magicRune(s, i)
	}
	value := s[start:i]
	for r >= 0 && !isLineTerminator(r) {
		if !isLineWhiteSpace(r) {
			value = ""
			break
		}
		i += w
		r, w = magicRune(s, i)
	}
	m.set(at, value)
}

// magicRune is the character at offset i of s and its width, -1 at the end.
func magicRune(s string, i int) (rune, int) {
	if i >= len(s) {
		return -1, 0
	}
	if b := s[i]; b < utf8.RuneSelf {
		return rune(b), 1
	}
	return wtf8.DecodeRuneInString(s[i:])
}

// skipSingleLineComment's fast path bulk-finds the next line terminator or EOF in self.str; it bails to
// the original loop on a non-ASCII byte (WTF-8, U+2028/U+2029).
func (self *_parser) skipSingleLineComment() {
	i := self.offset
	for i < self.length {
		b := self.str[i]
		if b >= utf8.RuneSelf {
			self.offset = i
			self.skipSingleLineCommentSlow()
			return
		}
		if b == '\n' || b == '\r' {
			// Land self.chr ON the terminator without consuming past it, matching the slow loop's
			// own `return` the instant isLineTerminator(self.chr) becomes true.
			self.offset = i
			self.read()
			return
		}
		i++
	}
	// Ran off the end with no line terminator \u2014 EOF ends the comment too.
	self.offset = i
	self.read() // sets self.chr = -1 (EOF), matching the slow loop's own exit
}

func (self *_parser) skipSingleLineCommentSlow() {
	for self.chr != -1 {
		self.read()
		if isLineTerminator(self.chr) {
			return
		}
	}
}

// skipMultiLineComment's fast path finds the closing "*/" with strings.Index; it bails to the original
// loop on a non-ASCII byte, for the same reason as skipSingleLineComment.
func (self *_parser) skipMultiLineComment() (hasLineTerminator bool) {
	rest := self.str[self.offset:]
	end := strings.Index(rest, "*/")
	if end < 0 {
		return self.skipMultiLineCommentSlow()
	}
	body := rest[:end]
	for i := 0; i < len(body); i++ {
		b := body[i]
		if b >= utf8.RuneSelf {
			return self.skipMultiLineCommentSlow()
		}
		if b == '\r' || b == '\n' {
			hasLineTerminator = true
		}
	}
	// Advance past the body and the closing "*/", then read ONE more char to land on whatever
	// follows \u2014 matching the slow path's own `self.read(); return` on finding "*/".
	self.offset += end + 2
	self.read()
	return
}

func (self *_parser) skipMultiLineCommentSlow() (hasLineTerminator bool) {
	self.read()
	for self.chr >= 0 {
		chr := self.chr
		if chr == '\r' || chr == '\n' || chr == '\u2028' || chr == '\u2029' {
			hasLineTerminator = true
			break
		}
		self.read()
		if chr == '*' && self.chr == '/' {
			self.read()
			return
		}
	}
	for self.chr >= 0 {
		chr := self.chr
		self.read()
		if chr == '*' && self.chr == '/' {
			self.read()
			return
		}
	}

	self.errorUnexpected(0, self.chr)
	return
}

func (self *_parser) skipWhiteSpaceCheckLineTerminator() bool {
	for {
		switch self.chr {
		case ' ', '\t', '\f', '\v', '\u00a0', '\ufeff':
			self.read()
			continue
		case '\r':
			if self._peek() == '\n' {
				self.read()
			}
			fallthrough
		case '\u2028', '\u2029', '\n':
			return true
		}
		if self.chr >= utf8.RuneSelf {
			if unicode.IsSpace(self.chr) {
				self.read()
				continue
			}
		}
		break
	}
	return false
}

func (self *_parser) skipWhiteSpace() {
	// Fast path: bulk-skip a run of plain ASCII spaces. Not \r/\n (the insertSemicolon early-return must see
	// line terminators one at a time) and not non-ASCII spaces (slow loop).
	switch self.chr {
	case ' ', '\t', '\f', '\v':
		i := self.offset
		for i < self.length {
			b := self.str[i]
			if b != ' ' && b != '\t' && b != '\f' && b != '\v' {
				break
			}
			i++
		}
		self.offset = i
		self.read()
	}
	for {
		switch self.chr {
		case ' ', '\t', '\f', '\v', '\u00a0', '\ufeff':
			self.read()
			continue
		case '\r':
			if self._peek() == '\n' {
				self.read()
			}
			fallthrough
		case '\u2028', '\u2029', '\n':
			if self.insertSemicolon {
				return
			}
			self.lineBreakSeen = true
			self.read()
			continue
		}
		if self.chr >= utf8.RuneSelf {
			if unicode.IsSpace(self.chr) {
				self.read()
				continue
			}
		}
		break
	}
}

func (self *_parser) scanMantissa(base int, allowSeparator bool) {
	for digitValue(self.chr) < base || (allowSeparator && self.chr == '_') {
		afterUnderscore := self.chr == '_'
		self.read()
		if afterUnderscore && !isDigit(self.chr, base) {
			at := self.idxOf(self.chrOffset)
			if self.chr == '_' {
				self.errorSpan(at, at+1, "Only one underscore is allowed as numeric separator")
			} else {
				self.errorSpan(at, at+1, "Numeric separators are not allowed at the end of numeric literals")
			}
		}
	}
}

func (self *_parser) scanEscape(quote rune) (int, bool) {

	var length, base uint32
	chr := self.chr
	switch chr {
	case '0', '1', '2', '3':
		//    Octal (ZeroToThree …): up to 3 digits (value <= 0o377).
		length, base = 3, 8
	case '4', '5', '6', '7':
		//    Octal (FourToSeven OctalDigit): at most 2 digits — `\400` is `\40` + literal '0'.
		length, base = 2, 8
	case 'a', 'b', 'f', 'n', 'r', 't', 'v', '\\', '"', '\'':
		self.read()
		return 1, false
	case '\r':
		self.read()
		if self.chr == '\n' {
			self.read()
			return 2, false
		}
		return 1, false
	case '\n':
		self.read()
		return 1, false
	case '\u2028', '\u2029':
		self.read()
		return 1, true
	case 'x':
		self.read()
		length, base = 2, 16
	case 'u':
		self.read()
		if self.chr == '{' {
			self.read()
			length, base = 0, 16
		} else {
			length, base = 4, 16
		}
	default:
		self.read() // Always make progress
	}

	if base > 0 {
		var value uint32
		if length > 0 {
			for ; length > 0 && self.chr != quote && self.chr >= 0; length-- {
				digit := uint32(digitValue(self.chr))
				if digit >= base {
					break
				}
				value = value*base + digit
				self.read()
			}
		} else {
			for self.chr != quote && self.chr >= 0 {
				if self.chr == '}' {
					self.read()
					break
				}
				digit := uint32(digitValue(self.chr))
				if digit >= base {
					break
				}
				// The accumulation stops at the maximum code point but the SCAN does not: a
				// `value < utf8.MaxRune` loop guard leaves `\u{10FFFF}`'s closing brace unconsumed, so
				// scanString counts it as one more character than parseStringLiteral produces and the
				// length assertion panics. An out-of-range code point is reported by
				// parseStringLiteral, which re-parses the same text.
				if value <= utf8.MaxRune {
					value = value*base + digit
				}
				self.read()
			}
		}
		chr = rune(value)
	}
	if chr >= utf8.RuneSelf {
		if chr > 0xFFFF {
			return 2, true
		}
		return 1, true
	}
	return 1, false
}

func (self *_parser) scanString(offset int, parse bool) (literal string, parsed unistring.String, err string) {
	// " ' /
	quote := rune(self.str[offset])
	length := 0
	isUnicode := false
	for self.chr != quote {
		chr := self.chr
		if chr == '\n' || chr == '\r' || chr < 0 {
			goto newline
		}
		if (quote == '/' || quote == -1) && (self.chr == '\u2028' || self.chr == '\u2029') {
			goto newline // a regular expression literal, in or out of a class, has no line terminator
		}
		self.read()
		if chr == '\\' {
			if self.chr == '\n' || self.chr == '\r' || self.chr == '\u2028' || self.chr == '\u2029' || self.chr < 0 {
				if quote == '/' || quote == -1 {
					goto newline
				}
				self.scanNewline()
			} else {
				l, u := self.scanEscape(quote)
				length += l
				if u {
					isUnicode = true
				}
			}
			continue
		} else if chr == '[' && quote == '/' {
			// Allow a slash (/) in a bracket character class ([...])
			quote = -1
		} else if chr == ']' && quote == -1 {
			quote = '/'
		}
		if chr >= utf8.RuneSelf {
			isUnicode = true
			if chr > 0xFFFF {
				length++
			}
		}
		length++
	}

	// " ' /
	self.read()
	literal = self.str[offset:self.chrOffset]
	if parse {
		parsed, err = parseStringLiteral(literal[1:len(literal)-1], length, isUnicode, false)
		if err != "" {
			self.escapeError(offset+1, literal[1:len(literal)-1])
		}
	}
	return

newline:
	// A string's ILLEGAL token ends before the line terminator, as V8's does.
	errStr := "String not terminated"
	if quote == '/' || quote == -1 {
		self.scanNewline()
		errStr = "Invalid regular expression: missing /"
		self.error(self.idxOf(offset), errStr)
	}
	return "", "", errStr
}

func (self *_parser) scanNewline() {
	if self.chr == '\u2028' || self.chr == '\u2029' {
		self.read()
		return
	}
	if self.chr == '\r' {
		self.read()
		if self.chr != '\n' {
			return
		}
	}
	self.read()
}

// templateEscape is a template segment's first escape that does not cook: V8's message and its
// extent in the source, as offsets.
type templateEscape struct {
	msg        string
	start, end int
}

func (self *_parser) parseTemplateCharacters() (literal string, parsed unistring.String, finished bool, bad templateEscape, err string) {
	offset := self.chrOffset
	var end int
	length := 0
	isUnicode := false
	hasCR := false
	for {
		chr := self.chr
		if chr < 0 {
			goto unterminated
		}
		self.read()
		if chr == '`' {
			finished = true
			end = self.chrOffset - 1
			break
		}
		if chr == '\\' {
			if self.chr == '\n' || self.chr == '\r' || self.chr == '\u2028' || self.chr == '\u2029' || self.chr < 0 {
				if self.chr == '\r' {
					hasCR = true
				}
				self.scanNewline()
			} else {
				l, u := self.scanEscape('`')
				length += l
				if u {
					isUnicode = true
				}
			}
			continue
		}
		if chr == '$' && self.chr == '{' {
			self.read()
			end = self.chrOffset - 2
			break
		}
		if chr >= utf8.RuneSelf {
			isUnicode = true
			if chr > 0xFFFF {
				length++
			}
		} else if chr == '\r' {
			hasCR = true
			if self.chr == '\n' {
				length--
			}
		}
		length++
	}
	literal = self.str[offset:end]
	if msg, s, e := badEscape(literal, true); msg != "" {
		bad = templateEscape{msg, offset + s, offset + e}
	}
	if hasCR {
		literal = normaliseCRLF(literal)
	}
	if bad.msg == "" {
		var perr string
		if parsed, perr = parseStringLiteral(literal, length, isUnicode, true); perr != "" {
			bad = templateEscape{perr, offset, offset}
		}
	}
	self.insertSemicolon = true
	return
unterminated:
	err = err_UnexpectedEndOfInput
	finished = true
	return
}

func normaliseCRLF(s string) string {
	var buf strings.Builder
	buf.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\r' {
			buf.WriteByte('\n')
			if i < len(s)-1 && s[i+1] == '\n' {
				i++
			}
		} else {
			buf.WriteByte(s[i])
		}
	}
	return buf.String()
}

func hex2decimal(chr byte) (value rune, ok bool) {
	{
		chr := rune(chr)
		switch {
		case '0' <= chr && chr <= '9':
			return chr - '0', true
		case 'a' <= chr && chr <= 'f':
			return chr - 'a' + 10, true
		case 'A' <= chr && chr <= 'F':
			return chr - 'A' + 10, true
		}
		return
	}
}

// numKind discriminates numLit's payload, a typed replacement for an `interface{}` return that
// heap-boxed every int64 outside Go's small-value cache and every float64.
type numKind uint8

const (
	numInt numKind = iota
	numFloat
	numBig
)

type numLit struct {
	kind numKind
	i    int64
	f    float64
	big  *big.Int
}

// parseNumberLiteral parses a NUMBER token's raw text. The order of the cases below matters:
//
//   - a 0x/0X/0o/0O/0b/0B-prefixed literal is tried as an integer FIRST — ParseInt's base-0
//     inference handles all three prefixes (and legacy octal via a bare leading zero) correctly,
//     including "0xE" (an integer: E is a hex digit, not an exponent marker).
//   - ParseInt failing with ErrRange on a HEX literal (too big for int64, e.g.
//     "0x8000000000000000") falls to manual hex-digit accumulation into a float64 — NOT to
//     ParseFloat, which requires a "p" exponent for hex float syntax and would reject this input
//     outright (a decimal literal too big for int64 has no such problem — plain decimal IS valid
//     float syntax, so it falls through to the ordinary ParseFloat call below instead).
//   - ParseFloat succeeding with ErrRange (e.g. "1e400") is not a parse failure: the literal is
//     valid, it just overflows to +/-Inf, which IS the correct value.
//   - a NonOctalDecimalIntegerLiteral ("08", "09" — invalid as octal, since 8/9 aren't octal
//     digits) fails ParseInt with ErrSyntax, not ErrRange, and needs no special case at all: it
//     falls straight through to ParseFloat, which accepts a leading-zero decimal literal fine.
func parseNumberLiteral(literal string) (numLit, error) {
	// A BigInt suffix invalidates both ParseInt and ParseFloat and needs an arbitrary-precision parse, so it
	// is checked first.
	if len(literal) > 1 && literal[len(literal)-1] == 'n' {
		base := literal[:len(literal)-1]
		if base[0] == '0' && len(base) > 1 && isDecimalDigit(rune(base[1])) {
			return numLit{}, errIllegalNumericLiteral
		}
		bigInt := new(big.Int)
		if _, ok := bigInt.SetString(base, 0); !ok {
			return numLit{}, errIllegalNumericLiteral
		}
		return numLit{kind: numBig, big: bigInt}, nil
	}

	if i, err := strconv.ParseInt(literal, 0, 64); err == nil {
		return numLit{kind: numInt, i: i}, nil
	} else if err.(*strconv.NumError).Err == strconv.ErrRange &&
		len(literal) > 2 && literal[0] == '0' && (literal[1] == 'x' || literal[1] == 'X') {
		var f float64
		for _, chr := range literal[2:] {
			digit := digitValue(chr)
			if digit >= 16 {
				return numLit{}, errIllegalNumericLiteral
			}
			f = f*16 + float64(digit)
		}
		return numLit{kind: numFloat, f: f}, nil
	}

	if f, err := value.ParseFloat(literal); err == nil || err.(*strconv.NumError).Err == strconv.ErrRange {
		return numLit{kind: numFloat, f: f}, nil
	}
	return numLit{}, errIllegalNumericLiteral
}

var errIllegalNumericLiteral = errors.New("Illegal numeric literal")

func parseStringLiteral(literal string, length int, unicode, strict bool) (unistring.String, string) {
	var sb strings.Builder
	var chars []uint16
	if unicode {
		chars = make([]uint16, 1, length+1)
		chars[0] = unistring.BOM
	} else {
		sb.Grow(length)
	}
	str := literal
	for len(str) > 0 {
		switch chr := str[0]; {
		// We do not explicitly handle the case of the quote
		// value, which can be: " ' /
		// This assumes we're already passed a partially well-formed literal
		case chr >= utf8.RuneSelf:
			// wtf8: a lone surrogate is one code unit spelled in three bytes. utf8.DecodeRuneInString
			// returned (RuneError, 1) for it, so the literal grew by THREE U+FFFD units where
			// scanString had counted one character — and the length assertion below then panicked
			// (recovered as "SyntaxError: parser: recovered panic: unexpected unicode length").
			chr, size := wtf8.DecodeRuneInString(str)
			if chr <= 0xFFFF {
				chars = append(chars, uint16(chr))
			} else {
				first, second := utf16.EncodeRune(chr)
				chars = append(chars, uint16(first), uint16(second))
			}
			str = str[size:]
			continue
		case chr != '\\':
			if unicode {
				chars = append(chars, uint16(chr))
			} else {
				sb.WriteByte(chr)
			}
			str = str[1:]
			continue
		}

		if len(str) <= 1 {
			panic("len(str) <= 1")
		}
		chr := str[1]
		var value rune
		if chr >= utf8.RuneSelf {
			str = str[1:]
			var size int
			value, size = utf8.DecodeRuneInString(str)
			str = str[size:] // \ + <character>
			if value == '\u2028' || value == '\u2029' {
				continue
			}
		} else {
			str = str[2:] // \<character>
			switch chr {
			case 'b':
				value = '\b'
			case 'f':
				value = '\f'
			case 'n':
				value = '\n'
			case 'r':
				value = '\r'
			case 't':
				value = '\t'
			case 'v':
				value = '\v'
			case 'x', 'u':
				size := 0
				switch chr {
				case 'x':
					size = 2
				case 'u':
					if str == "" || str[0] != '{' {
						size = 4
					}
				}
				if size > 0 {
					if len(str) < size {
						return "", fmt.Sprintf("invalid escape: \\%s: len(%q) != %d", string(chr), str, size)
					}
					for j := 0; j < size; j++ {
						decimal, ok := hex2decimal(str[j])
						if !ok {
							return "", fmt.Sprintf("invalid escape: \\%s: %q", string(chr), str[:size])
						}
						value = value<<4 | decimal
					}
				} else {
					str = str[1:]
					var val rune
					value = -1
					for ; size < len(str); size++ {
						if str[size] == '}' {
							if size == 0 {
								return "", fmt.Sprintf("invalid escape: \\%s", string(chr))
							}
							size++
							value = val
							break
						}
						decimal, ok := hex2decimal(str[size])
						if !ok {
							return "", fmt.Sprintf("invalid escape: \\%s: %q", string(chr), str[:size+1])
						}
						val = val<<4 | decimal
						if val > utf8.MaxRune {
							return "", fmt.Sprintf("undefined Unicode code-point: %q", str[:size+1])
						}
					}
					if value == -1 {
						return "", fmt.Sprintf("unterminated \\u{: %q", str)
					}
				}
				str = str[size:]
				if chr == 'x' {
					break
				}
				if value > utf8.MaxRune {
					panic("value > utf8.MaxRune")
				}
			case '0':
				if len(str) == 0 || '0' > str[0] || str[0] > '7' {
					value = 0
					break
				}
				fallthrough
			case '1', '2', '3', '4', '5', '6', '7':
				if strict {
					return "", "Octal escape sequences are not allowed in this context"
				}
				value = rune(chr) - '0'
				// A 3-digit octal escape is only ZeroToThree OctalDigit OctalDigit (value <= 0o377). When
				// the first digit is 4-7 (FourToSeven OctalDigit) at most 2 digits are consumed, so `\400`
				// is `\40` (space) followed by a literal '0', not U+0100.
				maxMore := 2
				if value >= 4 {
					maxMore = 1
				}
				j := 0
				for ; j < maxMore; j++ {
					if len(str) < j+1 {
						break
					}
					chr := str[j]
					if '0' > chr || chr > '7' {
						break
					}
					decimal := rune(str[j]) - '0'
					value = (value << 3) | decimal
				}
				str = str[j:]
			case '\\':
				value = '\\'
			case '\'', '"':
				value = rune(chr)
			case '\r':
				if len(str) > 0 {
					if str[0] == '\n' {
						str = str[1:]
					}
				}
				fallthrough
			case '\n':
				continue
			default:
				value = rune(chr)
			}
		}
		if unicode {
			if value <= 0xFFFF {
				chars = append(chars, uint16(value))
			} else {
				first, second := utf16.EncodeRune(value)
				chars = append(chars, uint16(first), uint16(second))
			}
		} else {
			if value >= utf8.RuneSelf {
				return "", "Unexpected unicode character"
			}
			sb.WriteByte(byte(value))
		}
	}

	if unicode {
		if len(chars) != length+1 {
			panic(fmt.Errorf("unexpected unicode length while parsing '%s'", literal))
		}
		return unistring.FromUtf16(chars), ""
	}
	if sb.Len() != length {
		panic(fmt.Errorf("unexpected length while parsing '%s'", literal))
	}
	return unistring.String(sb.String()), ""
}

func (self *_parser) scanNumericLiteral(decimalPoint bool) (token.Token, string) {

	offset := self.chrOffset
	tkn := token.NUMBER

	if decimalPoint {
		offset--
		self.scanMantissa(10, true)
	} else {
		if self.chr == '0' {
			self.read()
			base := 0
			switch self.chr {
			case 'x', 'X':
				base = 16
			case 'o', 'O':
				base = 8
			case 'b', 'B':
				base = 2
			case '.', 'e', 'E':
			default:
				if self.chr == '_' {
					at := self.idxOf(self.chrOffset)
					self.errorSpan(at, at+1, "Numeric separator can not be used after leading 0.")
					return token.ILLEGAL, self.str[offset:self.chrOffset]
				}
				// LegacyOctalLikeDecimalIntegerLiteral. Consume the octal-looking run first.
				self.scanMantissa(8, false)
				if !isDecimalDigit(self.chr) {
					// A genuine LegacyOctalIntegerLiteral (`0777`). B.1.1 gives it no fraction and
					// no ExponentPart, so `0777.5` and `0777e1` must stay SyntaxErrors: stop here
					// rather than falling into the shared fraction/exponent scan.
					goto end
				}
				// An 8 or 9 makes the whole run a NonOctalDecimalIntegerLiteral (`018` → 18), and
				// B.1.1 makes that a DecimalIntegerLiteral, so DecimalLiteral :: DecimalIntegerLiteral
				// `.` DecimalDigits_opt ExponentPart_opt applies to it too — `08.5` is 8.5 and `09e2`
				// is 900. Fall through to the fraction/exponent code below.
				self.scanMantissa(10, false)
				if self.chr == '_' { // V8 scans a NonOctalDecimalIntegerLiteral's digits with no separators
					at := self.idxOf(self.chrOffset)
					self.errorSpan(at, at+1, "Invalid or unexpected token")
					return token.ILLEGAL, self.str[offset:self.chrOffset]
				}
			}
			if base > 0 {
				self.read()
				if !isDigit(self.chr, base) {
					return token.ILLEGAL, self.str[offset:self.chrOffset]
				}
				self.scanMantissa(base, true)
				goto end
			}
		} else {
			self.scanMantissa(10, true)
		}
		if self.chr == '.' {
			self.read()
			self.scanMantissa(10, true)
		}
	}

	if self.chr == 'e' || self.chr == 'E' {
		self.read()
		if self.chr == '-' || self.chr == '+' {
			self.read()
		}
		if isDecimalDigit(self.chr) {
			self.read()
			self.scanMantissa(10, true)
		} else {
			return token.ILLEGAL, self.str[offset:self.chrOffset]
		}
	}
end:
	if self.chr == 'n' || self.chr == 'N' {
		self.read()
		return tkn, self.str[offset:self.chrOffset]
	}
	if isIdentifierStart(self.chr) || isDecimalDigit(self.chr) {
		return token.ILLEGAL, self.str[offset:self.chrOffset]
	}

	return tkn, self.str[offset:self.chrOffset]
}

// htmlComment skips an Annex B HTML-like comment (<!-- or -->, its opener n long, at idx) to the end
// of its line. A module has none: V8 reports it there, at the opener's last character, where the spec
// would read the characters as operators.
func (self *_parser) htmlComment(idx file.Idx, n int) {
	if self.isModule {
		at := idx + file.Idx(n-1)
		self.errorSpan(at, at+1, "HTML comments are not allowed in modules")
	}
	self.skipSingleLineComment()
}

const errUnicodeEscape = "Invalid Unicode escape sequence"

// escapeError reports V8's error for the first escape that does not scan in s, a string literal's
// text at offset off.
func (self *_parser) escapeError(off int, s string) {
	if msg, start, end := badEscape(s, false); msg != "" {
		self.errorSpan(self.idxOf(off+start), self.idxOf(off+end), msg)
	}
}

// badEscape finds the first escape in s that V8's scanner rejects, and the message and extent V8
// gives it: a short \x or \u escape over the escape as long as it should be, a \u{ with no digits or
// no closing brace at that character, a code point past U+10FFFF through the digit that overflows.
// A template's text (template) also rejects an octal escape, over its digits after the first (V8's
// octal_pos), and \8 and \9, at the backslash.
func badEscape(s string, template bool) (msg string, start, end int) {
	hexRun := func(i, n int) bool {
		for j := i; j < i+n; j++ {
			if j >= len(s) {
				return false
			}
			if _, ok := hex2decimal(s[j]); !ok {
				return false
			}
		}
		return true
	}
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		switch c := s[i+1]; {
		case c == 'x':
			if !hexRun(i+2, 2) {
				return "Invalid hexadecimal escape sequence", i, i + 4
			}
			i += 3
		case c == 'u':
			if i+2 < len(s) && s[i+2] == '{' {
				j, v := i+3, rune(0)
				for ; j < len(s); j++ {
					d, ok := hex2decimal(s[j])
					if !ok {
						break
					}
					if v = v<<4 | d; v > utf8.MaxRune {
						return "Undefined Unicode code-point", i, j + 1
					}
				}
				if j == i+3 || j >= len(s) || s[j] != '}' {
					return errUnicodeEscape, j, j + 1
				}
				i = j
			} else {
				if !hexRun(i+2, 4) {
					return errUnicodeEscape, i, i + 6
				}
				i += 5
			}
		case template && c >= '0' && c <= '7':
			j, v := i+2, int(c-'0')
			for ; j < len(s) && j < i+4 && s[j] >= '0' && s[j] <= '7' && v*8+int(s[j]-'0') < 256; j++ {
				v = v*8 + int(s[j]-'0')
			}
			if c != '0' || j > i+2 || j < len(s) && (s[j] == '8' || s[j] == '9') {
				return "Octal escape sequences are not allowed in template strings.", i + 1, j - 1
			}
			i++
		case template && (c == '8' || c == '9'):
			return "\\8 and \\9 are not allowed in template strings.", i, i + 1
		default:
			i++
		}
	}
	return "", 0, 0
}
