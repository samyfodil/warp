package parser

import (
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/py/pytok"
	"github.com/samyfodil/warp/internal/unicodedb"
	"github.com/samyfodil/warp/internal/value"
)

// tokenizeLazy splits src with pytok, the port of CPython's tokenizer, into the parser's tokens.
// CPython's tokenizer runs as the parser asks for the next token, so an error the parser finds
// first wins over a tokenizer error after it: the tokens end at the tokenizer's first error, in a
// tError token placed as pegen places it, with end tokens after it for lookahead. Running out of
// interactive input is reported at once. execInput is file or single input, which ends in a newline.
func tokenizeLazy(src string, interactive, execInput bool, opts Options) ([]token, []TypeIgnore, error) {
	tk := pytok.FromUTF8([]byte(TranslateNewlines(src)), execInput, false)
	tk.TypeComments = opts.TypeComments
	tk.AsyncHacks = opts.Feature && opts.FeatureVersion < 7
	if opts.Warn != nil {
		tk.Warn = opts.Warn
	}
	var ignores []TypeIgnore
	lx := &lexer{src: string(tk.Data()), line: 1, interactive: interactive, tk: tk, opts: opts}
	depth, depthAtNewline := 0, 0
	for {
		var t pytok.Token
		typ := tk.Get(&t)
		var se *SyntaxError
		switch typ {
		case pytok.ERRORTOKEN:
			se = lx.pyErr(tk, &t)
			if interactive && (tk.Done() == pytok.EEOF || tk.Done() == pytok.EEOFS) {
				return nil, nil, &SyntaxError{Line: Pos(tk.Lineno()), Msg: "incomplete input", Incomplete: true}
			}
		case pytok.ENDMARKER:
			if interactive && depthAtNewline > 0 && !endsWithBlankLine(src) {
				return nil, nil, &SyntaxError{Line: Pos(tk.Lineno()), Msg: "incomplete input", Incomplete: true}
			}
			lx.put(token{kind: tEOF}, &t)
			return lx.toks, ignores, nil
		case pytok.NEWLINE:
			depthAtNewline = depth
			lx.put(token{kind: tNewline}, &t)
			if nl := &lx.toks[len(lx.toks)-1]; nl.endCol == nl.col {
				nl.endCol++ // an error there spans the newline
			}
		case pytok.INDENT, pytok.DEDENT:
			// No text: pegen places it where the tokenizer stands, after the line's indent.
			kind := tIndent
			if typ == pytok.DEDENT {
				kind, depth = tDedent, depth-1
			} else {
				depth++
			}
			col := tk.Cur() - tk.LineStart()
			lx.toks = append(lx.toks, token{kind: kind, line: Pos(tk.Lineno()), col: col, endCol: -1, off: tk.Cur(), end: tk.Cur()})
		case pytok.TYPE_COMMENT:
			lx.put(token{kind: tTypeComment, text: lx.src[t.Start:t.End]}, &t)
		case pytok.TYPE_IGNORE:
			ignores = append(ignores, TypeIgnore{Line: t.Lineno, Tag: lx.src[t.Start:t.End]})
		default:
			se = lx.convert(tk, typ, &t)
		}
		if se != nil {
			toks := append(lx.toks, token{kind: tError, err: se, line: se.Line})
			for range 3 {
				toks = append(toks, token{kind: tEOF, line: se.Line, endCol: -1})
			}
			return toks, ignores, nil
		}
	}
}

