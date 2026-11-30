package parser

import (
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/py/pytok"
	"github.com/samyfodil/warp/internal/unicodedb"
)

type tokKind uint8

const (
	tEOF tokKind = iota
	tNewline
	tIndent
	tDedent
	tName
	tInt
	tFloat
	tStr
	tFStr  // an f-string: fs is its tokens, src the source they index, raw marks an rf-string
	tBytes // a bytes literal: text is the bytes
	tImag  // an imaginary literal: f is its value
	tOp
	tError       // where the tokenizer stopped: err is its error, which the parser raises on reaching it
	tTypeComment // a `# type:` comment, its text the type (PyCF_TYPE_COMMENTS)
	tFMid        // an f-string's literal text or end, inside a replacement field: it matches nothing
)

type token struct {
	kind tokKind
	err  *SyntaxError
	// plain marks an async or await the tokenizer gave as a NAME, an identifier under the async
	// hacks of a _feature_version before 3.7.
	plain bool
	level int // the brackets open around the token
	// warn is the warning a string literal's first invalid escape gives when the parser reaches it.
	warn string
	text string // the name, the operator, the decoded string
	line Pos
	col  int // 1-based character offset of the token's start in its line
	// endCol is the 1-based character offset after it, -1 when it spans lines or is synthetic;
	// placeless marks a token the tokenizer gave no place (col_offset -1), the end of the input.
	endCol    int
	placeless bool
	// off and end are the byte offsets of the token's first byte and of the byte after it.
	off, end int
	u        bool // a u-prefixed string
	i        int64
	big      *big.Int
	f        float64
	raw      bool
	fs       []ftok
	src      string
}

// ftok is a token of CPython's tokenizer (pytok) inside an f-string, FSTRING_START to FSTRING_END:
// start and end index the source, meta is the debug text set_fstring_expr gives a field's '!', ':'
// or '}', tok the parser's token.
type ftok struct {
	typ        int
	start, end int
	line       Pos
	meta       string
	hasMeta    bool
	tok        token
}

func (f ftok) op(s string) bool { return f.tok.kind == tOp && f.tok.text == s }

// SyntaxError is a parse failure at a line and, when known, a 1-based character offset in it.
type SyntaxError struct {
	// Type is the SyntaxError subclass raised: "" for SyntaxError itself, IndentationError or TabError.
	Type string
	Line Pos
	Col  int
	Msg  string
	// Where is the range at fault when Col is not known: in the source, or for a tree built from
	// node objects its own column offsets plus one.
	Where *Span
	// Compile marks an error of CPython's compiler or symtable, whose text is only ever the file's.
	Compile bool
	// EndLine and EndCol end the range when pegen gives one (EndCol -1 when it gives a line only);
	// Text, when HasText, is the line pegen shows, decoded with replacement.
	EndLine Pos
	EndCol  int
	Text    string
	HasText bool
	// Exact marks columns pegen gave, which stand even when zero.
	Exact bool
	// Decode, when set, is raised as the UnicodeDecodeError it is: an f-string literal part's.
	Decode *pytok.DecodeError
	// Cause, when set, is the exception a warning raised, which stands instead.
	Cause error
	// escape is the unicode-escape codec's error a bad escape is, which a format spec raises as it is.
	escape *pytok.DecodeError
	// hard marks a tokenizer error that came with an exception, unclosed one at the end of the input
	// inside a bracket: what _PyPegen_tokenize_full_source_to_check_for_errors puts first.
	hard, unclosed bool
	// Incomplete marks interactive input that ran out mid-statement: the REPL reads another line.
	Incomplete bool
}

func (e *SyntaxError) Error() string { return fmt.Sprintf("line %d: SyntaxError: %s", e.Line, e.Msg) }

