package pytok

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/unicodedb"
)

// The tokenizer's done codes (Include/errcode.h).
const (
	EOK             = 10
	EEOF            = 11
	EINTR           = 12
	ETOKEN          = 13
	ESYNTAX         = 14
	ENOMEM          = 15
	EDONE           = 16
	EERROR          = 17
	ETABSPACE       = 18
	EOVERFLOW       = 19
	ETOODEEP        = 20
	EDEDENT         = 21
	EDECODE         = 22
	EEOFS           = 23
	EEOLS           = 24
	ELINECONT       = 25
	EBADSINGLE      = 27
	EINTERACTSTOP   = 28
	ECOLUMNOVERFLOW = 29
)

const (
	maxIndent       = 100
	maxLevel        = 200
	maxFstringLevel = 150
	maxExprNesting  = 3
	tabSize         = 8
	altTabSize      = 1
	eof             = -1
)

const (
	regularMode = iota
	fstringMode
)

const typeCommentPrefix = "# type: "

// A mode is one entry of the f-string mode stack (tokenizer_mode).
type mode struct {
	kind                int
	curlyDepth          int
	curlyExprStartDepth int
	quote               byte
	quoteSize           int
	raw                 bool
	start               int
	multiLineStart      int
	lineStart           int
	lastExpr            []byte
	hasLastExpr         bool
	lastExprEnd         int
	debug               bool
}

// A Token is struct token: its type comes back from Get, its text is Tok.Text(token).
type Token struct {
	Level                                      int
	Lineno, ColOffset, EndLineno, EndColOffset int
	Start, End                                 int // byte offsets into the buffer, -1 for none
	Metadata                                   string
	HasMetadata                                bool
}

// SyntaxError is the SyntaxError (or IndentationError, TabError) the tokenizer raised: with a
// location when Lineno > 0, as PyErr_SetObject(SyntaxError, (msg, (filename, lineno, offset, text,
// end_lineno, end_offset))) builds it.
type SyntaxError struct {
	Type                 string
	Msg                  string
	Filename             string
	Lineno, Offset       int
	Text                 string
	EndLineno, EndOffset int
	HasLocation, HasEnd  bool
}

func (e *SyntaxError) Error() string { return e.Type + ": " + e.Msg }

// DecodeError is the UnicodeDecodeError of a strict UTF-8 decode of Object.
type DecodeError struct {
	Encoding   string // "" is utf-8
	Object     []byte
	Start, End int
	Reason     string
}

func (e *DecodeError) Error() string { return "UnicodeDecodeError: " + e.Reason }

// Tok is struct tok_state, its pointers kept as offsets into data. In readline mode data holds the
// lines read since the buffer was last reset and ends where C's NUL terminator stands; in string
// mode it is the whole input.
type Tok struct {
	data              []byte
	buf               int
	cur, inp          int
	start             int
	lineStart         int
	multiLineStart    int
	done              int
	tabsize           int
	indent            int
	indstack          [maxIndent]int
	altindstack       [maxIndent]int
	atbol             bool
	pendin            int
	lineno            int
	firstLineno       int
	startingColOffset int
	colOffset         int
	level             int
	parenstack        [maxLevel]byte
	parenlinenostack  [maxLevel]int
	parencolstack     [maxLevel]int
	decodingErred     bool
	encoding          string
	hasEncoding       bool
	contLine          bool
	TypeComments      bool
	AsyncHacks        bool
	asyncDef          bool
	asyncDefIndent    int
	asyncDefNL        bool
	ReportWarnings    bool
	modes             []mode
	ExtraTokens       bool
	commentNewline    bool
	implicitNewline   bool
	readlineMode      bool

	Filename string
	// Readline gives the next line as UTF-8, io.EOF at the end (the readline() raising
	// StopIteration), or the exception readline() raised.
	Readline func() ([]byte, error)
	// Warn is PyErr_WarnExplicitObject(category, msg, filename, lineno): the exception when the
	// warning raised one, and whether that exception is of category.
	Warn func(category, msg string, lineno int) (isCategory bool, err error)
	// Err is the exception a token that came back ERRORTOKEN raised, nil when the done code alone
	// says what happened.
	Err error
}

func newTok() *Tok {
	return &Tok{
		start: -1, lineStart: -1, multiLineStart: -1, done: EOK, tabsize: tabSize, atbol: true,
		startingColOffset: -1, colOffset: -1, ReportWarnings: true,
		modes: []mode{{kind: regularMode, lastExprEnd: -1}},
	}
}

// FromReadline is _PyTokenizer_FromReadline: lines from readline, decoded by the caller from
// encoding when hasEncoding.
func FromReadline(readline func() ([]byte, error), encoding string, hasEncoding bool) *Tok {
	t := newTok()
	t.readlineMode = true
	t.encoding, t.hasEncoding = encoding, hasEncoding
	t.Readline = readline
	return t
}

// FromUTF8 is _PyTokenizer_FromUTF8: src already UTF-8, its newlines translated.
func FromUTF8(src []byte, execInput, preserveCRLF bool) *Tok {
	t := newTok()
	t.data = translateNewlines(src, execInput, preserveCRLF)
	t.encoding, t.hasEncoding = "utf-8", true
	return t
}

// translateNewlines is translate_newlines: \r\n and \r become \n unless preserveCRLF, and exec input
// ends with a newline. The input is a C string: it ends at its first NUL.
func translateNewlines(s []byte, execInput, preserveCRLF bool) []byte {
	if i := bytes.IndexByte(s, 0); i >= 0 {
		s = s[:i]
	}
	out := make([]byte, 0, len(s)+1)
	skipNextLF := false
	var c byte
	for i := 0; i < len(s); i++ {
		c = s[i]
		if skipNextLF {
			skipNextLF = false
			if c == '\n' {
				i++
				if i == len(s) {
					break
				}
				c = s[i]
			}
		}
		if !preserveCRLF && c == '\r' {
			skipNextLF = true
			c = '\n'
		}
		out = append(out, c)
	}
	if execInput && c != '\n' && c != 0 {
		out = append(out, '\n')
	}
	return out
}