// convert appends the parser's token for t, a token of an expression: a name, number, string,
// f-string or operator. A tokenizer error inside an f-string comes back after its tokens so far.
func (lx *lexer) convert(tk *pytok.Tok, typ int, t *pytok.Token) *SyntaxError {
	switch typ {
	case pytok.NAME, pytok.ASYNC, pytok.AWAIT:
		word := lx.src[t.Start:t.End]
		for i := 0; i < len(word); i++ {
			if word[i] >= utf8.RuneSelf {
				// PEP 3131: the parser NFKC-normalizes an identifier the tokenizer verified.
				n, _ := unicodedb.Normalize("NFKC", []rune(word))
				word = string(n)
				break
			}
		}
		lx.put(token{kind: tName, text: word, plain: typ == pytok.NAME && (word == "async" || word == "await")}, t)
	case pytok.NUMBER:
		text := lx.src[t.Start:t.End]
		if n := decimalDigits(text); lx.opts.MaxStrDigits > 0 && n > lx.opts.MaxStrDigits {
			// _PyPegen_number_token, with no columns: they would underline thousands of digits.
			return lx.knownLocation(tk, "", t.Lineno, 0, t.EndLineno, 0, fmt.Sprintf("Exceeds the limit (%d digits) for integer "+
				"string conversion: value has %d digits; use sys.set_int_max_str_digits() to increase the limit - Consider "+
				"hexadecimal for huge integer literals to avoid decimal conversion limits.", lx.opts.MaxStrDigits, n))
		}
		if lx.opts.Feature && lx.opts.FeatureVersion < 6 && strings.Contains(text, "_") {
			col := lx.colAt(t.Start)
			return &SyntaxError{Line: Pos(t.Lineno), Col: col, EndLine: Pos(t.Lineno), EndCol: col + len(text),
				Msg: "Underscores in numeric literals are only supported in Python 3.6 and greater"}
		}
		lx.put(numberToken(text), t)
	case pytok.STRING:
		return lx.pyString(t)
	case pytok.FSTRING_START:
		start := *t
		fs, se := lx.pyFstring(tk, t)
		lx.put(token{kind: tFStr, fs: fs, src: lx.src, raw: strings.ContainsAny(lx.src[start.Start:fs[0].end], "rR")}, &start)
		last := &lx.toks[len(lx.toks)-1]
		end := fs[len(fs)-1]
		last.end, last.endCol = max(end.end, last.end), -1
		if Pos(end.line) == last.line {
			last.endCol = last.col + utf8.RuneCountInString(lx.src[last.off:last.end])
		}
		return se
	default:
		if typ > pytok.DEDENT && typ <= pytok.OP {
			lx.put(token{kind: tOp, text: lx.src[t.Start:t.End]}, t)
		}
	}
	return nil
}

// put appends tok at pytok token t's place.
func (lx *lexer) put(tok token, t *pytok.Token) {
	tok.line, tok.level = Pos(t.Lineno), t.Level
	tok.off, tok.end, tok.endCol = max(t.Start, 0), max(t.End, 0), -1
	if t.Start >= 0 {
		tok.col = lx.colAt(min(t.Start, len(lx.src)))
		if t.End >= t.Start && t.EndLineno == t.Lineno {
			tok.endCol = tok.col + utf8.RuneCountInString(lx.src[t.Start:min(t.End, len(lx.src))])
		}
	} else {
		// No place: _PyPegen_raise_error's, where the tokenizer stands.
		tok.off, tok.end, tok.placeless = len(lx.src), len(lx.src), true
		tok.col = 0
		if lx.tk.Cur() != lx.tk.Buf() {
			tok.col = lx.tk.Cur() - lx.tk.LineStart()
		}
	}
	lx.toks = append(lx.toks, tok)
}

// pyString decodes a STRING token with the lexer's literal decoder; its error is the parser's,
// raised when the parser reaches it.
func (lx *lexer) pyString(t *pytok.Token) (se *SyntaxError) {
	i := t.Start
	for lx.src[i] != '\'' && lx.src[i] != '"' {
		i++
	}
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*SyntaxError)
			if !ok {
				panic(r)
			}
			se = e
		}
	}()
	lx.start, lx.pos, lx.line, lx.tokEnd = t.Start, i, Pos(t.Lineno), t.End
	defer func() { lx.tokEnd = 0 }()
	n := len(lx.toks)
	lx.str(strings.ToLower(lx.src[t.Start:i]))
	tok := lx.toks[n]
	lx.toks = lx.toks[:n]
	lx.put(tok, t)
	return nil
}