type lexer struct {
	src  string
	pos  int
	line Pos
	// interactive is REPL input: running out inside a bracket, string or continuation, or inside a
	// block before a blank line, asks for more.
	interactive bool
	toks        []token
	start       int    // where the token being scanned starts
	body        int    // where the string literal being decoded starts, after its quotes
	tokEnd      int    // where the literal being decoded ends, for its errors (0 when not known)
	badEscape   string // the warning of the literal's first invalid escape
	tk          *pytok.Tok
	closeQ      string
	opts        Options
	// colOff is the last position colAt counted to, colN the characters before it in its line.
	colOff, colN int
}

// bodyEnd is where the string literal being decoded ends: its closing quotes, or the line's end.
func (lx *lexer) bodyEnd() int {
	if lx.closeQ == "" {
		return len(lx.src)
	}
	if i := strings.Index(lx.src[lx.pos:], lx.closeQ); i >= 0 {
		return lx.pos + i
	}
	if i := strings.IndexByte(lx.src[lx.pos:], '\n'); i >= 0 {
		return lx.pos + i
	}
	return len(lx.src)
}

// escapeFail is the SyntaxError a string literal's bad escape raises, at the literal.
func (lx *lexer) escapeFail(from, to int, why string) {
	defer func() {
		se := recover().(*SyntaxError)
		se.escape = &pytok.DecodeError{Encoding: "unicodeescape", Object: []byte(lx.src[lx.body:]), Start: from, End: to + 1, Reason: why}
		panic(se)
	}()
	lx.decodeFail("(unicode error) 'unicodeescape' codec can't decode bytes in position %d-%d: %s", from, to, why)
}

func isHexDigit(c byte) bool { return c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'f' }

// decodeFail is a literal's decoding error, reported at the literal's start; without a line (an
// f-string's text, through unescape) the caller places it.
func (lx *lexer) decodeFail(format string, args ...any) {
	if lx.tokEnd > lx.start {
		lx.rangeFail(lx.start, lx.tokEnd, fmt.Sprintf(format, args...))
	}
	var line Pos
	if lx.line > 0 {
		line = lx.line - Pos(strings.Count(lx.src[lx.start:lx.pos], "\n"))
	}
	panic(&SyntaxError{Line: line, Col: lx.colAt(lx.start), Msg: fmt.Sprintf(format, args...)})
}

// TranslateNewlines is translate_newlines for compile()'s input: "\r\n" and a lone "\r" are "\n".
func TranslateNewlines(src string) string {
	if strings.IndexByte(src, '\r') < 0 {
		return src
	}
	return strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
}

// colAt is the 1-based character offset of source position p in its line. It counts on from the
// last position asked for, which a long line's tokens would otherwise make quadratic.
func (lx *lexer) colAt(p int) int {
	if p < lx.colOff || strings.IndexByte(lx.src[lx.colOff:p], '\n') >= 0 {
		lx.colOff, lx.colN = strings.LastIndexByte(lx.src[:p], '\n')+1, 0
	}
	lx.colN += utf8.RuneCountInString(lx.src[lx.colOff:p])
	lx.colOff = p
	return lx.colN + 1
}

// failAt raises a SyntaxError at source position p of line.
func (lx *lexer) failAt(line Pos, p int, format string, a ...any) {
	panic(&SyntaxError{Line: line, Col: lx.colAt(min(p, len(lx.src))), Msg: fmt.Sprintf(format, a...)})
}

// unterminated is the SyntaxError of a string literal that never closes, at its start; interactive
// input that ends inside a triple-quoted one asks for more.
func (lx *lexer) unterminated(triple, f bool, line Pos, start int) {
	if triple && lx.interactive {
		lx.incomplete()
	}
	kind := "string"
	if f {
		kind = "f-string"
	}
	if triple {
		kind = "triple-quoted " + kind
	}
	lx.failAt(line, start, "unterminated %s literal (detected at line %d)", kind, lx.line)
}

// incomplete stops interactive input that ran out mid-statement.
func (lx *lexer) incomplete() {
	panic(&SyntaxError{Line: lx.line, Col: lx.colAt(len(lx.src)), Msg: "incomplete input", Incomplete: true})
}