func (t *Tok) mode() *mode { return &t.modes[len(t.modes)-1] }

func (t *Tok) insideFstring() bool { return len(t.modes) > 1 }

func insideFstringExpr(m *mode) bool { return m.curlyExprStartDepth >= 0 }

// at is the byte at offset i, NUL past the data (C's terminator).
func (t *Tok) at(i int) int {
	if i < len(t.data) {
		return int(t.data[i])
	}
	return 0
}

// cstrlen is strlen from offset i.
func (t *Tok) cstrlen(i int) int {
	if i >= len(t.data) {
		return 0
	}
	if j := bytes.IndexByte(t.data[i:], 0); j >= 0 {
		return j
	}
	return len(t.data) - i
}

// Text is a token's bytes.
func (t *Tok) Text(tok *Token) []byte {
	if tok.Start < 0 || tok.End < 0 {
		return nil
	}
	return t.data[tok.Start:tok.End]
}

// Encoding is the source encoding, false when there is none (readline gives str).
func (t *Tok) Encoding() (string, bool) { return t.encoding, t.hasEncoding }

// Done is the done code.
func (t *Tok) Done() int { return t.done }

// Unclosed is the innermost open bracket, its line and its byte column, false when none is open:
// the bracket a parser names when the input ends inside it.
func (t *Tok) Unclosed() (c byte, lineno, col int, ok bool) {
	if t.level == 0 {
		return 0, 0, 0, false
	}
	return t.parenstack[t.level-1], t.parenlinenostack[t.level-1], t.parencolstack[t.level-1], true
}

// Lineno and FirstLineno are the current line and the first line of the current string literal.
func (t *Tok) Lineno() int      { return t.lineno }
func (t *Tok) FirstLineno() int { return t.firstLineno }

// ImplicitNewline says the current line got a newline the input lacked.
func (t *Tok) ImplicitNewline() bool { return t.implicitNewline }

// LineStart and MultiLineStart are the offsets of the current line and of the first line of the
// current string literal; Inp is the end of the data read; Buf is the buffer's start.
func (t *Tok) LineStart() int      { return t.lineStart }
func (t *Tok) MultiLineStart() int { return t.multiLineStart }
func (t *Tok) Inp() int            { return t.inp }
func (t *Tok) Buf() int            { return t.buf }

// Cur is the offset the tokenizer has read to (tok->cur).
func (t *Tok) Cur() int { return t.cur }

// Data is the input in string mode, its newlines translated.
func (t *Tok) Data() []byte { return t.data }

// StartByte is the first byte of the current token (tok->start[0]).
func (t *Tok) StartByte() int { return t.at(t.start) }

// Slice is the data between two offsets.
func (t *Tok) Slice(from, to int) []byte { return t.data[from:to] }

// CStr is the data from offset i to the terminator.
func (t *Tok) CStr(i int) []byte { return t.data[i : i+t.cstrlen(i)] }

func (t *Tok) errorRet() {
	t.decodingErred = true
	t.data = nil
	t.buf, t.cur, t.inp = 0, 0, 0
	t.start = -1
	t.done = EDECODE
}

func (t *Tok) readlineString() bool {
	line, err := t.Readline()
	if err == io.EOF {
		return true
	}
	if err != nil {
		t.errorRet()
		t.Err = err
		return false
	}
	t.data = append(t.data[:t.inp], line...)
	t.inp += len(line)
	t.lineStart = t.cur
	return true
}

func (t *Tok) underflowString() bool {
	end := -1
	if j := bytes.IndexByte(t.data[t.inp:], '\n'); j >= 0 {
		end = t.inp + j + 1
	} else {
		end = len(t.data)
		if end == t.inp {
			t.done = EEOF
			return false
		}
	}
	if t.start < 0 {
		t.buf = t.cur
	}
	t.lineStart = t.cur
	t.lineno++
	t.colOffset = 0
	t.inp = end
	return true
}

func (t *Tok) underflowReadline() bool {
	if t.start < 0 && !t.insideFstring() {
		t.cur, t.inp = t.buf, t.buf
		t.data = t.data[:t.buf]
	}
	if !t.readlineString() {
		return false
	}
	if t.inp == t.cur {
		t.done = EEOF
		return false
	}
	t.implicitNewline = false
	if t.data[t.inp-1] != '\n' {
		t.data = append(t.data, '\n')
		t.inp++
		t.implicitNewline = true
	}
	if len(t.modes) > 1 && !t.updateFstringExpr(0) {
		return false
	}
	t.lineno++
	t.colOffset = 0
	if !t.hasEncoding && !t.ensureUTF8(t.cur) {
		t.errorRet()
		return false
	}
	return t.done == EOK
}

// validUTF8 is valid_utf8: the length of the sequence at s, 0 when it is not UTF-8.
func validUTF8(s []byte) int {
	at := func(i int) byte {
		if i < len(s) {
			return s[i]
		}
		return 0
	}
	c := at(0)
	expected := 0
	switch {
	case c < 0x80:
		return 1
	case c < 0xE0:
		if c < 0xC2 {
			return 0
		}
		expected = 1
	case c < 0xF0:
		if c == 0xE0 && at(1) < 0xA0 || c == 0xED && at(1) >= 0xA0 {
			return 0
		}
		expected = 2
	case c < 0xF5:
		if at(1) < 0x90 && c == 0xF0 || at(1) >= 0x90 && c == 0xF4 {
			return 0
		}
		expected = 3
	default:
		return 0
	}
	for i := expected; i > 0; i-- {
		if b := at(i); b < 0x80 || b >= 0xC0 {
			return 0
		}
	}
	return expected + 1
}