// pyFstring collects an f-string's tokens, FSTRING_START to its FSTRING_END, each with the parser's
// token for it; a nested f-string is one token. A tokenizer error ends them in an ERRORTOKEN, which
// the parser raises when it reaches it, as pegen fetches tokens.
func (lx *lexer) pyFstring(tk *pytok.Tok, start *pytok.Token) ([]ftok, *SyntaxError) {
	tok := func(typ int, t *pytok.Token) ftok {
		return ftok{typ: typ, start: min(max(t.Start, 0), len(lx.src)), end: min(max(t.End, 0), len(lx.src)), line: Pos(t.Lineno),
			meta: t.Metadata, hasMeta: t.HasMetadata}
	}
	placeholder := func(f *ftok, t *pytok.Token) {
		n := len(lx.toks)
		lx.put(token{kind: tFMid}, t)
		f.tok = lx.toks[n]
		lx.toks = lx.toks[:n]
	}
	fs := []ftok{tok(pytok.FSTRING_START, start)}
	placeholder(&fs[0], start)
	for {
		var t pytok.Token
		typ := tk.Get(&t)
		f := tok(typ, &t)
		switch typ {
		case pytok.ERRORTOKEN, pytok.ENDMARKER:
			se := lx.pyErr(tk, &t)
			// _PyPegen_tokenize_full_source_to_check_for_errors keeps the parser's error over one
			// the tokenizer raises inside an f-string.
			se.hard, se.unclosed = false, false
			f.typ, f.tok = pytok.ERRORTOKEN, token{kind: tError, err: se, line: se.Line}
			return append(fs, f), se
		case pytok.FSTRING_MIDDLE, pytok.FSTRING_END:
			placeholder(&f, &t)
			fs = append(fs, f)
			if typ == pytok.FSTRING_END {
				return fs, nil
			}
			continue
		}
		n := len(lx.toks)
		se := lx.convert(tk, typ, &t)
		if len(lx.toks) > n {
			f.tok = lx.toks[n]
			lx.toks = lx.toks[:n]
			fs = append(fs, f)
		}
		if se != nil {
			return append(fs, ftok{typ: pytok.ERRORTOKEN, line: se.Line, tok: token{kind: tError, err: se, line: se.Line}}), se
		}
	}
}

// decimalDigits is the digits of a decimal integer literal, 0 for any other number.
func decimalDigits(text string) int {
	if len(text) > 1 && text[0] == '0' && strings.ContainsRune("xXoObB", rune(text[1])) || strings.ContainsAny(text, ".eEjJ") {
		return 0
	}
	return len(text) - strings.Count(text, "_")
}

// numberToken is a NUMBER token's value; the tokenizer has checked its syntax.
func numberToken(text string) token {
	s := strings.ReplaceAll(text, "_", "")
	if c := s[len(s)-1]; c == 'j' || c == 'J' {
		f, _ := value.ParseFloat(s[:len(s)-1])
		return token{kind: tImag, f: f}
	}
	base := 10
	if len(s) > 1 && s[0] == '0' {
		switch s[1] | 0x20 {
		case 'x':
			base = 16
		case 'o':
			base = 8
		case 'b':
			base = 2
		}
	}
	if base == 10 && strings.ContainsAny(s, ".eE") {
		f, _ := value.ParseFloat(s) // out of range is ±inf or 0, as float() has it
		return token{kind: tFloat, f: f}
	}
	if base != 10 {
		s = s[2:]
	}
	b, _ := new(big.Int).SetString(s, base)
	t := token{kind: tInt}
	if b.IsInt64() {
		t.i = b.Int64()
	} else {
		t.big = b
	}
	return t
}

// pyErr is the SyntaxError for the tokenizer's ERRORTOKEN t: the one the tokenizer raised, else the
// one _Pypegen_tokenizer_error makes of its done code.
func (lx *lexer) pyErr(tk *pytok.Tok, t *pytok.Token) *SyntaxError {
	se := lx.pyErrOf(tk, t)
	if tk.Err != nil {
		se.hard = true
	} else if _, _, _, ok := tk.Unclosed(); ok && tk.Done() == pytok.EEOF {
		se.unclosed = true
	}
	return se
}