// endsWithBlankLine reports whether src's last line is empty or blank, which ends an interactive
// block.
func endsWithBlankLine(src string) bool {
	if !strings.HasSuffix(src, "\n") {
		return false
	}
	body := src[:len(src)-1]
	return strings.TrimLeft(body[strings.LastIndexByte(body, '\n')+1:], " \t\f\r") == ""
}

// fail is a tokenizer error at the current position, a range of no width as _syntaxerror_range
// gives one.
func (lx *lexer) fail(format string, a ...any) {
	col := lx.colAt(min(lx.pos, len(lx.src)))
	panic(&SyntaxError{Line: lx.line, Col: col, EndLine: lx.line, EndCol: col, Msg: fmt.Sprintf(format, a...)})
}

func (lx *lexer) emit(t token) {
	t.line = lx.line
	t.col = lx.colAt(min(lx.start, len(lx.src)))
	t.off, t.end = min(lx.start, len(lx.src)), min(lx.pos, len(lx.src))
	t.endCol = -1
	if s := lx.src[t.off:t.end]; s != "" && strings.IndexByte(s, '\n') < 0 {
		t.endCol = t.col + utf8.RuneCountInString(s)
	}
	lx.toks = append(lx.toks, t)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (lx *lexer) str(prefix string) {
	bytes := strings.Contains(prefix, "b")
	raw := strings.Contains(prefix, "r")
	startLine, startPos := lx.line, lx.start
	q := lx.src[lx.pos]
	triple := strings.HasPrefix(lx.src[lx.pos:], strings.Repeat(string(q), 3))
	if triple {
		lx.pos += 3
		lx.closeQ = strings.Repeat(string(q), 3)
	} else {
		lx.pos++
		lx.closeQ = string(q)
	}
	lx.body = lx.pos
	lx.badEscape = ""
	if end := lx.literalEnd(q, triple); end >= 0 {
		// parsestr's checks of the whole literal, before its escapes are decoded.
		body, tokEnd := lx.src[lx.body:end], end+len(lx.closeQ)
		if bytes {
			for i := 0; i < len(body); i++ {
				if body[i] >= utf8.RuneSelf {
					lx.rangeFail(startPos, tokEnd, "bytes can only contain ASCII literal characters")
				}
			}
		} else if e := literalUTF8(body, raw || !strings.Contains(body, "\\")); e != nil {
			lx.rangeFail(startPos, tokEnd, "(unicode error) "+decodeMsg(e))
		}
	}
	var sb strings.Builder
	for {
		if lx.pos >= len(lx.src) {
			lx.unterminated(triple, false, startLine, startPos)
		}
		c := lx.src[lx.pos]
		if c == q && (!triple || strings.HasPrefix(lx.src[lx.pos:], strings.Repeat(string(q), 3))) {
			if triple {
				lx.pos += 3
			} else {
				lx.pos++
			}
			break
		}
		if c == '\n' {
			if !triple {
				lx.unterminated(false, false, startLine, startPos)
			}
			lx.line++
		}
		if c == '\\' && lx.pos+1 < len(lx.src) {
			if raw {
				sb.WriteByte(c)
				sb.WriteByte(lx.src[lx.pos+1])
				if lx.src[lx.pos+1] == '\n' {
					lx.line++
				}
				lx.pos += 2
				continue
			}
			lx.pos++
			lx.escape(&sb, bytes)
			continue
		}
		sb.WriteByte(c)
		lx.pos++
	}
	if bytes {
		lx.emit(token{kind: tBytes, text: sb.String(), warn: lx.badEscape})
		return
	}
	lx.emit(token{kind: tStr, text: sb.String(), u: strings.Contains(prefix, "u"), warn: lx.badEscape})
}

// literalEnd is where the closing quotes of the literal whose body starts at lx.pos are, -1 when it
// is not terminated.
func (lx *lexer) literalEnd(q byte, triple bool) int {
	src := lx.src
	for i := lx.pos; i < len(src); i++ {
		switch c := src[i]; {
		case c == '\\':
			i++
		case c == q && (!triple || strings.HasPrefix(src[i:], lx.closeQ)):
			return i
		case c == '\n' && !triple:
			return -1
		}
	}
	return -1
}

// literalUTF8 is the error decoding a string literal's body as UTF-8: the whole of it (whole, as
// PyUnicode_DecodeUTF8 decodes a raw or escape-free body), else each run of non-ASCII bytes on its
// own (decode_unicode_with_escapes), positions counted from the run.
func literalUTF8(body string, whole bool) *pytok.DecodeError {
	if whole {
		return pytok.StrictUTF8([]byte(body))
	}
	for i := 0; i < len(body); i++ {
		if body[i] < utf8.RuneSelf {
			continue
		}
		j := i
		for j < len(body) && body[j] >= utf8.RuneSelf {
			j++
		}
		if e := pytok.StrictUTF8([]byte(body[i:j])); e != nil {
			return e
		}
		i = j
	}
	return nil
}

// decodeMsg is str() of the UnicodeDecodeError e.
func decodeMsg(e *pytok.DecodeError) string {
	if e.End-e.Start == 1 {
		return fmt.Sprintf("'utf-8' codec can't decode byte 0x%02x in position %d: %s", e.Object[e.Start], e.Start, e.Reason)
	}
	return fmt.Sprintf("'utf-8' codec can't decode bytes in position %d-%d: %s", e.Start, e.End-1, e.Reason)
}

// rangeFail is a SyntaxError pegen raises over bytes start to end of the source (end -1 for a start
// only), placed as _PyPegen_raise_error_known_location places it: the text is the start line, the
// whole line when the range ends on it, decoded with replacement, and both columns are byte offsets
// counted in characters of that text.
func (lx *lexer) rangeFail(start, end int, msg string) {
	src := lx.src
	ls := strings.LastIndexByte(src[:start], '\n') + 1
	le := len(src)
	if i := strings.IndexByte(src[start:], '\n'); i >= 0 {
		le = start + i
	}
	line := Pos(1 + strings.Count(src[:start], "\n"))
	se := &SyntaxError{Line: line, Msg: msg, EndLine: line, EndCol: -1, HasText: true}
	text := src[ls:le]
	if end < 0 || end <= le {
		if le < len(src) {
			text = src[ls : le+1]
		}
	}
	re := []byte(pytok.DecodeReplace([]byte(text)))
	se.Text = string(re)
	se.Col = pytok.CharOffset(re, start-ls+1)
	if end >= 0 {
		els := strings.LastIndexByte(src[:end], '\n') + 1
		se.EndLine = Pos(1 + strings.Count(src[:end], "\n"))
		se.EndCol = pytok.CharOffset(re, end-els+1)
	}
	panic(se)
}

// unescape decodes a string literal's backslash escapes in s.
func unescape(s string) string {
	out, _ := unescapeWarn(s)
	return out
}

// unescapeWarn is unescape and the warning of s's first invalid escape.
func unescapeWarn(s string) (string, string) {
	lx := &lexer{src: s}
	var sb strings.Builder
	for lx.pos < len(s) {
		if c := s[lx.pos]; c == '\\' && lx.pos+1 < len(s) {
			lx.pos++
			lx.escape(&sb, false)
			continue
		}
		sb.WriteByte(s[lx.pos])
		lx.pos++
	}
	return sb.String(), lx.badEscape
}

func (lx *lexer) escape(sb *strings.Builder, bytes bool) {
	c := lx.src[lx.pos]
	lx.pos++
	if bytes && (c == 'u' || c == 'U' || c == 'N') {
		lx.invalidEscape(c)
		sb.WriteByte('\\')
		sb.WriteByte(c)
		return
	}
	if c == 'N' {
		// \N{name}: a character by its name or alias. A failure is the unicode-escape codec's,
		// its byte positions counted from the start of the literal's body.
		at := lx.pos - 2 - lx.body
		end := strings.IndexByte(lx.src[lx.pos:], '}')
		if lx.pos >= len(lx.src) || lx.src[lx.pos] != '{' || end < 2 {
			lx.escapeFail(at, lx.bodyEnd()-1-lx.body, "malformed \\N character escape")
		}
		name := lx.src[lx.pos+1 : lx.pos+end]
		ch, ok := unicodedb.Lookup(name, true, false)
		if !ok {
			lx.escapeFail(at, lx.pos+end-lx.body, "unknown Unicode character name")
		}
		sb.WriteString(ch)
		lx.pos += end + 1
		return
	}
	put := func(v rune) {
		switch {
		case bytes:
			sb.WriteByte(byte(v))
		case v >= 0xd800 && v <= 0xdfff:
			// A lone surrogate is a str's code point too, held in the 3-byte form (docs/56 §7.50).
			sb.Write([]byte{0xed, 0x80 | byte(v>>6&0x3f), 0x80 | byte(v&0x3f)})
		default:
			sb.WriteRune(v)
		}
	}
	// A \x, \u or \U escape short of its digits, or past the last code point, is the decoder's
	// error, at byte positions in the literal's body.
	hex := func(n int, form string) {
		at := lx.pos - 2 - lx.body
		k := 0
		for k < n && lx.pos+k < len(lx.src) && isHexDigit(lx.src[lx.pos+k]) {
			k++
		}
		if k < n {
			if bytes {
				lx.decodeFail("(value error) invalid \\x escape at position %d", at)
			}
			lx.escapeFail(at, lx.pos+k-lx.body-1, "truncated \\"+form+" escape")
		}
		v, _ := strconv.ParseUint(lx.src[lx.pos:lx.pos+n], 16, 32)
		lx.pos += n
		if v > utf8.MaxRune {
			lx.escapeFail(at, lx.pos-lx.body-1, "illegal Unicode character")
		}
		put(rune(v))
	}
	switch c {
	case '\n':
		lx.line++
	case '\\', '\'', '"':
		sb.WriteByte(c)
	case 'n':
		sb.WriteByte('\n')
	case 't':
		sb.WriteByte('\t')
	case 'r':
		sb.WriteByte('\r')
	case 'a':
		sb.WriteByte('\a')
	case 'b':
		sb.WriteByte('\b')
	case 'f':
		sb.WriteByte('\f')
	case 'v':
		sb.WriteByte('\v')
	case 'x':
		hex(2, "xXX")
	case 'u':
		hex(4, "uXXXX")
	case 'U':
		hex(8, "UXXXXXXXX")
	case '0', '1', '2', '3', '4', '5', '6', '7':
		v, from := int(c-'0'), lx.pos-1
		for i := 0; i < 2 && lx.pos < len(lx.src) && lx.src[lx.pos] >= '0' && lx.src[lx.pos] <= '7'; i++ {
			v = v*8 + int(lx.src[lx.pos]-'0')
			lx.pos++
		}
		if v > 0o377 && lx.badEscape == "" {
			lx.badEscape = "invalid octal escape sequence '\\" + lx.src[from:lx.pos] + "'"
		}
		put(rune(v))
	default:
		lx.invalidEscape(c)
		sb.WriteByte('\\')
		sb.WriteByte(c)
	}
}

// invalidEscape notes a literal's first invalid escape, \c, for warn_invalid_escape_sequence; a
// backslash before a non-ASCII character is a plain backslash (decode_unicode_with_escapes).
func (lx *lexer) invalidEscape(c byte) {
	if lx.badEscape == "" && c < utf8.RuneSelf {
		lx.badEscape = "invalid escape sequence '\\" + string(rune(c)) + "'"
	}
}