func (t *Tok) ensureUTF8(i int) bool {
	line := t.CStr(i)
	for k := 0; k < len(line); {
		n := validUTF8(line[k:])
		if n == 0 {
			t.Err = &SyntaxError{Type: "SyntaxError", Msg: fmt.Sprintf("Non-UTF-8 code starting with '\\x%.2x' in file %s on line %d, but no encoding declared; see https://peps.python.org/pep-0263/ for details", line[k], t.Filename, t.lineno)}
			return false
		}
		k += n
	}
	return true
}

func (t *Tok) nextc() int {
	for {
		if t.cur != t.inp {
			if uint32(int32(t.colOffset)) >= math.MaxInt32 {
				t.done = ECOLUMNOVERFLOW
				return eof
			}
			t.colOffset++
			c := t.data[t.cur]
			t.cur++
			return int(c)
		}
		if t.done != EOK {
			return eof
		}
		var rc bool
		if t.readlineMode {
			rc = t.underflowReadline()
		} else {
			rc = t.underflowString()
		}
		if !rc {
			t.cur = t.inp
			return eof
		}
		t.lineStart = t.cur
		if bytes.IndexByte(t.data[t.lineStart:t.inp], 0) >= 0 {
			t.syntaxError("source code cannot contain null bytes")
			t.cur = t.inp
			return eof
		}
	}
}

// backup is tok_backup. CPython aborts (Py_FatalError) on a broken invariant; here it ends the
// tokenization with an error instead.
func (t *Tok) backup(c int) {
	if c == eof {
		return
	}
	t.cur--
	switch {
	case t.cur < t.buf:
		t.Err, t.done = errors.New("tokenizer beginning of buffer"), EERROR
		t.cur = t.buf
	case int(t.data[t.cur]) != c:
		t.Err, t.done = errors.New("tok_backup: wrong character"), EERROR
	}
	t.colOffset--
}

func (t *Tok) syntaxErrorRange(colOffset, endColOffset int, msg string) int {
	if t.done == EERROR {
		return ERRORTOKEN
	}
	errtext := DecodeReplace(t.data[t.lineStart:t.cur])
	if colOffset == -1 {
		colOffset = utf8.RuneCountInString(errtext)
	}
	if endColOffset == -1 {
		endColOffset = colOffset
	}
	line := t.CStr(t.lineStart)
	lineLen := len(line)
	if j := bytes.IndexByte(line, '\n'); j >= 0 {
		lineLen = j
	}
	if lineLen != t.cur-t.lineStart {
		errtext = DecodeReplace(t.data[t.lineStart : t.lineStart+lineLen])
	}
	t.Err = &SyntaxError{Type: "SyntaxError", Msg: msg, Filename: t.Filename, Lineno: t.lineno, Offset: colOffset, Text: errtext,
		EndLineno: t.lineno, EndOffset: endColOffset, HasLocation: true, HasEnd: true}
	t.done = EERROR
	return ERRORTOKEN
}

func (t *Tok) syntaxError(format string, a ...any) int {
	return t.syntaxErrorRange(-1, -1, fmt.Sprintf(format, a...))
}

func (t *Tok) indentError() int {
	t.done = ETABSPACE
	t.cur = t.inp
	return ERRORTOKEN
}

// parserWarn is parser_warn: true when the warning raised.
func (t *Tok) parserWarn(category, msg string) bool {
	if !t.ReportWarnings || t.Warn == nil {
		return false
	}
	isCategory, err := t.Warn(category, msg, t.lineno)
	if err == nil {
		return false
	}
	if isCategory {
		t.syntaxError("%s", msg)
	} else {
		t.Err = err
	}
	t.done = EERROR
	return true
}

// warnInvalidEscapeSequence is warn_invalid_escape_sequence: nonzero when it raised.
func (t *Tok) warnInvalidEscapeSequence(c int) int {
	if !t.ReportWarnings || t.Warn == nil {
		return 0
	}
	msg := fmt.Sprintf("invalid escape sequence '\\%c'", rune(byte(c)))
	isCategory, err := t.Warn("SyntaxWarning", msg, t.lineno)
	if err == nil {
		return 0
	}
	if isCategory {
		return t.syntaxError("%s", msg)
	}
	t.Err = err
	return -1
}

func isPotentialIdentifierStart(c int) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c >= 128
}

func isPotentialIdentifierChar(c int) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c >= 128
}