func (lx *lexer) pyErrOf(tk *pytok.Tok, t *pytok.Token) *SyntaxError {
	switch e := tk.Err.(type) {
	case *pytok.SyntaxError:
		se := &SyntaxError{Msg: e.Msg}
		if e.Type != "SyntaxError" {
			se.Type = e.Type
		}
		if e.HasLocation {
			se.Line, se.Col, se.Text, se.HasText, se.Exact = Pos(e.Lineno), e.Offset, e.Text, true, true
		}
		if e.HasEnd {
			se.EndLine, se.EndCol = Pos(e.EndLineno), e.EndOffset
		}
		return se
	case *pytok.DecodeError:
		// _Pypegen_raise_decode_error.
		return lx.pegenErr(tk, t, "", "(unicode error) "+decodeMsg(e))
	case nil:
	default:
		return &SyntaxError{Line: Pos(tk.Lineno()), Msg: e.Error(), Cause: e}
	}
	line := tk.Lineno()
	switch tk.Done() {
	case pytok.EEOF:
		if c, l, col, ok := tk.Unclosed(); ok {
			return lx.knownLocation(tk, "", l, col+1, l, 0, fmt.Sprintf("'%c' was never closed", c))
		}
		return lx.pegenErr(tk, t, "", "unexpected EOF while parsing")
	case pytok.EDEDENT:
		return lx.pegenErr(tk, t, "IndentationError", "unindent does not match any outer indentation level")
	case pytok.ETABSPACE:
		return lx.knownLocation(tk, "TabError", line, 1, line, 0, "inconsistent use of tabs and spaces in indentation")
	case pytok.ETOODEEP:
		return lx.knownLocation(tk, "IndentationError", line, 1, line, 0, "too many levels of indentation")
	case pytok.ELINECONT:
		col := max(tk.Cur()-tk.Buf()-1, 0)
		return lx.knownLocation(tk, "", line, col+1, line, 0, "unexpected character after line continuation character")
	case pytok.ETOKEN:
		return lx.knownLocation(tk, "", line, 1, line, 0, "invalid token")
	}
	return lx.knownLocation(tk, "", line, 1, line, 0, "unknown parsing error")
}

// pegenErr is _PyPegen_raise_error at the error token t, the last token the parser holds: placed
// at t, or where the tokenizer stands when t has no place.
func (lx *lexer) pegenErr(tk *pytok.Tok, t *pytok.Token, typ, msg string) *SyntaxError {
	col := t.ColOffset + 1
	if t.ColOffset == -1 {
		col = 0
		if tk.Cur() != tk.Buf() {
			col = tk.Cur() - tk.LineStart()
		}
	}
	end := -1
	if t.EndColOffset != -1 {
		end = t.EndColOffset + 1
	}
	return lx.knownLocation(tk, typ, t.Lineno, col, t.EndLineno, end, msg)
}

// knownLocation is _PyPegen_raise_error_known_location for string input: the text is the line the
// tokenizer holds when it is still on that line, else the line from the source, decoded with
// replacement; the columns are byte offsets counted in characters of it.
func (lx *lexer) knownLocation(tk *pytok.Tok, typ string, line, col, endLine, endCol int, msg string) *SyntaxError {
	var text []byte
	if tk.Lineno() <= line && tk.Inp() > tk.Buf() {
		text = tk.Slice(tk.Buf(), tk.Inp())
	} else {
		text = []byte(sourceLine(lx.src, line))
	}
	re := []byte(pytok.DecodeReplace(text))
	se := &SyntaxError{Type: typ, Line: Pos(line), Col: pytok.CharOffset(re, col), EndLine: Pos(endLine), EndCol: endCol,
		Text: string(re), HasText: true, Exact: true, Msg: msg}
	if endCol > 0 {
		se.EndCol = pytok.CharOffset(re, endCol)
	}
	return se
}

// sourceLine is 1-based line n of src without its newline (get_error_line_from_tokenizer_buffers).
func sourceLine(src string, n int) string {
	for ; n > 1; n-- {
		i := strings.IndexByte(src, '\n')
		if i < 0 {
			break
		}
		src = src[i+1:]
	}
	if i := strings.IndexByte(src, '\n'); i >= 0 {
		return src[:i]
	}
	return src
}