func isdigit(c int) bool  { return c >= '0' && c <= '9' }
func isxdigit(c int) bool { return isdigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
func isalnum(c int) bool  { return isdigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func tolower(c int) int {
	if c >= 'A' && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

func (t *Tok) lookahead(test string) bool {
	i := 0
	for {
		c := t.nextc()
		res := false
		if i == len(test) {
			res = !isPotentialIdentifierChar(c)
		} else if c == int(test[i]) {
			i++
			continue
		}
		t.backup(c)
		for i > 0 {
			i--
			t.backup(int(test[i]))
		}
		return res
	}
}

func (t *Tok) verifyEndOfNumber(c int, kind string) bool {
	if t.ExtraTokens {
		return true
	}
	r := false
	switch c {
	case 'a':
		r = t.lookahead("nd")
	case 'e':
		r = t.lookahead("lse")
	case 'f':
		r = t.lookahead("or")
	case 'i':
		c2 := t.nextc()
		if c2 == 'f' || c2 == 'n' || c2 == 's' {
			r = true
		}
		t.backup(c2)
	case 'o':
		r = t.lookahead("r")
	case 'n':
		r = t.lookahead("ot")
	}
	if r {
		t.backup(c)
		if t.parserWarn("SyntaxWarning", fmt.Sprintf("invalid %s literal", kind)) {
			return false
		}
		t.nextc()
	} else if c < 128 && isPotentialIdentifierChar(c) {
		t.backup(c)
		t.syntaxError("invalid %s literal", kind)
		return false
	}
	return true
}

// verifyIdentifier is verify_identifier: PEP 3131's XID_Start and XID_Continue.
func (t *Tok) verifyIdentifier() bool {
	if t.ExtraTokens {
		return true
	}
	if t.decodingErred {
		return false
	}
	raw := t.data[t.start:t.cur]
	if derr := StrictUTF8(raw); derr != nil {
		t.done = EDECODE
		t.Err = derr
		return false
	}
	s := []rune(string(raw))
	invalid := len(s)
	if !unicodedb.IsXIDStart(s[0]) && s[0] != '_' {
		invalid = 0
	} else {
		for i := 1; i < len(s); i++ {
			if !unicodedb.IsXIDContinue(s[i]) {
				invalid = i
				break
			}
		}
	}
	if invalid < len(s) {
		ch := s[invalid]
		if invalid+1 < len(s) {
			t.cur = t.start + len(string(s[:invalid+1]))
		}
		if unicodedb.IsPrintable(ch) {
			t.syntaxError("invalid character '%c' (U+%04X)", ch, ch)
		} else {
			t.syntaxError("invalid non-printable character U+%04X", ch)
		}
		return false
	}
	return true
}

func (t *Tok) decimalTail() int {
	var c int
	for {
		for {
			c = t.nextc()
			if !isdigit(c) {
				break
			}
		}
		if c != '_' {
			break
		}
		c = t.nextc()
		if !isdigit(c) {
			t.backup(c)
			t.syntaxError("invalid decimal literal")
			return 0
		}
	}
	return c
}

func (t *Tok) continuationLine() int {
	c := t.nextc()
	if c == '\r' {
		c = t.nextc()
	}
	if c != '\n' {
		t.done = ELINECONT
		return -1
	}
	c = t.nextc()
	if c == eof {
		t.done = EEOF
		t.cur = t.inp
		return -1
	}
	t.backup(c)
	return c
}

func (t *Tok) typeCommentSetup(tok *Token, typ, colOffset, endColOffset, start, end int) int {
	tok.Level = t.level
	tok.Lineno, tok.EndLineno = t.lineno, t.lineno
	tok.ColOffset, tok.EndColOffset = colOffset, endColOffset
	tok.Start, tok.End = start, end
	return typ
}

func (t *Tok) setup(tok *Token, typ, start, end int) int {
	tok.Level = t.level
	if IsStringLit(typ) {
		tok.Lineno = t.firstLineno
	} else {
		tok.Lineno = t.lineno
	}
	tok.EndLineno = t.lineno
	tok.ColOffset, tok.EndColOffset = -1, -1
	tok.Start, tok.End = start, end
	if start >= 0 && end >= 0 {
		tok.ColOffset = t.startingColOffset
		tok.EndColOffset = t.colOffset
	}
	return typ
}

func (t *Tok) updateFstringExpr(cur int) bool {
	size := t.cstrlen(t.cur)
	m := t.mode()
	switch cur {
	case 0:
		if !m.hasLastExpr || m.lastExprEnd >= 0 {
			return true
		}
		m.lastExpr = append(m.lastExpr, t.data[t.cur:t.cur+size]...)
	case '{':
		m.lastExpr = append([]byte(nil), t.data[t.cur:t.cur+size]...)
		m.hasLastExpr = true
		m.lastExprEnd = -1
	case '}', '!', ':':
		if m.lastExprEnd == -1 {
			m.lastExprEnd = t.cstrlen(t.start)
		}
	}
	return true
}

// setFstringExpr is set_fstring_expr: a debug f-string's expression text, comments dropped, as
// the token's metadata. Nonzero on a decode error.
func (t *Tok) setFstringExpr(tok *Token) int {
	m := t.mode()
	if !m.debug || tok.HasMetadata {
		return 0
	}
	n := len(m.lastExpr) - m.lastExprEnd
	src := m.lastExpr[:n]
	if bytes.IndexByte(src, '#') >= 0 {
		out := make([]byte, 0, n)
		for i := 0; i < n; i++ {
			if src[i] == '#' {
				for i < n && src[i] != 0 {
					if src[i] == '\n' {
						out = append(out, '\n')
						break
					}
					i++
				}
			} else {
				out = append(out, src[i])
			}
		}
		src = out
	}
	if derr := StrictUTF8(src); derr != nil {
		t.Err = derr
		return -1
	}
	tok.Metadata, tok.HasMetadata = string(src), true
	return 0
}

// Get is _PyTokenizer_Get: the next token's type, its position in tok.
func (t *Tok) Get(tok *Token) int {
	var result int
	if m := t.mode(); m.kind == regularMode {
		result = t.getNormal(m, tok)
	} else {
		result = t.getFstring(m, tok)
	}
	if t.decodingErred {
		result = ERRORTOKEN
		t.done = EDECODE
	}
	return result
}

func (t *Tok) getNormal(cur *mode, tok *Token) int {
	pStart, pEnd := -1, -1
	mk := func(typ int) int { return t.setup(tok, typ, pStart, pEnd) }
	var c int
	var blankline bool

nextline:
	t.start = -1
	t.startingColOffset = -1
	blankline = false

	if t.atbol {
		col, altcol, contLineCol := 0, 0, 0
		t.atbol = false
		for {
			c = t.nextc()
			if c == ' ' {
				col++
				altcol++
			} else if c == '\t' {
				col = (col/t.tabsize + 1) * t.tabsize
				altcol = (altcol/altTabSize + 1) * altTabSize
			} else if c == '\014' {
				col, altcol = 0, 0
			} else if c == '\\' {
				if contLineCol == 0 {
					contLineCol = col
				}
				if c = t.continuationLine(); c == -1 {
					return mk(ERRORTOKEN)
				}
			} else {
				break
			}
		}
		t.backup(c)
		if c == '#' || c == '\n' || c == '\r' {
			blankline = true
		}
		if !blankline && t.level == 0 {
			if contLineCol != 0 {
				col, altcol = contLineCol, contLineCol
			}
			switch {
			case col == t.indstack[t.indent]:
				if altcol != t.altindstack[t.indent] {
					return mk(t.indentError())
				}
			case col > t.indstack[t.indent]:
				if t.indent+1 >= maxIndent {
					t.done = ETOODEEP
					t.cur = t.inp
					return mk(ERRORTOKEN)
				}
				if altcol <= t.altindstack[t.indent] {
					return mk(t.indentError())
				}
				t.pendin++
				t.indent++
				t.indstack[t.indent] = col
				t.altindstack[t.indent] = altcol
			default:
				for t.indent > 0 && col < t.indstack[t.indent] {
					t.pendin--
					t.indent--
				}
				if col != t.indstack[t.indent] {
					t.done = EDEDENT
					t.cur = t.inp
					return mk(ERRORTOKEN)
				}
				if altcol != t.altindstack[t.indent] {
					return mk(t.indentError())
				}
			}
		}
	}

	t.start = t.cur
	t.startingColOffset = t.colOffset

	if t.pendin != 0 {
		if t.pendin < 0 {
			if t.ExtraTokens {
				pStart, pEnd = t.cur, t.cur
			}
			t.pendin++
			return mk(DEDENT)
		}
		if t.ExtraTokens {
			pStart, pEnd = t.buf, t.cur
		}
		t.pendin--
		return mk(INDENT)
	}

	c = t.nextc()
	t.backup(c)
	if t.asyncDef && !blankline && c != '\n' && t.level == 0 && t.asyncDefNL && t.asyncDefIndent >= t.indent {
		t.asyncDef = false
		t.asyncDefIndent = 0
		t.asyncDefNL = false
	}

again:
	t.start = -1
	for {
		c = t.nextc()
		if c != ' ' && c != '\t' && c != '\014' {
			break
		}
	}
	t.start = t.cur - 1
	t.startingColOffset = t.colOffset - 1

	if c == '#' {
		p := -1
		for c != eof && c != '\n' && c != '\r' {
			c = t.nextc()
		}
		if t.ExtraTokens {
			p = t.start
		}
		if t.TypeComments {
			p = t.start
			curStart := t.startingColOffset
			prefix := 0
			for prefix < len(typeCommentPrefix) && p < t.cur {
				if typeCommentPrefix[prefix] == ' ' {
					for t.at(p) == ' ' || t.at(p) == '\t' {
						p++
						curStart++
					}
				} else if int(typeCommentPrefix[prefix]) == t.at(p) {
					p++
					curStart++
				} else {
					break
				}
				prefix++
			}
			if prefix == len(typeCommentPrefix) {
				ignoreEnd := p + 6
				ignoreEndCol := curStart + 6
				t.backup(c)
				typeStart := p
				isTypeIgnore := t.cur >= ignoreEnd && bytes.HasPrefix(t.data[p:], []byte("ignore")) &&
					!(t.cur > ignoreEnd && (t.at(ignoreEnd) >= 128 || isalnum(t.at(ignoreEnd))))
				if isTypeIgnore {
					pStart, pEnd = ignoreEnd, t.cur
					if blankline {
						t.nextc()
						t.atbol = true
					}
					return t.typeCommentSetup(tok, TYPE_IGNORE, ignoreEndCol, t.colOffset, pStart, pEnd)
				}
				pStart, pEnd = typeStart, t.cur
				return t.typeCommentSetup(tok, TYPE_COMMENT, curStart, t.colOffset, pStart, pEnd)
			}
		}
		if t.ExtraTokens {
			t.backup(c)
			pStart, pEnd = p, t.cur
			t.commentNewline = blankline
			return mk(COMMENT)
		}
	}

	if t.done == EINTERACTSTOP {
		return mk(ENDMARKER)
	}

	if c == eof {
		if t.level != 0 {
			return mk(ERRORTOKEN)
		}
		if t.done == EEOF {
			return mk(ENDMARKER)
		}
		return mk(ERRORTOKEN)
	}

	if isPotentialIdentifierStart(c) {
		sawB, sawR, sawU, sawF := false, false, false, false
		for {
			switch {
			case !(sawB || sawU || sawF) && (c == 'b' || c == 'B'):
				sawB = true
			case !(sawB || sawU || sawR || sawF) && (c == 'u' || c == 'U'):
				sawU = true
			case !(sawR || sawU) && (c == 'r' || c == 'R'):
				sawR = true
			case !(sawF || sawB || sawU) && (c == 'f' || c == 'F'):
				sawF = true
			default:
				goto identifier
			}
			c = t.nextc()
			if c == '"' || c == '\'' {
				if sawF {
					return t.fstringStart(c, tok)
				}
				return t.stringLiteral(c, tok)
			}
		}
	identifier:
		nonascii := false
		for isPotentialIdentifierChar(c) {
			if c >= 128 {
				nonascii = true
			}
			c = t.nextc()
		}
		t.backup(c)
		if nonascii && !t.verifyIdentifier() {
			return mk(ERRORTOKEN)
		}
		pStart, pEnd = t.start, t.cur
		if t.cur-t.start == 5 && t.at(t.start) == 'a' {
			word := string(t.data[t.start:t.cur])
			if !t.AsyncHacks || t.asyncDef {
				if word == "async" {
					return mk(ASYNC)
				}
				if word == "await" {
					return mk(AWAIT)
				}
			} else if word == "async" {
				ahead := *t
				ahead.modes = append([]mode(nil), t.modes...)
				var aheadTok Token
				kind := ahead.getNormal(ahead.mode(), &aheadTok)
				if kind == NAME && ahead.cur-ahead.start == 3 && string(ahead.data[ahead.start:ahead.cur]) == "def" {
					t.asyncDefIndent = t.indent
					t.asyncDef = true
					return mk(ASYNC)
				}
			}
		}
		return mk(NAME)
	}

	if c == '\r' {
		c = t.nextc()
	}

	if c == '\n' {
		t.atbol = true
		if blankline || t.level > 0 {
			if t.ExtraTokens {
				if t.commentNewline {
					t.commentNewline = false
				}
				pStart, pEnd = t.start, t.cur
				return mk(NL)
			}
			goto nextline
		}
		if t.commentNewline && t.ExtraTokens {
			t.commentNewline = false
			pStart, pEnd = t.start, t.cur
			return mk(NL)
		}
		pStart, pEnd = t.start, t.cur-1
		t.contLine = false
		if t.asyncDef {
			t.asyncDefNL = true
		}
		return mk(NEWLINE)
	}

	if c == '.' {
		c = t.nextc()
		if isdigit(c) {
			return t.numberFraction(c, tok)
		} else if c == '.' {
			c = t.nextc()
			if c == '.' {
				pStart, pEnd = t.start, t.cur
				return mk(ELLIPSIS)
			}
			t.backup(c)
			t.backup('.')
		} else {
			t.backup(c)
		}
		pStart, pEnd = t.start, t.cur
		return mk(DOT)
	}

	if isdigit(c) {
		return t.number(c, tok)
	}

	if c == '\'' || c == '"' {
		return t.stringLiteral(c, tok)
	}

	if c == '\\' {
		if c = t.continuationLine(); c == -1 {
			return mk(ERRORTOKEN)
		}
		t.contLine = true
		goto again
	}

	if (c == ':' || c == '}' || c == '!' || c == '{') && t.insideFstring() && insideFstringExpr(cur) {
		cursor := cur.curlyDepth
		if c != '{' {
			cursor--
		}
		if cursor == 0 && !t.updateFstringExpr(c) {
			return mk(ENDMARKER)
		}
		if cursor == 0 && c != '{' && t.setFstringExpr(tok) != 0 {
			return mk(ERRORTOKEN)
		}
		if c == ':' && cursor == cur.curlyExprStartDepth {
			cur.kind = fstringMode
			pStart, pEnd = t.start, t.cur
			return mk(OneChar(c))
		}
	}

	{
		c2 := t.nextc()
		currentToken := TwoChars(c, c2)
		if currentToken != OP {
			c3 := t.nextc()
			if t3 := ThreeChars(c, c2, c3); t3 != OP {
				currentToken = t3
			} else {
				t.backup(c3)
			}
			pStart, pEnd = t.start, t.cur
			return mk(currentToken)
		}
		t.backup(c2)
	}

	switch c {
	case '(', '[', '{':
		if t.level >= maxLevel {
			return mk(t.syntaxError("too many nested parentheses"))
		}
		t.parenstack[t.level] = byte(c)
		t.parenlinenostack[t.level] = t.lineno
		t.parencolstack[t.level] = t.start - t.lineStart
		t.level++
		if t.insideFstring() {
			cur.curlyDepth++
		}
	case ')', ']', '}':
		if t.insideFstring() && cur.curlyDepth == 0 && c == '}' {
			return mk(t.syntaxError("f-string: single '}' is not allowed"))
		}
		if !t.ExtraTokens && t.level == 0 {
			return mk(t.syntaxError("unmatched '%c'", rune(c)))
		}
		if t.level > 0 {
			t.level--
			opening := int(t.parenstack[t.level])
			if !t.ExtraTokens && !(opening == '(' && c == ')' || opening == '[' && c == ']' || opening == '{' && c == '}') {
				if t.insideFstring() && opening == '{' {
					if cur.curlyDepth-1 == cur.curlyExprStartDepth {
						return mk(t.syntaxError("f-string: unmatched '%c'", rune(c)))
					}
				}
				if t.parenlinenostack[t.level] != t.lineno {
					return mk(t.syntaxError("closing parenthesis '%c' does not match opening parenthesis '%c' on line %d",
						rune(c), rune(opening), t.parenlinenostack[t.level]))
				}
				return mk(t.syntaxError("closing parenthesis '%c' does not match opening parenthesis '%c'", rune(c), rune(opening)))
			}
		}
		if t.insideFstring() {
			cur.curlyDepth--
			if c == '}' && cur.curlyDepth == cur.curlyExprStartDepth {
				cur.curlyExprStartDepth--
				cur.kind = fstringMode
				cur.debug = false
			}
		}
	}

	if !unicodedb.IsPrintable(rune(c)) {
		return mk(t.syntaxError("invalid non-printable character U+%04X", c))
	}

	if c == '=' && insideFstringExpr(cur) {
		cur.debug = true
	}

	pStart, pEnd = t.start, t.cur
	return mk(OneChar(c))
}

// number scans a number whose first digit is c (the "Number" block of tok_get_normal_mode).
func (t *Tok) number(c int, tok *Token) int {
	mkErr := func() int { return t.setup(tok, ERRORTOKEN, -1, -1) }
	if c == '0' {
		c = t.nextc()
		switch {
		case c == 'x' || c == 'X':
			c = t.nextc()
			for {
				if c == '_' {
					c = t.nextc()
				}
				if !isxdigit(c) {
					t.backup(c)
					return t.setup(tok, t.syntaxError("invalid hexadecimal literal"), -1, -1)
				}
				for {
					c = t.nextc()
					if !isxdigit(c) {
						break
					}
				}
				if c != '_' {
					break
				}
			}
			if !t.verifyEndOfNumber(c, "hexadecimal") {
				return mkErr()
			}
		case c == 'o' || c == 'O':
			c = t.nextc()
			for {
				if c == '_' {
					c = t.nextc()
				}
				if c < '0' || c >= '8' {
					if isdigit(c) {
						return t.setup(tok, t.syntaxError("invalid digit '%c' in octal literal", rune(c)), -1, -1)
					}
					t.backup(c)
					return t.setup(tok, t.syntaxError("invalid octal literal"), -1, -1)
				}
				for {
					c = t.nextc()
					if c < '0' || c >= '8' {
						break
					}
				}
				if c != '_' {
					break
				}
			}
			if isdigit(c) {
				return t.setup(tok, t.syntaxError("invalid digit '%c' in octal literal", rune(c)), -1, -1)
			}
			if !t.verifyEndOfNumber(c, "octal") {
				return mkErr()
			}
		case c == 'b' || c == 'B':
			c = t.nextc()
			for {
				if c == '_' {
					c = t.nextc()
				}
				if c != '0' && c != '1' {
					if isdigit(c) {
						return t.setup(tok, t.syntaxError("invalid digit '%c' in binary literal", rune(c)), -1, -1)
					}
					t.backup(c)
					return t.setup(tok, t.syntaxError("invalid binary literal"), -1, -1)
				}
				for {
					c = t.nextc()
					if c != '0' && c != '1' {
						break
					}
				}
				if c != '_' {
					break
				}
			}
			if isdigit(c) {
				return t.setup(tok, t.syntaxError("invalid digit '%c' in binary literal", rune(c)), -1, -1)
			}
			if !t.verifyEndOfNumber(c, "binary") {
				return mkErr()
			}
		default:
			nonzero := false
			for {
				if c == '_' {
					c = t.nextc()
					if !isdigit(c) {
						t.backup(c)
						return t.setup(tok, t.syntaxError("invalid decimal literal"), -1, -1)
					}
				}
				if c != '0' {
					break
				}
				c = t.nextc()
			}
			zerosEnd := t.cur
			if isdigit(c) {
				nonzero = true
				if c = t.decimalTail(); c == 0 {
					return mkErr()
				}
			}
			switch {
			case c == '.':
				return t.numberFraction(t.nextc(), tok)
			case c == 'e' || c == 'E':
				return t.numberExponent(c, tok)
			case c == 'j' || c == 'J':
				return t.numberImaginary(tok)
			case nonzero && !t.ExtraTokens:
				t.backup(c)
				return t.setup(tok, t.syntaxErrorRange(t.start+1-t.lineStart, zerosEnd-t.lineStart,
					"leading zeros in decimal integer literals are not permitted; use an 0o prefix for octal integers"), -1, -1)
			}
			if !t.verifyEndOfNumber(c, "decimal") {
				return mkErr()
			}
		}
		t.backup(c)
		return t.setup(tok, NUMBER, t.start, t.cur)
	}
	if c = t.decimalTail(); c == 0 {
		return mkErr()
	}
	if c == '.' {
		return t.numberFraction(t.nextc(), tok)
	}
	return t.numberAfterFraction(c, tok)
}

// numberFraction continues a number at the first character after its '.'.
func (t *Tok) numberFraction(c int, tok *Token) int {
	if isdigit(c) {
		if c = t.decimalTail(); c == 0 {
			return t.setup(tok, ERRORTOKEN, -1, -1)
		}
	}
	return t.numberAfterFraction(c, tok)
}

func (t *Tok) numberAfterFraction(c int, tok *Token) int {
	if c == 'e' || c == 'E' {
		return t.numberExponent(c, tok)
	}
	return t.numberAfterExponent(c, tok)
}

func (t *Tok) numberExponent(e int, tok *Token) int {
	c := t.nextc()
	if c == '+' || c == '-' {
		c = t.nextc()
		if !isdigit(c) {
			t.backup(c)
			return t.setup(tok, t.syntaxError("invalid decimal literal"), -1, -1)
		}
	} else if !isdigit(c) {
		t.backup(c)
		if !t.verifyEndOfNumber(e, "decimal") {
			return t.setup(tok, ERRORTOKEN, -1, -1)
		}
		t.backup(e)
		return t.setup(tok, NUMBER, t.start, t.cur)
	}
	if c = t.decimalTail(); c == 0 {
		return t.setup(tok, ERRORTOKEN, -1, -1)
	}
	return t.numberAfterExponent(c, tok)
}

func (t *Tok) numberAfterExponent(c int, tok *Token) int {
	if c == 'j' || c == 'J' {
		return t.numberImaginary(tok)
	}
	if !t.verifyEndOfNumber(c, "decimal") {
		return t.setup(tok, ERRORTOKEN, -1, -1)
	}
	t.backup(c)
	return t.setup(tok, NUMBER, t.start, t.cur)
}

func (t *Tok) numberImaginary(tok *Token) int {
	c := t.nextc()
	if !t.verifyEndOfNumber(c, "imaginary") {
		return t.setup(tok, ERRORTOKEN, -1, -1)
	}
	t.backup(c)
	return t.setup(tok, NUMBER, t.start, t.cur)
}

// fstringStart is the f_string_quote block: c is the opening quote of an f-string.
func (t *Tok) fstringStart(c int, tok *Token) int {
	quote := c
	quoteSize := 1
	t.firstLineno = t.lineno
	t.multiLineStart = t.lineStart
	afterQuote := t.nextc()
	if afterQuote == quote {
		afterAfter := t.nextc()
		if afterAfter == quote {
			quoteSize = 3
		} else {
			t.backup(afterAfter)
			t.backup(afterQuote)
		}
	}
	if afterQuote != quote {
		t.backup(afterQuote)
	}
	pStart, pEnd := t.start, t.cur
	if len(t.modes)+1 > maxFstringLevel {
		return t.setup(tok, t.syntaxError("too many nested f-strings"), pStart, pEnd)
	}
	m := mode{
		kind: fstringMode, quote: byte(quote), quoteSize: quoteSize, start: t.start, multiLineStart: t.lineStart,
		lineStart: t.lineno, lastExprEnd: -1, curlyExprStartDepth: -1,
	}
	switch t.at(t.start) {
	case 'F', 'f':
		m.raw = tolower(t.at(t.start+1)) == 'r'
	case 'R', 'r':
		m.raw = true
	}
	t.modes = append(t.modes, m)
	return t.setup(tok, FSTRING_START, pStart, pEnd)
}

// stringLiteral is the letter_quote block: c is the opening quote.
func (t *Tok) stringLiteral(c int, tok *Token) int {
	quote := c
	quoteSize, endQuoteSize := 1, 0
	t.firstLineno = t.lineno
	t.multiLineStart = t.lineStart
	c = t.nextc()
	if c == quote {
		c = t.nextc()
		if c == quote {
			quoteSize = 3
		} else {
			endQuoteSize = 1
		}
	}
	if c != quote {
		t.backup(c)
	}
	for endQuoteSize != quoteSize {
		c = t.nextc()
		if t.done == EERROR {
			return t.setup(tok, ERRORTOKEN, -1, -1)
		}
		if t.done == EDECODE {
			break
		}
		if c == eof || quoteSize == 1 && c == '\n' {
			t.cur = t.start + 1
			t.lineStart = t.multiLineStart
			start := t.lineno
			t.lineno = t.firstLineno
			if t.insideFstring() {
				m := t.mode()
				if int(m.quote) == quote && m.quoteSize == quoteSize {
					return t.setup(tok, t.syntaxError("f-string: expecting '}'"), -1, -1)
				}
			}
			if quoteSize == 3 {
				t.syntaxError("unterminated triple-quoted string literal (detected at line %d)", start)
				if c != '\n' {
					t.done = EEOFS
				}
				return t.setup(tok, ERRORTOKEN, -1, -1)
			}
			t.syntaxError("unterminated string literal (detected at line %d)", start)
			if c != '\n' {
				t.done = EEOLS
			}
			return t.setup(tok, ERRORTOKEN, -1, -1)
		}
		if c == quote {
			endQuoteSize++
		} else {
			endQuoteSize = 0
			if c == '\\' {
				c = t.nextc()
				if c == '\r' {
					t.nextc()
				}
			}
		}
	}
	return t.setup(tok, STRING, t.start, t.cur)
}

func (t *Tok) getFstring(cur *mode, tok *Token) int {
	pStart, pEnd := -1, -1
	mk := func(typ int) int { return t.setup(tok, typ, pStart, pEnd) }
	endQuoteSize := 0
	unicodeEscape := false

	t.start = t.cur
	t.firstLineno = t.lineno
	t.startingColOffset = t.colOffset

	startChar := t.nextc()
	if startChar == '{' {
		peek1 := t.nextc()
		t.backup(peek1)
		t.backup(startChar)
		if peek1 != '{' {
			cur.curlyExprStartDepth++
			if cur.curlyExprStartDepth >= maxExprNesting {
				return mk(t.syntaxError("f-string: expressions nested too deeply"))
			}
			t.mode().kind = regularMode
			return t.getNormal(cur, tok)
		}
	} else {
		t.backup(startChar)
	}

	atEnd := true
	for i := 0; i < cur.quoteSize; i++ {
		q := t.nextc()
		if q != int(cur.quote) {
			t.backup(q)
			atEnd = false
			break
		}
	}
	if atEnd {
		if cur.hasLastExpr {
			cur.lastExpr, cur.hasLastExpr = nil, false
			cur.lastExprEnd = -1
		}
		pStart, pEnd = t.start, t.cur
		t.modes = t.modes[:len(t.modes)-1]
		return mk(FSTRING_END)
	}

	t.multiLineStart = t.lineStart
	for endQuoteSize != cur.quoteSize {
		c := t.nextc()
		if t.done == EERROR {
			return mk(ERRORTOKEN)
		}
		inFormatSpec := cur.lastExprEnd != -1 && insideFstringExpr(cur)
		if c == eof || cur.quoteSize == 1 && c == '\n' {
			if t.decodingErred {
				return mk(ERRORTOKEN)
			}
			if inFormatSpec && c == '\n' {
				t.backup(c)
				t.mode().kind = regularMode
				pStart, pEnd = t.start, t.cur
				return mk(FSTRING_MIDDLE)
			}
			t.cur = cur.start + 1
			t.lineStart = cur.multiLineStart
			start := t.lineno
			t.lineno = t.mode().lineStart
			if cur.quoteSize == 3 {
				t.syntaxError("unterminated triple-quoted f-string literal (detected at line %d)", start)
				if c != '\n' {
					t.done = EEOFS
				}
				return mk(ERRORTOKEN)
			}
			return mk(t.syntaxError("unterminated f-string literal (detected at line %d)", start))
		}
		if c == int(cur.quote) {
			endQuoteSize++
			continue
		}
		endQuoteSize = 0
		switch c {
		case '{':
			peek := t.nextc()
			if peek != '{' || inFormatSpec {
				t.backup(peek)
				t.backup(c)
				cur.curlyExprStartDepth++
				if cur.curlyExprStartDepth >= maxExprNesting {
					return mk(t.syntaxError("f-string: expressions nested too deeply"))
				}
				t.mode().kind = regularMode
				pStart, pEnd = t.start, t.cur
			} else {
				pStart, pEnd = t.start, t.cur-1
			}
			return mk(FSTRING_MIDDLE)
		case '}':
			if unicodeEscape {
				pStart, pEnd = t.start, t.cur
				return mk(FSTRING_MIDDLE)
			}
			peek := t.nextc()
			if peek == '}' && !inFormatSpec {
				pStart, pEnd = t.start, t.cur-1
			} else {
				t.backup(peek)
				t.backup(c)
				t.mode().kind = regularMode
				pStart, pEnd = t.start, t.cur
			}
			return mk(FSTRING_MIDDLE)
		case '\\':
			peek := t.nextc()
			if peek == '\r' {
				peek = t.nextc()
			}
			if peek == '{' || peek == '}' {
				if !cur.raw && t.warnInvalidEscapeSequence(peek) != 0 {
					return mk(ERRORTOKEN)
				}
				t.backup(peek)
				continue
			}
			if !cur.raw && peek == 'N' {
				peek = t.nextc()
				if peek == '{' {
					unicodeEscape = true
				} else {
					t.backup(peek)
				}
			}
		}
	}
	for i := 0; i < cur.quoteSize; i++ {
		t.backup(int(cur.quote))
	}
	pStart, pEnd = t.start, t.cur
	return mk(FSTRING_MIDDLE)
}
