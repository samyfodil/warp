package parser

import (
	"fmt"
	"slices"
	"strings"

	"github.com/samyfodil/warp/internal/py/pytok"
)

// Options are compile()'s parse settings beyond its mode.
type Options struct {
	// MaxStrDigits is sys.get_int_max_str_digits(): a decimal integer literal of more digits is a
	// SyntaxError, as PyLong_FromString refuses to read it (0: no limit).
	MaxStrDigits int
	// TypeComments reads `# type:` comments where the grammar takes them (PyCF_TYPE_COMMENTS).
	TypeComments bool
	// Feature, when set, is _feature_version: syntax newer than 3.FeatureVersion is an error.
	Feature        bool
	FeatureVersion int
	// Warn is PyErr_WarnExplicitObject(category, msg, filename, lineno) for the tokenizer's, the
	// parser's and the compiler's warnings: the exception it raised, and whether that is of
	// category, which makes it the SyntaxError at the warning's place. Nil warns of nothing.
	Warn func(category, msg string, lineno int) (isCategory bool, err error)
}

// Parse reads a module, lowered for the compiler.
func Parse(src string) (*Module, error) { return ParseWith(src, Options{}) }

// ParseWith is Parse with opts.
func ParseWith(src string, opts Options) (*Module, error) {
	return parseLowered(src, false, LowerExec, opts)
}

// ParseSingle reads the source of compile()'s 'single' mode: a module whose leading string is an
// expression to display, not a docstring.
func ParseSingle(src string) (*Module, error) { return ParseSingleWith(src, Options{}) }

// ParseSingleWith is ParseSingle with opts.
func ParseSingleWith(src string, opts Options) (*Module, error) {
	return parseLowered(src, false, LowerSingle, opts)
}

// ParseTree reads a module as the source spells it, unlowered, every node with its span: the tree
// ast.parse gives (docs/56 §7.93).
func ParseTree(src string, opts Options) (*Module, error) {
	return parseModule(src, false, false, opts)
}

func parseLowered(src string, interactive bool, mode LowerMode, opts Options) (*Module, error) {
	mod, err := parseModule(src, interactive, mode == LowerSingle, opts)
	if err != nil {
		return nil, err
	}
	return Lower(mod, mode)
}

// parseModule reads file input, or a single statement (compile's 'single'), which the tokenizer gets
// as it is: past its last token, the parser takes the end of the input for a newline
// (_PyPegen_fill_token), and then for the dedents of the blocks open.
func parseModule(src string, interactive, single bool, opts Options) (mod *Module, err error) {
	toks, ignores, err := tokenizeLazy(src, interactive, !single, opts)
	if err != nil {
		return nil, err
	}
	if n := len(toks); single && n > 1 && toks[n-1].kind == tEOF && toks[n-2].kind != tNewline && toks[n-2].kind != tDedent {
		end := toks[n-1]
		depth := 0
		for _, t := range toks {
			switch t.kind {
			case tIndent:
				depth++
			case tDedent:
				depth--
			}
		}
		nl := end
		nl.kind = tNewline
		toks = append(toks[:n-1], nl)
		for ; depth > 0; depth-- {
			d := end
			d.kind = tDedent
			toks = append(toks, d)
		}
		toks = append(toks, end)
	}
	p := &parser{toks: toks, interactive: interactive, opts: opts}
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(*SyntaxError)
			if !ok {
				panic(r)
			}
			if t := p.tokenizerFirst(se); t != nil {
				se = t
			}
			mod, err = nil, se
		}
	}()
	mod = &Module{TypeIgnores: ignores}
	for p.peek().kind != tEOF {
		if p.peek().kind == tNewline {
			p.next()
			continue
		}
		mod.Body = append(mod.Body, p.stmt()...)
		if single {
			// One statement, then only blanks and comments (bad_single_statement).
			if last := p.toks[p.i-1]; moreThanComments(TranslateNewlines(src)[min(last.end, len(src)):]) {
				panic(&SyntaxError{Line: last.line, Col: last.col, EndLine: last.line, EndCol: last.endCol,
					Msg: "multiple statements found while compiling a single statement"})
			}
			break
		}
	}
	return mod, nil
}

// moreThanComments reports whether s holds anything but whitespace and comments.
func moreThanComments(s string) bool {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ', '\t', '\n', '\f':
		case '#':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		default:
			return true
		}
	}
	return false
}

// IsCompound reports whether s is a compound statement, which the interactive interpreter ends
// with a blank line.
func IsCompound(s Stmt) bool {
	switch s.(type) {
	case *If, *While, *For, *Try, *With, *FunctionDef, *ClassDef, *Match:
		return true
	}
	return false
}

// ParseInteractive reads one entry of the interactive interpreter: a SyntaxError with Incomplete set
// when the input stops inside a statement, which more lines may finish.
func ParseInteractive(src string) (*Module, error) {
	return parseLowered(src, true, LowerInteractive, Options{})
}

// ParseFuncType reads compile()'s 'func_type' input, a signature type comment: (types) -> type.
// Like CPython's func_type rule, a *type and a **type stand in the list as the types themselves.
func ParseFuncType(src string, opts Options) (args []Expr, ret Expr, err error) {
	toks, _, err := tokenizeLazy(src, false, false, opts)
	if err != nil {
		return nil, nil, err
	}
	p := &parser{toks: toks, opts: opts}
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(*SyntaxError)
			if !ok {
				panic(r)
			}
			args, ret, err = nil, nil, se
		}
	}()
	p.expectOp("(")
	// type_expressions: types, then at most one *type, then at most one **type.
	stars := 0
	for !p.isOp(")") {
		switch {
		case p.acceptOp("**"):
			stars = 2
		case stars == 0 && p.acceptOp("*"):
			stars = 1
		case stars > 0:
			p.fail("invalid syntax")
		}
		args = append(args, p.expr())
		if stars == 2 || !p.acceptOp(",") {
			break
		}
		if p.isOp(")") {
			p.fail("invalid syntax") // no trailing comma
		}
	}
	p.expectOp(")")
	p.expectOp("->")
	ret = p.expr()
	for p.peek().kind == tNewline {
		p.next()
	}
	if t := p.peek(); t.kind != tEOF {
		p.fail("invalid syntax")
	}
	return args, ret, nil
}

// ParseExpression reads the input of eval(): expressions, a tuple when several, then only newlines.
func ParseExpression(src string) (Expr, error) { return ParseExpressionWith(src, Options{}) }

// ParseExpressionWith is ParseExpression with opts.
func ParseExpressionWith(src string, opts Options) (e Expr, err error) {
	toks, _, err := tokenizeLazy(src, false, false, opts)
	if err != nil {
		return nil, err
	}
	p := &parser{toks: toks, opts: opts}
	defer func() {
		if r := recover(); r != nil {
			se, ok := r.(*SyntaxError)
			if !ok {
				panic(r)
			}
			if t := p.tokenizerFirst(se); t != nil {
				se = t
			}
			e, err = nil, se
		}
	}()
	for p.peek().kind == tNewline {
		p.next()
	}
	p.unexpectedIndent()
	e = p.exprList()
	for p.peek().kind == tNewline {
		p.next()
	}
	if t := p.peek(); t.kind != tEOF {
		p.fail("invalid syntax")
	}
	return e, nil
}

// Docstring is a function body's leading string literal.
func Docstring(body []Stmt) (string, bool) {
	if len(body) > 0 {
		if e, ok := body[0].(*ExprStmt); ok {
			if s, ok := e.Value.(*Str); ok {
				return s.S, true
			}
		}
	}
	return "", false
}

type parser struct {
	toks []token
	i    int
	// blockWhat and blockLine name the statement whose block suite reads next, for its error.
	blockWhat string
	blockLine Pos
	// interactive marks input for the REPL, where running out of input mid-statement asks for more.
	interactive bool
	// async is one entry per enclosing function, lambda or class body: whether await may appear.
	async []bool
	// jumps is one entry per enclosing except* block ('s'), loop body ('l') or function ('f'),
	// for the rule that break, continue and return cannot leave an except* block.
	jumps []byte
	// parens is where each parenthesized expression's outermost '(' is: a node that begins with
	// one begins there, as CPython's first-token positions do.
	parens map[any]int32
	opts   Options
	// far is the furthest token the parser has looked at: pegen places its generic error at the
	// last token its first pass fetched.
	far int
}

// warnTok is warn_invalid_escape_sequence for string token t, which the parser has reached: a
// SyntaxWarning (a DeprecationWarning before 3.12's grammar), made the SyntaxError at t when its
// filter makes it an error.
func (p *parser) warnTok(t token) {
	if p.opts.Warn == nil {
		return
	}
	category := "SyntaxWarning"
	if p.opts.Feature && p.opts.FeatureVersion < 12 {
		category = "DeprecationWarning"
	}
	isCategory, err := p.opts.Warn(category, t.warn, int(t.line))
	if err == nil {
		return
	}
	if isCategory {
		p.failTok(t, t.warn)
	}
	panic(&SyntaxError{Line: t.line, Msg: t.warn, Cause: err})
}

// tokenizerFirst is _PyPegen_tokenize_full_source_to_check_for_errors: once the parser has failed
// with se, the tokenizer reads on, and an error it raises with an exception stands instead, as
// does an unclosed bracket opened on a line before se's; nil leaves se.
func (p *parser) tokenizerFirst(se *SyntaxError) *SyntaxError {
	if p.interactive || se.Incomplete {
		return nil
	}
	for _, t := range p.toks {
		if t.kind != tError {
			continue
		}
		if t.err == se {
			return nil
		}
		if t.err.hard || t.err.unclosed && se.Line > t.err.Line {
			return t.err
		}
		return nil
	}
	return nil
}

// since is CHECK_VERSION: syntax of 3.v, an error under an older _feature_version.
func (p *parser) since(v int, what string) {
	if p.opts.Feature && p.opts.FeatureVersion < v {
		p.fail("%s only supported in Python 3.%d and greater", what, v)
	}
}

// jumpOut fails when the innermost of the kinds in stop that encloses is an except* block.
func (p *parser) jumpOut(stop string) {
	for i := len(p.jumps) - 1; i >= 0; i-- {
		if p.jumps[i] == 's' {
			p.fail("'break', 'continue' and 'return' cannot appear in an except* block")
		}
		if strings.IndexByte(stop, p.jumps[i]) >= 0 {
			return
		}
	}
}

func (p *parser) within(kind byte, body func() []Stmt) []Stmt {
	p.jumps = append(p.jumps, kind)
	out := body()
	p.jumps = p.jumps[:len(p.jumps)-1]
	return out
}

func (p *parser) inAsync() bool { return len(p.async) > 0 && p.async[len(p.async)-1] }

func (p *parser) peek() token {
	p.far = max(p.far, p.i)
	t := p.toks[p.i]
	if t.kind == tError {
		panic(t.err)
	}
	return t
}

func (p *parser) next() token {
	t := p.peek()
	if t.warn != "" {
		p.toks[p.i].warn = ""
		p.warnTok(t)
	}
	if t.kind != tEOF {
		p.i++
	}
	return t
}

// off is where the next token starts.
func (p *parser) off() int32 { return int32(p.peek().off) }

// lastEnd is where the last token consumed ends, newlines, indents and dedents passed over.
func (p *parser) lastEnd() int32 {
	for k := p.i - 1; k >= 0; k-- {
		switch p.toks[k].kind {
		case tNewline, tIndent, tDedent, tEOF:
			continue
		}
		return int32(p.toks[k].end)
	}
	return 0
}

// fin gives n the span from start to the end of the last token consumed.
func fin[N interface{ span() *Span }](p *parser, n N, start int32) N {
	sp := n.span()
	sp.Start, sp.End = start, p.lastEnd()
	return n
}

// startOf is where a node beginning with n starts.
func (p *parser) startOf(n any) int32 {
	if o, ok := p.parens[n]; ok {
		return o
	}
	sp, _ := SpanOf(n)
	return sp.Start
}

func (p *parser) paren(e Expr, start int32) Expr {
	if p.parens == nil {
		p.parens = map[any]int32{}
	}
	p.parens[e] = start
	return e
}

// opener records the statement whose block comes next.
func (p *parser) opener(what string, line Pos) { p.blockWhat, p.blockLine = what, line }

// lastLine is the line of the token just consumed.
func (p *parser) lastLine() Pos { return p.toks[p.i-1].line }

// incomplete stops an interactive parse that ran out of input mid-statement.
func (p *parser) incomplete() {
	panic(&SyntaxError{Line: p.peek().line, Col: p.peek().col, Msg: "incomplete input", Incomplete: true})
}

// indentFail is an IndentationError at the next token, as RAISE_INDENTATION_ERROR places it.
func (p *parser) indentFail(format string, a ...any) {
	t := p.peek()
	panic(&SyntaxError{Type: "IndentationError", Line: t.line, Col: t.col, EndLine: t.line, EndCol: t.endCol, Msg: fmt.Sprintf(format, a...)})
}

// unexpectedIndent is _PyPegen_set_syntax_error's error for an INDENT no rule takes: placed where
// the tokenizer stood, after the indent.
func (p *parser) unexpectedIndent() {
	if t := p.peek(); t.kind == tIndent {
		panic(&SyntaxError{Type: "IndentationError", Line: t.line, Col: t.col, EndLine: t.line, EndCol: -1, Msg: "unexpected indent"})
	}
}

// fail is a SyntaxError at the next token, over its range as RAISE_SYNTAX_ERROR places it; the
// generic "invalid syntax" at the furthest token looked at, as _PyPegen_set_syntax_error has it.
func (p *parser) fail(format string, a ...any) {
	t := p.peek()
	msg := fmt.Sprintf(format, a...)
	if msg == "invalid syntax" && p.far > p.i && p.toks[p.far].kind != tError {
		t = p.toks[p.far]
	}
	se := &SyntaxError{Line: t.line, Col: t.col, Msg: msg}
	switch {
	case msg == "invalid syntax" && t.placeless:
		// RAISE_SYNTAX_ERROR_KNOWN_LOCATION at a token of col_offset -1: offsets 0.
		se.Col, se.EndLine, se.EndCol, se.Exact = 0, t.line, 0, true
	case t.endCol > 0:
		se.EndLine, se.EndCol = t.line, t.endCol
	case t.kind == tIndent || t.kind == tDedent || t.kind == tEOF:
		se.EndLine, se.EndCol, se.Exact = t.line, -1, true // a token of no place
	}
	panic(se)
}

func (p *parser) isOp(o string) bool {
	t := p.peek()
	return t.kind == tOp && t.text == o
}

func (p *parser) isKw(k string) bool {
	t := p.peek()
	return t.kind == tName && t.text == k && !t.plain
}

func (p *parser) acceptOp(o string) bool {
	if p.isOp(o) {
		p.next()
		return true
	}
	return false
}

func (p *parser) acceptKw(k string) bool {
	if p.isKw(k) {
		p.next()
		return true
	}
	return false
}

func (p *parser) expectOp(o string) {
	if !p.acceptOp(o) {
		p.fail("invalid syntax")
	}
}

// expectKw and expectOp take a token the grammar requires; its absence is pegen's generic error, as
// none of these is a forced (&&) token.
func (p *parser) expectKw(k string) {
	if !p.acceptKw(k) {
		p.fail("invalid syntax")
	}
}

// colon is a compound statement's ':'. Its absence is "expected ':'" where the grammar forces it
// (&&':' after a def's signature, else, try and finally) and where the line ends there (the
// invalid_*_stmt rules); else the generic error.
func (p *parser) colon() {
	if p.acceptOp(":") {
		return
	}
	w := p.blockWhat
	if p.peek().kind == tNewline || w == "function definition" || strings.HasPrefix(w, "'else'") ||
		strings.HasPrefix(w, "'try'") || strings.HasPrefix(w, "'finally'") {
		p.fail("expected ':'")
	}
	p.fail("invalid syntax")
}

var keywords = map[string]bool{
	"False": true, "None": true, "True": true, "and": true, "as": true, "assert": true, "async": true,
	"await": true, "break": true, "class": true, "continue": true, "def": true, "del": true, "elif": true,
	"else": true, "except": true, "finally": true, "for": true, "from": true, "global": true, "if": true,
	"import": true, "in": true, "is": true, "lambda": true, "nonlocal": true, "not": true, "or": true,
	"pass": true, "raise": true, "return": true, "try": true, "while": true, "with": true, "yield": true,
}

func (p *parser) name() string {
	t := p.peek()
	if t.kind != tName || keywords[t.text] && !t.plain {
		p.fail("invalid syntax")
	}
	p.next()
	return t.text
}

// nameExpr is a Name for the identifier src.
func (p *parser) nameExpr(at Pos, src string) *Name {
	t := p.toks[p.i-1] // the name, just consumed
	return &Name{At: at, Id: src, Span: Span{int32(t.off), int32(t.end)}}
}

// attrExpr is v.src.
func (p *parser) attrExpr(at Pos, v Expr, src string) *Attribute {
	return fin(p, &Attribute{At: at, Value: v, Attr: src}, p.startOf(v))
}

func (p *parser) stmt() []Stmt {
	p.unexpectedIndent()
	if p.isOp("@") {
		var decs []Expr
		for p.acceptOp("@") {
			decs = append(decs, p.namedExpr())
			if p.peek().kind != tNewline {
				p.fail("invalid syntax")
			}
			p.next()
		}
		if p.interactive && p.peek().kind == tEOF {
			p.incomplete()
		}
		switch s := p.stmt(); {
		case len(s) == 1:
			switch d := s[0].(type) {
			case *FunctionDef:
				d.Decorators = decs
				return s
			case *ClassDef:
				d.Decorators = decs
				return s
			}
		}
		p.fail("a decorator must precede def or class")
	}
	t := p.peek()
	if t.kind == tName && !t.plain {
		switch t.text {
		case "if":
			return []Stmt{p.ifStmt()}
		case "while":
			p.next()
			s := &While{At: t.line, Test: p.namedExpr()}
			p.opener("'while' statement", t.line)
			s.Body = p.within('l', p.suite)
			if p.acceptKw("else") {
				p.opener("'else' statement", p.lastLine())
				s.Else = p.suite()
			}
			return []Stmt{fin(p, s, int32(t.off))}
		case "for":
			return []Stmt{p.forStmt(false, int32(t.off))}
		case "def":
			return []Stmt{p.funcDef(false, int32(t.off))}
		case "try":
			return []Stmt{p.tryStmt()}
		case "class":
			p.next()
			s := &ClassDef{At: t.line, Name: p.name()}
			s.TypeParams = p.typeParams()
			if p.acceptOp("(") {
				c := &Call{}
				p.callArgs(c)
				s.Bases, s.Keywords = c.Args, c.Keywords
			}
			p.async = append(p.async, false)
			p.opener("class definition", s.At)
			s.Body = p.within('f', p.suite)
			p.async = p.async[:len(p.async)-1]
			return []Stmt{fin(p, s, int32(t.off))}
		case "with":
			return []Stmt{p.withStmt(false, int32(t.off))}
		case "match":
			if s := p.tryMatch(); s != nil {
				return []Stmt{s}
			}
		case "async":
			p.next()
			switch k := p.peek(); {
			case k.kind == tName && k.text == "def":
				return []Stmt{p.funcDef(true, int32(t.off))}
			case k.kind == tName && (k.text == "for" || k.text == "with"):
				if !p.inAsync() {
					p.fail("'async %s' outside async function", k.text)
				}
				if k.text == "for" {
					return []Stmt{p.forStmt(true, int32(t.off))}
				}
				return []Stmt{p.withStmt(true, int32(t.off))}
			}
			p.fail("invalid syntax")
		}
	}
	return p.simpleStmt()
}

func (p *parser) tryStmt() Stmt {
	start := p.off()
	s := &Try{At: p.next().line}
	p.opener("'try' statement", s.At)
	s.Body = p.suite()
	star, plain := false, false
	for p.isKw("except") {
		hstart := p.off()
		exceptTok := p.next()
		h := &ExceptHandler{At: exceptTok.line}
		isStar := p.acceptOp("*")
		star, plain = star || isStar, plain || !isStar
		if star && plain {
			const msg = "cannot have both 'except' and 'except*' on the same 'try'"
			if isStar {
				p.failRange(exceptTok, p.toks[p.i-1], msg)
			}
			p.failTok(exceptTok, msg)
		}
		if isStar && p.isOp(":") {
			p.fail("expected one or more exception types")
		}
		if !p.isOp(":") {
			h.Type = p.expr()
			if p.isOp(",") {
				p.fail("multiple exception types must be parenthesized")
			}
			if p.acceptKw("as") {
				h.Name = p.name()
			}
		}
		if isStar {
			p.opener("'except*' statement", h.At)
			h.Body = p.within('s', p.suite)
		} else {
			p.opener("'except' statement", h.At)
			h.Body = p.suite()
		}
		if h.Type == nil && p.isKw("except") {
			p.fail("default 'except:' must be last")
		}
		s.Handlers = append(s.Handlers, fin(p, h, hstart))
	}
	if p.acceptKw("else") {
		if len(s.Handlers) == 0 {
			p.fail("invalid syntax")
		}
		p.opener("'else' statement", p.lastLine())
		s.Else = p.suite()
	}
	if p.acceptKw("finally") {
		p.opener("'finally' statement", p.lastLine())
		s.Finally = p.suite()
	}
	if len(s.Handlers) == 0 && s.Finally == nil {
		p.fail("expected 'except' or 'finally' block")
	}
	s.Star = star
	if star {
		p.since(11, "Exception groups are")
	}
	return fin(p, s, start)
}

// fstring is an f-string's parts from its tokens (CPython's fstring rule): FSTRING_MIDDLE text, and
// replacement fields.
func (p *parser) fstring(t token) []Expr {
	// The parser's tokens, for the replacement fields' expressions.
	toks := make([]token, len(t.fs), len(t.fs)+3)
	for k, f := range t.fs {
		toks[k] = f.tok
	}
	for range 3 {
		toks = append(toks, token{kind: tEOF, line: toks[len(t.fs)-1].line, endCol: -1})
	}
	var out []Expr
	for i := 1; ; {
		f := t.fs[i]
		switch f.typ {
		case pytok.FSTRING_END:
			return out
		case pytok.ERRORTOKEN:
			panic(f.tok.err)
		case pytok.FSTRING_MIDDLE:
			if f.end > f.start {
				end := f.end
				if c := t.src[end-1]; (c == '{' || c == '}') && end < len(t.src) && t.src[end] == c {
					end++ // the literal spans both braces of an escape
				}
				out = append(out, &Str{At: f.line, S: p.fsText(t, f, false), Span: t.span(f.start, end)})
			}
			i++
		default:
			var parts []Expr
			parts, i = p.field(t, toks, i)
			out = append(out, parts...)
		}
	}
}

// span is the source's span of offsets start to end.
func (t *token) span(start, end int) Span { return Span{int32(start), int32(end)} }

// fsText is an FSTRING_MIDDLE's text, its escapes decoded unless the f-string is raw. A decoding
// error is reported at the FSTRING_END, as CPython's is.
func (p *parser) fsText(t token, f ftok, spec bool) string {
	s := t.src[f.start:f.end]
	if e := literalUTF8(s, t.raw || !strings.Contains(s, "\\")); e != nil {
		// _PyPegen_decode_fstring_part lets the decode error through as it is.
		panic(&SyntaxError{Msg: decodeMsg(e), Decode: e})
	}
	if t.raw {
		return s
	}
	defer func() {
		r := recover()
		if se, ok := r.(*SyntaxError); ok && spec && se.escape != nil {
			// A format spec's text is decoded apart, its codec error let through.
			r = &SyntaxError{Msg: se.Msg, Decode: se.escape}
		} else if ok && se.Line == 0 {
			end := t.fs[len(t.fs)-1].tok
			se.Line, se.Col = end.line, end.col
			if end.endCol > 0 {
				se.EndLine, se.EndCol = end.line, end.endCol
			}
		}
		if r != nil {
			panic(r)
		}
	}()
	out, bad := unescapeWarn(s)
	// An escaped brace the tokenizer has warned of already. The f-string's last token is the one
	// the parser holds when it decodes the parts.
	if bad != "" && !strings.HasSuffix(bad, "\\{'") && !strings.HasSuffix(bad, "\\}'") {
		end := t.fs[len(t.fs)-1].tok
		end.warn = bad
		p.warnTok(end)
	}
	return out
}

// field is fstring_replacement_field from the '{' at fs[i]: '{' expression ['='] ['!' NAME]
// [':' spec] '}', with invalid_replacement_field's errors. It returns the parts (a debug '=' puts
// its text first) and the index after the '}'. toks are the parser's tokens for t.fs.
func (p *parser) field(t token, toks []token, i int) ([]Expr, int) {
	fs := t.fs
	// tok is the token at k, the tokenizer's error when the tokens stop there.
	tok := func(k int) ftok {
		f := fs[min(k, len(fs)-1)]
		if f.typ == pytok.ERRORTOKEN {
			panic(f.tok.err)
		}
		return f
	}
	at := func(s ...string) bool {
		f := tok(i)
		for _, o := range s {
			if f.op(o) {
				return true
			}
		}
		return false
	}
	fail := func(k int, format string, a ...any) { p.failTok(tok(k).tok, fmt.Sprintf(format, a...)) }
	open := fs[i]
	i++
	if at("=", "!", ":", "}") {
		fail(i, "f-string: valid expression required before '%s'", fs[i].tok.text)
	}
	value, n := p.fieldExpr(toks[i:])
	if value == nil {
		fail(i, "f-string: expecting a valid expression after '{'")
	}
	i += n
	fv := &FormattedValue{At: open.line, Value: value}
	if !at("=", "!", ":", "}") {
		fail(i, "f-string: expecting '=', or '!', or ':', or '}'")
	}
	debug := at("=")
	if debug {
		i++
		if !at("!", ":", "}") {
			fail(i, "f-string: expecting '!', or ':', or '}'")
		}
	}
	var meta ftok
	if debug {
		meta = fs[i]
	}
	conv := -1
	if at("!") {
		bang := fs[i]
		i++
		switch {
		case at(":", "}"):
			fail(i, "f-string: missing conversion character")
		case tok(i).tok.kind != tName:
			fail(i, "f-string: invalid conversion character")
		case fs[i].start != bang.end:
			p.failRange(bang.tok, fs[i].tok, "f-string: conversion type must come right after the exclamanation mark")
		}
		conv = i
		i++
		if !at(":", "}") {
			fail(i, "f-string: expecting ':' or '}'")
		}
	}
	if at(":") {
		colon := fs[i]
		i++
		spec := &JoinedStr{At: open.line, Span: t.span(colon.start, colon.start)}
		for !at("}") {
			if f := tok(i); f.typ == pytok.FSTRING_MIDDLE {
				if f.end > f.start {
					spec.Values = append(spec.Values, &Str{At: f.line, S: p.fsText(t, f, true), Span: t.span(f.start, f.end)})
				}
				i++
				continue
			}
			if !at("{") {
				fail(i, "f-string: expecting '}', or format specs")
			}
			var parts []Expr
			parts, i = p.field(t, toks, i)
			spec.Values = append(spec.Values, parts...)
		}
		spec.End = t.span(0, fs[i].start).End
		fv.Spec = spec
	}
	if conv >= 0 {
		// _PyPegen_formatted_value's check, once the whole field has matched.
		c := fs[conv].tok.text
		if len(c) != 1 || !strings.Contains("sra", c) {
			// %R of a NAME: an identifier needs no escaping.
			fail(conv, "f-string: invalid conversion character '%s': expected 's', 'r', or 'a'", c)
		}
		fv.Conv = c[0]
	}
	fv.Span = t.span(open.start, fs[i].end)
	var parts []Expr
	if debug {
		parts = append(parts, &Str{At: open.line, S: meta.meta, Span: t.span(open.end, meta.start)})
		if fv.Conv == 0 && fv.Spec == nil {
			fv.Conv = 'r'
		}
	}
	return append(parts, fv), i + 1
}

// fieldExpr parses a replacement field's (yield_expr | star_expressions) from its tokens toks, and
// how many it took; nil when no expression starts there. A pegen rule that fails further on still
// matches the longest prefix that parses, so a generic failure parses again with the tokens cut
// short, from the furthest one looked at back.
func (p *parser) fieldExpr(toks []token) (Expr, int) {
	sp := *p
	parse := func(toks []token) (e Expr, se *SyntaxError) {
		sp.toks, sp.i, sp.far = toks, 0, 0
		defer func() {
			if r := recover(); r != nil {
				var ok bool
				if se, ok = r.(*SyntaxError); !ok {
					panic(r)
				}
			}
		}()
		if sp.isKw("yield") {
			return sp.yieldExpr(), nil
		}
		return sp.exprList(), nil
	}
	e, se := parse(toks)
	if se == nil {
		return e, sp.i
	}
	if se.Msg != "invalid syntax" {
		panic(se)
	}
	sp.opts.Warn = nil
	for cut := sp.far; cut > 0; cut-- {
		c := slices.Clone(toks)
		t := toks[cut]
		c[cut] = token{kind: tFMid, line: t.line, col: t.col, endCol: t.col, off: t.off, end: t.off}
		if e, se := parse(c); se == nil {
			return e, sp.i
		}
	}
	return nil, 0
}

// annotation records a parameter's annotation; a lambda's parameters (end ":") have none.
func (p *parser) annotation(a *Arguments, name, end string) {
	if end != ":" && p.acceptOp(":") {
		a.Annotations = append(a.Annotations, ArgAnnotation{name, p.expr()})
	}
}

// starAnnotation is *args's annotation, which may be starred (PEP 646).
func (p *parser) starAnnotation(a *Arguments, name, end string) {
	if end == ":" || !p.acceptOp(":") {
		return
	}
	at, start := p.peek().line, p.off()
	if !p.acceptOp("*") {
		a.Annotations = append(a.Annotations, ArgAnnotation{name, p.expr()})
		return
	}
	a.Annotations = append(a.Annotations, ArgAnnotation{name, fin(p, &Starred{At: at, Value: p.expr()}, start)})
}

// tryMatch parses a match statement when the line is one: `match subject:` and an indented case.
// match and case are soft keywords, so anything else leaves the tokens for an ordinary statement.
func (p *parser) tryMatch() (s *Match) {
	save := p.i
	header := func() (subject Expr, ok bool) {
		defer func() {
			if recover() != nil {
				ok = false
			}
		}()
		p.next()
		subject = p.subjectExpr()
		ok = p.acceptOp(":") && p.peek().kind == tNewline && p.toks[p.i+1].kind == tIndent &&
			p.toks[p.i+2].kind == tName && p.toks[p.i+2].text == "case"
		return subject, ok
	}
	at, start := p.peek().line, p.off()
	subject, ok := header()
	if !ok {
		p.i = save
		return nil
	}
	p.next()
	p.next()
	s = &Match{At: at, Subject: subject}
	for p.peek().kind == tName && p.peek().text == "case" {
		caseLine := p.next().line
		c := &MatchCase{Pattern: p.patterns()}
		if p.acceptKw("if") {
			c.Guard = p.namedExpr()
		}
		p.opener("'case' statement", caseLine)
		c.Body = p.suite()
		s.Cases = append(s.Cases, c)
		for p.peek().kind == tNewline {
			p.next()
		}
	}
	if p.peek().kind != tDedent && p.peek().kind != tEOF {
		p.fail("invalid syntax")
	}
	p.next()
	p.since(10, "Pattern matching is")
	return fin(p, s, start)
}

// patterns is a case's pattern: an open sequence (a, b) when it has a top-level comma.
func (p *parser) patterns() Pattern {
	at := p.peek().line
	first := p.pattern(true)
	if !p.isOp(",") {
		return first
	}
	seq := &MatchSequence{At: at, Patterns: []Pattern{first}}
	for p.acceptOp(",") && !p.isOp(":") && !p.isKw("if") {
		seq.Patterns = append(seq.Patterns, p.pattern(true))
	}
	return fin(p, seq, p.startOf(first))
}

// pattern is an or-pattern, optionally `as name`; star allows *name (inside a sequence).
func (p *parser) pattern(star bool) Pattern {
	at, start := p.peek().line, p.off()
	if star && p.acceptOp("*") {
		n := p.name()
		if n == "_" {
			n = ""
		}
		return fin(p, &MatchStar{At: at, Name: n}, start)
	}
	var pat Pattern = p.closedPattern()
	if p.isOp("|") {
		or := &MatchOr{At: at, Patterns: []Pattern{pat}}
		for p.acceptOp("|") {
			or.Patterns = append(or.Patterns, p.closedPattern())
		}
		pat = fin(p, or, start)
	}
	if p.acceptKw("as") {
		n := p.name()
		if n == "_" {
			p.fail("cannot use '_' as a target")
		}
		pat = fin(p, &MatchAs{At: at, Pattern: pat, Name: n}, start)
	}
	return pat
}

// signedNumber is a pattern's signed_number, or a string literal's run of strings: a literal and
// no operation on it.
func (p *parser) signedNumber() Expr {
	if t := p.peek(); t.kind == tOp && t.text == "-" {
		p.next()
		if n := p.peek(); n.kind != tInt && n.kind != tFloat && n.kind != tImag {
			p.fail("invalid syntax")
		}
		return fin(p, &UnaryOp{At: t.line, Op: "-", Operand: p.atom()}, int32(t.off))
	}
	return p.atom()
}

func (p *parser) closedPattern() Pattern {
	t := p.peek()
	start := int32(t.off)
	switch {
	case t.kind == tInt || t.kind == tFloat || t.kind == tImag || t.kind == tStr || t.kind == tBytes || t.kind == tOp && t.text == "-":
		numTok := t
		if t.kind == tOp {
			numTok = p.toks[p.i+1]
		}
		v := p.signedNumber()
		if op := p.peek(); op.kind == tOp && (op.text == "+" || op.text == "-") {
			if numTok.kind == tImag {
				p.failTok(numTok, "real number required in complex literal") // _PyPegen_ensure_real
			}
			p.next()
			im := p.peek()
			switch im.kind {
			case tImag:
			case tInt, tFloat:
				p.failTok(im, "imaginary number required in complex literal") // _PyPegen_ensure_imaginary
			default:
				p.fail("invalid syntax")
			}
			p.next()
			imag := &Imag{At: im.line, V: im.f, Span: Span{int32(im.off), int32(im.end)}}
			v = fin(p, &BinOp{At: t.line, Op: op.text, Left: v, Right: imag}, p.startOf(v))
		}
		return fin(p, &MatchValue{At: t.line, Value: v}, start)
	case t.kind == tFStr:
		p.fail("patterns may only match literals and attribute lookups")
	case t.kind == tName && (t.text == "None" || t.text == "True" || t.text == "False"):
		p.next()
		return fin(p, &MatchSingleton{At: t.line, Value: t.text}, start)
	case t.kind == tName:
		p.next()
		var e Expr = p.nameExpr(t.line, t.text)
		dotted := false
		for p.acceptOp(".") {
			e = p.attrExpr(t.line, e, p.name())
			dotted = true
		}
		switch {
		case p.isOp("("):
			return p.classPattern(e, t.line)
		case dotted:
			return fin(p, &MatchValue{At: t.line, Value: e}, start)
		case t.text == "_":
			return fin(p, &MatchAs{At: t.line}, start)
		}
		return fin(p, &MatchAs{At: t.line, Name: t.text}, start)
	case t.kind == tOp && t.text == "(":
		p.next()
		if p.acceptOp(")") {
			return fin(p, &MatchSequence{At: t.line}, start)
		}
		first := p.pattern(true)
		if !p.isOp(",") {
			p.expectOp(")")
			if _, starred := first.(*MatchStar); starred {
				p.fail("cannot use starred expression here")
			}
			return first
		}
		seq := &MatchSequence{At: t.line, Patterns: []Pattern{first}}
		for p.acceptOp(",") && !p.isOp(")") {
			seq.Patterns = append(seq.Patterns, p.pattern(true))
		}
		p.expectOp(")")
		return fin(p, seq, start)
	case t.kind == tOp && t.text == "[":
		p.next()
		seq := &MatchSequence{At: t.line}
		for !p.isOp("]") {
			seq.Patterns = append(seq.Patterns, p.pattern(true))
			if !p.acceptOp(",") {
				break
			}
		}
		p.expectOp("]")
		return fin(p, seq, start)
	case t.kind == tOp && t.text == "{":
		p.next()
		m := &MatchMapping{At: t.line}
		for !p.isOp("}") {
			if p.acceptOp("**") {
				if p.isKw("_") || p.peek().text == "_" {
					p.fail("invalid syntax") // pattern_capture_target: !"_" NAME
				}
				m.Rest = p.name()
				p.acceptOp(",")
				break
			}
			var key Expr
			switch k := p.closedPattern().(type) {
			case *MatchValue:
				key = k.Value
			case *MatchSingleton:
				key = &Const{At: k.At, V: k.Value, Span: k.Span}
			default:
				p.fail("mapping pattern keys may only match literals and attribute lookups")
			}
			p.expectOp(":")
			m.Keys = append(m.Keys, key)
			m.Patterns = append(m.Patterns, p.pattern(false))
			if !p.acceptOp(",") {
				break
			}
		}
		p.expectOp("}")
		return fin(p, m, start)
	}
	p.fail("invalid syntax")
	return nil
}

func (p *parser) classPattern(cls Expr, at Pos) Pattern {
	p.expectOp("(")
	c := &MatchClass{At: at, Cls: cls}
	// invalid_class_pattern's run of positional patterns after keyword ones, reported once the
	// arguments are read, as pegen's second pass finds it.
	var late []Pattern
	for !p.isOp(")") {
		if t := p.peek(); t.kind == tName && p.toks[p.i+1].kind == tOp && p.toks[p.i+1].text == "=" {
			if len(late) > 0 {
				break
			}
			c.KwdAttrs = append(c.KwdAttrs, p.name())
			p.next()
			c.KwdPatterns = append(c.KwdPatterns, p.pattern(false))
		} else {
			x := p.pattern(false)
			if len(c.KwdAttrs) > 0 {
				late = append(late, x)
			}
			c.Patterns = append(c.Patterns, x)
		}
		if !p.acceptOp(",") {
			break
		}
	}
	if len(late) > 0 {
		p.failSpans(late[0], late[len(late)-1], "positional patterns follow keyword patterns")
	}
	p.expectOp(")")
	return fin(p, c, p.startOf(cls))
}

// parameters parses a def's (end ")") or a lambda's (end ":") parameters, with CPython's grammar
// and the errors of its invalid_parameters, invalid_star_etc, invalid_kwds and invalid_default rules,
// each placed where pegen places it.
func (p *parser) parameters(end string) *Arguments {
	a := &Arguments{}
	lambda := end == ":"
	star, slash := false, false
	defer func() {
		if slash {
			p.since(8, "Positional-only parameters are")
		}
	}()
	// tc takes the type comment a def's parameter may have after its comma or before the ')'.
	bare := false
	tc := func(name string) {
		if lambda || p.peek().kind != tTypeComment {
			return
		}
		if name == "" {
			if bare {
				p.fail("bare * has associated type comment")
			}
			return // after '/': no rule takes it
		}
		if a.TypeComments == nil {
			a.TypeComments = map[string]string{}
		}
		a.TypeComments[name] = p.next().text
	}
	// param parses a name and its annotation, recording its span; tok is its first token.
	param := func(starred bool) (name string, sp Span) {
		st := p.off()
		name = p.name()
		if starred {
			p.starAnnotation(a, name, end)
		} else {
			p.annotation(a, name, end)
		}
		a.span(name, st, p.lastEnd())
		return name, a.Spans[name]
	}
	isOp := func(k int, o string) bool {
		t := p.toks[min(p.i+k, len(p.toks)-1)]
		return t.kind == tOp && t.text == o
	}
	for !p.isOp(end) {
		name := ""
		bare = false
		switch t := p.peek(); {
		case p.isOp("/"):
			switch {
			case len(a.Args) == 0 && !slash && !star && (isOp(1, ",") || isOp(1, end)):
				p.failTok(t, "at least one argument must precede /")
			case star:
				p.failTok(t, "/ must be ahead of *")
			case slash:
				p.failTok(t, "/ may appear only once")
			}
			p.next()
			slash = true
			a.PosOnly, a.Args = a.Args, nil
			if p.isOp("*") {
				p.failTok(p.peek(), "expected comma between / and *")
			}
		case p.isOp("**"):
			p.next()
			a.KwArg, _ = param(false)
			if p.isOp("=") {
				p.failTok(p.peek(), "var-keyword argument cannot have default value")
			}
			if p.acceptOp(",") {
				tc(a.KwArg)
				switch next := p.peek(); {
				case p.isOp("*") || p.isOp("**") || p.isOp("/"):
					p.failTok(next, "arguments cannot follow var-keyword argument")
				case next.kind == tName:
					_, sp := param(false)
					p.failSpan(next.line, sp, "arguments cannot follow var-keyword argument")
				}
			}
			tc(a.KwArg)
			if !p.isOp(end) {
				p.fail("invalid syntax")
			}
			return a
		case p.isOp("*"):
			if star {
				if isOp(1, ",") || p.toks[min(p.i+1, len(p.toks)-1)].kind == tName {
					p.failTok(t, "* argument may appear only once")
				}
				p.fail("invalid syntax")
			}
			p.next()
			star = true
			if !p.isOp(",") && !p.isOp(end) {
				a.VarArg, _ = param(true)
				name = a.VarArg
				if p.isOp("=") {
					p.failTok(p.peek(), "var-positional argument cannot have default value")
				}
			} else if p.isOp(end) || isOp(1, end) || isOp(1, "**") {
				if lambda {
					p.next()
					p.fail("named arguments must follow bare *")
				}
				p.failTok(t, "named arguments must follow bare *")
			} else {
				bare = true
			}
		case p.isOp("("):
			// Function parameters cannot be parenthesized: '(' names [','] ')'.
			k := 1
			for p.toks[min(p.i+k, len(p.toks)-1)].kind == tName {
				if !isOp(k+1, ",") {
					k++
					break
				}
				k += 2
			}
			if k > 1 && isOp(k, ")") {
				what := "Function parameters"
				if lambda {
					what = "Lambda expression parameters"
				}
				p.failRange(t, p.toks[p.i+k], what+" cannot be parenthesized")
			}
			p.fail("invalid syntax")
		default:
			var sp Span
			nameTok := p.peek()
			name, sp = param(false)
			var def Expr
			if p.isOp("=") {
				eq := p.next()
				if p.isOp(")") || p.isOp(",") {
					p.failTok(eq, "expected default value expression")
				}
				def = p.expr()
			}
			switch {
			case star:
				a.KwOnly = append(a.KwOnly, name)
				a.KwDefaults = append(a.KwDefaults, def)
			case def != nil:
				a.Args = append(a.Args, name)
				a.Defaults = append(a.Defaults, def)
			case len(a.Defaults) > 0:
				p.failSpan(nameTok.line, sp, "parameter without a default follows parameter with a default")
			default:
				a.Args = append(a.Args, name)
			}
		}
		if !p.acceptOp(",") {
			if p.isOp(end) || p.peek().kind == tTypeComment {
				tc(name)
			}
			break
		}
		tc(name)
	}
	return a
}

// comprehensionTarget is invalid_comprehension: a list or set display of several elements, or of
// one with a trailing comma, before a comprehension's for.
func (p *parser) comprehensionTarget(elts []Expr) {
	if !p.atCompFor() {
		return
	}
	const msg = "did you forget parentheses around the comprehension target?"
	if prev := p.toks[p.i-1]; prev.kind == tOp && prev.text == "," && len(elts) == 1 {
		sa, _ := SpanOf(elts[0])
		panic(&SyntaxError{Line: elts[0].Line(), Msg: msg, Where: &Span{sa.Start, int32(prev.end)}})
	}
	if len(elts) > 1 {
		p.failSpans(elts[0], elts[len(elts)-1], msg)
	}
}

// failTok is RAISE_SYNTAX_ERROR_KNOWN_LOCATION at token t.
func (p *parser) failTok(t token, msg string) {
	se := &SyntaxError{Line: t.line, Col: t.col, Msg: msg}
	if t.endCol > 0 {
		se.EndLine, se.EndCol = t.line, t.endCol
	}
	panic(se)
}

// failRange is RAISE_SYNTAX_ERROR_KNOWN_RANGE from token a to token b.
func (p *parser) failRange(a, b token, msg string) {
	panic(&SyntaxError{Line: a.line, Col: a.col, EndLine: b.line, EndCol: b.endCol, Msg: msg})
}

// failSpan is RAISE_SYNTAX_ERROR_KNOWN_LOCATION over span sp, which starts on line.
func (p *parser) failSpan(line Pos, sp Span, msg string) {
	panic(&SyntaxError{Line: line, Msg: msg, Where: &sp})
}

func (p *parser) ifStmt() Stmt {
	t := p.next() // if or elif
	s := &If{At: t.line, Test: p.namedExpr()}
	defer fin(p, s, int32(t.off))
	p.opener("'"+t.text+"' statement", t.line)
	s.Body = p.suite()
	switch {
	case p.isKw("elif"):
		s.Else = []Stmt{p.ifStmt()}
	case p.acceptKw("else"):
		p.opener("'else' statement", p.lastLine())
		s.Else = p.suite()
	}
	return s
}

// suite is the block after a colon: statements on the same line, or an indented block.
func (p *parser) suite() []Stmt {
	p.colon()
	return p.block()
}

// suiteTC is suite where the grammar takes a type comment after the colon (for, with).
func (p *parser) suiteTC() ([]Stmt, string) {
	p.colon()
	tc := p.typeComment()
	return p.block(), tc
}

// funcTypeComment is func_type_comment: a type comment after a def's colon, or alone on the next
// line before the indented body.
func (p *parser) funcTypeComment() string {
	k := func(i int) tokKind { return p.toks[min(p.i+i, len(p.toks)-1)].kind }
	switch {
	case k(0) == tTypeComment:
		if k(1) == tNewline && k(2) == tTypeComment && k(3) == tNewline && k(4) == tIndent {
			p.i += 4 // invalid_double_type_comments, raised at the INDENT
			p.fail("Cannot have two type comments on def")
		}
		return p.next().text
	case k(0) == tNewline && k(1) == tTypeComment && k(2) == tNewline && k(3) == tIndent:
		p.next()
		return p.next().text
	}
	return ""
}

// typeComment takes a `# type:` comment when one comes next.
func (p *parser) typeComment() string {
	if p.peek().kind != tTypeComment {
		return ""
	}
	return p.next().text
}

// block is a suite after its colon.
func (p *parser) block() []Stmt {
	if p.peek().kind != tNewline {
		return p.simpleStmt()
	}
	p.next()
	if p.peek().kind != tIndent {
		if p.peek().kind == tEOF && p.interactive {
			p.incomplete()
		}
		if p.blockWhat != "" {
			p.indentFail("expected an indented block after %s on line %d", p.blockWhat, p.blockLine)
		}
		p.indentFail("expected an indented block")
	}
	p.blockWhat = ""
	p.next()
	var body []Stmt
	for p.peek().kind != tDedent && p.peek().kind != tEOF {
		if p.peek().kind == tNewline {
			p.next()
			continue
		}
		body = append(body, p.stmt()...)
	}
	p.next()
	return body
}

func (p *parser) simpleStmt() []Stmt {
	var out []Stmt
	for {
		out = append(out, p.smallStmt())
		if !p.acceptOp(";") || p.peek().kind == tNewline {
			break
		}
	}
	if p.peek().kind != tNewline && p.peek().kind != tEOF {
		p.fail("invalid syntax")
	}
	p.next()
	return out
}

// typeParams parses a PEP 695 type parameter list, [T, T: bound, T: (a, b), *Ts, **P], if one
// follows; nil if none does.
func (p *parser) typeParams() []*TypeParam {
	if !p.acceptOp("[") {
		return nil
	}
	var out []*TypeParam
	seen := map[string]bool{}
	for !p.isOp("]") {
		tpStart := p.off()
		tp := &TypeParam{At: p.peek().line}
		switch {
		case p.acceptOp("*"):
			tp.Kind = '*'
		case p.acceptOp("**"):
			tp.Kind = '%'
		}
		tp.Src = p.name()
		tp.Name = tp.Src
		if seen[tp.Name] {
			p.fail("duplicate type parameter '%s'", tp.Name)
		}
		seen[tp.Name] = true
		if p.acceptOp(":") {
			if tp.Kind != 0 {
				p.fail("cannot use bound with %s", map[byte]string{'*': "TypeVarTuple", '%': "ParamSpec"}[tp.Kind])
			}
			tp.Bound = p.expr()
		}
		out = append(out, fin(p, tp, tpStart))
		if !p.acceptOp(",") {
			break
		}
	}
	p.expectOp("]")
	if len(out) == 0 {
		p.fail("Type parameter list cannot be empty")
	}
	p.since(12, "Type parameter lists are")
	return out
}

// isTypeAlias reports a `type` statement ahead: the soft keyword, a name, then = or [.
func (p *parser) isTypeAlias() bool {
	if t := p.peek(); t.kind != tName || t.text != "type" || p.i+2 >= len(p.toks) {
		return false
	}
	n, after := p.toks[p.i+1], p.toks[p.i+2]
	return n.kind == tName && !keywords[n.text] && after.kind == tOp && (after.text == "=" || after.text == "[")
}

func (p *parser) smallStmt() Stmt {
	t := p.peek()
	start := int32(t.off)
	if p.isTypeAlias() {
		p.next()
		s := &TypeAlias{At: t.line, Name: p.nameExpr(t.line, p.name())}
		s.TypeParams = p.typeParams()
		p.expectOp("=")
		s.Value = p.expr()
		p.since(12, "Type statement is")
		return fin(p, s, start)
	}
	if t.kind == tName {
		switch t.text {
		case "pass":
			p.next()
			return fin(p, &Pass{At: t.line}, start)
		case "break":
			p.jumpOut("lf")
			p.next()
			return fin(p, &Break{At: t.line}, start)
		case "continue":
			p.jumpOut("lf")
			p.next()
			return fin(p, &Continue{At: t.line}, start)
		case "return":
			p.jumpOut("f")
			p.next()
			s := &Return{At: t.line}
			if p.peek().kind != tNewline && !p.isOp(";") {
				s.Value = p.exprList()
			}
			return fin(p, s, start)
		case "global":
			p.next()
			s := &Global{At: t.line, Names: []string{p.name()}}
			for p.acceptOp(",") {
				s.Names = append(s.Names, p.name())
			}
			return fin(p, s, start)
		case "nonlocal":
			p.next()
			s := &Nonlocal{At: t.line, Names: []string{p.name()}}
			for p.acceptOp(",") {
				s.Names = append(s.Names, p.name())
			}
			return fin(p, s, start)
		case "raise":
			p.next()
			s := &Raise{At: t.line}
			if p.peek().kind != tNewline && !p.isOp(";") {
				s.Exc = p.expr()
				if p.acceptKw("from") {
					s.Cause = p.expr()
				}
			}
			return fin(p, s, start)
		case "assert":
			p.next()
			s := &Assert{At: t.line, Test: p.expr()}
			if p.acceptOp(",") {
				s.Msg = p.expr()
			}
			return fin(p, s, start)
		case "del":
			p.next()
			s := &Delete{At: t.line}
			for {
				if p.isOp("*") && !startsExpr(p.toks[p.i+1]) {
					p.fail("invalid syntax") // no del_target starts with '*'
				}
				e := p.starExpr(p.bitOr)
				p.targetError(e, delTargets)
				s.Targets = append(s.Targets, e)
				if !p.acceptOp(",") || p.peek().kind == tNewline || p.isOp(";") {
					break
				}
			}
			return fin(p, s, start)
		case "yield":
			y := p.yieldExpr()
			if p.isOp("=") {
				p.failNode(y, "assignment to yield expression not possible")
			}
			return fin(p, &ExprStmt{At: t.line, Value: y}, start)
		case "import":
			p.next()
			s := &Import{At: t.line}
			for {
				astart := p.off()
				a := Alias{Name: p.dottedName()}
				if p.acceptKw("as") {
					a.AsName = p.name()
				}
				a.Span = Span{astart, p.lastEnd()}
				s.Names = append(s.Names, a)
				if !p.acceptOp(",") {
					break
				}
			}
			return fin(p, s, start)
		case "from":
			p.next()
			s := &ImportFrom{At: t.line}
			for {
				if p.acceptOp(".") {
					s.Level++
				} else if p.acceptOp("...") {
					s.Level += 3
				} else {
					break
				}
			}
			if s.Level == 0 || !p.isKw("import") {
				s.Module = p.dottedName()
			}
			p.expectKw("import")
			if p.acceptOp("*") {
				st := p.toks[p.i-1]
				s.Names = []Alias{{Name: "*", Span: Span{int32(st.off), int32(st.end)}}}
				return fin(p, s, start)
			}
			paren := p.acceptOp("(")
			for {
				astart := p.off()
				a := Alias{Name: p.name()}
				if p.acceptKw("as") {
					a.AsName = p.name()
				}
				a.Span = Span{astart, p.lastEnd()}
				s.Names = append(s.Names, a)
				if !p.acceptOp(",") || paren && p.isOp(")") {
					break
				}
			}
			if paren {
				p.expectOp(")")
			}
			return fin(p, s, start)
		}
	}
	firstTok := p.i
	first := p.exprList()
	if p.acceptOp(":") {
		// invalid_assignment's annotation rules.
		switch f := first.(type) {
		case *Name, *Attribute, *Subscript:
		case *List, *Tuple:
			t, bare := f.(*Tuple)
			if _, paren := p.parens[f]; paren || !bare || len(t.Elts) == 0 || p.toks[firstTok].kind == tOp && p.toks[firstTok].text == "[" {
				p.failNode(f, "only single target (not %s) can be annotated", exprName(f))
			}
			p.failNode(t.Elts[0], "only single target (not tuple) can be annotated")
		default:
			p.failNode(f, "illegal target for annotation")
		}
		ann := p.expr()
		var value Expr
		if p.acceptOp("=") {
			value = p.rhs()
		}
		simple := p.toks[firstTok].kind != tOp || p.toks[firstTok].text != "("
		_, isName := first.(*Name)
		if isName && simple {
			p.since(6, "Variable annotation syntax is")
		} else {
			p.since(6, "Variable annotations syntax is")
		}
		return fin(p, &AnnAssign{At: first.Line(), Target: first, Annotation: ann, Value: value, Simple: isName && simple}, p.startOf(first))
	}
	if t := p.peek(); t.kind == tOp && strings.HasSuffix(t.text, "=") && len(t.text) >= 2 && t.text != "==" && t.text != "<=" && t.text != ">=" && t.text != "!=" && t.text != ":=" {
		p.next()
		switch first.(type) {
		case *Name, *Attribute, *Subscript:
		default:
			p.failNode(first, "'%s' is an illegal expression for augmented assignment", exprName(first))
		}
		if t.text == "@=" {
			defer p.since(5, "The '@' operator is")
		}
		return fin(p, &AugAssign{At: first.Line(), Target: first, Op: strings.TrimSuffix(t.text, "="), Value: p.rhs()}, p.startOf(first))
	}
	if !p.isOp("=") {
		if n, ok := first.(*Name); ok && (n.Id == "print" || n.Id == "exec") && startsExpr(p.peek()) {
			// invalid_legacy_expression: print or exec used as a statement.
			if b := p.tryExpr(); b != nil {
				p.failSpans(n, b, fmt.Sprintf("Missing parentheses in call to '%s'. Did you mean %s(...)?", n.Id, n.Id))
			}
		}
		return fin(p, &ExprStmt{At: first.Line(), Value: first}, p.startOf(first))
	}
	s := &Assign{At: first.Line()}
	value := first
	for p.acceptOp("=") {
		s.Targets = append(s.Targets, value)
		value = p.rhs()
	}
	s.Value = value
	if t := s.Targets[0]; len(s.Targets) == 1 && !p.isOp(":=") && p.isTargetMistake(t) {
		p.failNode(t, "cannot assign to %s here. Maybe you meant '==' instead of '='?", exprName(t))
	}
	for _, t := range s.Targets {
		switch t.(type) {
		case *Yield, *YieldFrom:
			p.failNode(t, "assignment to yield expression not possible")
		}
		checkTarget(p, t)
	}
	s.TypeComment = p.typeComment()
	return fin(p, s, p.startOf(first))
}

// The kinds of target _PyPegen_get_invalid_target looks for.
const (
	starTargets = iota
	delTargets
	forTargets
)

// invalidTarget is _PyPegen_get_invalid_target: the part of e that cannot be a target of kind, nil
// when all of it can. Lists and tuples are searched, a starred value too unless deleting, and a
// for target's `a in b` (a comparison when parsed as an expression) on its left.
func invalidTarget(e Expr, kind int) Expr {
	switch e := e.(type) {
	case *List:
		return firstInvalid(e.Elts, kind)
	case *Tuple:
		return firstInvalid(e.Elts, kind)
	case *Starred:
		if kind == delTargets {
			return e
		}
		return invalidTarget(e.Value, kind)
	case *Compare:
		if kind == forTargets {
			if e.Ops[0] == "in" {
				return invalidTarget(e.Left, kind)
			}
			return nil
		}
		return e
	case *Name, *Subscript, *Attribute:
		return nil
	}
	return e
}

func firstInvalid(elts []Expr, kind int) Expr {
	for _, x := range elts {
		if bad := invalidTarget(x, kind); bad != nil {
			return bad
		}
	}
	return nil
}

// exprName is _PyPegen_get_expr_name: what an error calls e.
func exprName(e Expr) string {
	switch e := e.(type) {
	case *Attribute:
		return "attribute"
	case *Subscript:
		return "subscript"
	case *Starred:
		return "starred"
	case *Name:
		return "name"
	case *List:
		return "list"
	case *Tuple:
		return "tuple"
	case *Lambda:
		return "lambda"
	case *Call:
		return "function call"
	case *BoolOp, *BinOp, *UnaryOp:
		return "expression"
	case *GeneratorExp:
		return "generator expression"
	case *Yield, *YieldFrom:
		return "yield expression"
	case *Await:
		return "await expression"
	case *ListComp:
		return "list comprehension"
	case *SetComp:
		return "set comprehension"
	case *DictComp:
		return "dict comprehension"
	case *Dict:
		return "dict literal"
	case *Set:
		return "set display"
	case *JoinedStr, *FormattedValue:
		return "f-string expression"
	case *Const:
		switch e.V {
		case "None", "True", "False":
			return e.V
		case "Ellipsis":
			return "ellipsis"
		}
		return "literal"
	case *Int, *Float, *Imag, *Complex, *Str, *Bytes:
		return "literal"
	case *Compare:
		return "comparison"
	case *IfExp:
		return "conditional expression"
	case *NamedExpr:
		return "named expression"
	}
	return "expression"
}

// failNode is RAISE_SYNTAX_ERROR_KNOWN_LOCATION: msg over node n's own range.
func (p *parser) failNode(n Node, format string, a ...any) {
	sp, _ := SpanOf(n)
	panic(&SyntaxError{Line: n.Line(), Msg: fmt.Sprintf(format, a...), Where: &sp})
}

// targetError is RAISE_SYNTAX_ERROR_INVALID_TARGET for e, when part of it cannot be a target.
func (p *parser) targetError(e Expr, kind int) {
	bad := invalidTarget(e, kind)
	if bad == nil {
		return
	}
	if kind == delTargets {
		p.failNode(bad, "cannot delete %s", exprName(bad))
	}
	p.failNode(bad, "cannot assign to %s", exprName(bad))
}

// checkTarget checks an assignment, for or with target.
func checkTarget(p *parser, e Expr) {
	kind := starTargets
	p.targetError(e, kind)
	checkStars(e)
}

// checkStars is the compiler's rule for a starred target: inside a list or tuple, one at most.
func checkStars(e Expr) {
	var elts []Expr
	switch e := e.(type) {
	case *Starred:
		panic(&SyntaxError{Line: e.At, Msg: "starred assignment target must be in a list or tuple", Where: &e.Span, Compile: true})
	case *Tuple:
		elts = e.Elts
	case *List:
		elts = e.Elts
	default:
		return
	}
	star := false
	for _, x := range elts {
		if st, ok := x.(*Starred); ok {
			if star {
				sp, _ := SpanOf(e)
				panic(&SyntaxError{Line: e.Line(), Msg: "multiple starred expressions in assignment", Where: &sp, Compile: true})
			}
			star = true
			x = st.Value
		}
		checkStars(x)
	}
}

// isTargetMistake reports the target invalid_named_expression names "here": an invalid one of
// bitwise_or's level that is not a list, tuple, generator expression, True, None or False.
func (p *parser) isTargetMistake(e Expr) bool {
	if _, paren := p.parens[e]; paren {
		switch e.(type) {
		case *Tuple, *GeneratorExp:
			return false
		}
		return invalidTarget(e, starTargets) != nil // a group atom is of bitwise_or's level
	}
	switch e := e.(type) {
	case *List, *Tuple, *GeneratorExp, *Compare, *BoolOp, *IfExp, *Lambda, *NamedExpr, *Starred, *Yield, *YieldFrom:
		return false
	case *UnaryOp:
		return e.Op != "not"
	case *Const:
		return e.V == "Ellipsis" || e.Live > 0
	}
	return invalidTarget(e, starTargets) != nil
}

// starExpr is an element of an expression list or display: *x, or else what elt parses.
func (p *parser) starExpr(elt func() Expr) Expr {
	if t := p.peek(); t.kind == tOp && t.text == "*" {
		p.next()
		return fin(p, &Starred{At: t.line, Value: p.bitOr()}, int32(t.off))
	}
	return elt()
}

// starredExpr is starExpr where the grammar tries starred_expression, whose bare '*' is an error of
// its own: a subscript's slices, and the first element of a display (invalid_comprehension).
func (p *parser) starredExpr(elt func() Expr) Expr {
	if p.isOp("*") {
		p.next()
		if !startsExpr(p.peek()) && !p.isOp("*") {
			p.fail("Invalid star expression")
		}
		p.i--
	}
	return p.starExpr(elt)
}

// noStar refuses a starred expression standing alone, outside a list, tuple or set: CPython's
// compiler error, at the expression.
func noStar(p *parser, e Expr) Expr {
	if s, ok := e.(*Starred); ok {
		starHere(s)
	}
	return e
}

func starHere(s *Starred) {
	panic(&SyntaxError{Line: s.At, Msg: "can't use starred expression here", Where: &s.Span, Compile: true})
}

// targetList is a for-loop target: names, possibly a tuple of them.
func (p *parser) targetList() Expr {
	at := p.peek().line
	first := p.starExpr(p.bitOr)
	if !p.isOp(",") {
		checkTarget(p, first)
		return first
	}
	tu := &Tuple{At: at, Elts: []Expr{first}}
	for p.acceptOp(",") && !p.isKw("in") {
		tu.Elts = append(tu.Elts, p.starExpr(p.bitOr))
	}
	checkTarget(p, tu)
	return fin(p, tu, p.startOf(first))
}

// exprList is star_expressions: one expression, or a tuple of comma-separated ones; an assignment
// expression needs parentheses here.
func (p *parser) exprList() Expr { return p.exprListOf(p.expr) }

// subjectExpr is a match statement's subject_expr, where an assignment expression may stand bare.
func (p *parser) subjectExpr() Expr { return p.exprListOf(p.namedExpr) }

func (p *parser) exprListOf(elt func() Expr) Expr {
	at := p.peek().line
	first := p.starExpr(elt)
	if !p.isOp(",") {
		if s, ok := first.(*Starred); ok && !p.isOp("=") {
			starHere(s)
		}
		return first
	}
	tu := &Tuple{At: at, Elts: []Expr{first}}
	for p.acceptOp(",") {
		if t := p.peek(); t.kind == tNewline || t.kind == tEOF || t.kind == tFMid || p.isOp("=") || p.isOp(")") || p.isOp(";") || p.isOp(":") || p.isOp("!") || p.isOp("}") {
			break
		}
		tu.Elts = append(tu.Elts, p.starExpr(elt))
	}
	return fin(p, tu, p.startOf(first))
}

// dottedName parses a module name: names joined by dots.
func (p *parser) dottedName() string {
	n := p.name()
	for p.acceptOp(".") {
		n += "." + p.name()
	}
	return n
}

// rhs is an assignment's right-hand side: an expression list or a yield expression.
func (p *parser) rhs() Expr {
	if p.isKw("yield") {
		return p.yieldExpr()
	}
	return p.exprList()
}

// yieldExpr parses `yield`, `yield value` or `yield from value`.
func (p *parser) yieldExpr() Expr {
	start := p.off()
	at := p.next().line
	if p.acceptKw("from") {
		return fin(p, &YieldFrom{At: at, Value: p.expr()}, start)
	}
	if t := p.peek(); t.kind == tNewline || t.kind == tEOF || p.isOp(")") || p.isOp("=") || p.isOp(";") || p.isOp("]") || p.isOp("}") {
		return fin(p, &Yield{At: at}, start)
	}
	return fin(p, &Yield{At: at, Value: p.exprList()}, start)
}

// exprListFrom continues exprList after its first expression.
func (p *parser) exprListFrom(at Pos, first Expr) Expr {
	if !p.isOp(",") {
		return noStar(p, first)
	}
	tu := &Tuple{At: at, Elts: []Expr{first}}
	for p.acceptOp(",") && !p.isOp(")") {
		tu.Elts = append(tu.Elts, p.starExpr(p.namedExpr))
	}
	return fin(p, tu, p.startOf(first))
}

// compFor parses a comprehension's clauses: `for target in iter`, each followed by any `if`s.
// atCompFor reports a comprehension clause ahead: for, or async for.
func (p *parser) atCompFor() bool {
	return p.isKw("for") || p.isKw("async") && p.i+1 < len(p.toks) && p.toks[p.i+1].kind == tName && p.toks[p.i+1].text == "for"
}

func (p *parser) compFor() []*Comprehension {
	var gens []*Comprehension
	for p.atCompFor() {
		async := p.acceptKw("async")
		p.expectKw("for")
		c := &Comprehension{Target: p.targetList(), Async: async}
		p.expectKw("in")
		c.Iter = p.orTest()
		for p.acceptKw("if") {
			c.Ifs = append(c.Ifs, p.orTest())
		}
		if async {
			p.since(6, "Async comprehensions are")
		}
		gens = append(gens, c)
	}
	return gens
}

func (p *parser) namedExpr() Expr {
	e := p.expr()
	if p.isOp(":=") {
		n, ok := e.(*Name)
		if !ok {
			p.failNode(e, "cannot use assignment expressions with %s", exprName(e))
		}
		p.next()
		ne := fin(p, &NamedExpr{At: n.At, Target: n, Value: p.expr()}, p.startOf(n))
		p.since(8, "Assignment expressions are")
		return ne
	}
	return e
}

// checkDelete accepts what del can delete: names, attributes, subscripts and tuples or lists of
// them.
func (p *parser) expr() Expr {
	if p.isKw("lambda") {
		start := p.off()
		kw := p.next()
		l := &Lambda{At: kw.line}
		defer fin(p, l, start)
		l.Args = p.parameters(":")
		colon := p.peek()
		p.expectOp(":")
		if p.peek().kind == tFMid {
			// The tokenizer took the colon for a format spec's.
			p.failRange(kw, colon, "f-string: lambda expressions are not allowed without parentheses")
		}
		p.async = append(p.async, false)
		l.Body = p.expr()
		p.async = p.async[:len(p.async)-1]
		return l
	}
	first := p.i
	body := p.orTest()
	if !p.isKw("if") {
		p.forgotComma(first, body)
		return body
	}
	at := p.next().line
	test := p.orTest()
	if !p.isKw("else") && !p.isOp(":") {
		p.failSpans(body, test, "expected 'else' after 'if' expression")
	}
	p.expectKw("else")
	return fin(p, &IfExp{At: at, Test: test, Body: body, Else: p.expr()}, p.startOf(body))
}

// softKeywords are the names the grammar reads as keywords only where they lead a statement.
var softKeywords = map[string]bool{"match": true, "case": true, "_": true, "type": true}

// startsExpr reports whether t can begin an expression.
func startsExpr(t token) bool {
	switch t.kind {
	case tInt, tFloat, tImag, tStr, tBytes, tFStr:
		return true
	case tName:
		return !keywords[t.text] || t.plain || t.text == "None" || t.text == "True" || t.text == "False" ||
			t.text == "not" || t.text == "lambda" || t.text == "await"
	case tOp:
		switch t.text {
		case "(", "[", "{", "-", "+", "~", "...":
			return true
		}
	}
	return false
}

// forgotComma is invalid_expression's "Perhaps you forgot a comma?": inside brackets, expression a
// (from token first) followed directly by another, unless a is a NAME before a STRING, starts with a
// soft keyword or is a legacy print or exec.
func (p *parser) forgotComma(first int, a Expr) {
	t := p.peek()
	if p.i == 0 || p.toks[p.i-1].level == 0 || !startsExpr(t) {
		return
	}
	if ft, nt := p.toks[first], p.toks[first+1]; ft.kind == tName && (softKeywords[ft.text] || nt.kind == tStr || nt.kind == tBytes) {
		return
	}
	if n, ok := a.(*Name); ok && (n.Id == "print" || n.Id == "exec") {
		return
	}
	save := p.i
	b := p.tryExpr()
	if b == nil {
		p.i = save
		return
	}
	p.failSpans(a, b, "invalid syntax. Perhaps you forgot a comma?")
}

// tryExpr parses an expression, nil and no tokens taken when there is none.
func (p *parser) tryExpr() (e Expr) {
	save := p.i
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(*SyntaxError); !ok {
				panic(r)
			}
			p.i, e = save, nil
		}
	}()
	return p.expr()
}

// failSpans is RAISE_SYNTAX_ERROR_KNOWN_RANGE from node a to node b.
func (p *parser) failSpans(a, b Node, msg string) {
	sa, _ := SpanOf(a)
	sb, _ := SpanOf(b)
	panic(&SyntaxError{Line: a.Line(), Msg: msg, Where: &Span{sa.Start, sb.End}})
}

func (p *parser) orTest() Expr {
	e := p.andTest()
	if !p.isKw("or") {
		return e
	}
	b := &BoolOp{At: e.Line(), Op: "or", Values: []Expr{e}}
	for p.acceptKw("or") {
		b.Values = append(b.Values, p.andTest())
	}
	return fin(p, b, p.startOf(e))
}

func (p *parser) andTest() Expr {
	e := p.notTest()
	if !p.isKw("and") {
		return e
	}
	b := &BoolOp{At: e.Line(), Op: "and", Values: []Expr{e}}
	for p.acceptKw("and") {
		b.Values = append(b.Values, p.notTest())
	}
	return fin(p, b, p.startOf(e))
}

func (p *parser) notTest() Expr {
	if p.isKw("not") {
		start := p.off()
		at := p.next().line
		return fin(p, &UnaryOp{At: at, Op: "not", Operand: p.notTest()}, start)
	}
	return p.comparison()
}

func (p *parser) compOp() (string, bool) {
	t := p.peek()
	switch {
	case t.kind == tOp && (t.text == "<" || t.text == ">" || t.text == "==" || t.text == ">=" || t.text == "<=" || t.text == "!="):
		p.next()
		return t.text, true
	case p.isKw("in"):
		p.next()
		return "in", true
	case p.isKw("not") && p.toks[p.i+1].kind == tName && p.toks[p.i+1].text == "in":
		p.next()
		p.next()
		return "not in", true
	case p.isKw("is"):
		p.next()
		if p.acceptKw("not") {
			return "is not", true
		}
		return "is", true
	}
	return "", false
}

func (p *parser) comparison() Expr {
	left := p.bitOr()
	op, ok := p.compOp()
	if !ok {
		return left
	}
	c := &Compare{At: left.Line(), Left: left}
	for ok {
		c.Ops = append(c.Ops, op)
		c.Comparators = append(c.Comparators, p.bitOr())
		op, ok = p.compOp()
	}
	return fin(p, c, p.startOf(left))
}

// binary parses a left-associative level whose operators are ops over operands from sub.
func (p *parser) binary(sub func() Expr, ops ...string) Expr {
	e := sub()
	for {
		t := p.peek()
		matched := false
		for _, o := range ops {
			if t.kind == tOp && t.text == o {
				matched = true
				break
			}
		}
		if !matched {
			return e
		}
		p.next()
		e = fin(p, &BinOp{At: e.Line(), Op: t.text, Left: e, Right: sub()}, p.startOf(e))
		if t.text == "@" {
			p.since(5, "The '@' operator is")
		}
	}
}

func (p *parser) bitOr() Expr  { return p.binary(p.bitXor, "|") }
func (p *parser) bitXor() Expr { return p.binary(p.bitAnd, "^") }
func (p *parser) bitAnd() Expr { return p.binary(p.shift, "&") }
func (p *parser) shift() Expr  { return p.binary(p.arith, "<<", ">>") }
func (p *parser) arith() Expr  { return p.binary(p.term, "+", "-") }
func (p *parser) term() Expr   { return p.binary(p.factor, "*", "/", "//", "%", "@") }

func (p *parser) factor() Expr {
	if t := p.peek(); t.kind == tOp && (t.text == "-" || t.text == "+" || t.text == "~") {
		p.next()
		return fin(p, &UnaryOp{At: t.line, Op: t.text, Operand: p.factor()}, int32(t.off))
	}
	return p.power()
}

func (p *parser) power() Expr {
	e := p.atomExpr()
	if p.isOp("**") {
		p.next()
		return fin(p, &BinOp{At: e.Line(), Op: "**", Left: e, Right: p.factor()}, p.startOf(e))
	}
	return e
}

func (p *parser) atomExpr() Expr {
	if p.isKw("await") {
		// Where an await may stand is the compiler's to say (scopes.go), as in CPython: a
		// comprehension's body allows it, and the parser meets the body before the 'for'.
		start := p.off()
		at := p.next().line
		aw := fin(p, &Await{At: at, Value: p.atomExpr()}, start)
		p.since(5, "Await expressions are")
		return aw
	}
	e := p.atom()
	for {
		switch {
		case p.isOp("("):
			at := p.next().line
			c := &Call{At: at, Func: e}
			p.callArgs(c)
			e = fin(p, c, p.startOf(e))
		case p.isOp("["):
			at := p.next().line
			idx := p.slices()
			p.expectOp("]")
			e = fin(p, &Subscript{At: at, Value: e, Index: idx}, p.startOf(e))
		case p.isOp("."):
			at := p.next().line
			e = p.attrExpr(at, e, p.name())
		default:
			return e
		}
	}
}

// slices is a subscript's index: one slice or expression, or a tuple of them.
// slices is a subscript's index: one slice, or a tuple of slices and starred expressions (PEP 646),
// which a starred one alone makes too (a[*b] is a[(*b,)]).
func (p *parser) slices() Expr {
	at := p.peek().line
	first := p.starredExpr(p.slice)
	_, starred := first.(*Starred)
	if !p.isOp(",") && !starred {
		return first
	}
	tu := &Tuple{At: at, Elts: []Expr{first}}
	for p.acceptOp(",") && !p.isOp("]") {
		tu.Elts = append(tu.Elts, p.starredExpr(p.slice))
	}
	return fin(p, tu, p.startOf(first))
}

func (p *parser) slice() Expr {
	at, start := p.peek().line, p.off()
	var lower Expr
	if !p.isOp(":") {
		if lower = p.namedExpr(); !p.isOp(":") {
			return lower
		}
	}
	s := &Slice{At: at, Lower: lower}
	p.expectOp(":")
	end := func() bool { return p.isOp(":") || p.isOp("]") || p.isOp(",") }
	if !end() {
		s.Upper = p.expr()
	}
	if p.acceptOp(":") && !end() {
		s.Step = p.expr()
	}
	return fin(p, s, start)
}

func (p *parser) atom() Expr {
	t := p.peek()
	start := int32(t.off)
	switch t.kind {
	case tInt:
		p.next()
		return fin(p, &Int{At: t.line, V: t.i, Big: t.big}, start)
	case tFloat:
		p.next()
		return fin(p, &Float{At: t.line, V: t.f}, start)
	case tImag:
		p.next()
		return fin(p, &Imag{At: t.line, V: t.f}, start)
	case tBytes:
		var lit strings.Builder
		for k := p.peek(); k.kind == tBytes || k.kind == tStr || k.kind == tFStr; k = p.peek() {
			if k.kind != tBytes {
				p.fail("cannot mix bytes and nonbytes literals")
			}
			lit.WriteString(p.next().text)
		}
		return fin(p, &Bytes{At: t.line, S: lit.String()}, start)
	case tStr, tFStr:
		// Adjacent literals concatenate; any f-string among them makes the whole a JoinedStr.
		// A literal part spans its pieces, from the first's start to the last's end.
		var parts []Expr
		var lit strings.Builder
		var litSpan Span
		piece := func(sp Span) {
			if lit.Len() == 0 {
				litSpan.Start = sp.Start
			}
			litSpan.End = sp.End
		}
		joined := false
		for k := p.peek(); k.kind == tStr || k.kind == tFStr || k.kind == tBytes; k = p.peek() {
			if k.kind == tBytes {
				p.fail("cannot mix bytes and nonbytes literals")
			}
			p.next()
			if k.kind == tStr {
				piece(Span{int32(k.off), int32(k.end)})
				lit.WriteString(k.text)
				continue
			}
			joined = true
			for _, v := range p.fstring(k) {
				if s, ok := v.(*Str); ok {
					piece(s.Span)
					lit.WriteString(s.S)
					continue
				}
				if lit.Len() > 0 {
					parts = append(parts, &Str{At: t.line, S: lit.String(), Span: litSpan})
					lit.Reset()
				}
				parts = append(parts, v)
			}
		}
		if !joined {
			return fin(p, &Str{At: t.line, S: lit.String(), U: t.u}, start)
		}
		if lit.Len() > 0 {
			parts = append(parts, &Str{At: t.line, S: lit.String(), Span: litSpan})
		}
		return fin(p, &JoinedStr{At: t.line, Values: parts}, start)
	case tName:
		switch t.text {
		case "None", "True", "False":
			p.next()
			return fin(p, &Const{At: t.line, V: t.text}, start)
		}
		return p.nameExpr(t.line, p.name())
	case tOp:
		switch t.text {
		case "...":
			p.next()
			return fin(p, &Const{At: t.line, V: "Ellipsis"}, start)
		case "(":
			p.next()
			if p.acceptOp(")") {
				return fin(p, &Tuple{At: t.line}, start)
			}
			if p.isKw("yield") {
				y := p.yieldExpr()
				p.expectOp(")")
				return p.paren(y, start)
			}
			if p.isOp("**") {
				// invalid_group: (**x).
				star := p.next()
				p.expr()
				if p.isOp(")") {
					p.failTok(star, "cannot use double starred expression here")
				}
				p.fail("invalid syntax")
			}
			first := p.starredExpr(p.namedExpr)
			if st, ok := first.(*Starred); ok && p.isOp(")") {
				p.failNode(st, "cannot use starred expression here") // invalid_group
			}
			if p.atCompFor() {
				if st, ok := first.(*Starred); ok {
					p.failNode(st, "iterable unpacking cannot be used in comprehension")
				}
				g := &GeneratorExp{At: t.line, Elt: first, Generators: p.compFor()}
				p.expectOp(")")
				return fin(p, g, start)
			}
			e := p.exprListFrom(t.line, first)
			p.expectOp(")")
			if tu, ok := e.(*Tuple); ok && Expr(tu) != first {
				return fin(p, tu, start) // a tuple's parentheses are its own
			}
			return p.paren(e, start)
		case "[":
			p.next()
			l := &List{At: t.line}
			for elt := p.starredExpr; !p.isOp("]"); elt = p.starExpr {
				l.Elts = append(l.Elts, elt(p.namedExpr))
				if len(l.Elts) == 1 && p.atCompFor() {
					if st, ok := l.Elts[0].(*Starred); ok {
						p.failNode(st, "iterable unpacking cannot be used in comprehension")
					}
					c := &ListComp{At: t.line, Elt: l.Elts[0], Generators: p.compFor()}
					p.expectOp("]")
					return fin(p, c, start)
				}
				p.comprehensionTarget(l.Elts)
				if !p.acceptOp(",") {
					break
				}
				p.comprehensionTarget(l.Elts)
			}
			p.expectOp("]")
			return fin(p, l, start)
		case "{":
			p.next()
			if p.acceptOp("}") {
				return fin(p, &Dict{At: t.line}, start)
			}
			if p.acceptOp("**") {
				star := p.toks[p.i-1]
				d := &Dict{At: t.line, Keys: []Expr{nil}, Values: []Expr{p.bitOr()}}
				if p.atCompFor() {
					p.failTok(star, "dict unpacking cannot be used in dict comprehension")
				}
				p.dictItems(d)
				return fin(p, d, start)
			}
			first := p.starredExpr(p.namedExpr)
			if _, star := first.(*Starred); star || !p.isOp(":") {
				s := &Set{At: t.line, Elts: []Expr{first}}
				if p.atCompFor() {
					if star {
						p.failNode(first, "iterable unpacking cannot be used in comprehension")
					}
					c := &SetComp{At: t.line, Elt: first, Generators: p.compFor()}
					p.expectOp("}")
					return fin(p, c, start)
				}
				for p.acceptOp(",") {
					p.comprehensionTarget(s.Elts)
					if p.isOp("}") {
						break
					}
					s.Elts = append(s.Elts, p.starExpr(p.namedExpr))
					p.comprehensionTarget(s.Elts)
				}
				p.expectOp("}")
				return fin(p, s, start)
			}
			p.next()
			if _, paren := p.parens[first]; !paren {
				if _, named := first.(*NamedExpr); named {
					p.fail("invalid syntax") // a dict key is an expression
				}
			}
			d := &Dict{At: t.line, Keys: []Expr{first}, Values: []Expr{p.expr()}}
			if p.atCompFor() {
				c := &DictComp{At: t.line, Key: first, Value: d.Values[0], Generators: p.compFor()}
				p.expectOp("}")
				return fin(p, c, start)
			}
			p.dictItems(d)
			return fin(p, d, start)
		}
	}
	p.fail("invalid syntax")
	return nil
}

// dictItems parses a dict display's remaining items up to its '}': key: value, or **mapping with a
// nil key.
func (p *parser) dictItems(d *Dict) {
	for p.acceptOp(",") && !p.isOp("}") {
		if p.acceptOp("**") {
			d.Keys = append(d.Keys, nil)
			d.Values = append(d.Values, p.bitOr())
			continue
		}
		d.Keys = append(d.Keys, p.expr())
		p.expectOp(":")
		d.Values = append(d.Values, p.expr())
	}
	p.expectOp("}")
}

// callArgs parses a call's arguments after its '(' through the ')': positional ones, *iterables,
// name=value keywords and **mappings, in Python's order rules.
func (p *parser) callArgs(c *Call) {
	open := p.toks[p.i-1]
	var gx *GeneratorExp // a bare generator argument, whose span is the call's parentheses
	kwUnpack := false
	for !p.isOp(")") {
		t := p.peek()
		switch {
		case p.acceptOp("**"):
			kwUnpack = true
			k := fin(p, &Keyword{Value: p.expr()}, int32(t.off))
			if p.isOp("=") {
				p.next()
				b := p.expr()
				sb, _ := SpanOf(b)
				panic(&SyntaxError{Line: t.line, Msg: "cannot assign to keyword argument unpacking", Where: &Span{int32(t.off), sb.End}})
			}
			c.Keywords = append(c.Keywords, k)
		case p.acceptOp("*"):
			if !startsExpr(p.peek()) {
				p.fail("Invalid star expression")
			}
			comma := p.toks[p.i-2]
			c.Args = append(c.Args, fin(p, &Starred{At: t.line, Value: p.expr()}, int32(t.off)))
			if kwUnpack {
				panic(&SyntaxError{Line: comma.line, Msg: "iterable argument unpacking follows keyword argument unpacking",
					Where: &Span{int32(comma.off), p.lastEnd()}})
			}
		case t.kind == tName && p.toks[p.i+1].kind == tOp && p.toks[p.i+1].text == "=":
			// invalid_kwarg and invalid_arguments' keyword rules.
			eq := p.toks[p.i+1]
			if t.text == "True" || t.text == "False" || t.text == "None" {
				p.failRange(t, eq, "cannot assign to "+t.text)
			}
			if after := p.toks[p.i+2]; after.kind == tOp && (after.text == "," || after.text == ")") {
				p.failRange(t, eq, "expected argument value expression")
			}
			name := p.name()
			p.next()
			for _, k := range c.Keywords {
				if k.Arg == name {
					p.fail("keyword argument repeated: %s", name)
				}
			}
			v := p.expr()
			if p.atCompFor() {
				p.failRange(t, eq, "invalid syntax. Maybe you meant '==' or ':=' instead of '='?")
			}
			c.Keywords = append(c.Keywords, fin(p, &Keyword{Arg: name, Value: v}, int32(t.off)))
		default:
			a := p.namedExpr()
			if p.isOp("=") {
				eq := p.peek()
				sa, _ := SpanOf(a)
				panic(&SyntaxError{Line: a.Line(), Msg: "expression cannot contain assignment, perhaps you meant \"==\"?",
					Where: &Span{sa.Start, int32(eq.end)}})
			}
			if p.atCompFor() {
				gens := p.compFor()
				if len(c.Args)+len(c.Keywords) > 0 || p.isOp(",") {
					// A generator argument beside others needs its parentheses.
					last := gens[len(gens)-1]
					var end Node = last.Iter
					if len(last.Ifs) > 0 {
						end = last.Ifs[len(last.Ifs)-1]
					}
					p.failSpans(a, end, "Generator expression must be parenthesized")
				}
				gx = &GeneratorExp{At: a.Line(), Elt: a, Generators: gens}
				a = gx
			}
			switch {
			case kwUnpack:
				p.fail("positional argument follows keyword argument unpacking")
			case len(c.Keywords) > 0:
				p.fail("positional argument follows keyword argument")
			}
			c.Args = append(c.Args, a)
		}
		if !p.acceptOp(",") {
			break
		}
	}
	p.expectOp(")")
	if gx != nil {
		gx.At = open.line
		fin(p, gx, int32(open.off))
	}
}

func (p *parser) forStmt(async bool, start int32) Stmt {
	s := p.forBody(async)
	return fin(p, s, start)
}

func (p *parser) forBody(async bool) *For {
	s := &For{At: p.next().line, Target: p.targetList(), Async: async}
	p.expectKw("in")
	s.Iter = p.exprList()
	p.opener("'for' statement", s.At)
	s.Body = p.within('l', func() []Stmt {
		body, tc := p.suiteTC()
		s.TypeComment = tc
		return body
	})
	if p.acceptKw("else") {
		p.opener("'else' statement", p.lastLine())
		s.Else = p.suite()
	}
	if async {
		p.since(5, "Async for loops are")
	}
	return s
}

func (p *parser) funcDef(async bool, start int32) Stmt {
	return fin(p, p.funcBody(async), start)
}

func (p *parser) funcBody(async bool) *FunctionDef {
	s := &FunctionDef{At: p.next().line, Name: p.name(), Async: async}
	s.TypeParams = p.typeParams()
	if !p.acceptOp("(") {
		p.fail("expected '('") // &&'('
	}
	s.Args = p.parameters(")")
	p.expectOp(")")
	if p.acceptOp("->") {
		s.Returns = p.expr()
	}
	p.async = append(p.async, async)
	p.opener("function definition", s.At)
	s.Body = p.within('f', func() []Stmt {
		p.colon()
		s.TypeComment = p.funcTypeComment()
		return p.block()
	})
	p.async = p.async[:len(p.async)-1]
	if async {
		p.since(5, "Async functions are")
	}
	return s
}

func (p *parser) withStmt(async bool, start int32) Stmt {
	return fin(p, p.withBody(async), start)
}

func (p *parser) withBody(async bool) *With {
	s := &With{At: p.next().line, Async: async}
	p.opener("'with' statement", s.At)
	if items, ok := p.parenWithItems(); ok {
		s.Items = items
		s.Body = p.suite()
	} else {
		for {
			s.Items = append(s.Items, p.withItem())
			if !p.acceptOp(",") {
				break
			}
		}
		s.Body, s.TypeComment = p.suiteTC()
	}
	if async {
		p.since(5, "Async with statements are")
	}
	return s
}

func (p *parser) withItem() WithItem {
	it := WithItem{Context: p.expr()}
	if p.acceptKw("as") {
		it.Vars = p.bitOr()
		checkTarget(p, it.Vars)
	}
	return it
}

// parenWithItems parses with's parenthesized items, `with (a as x, b,):`, which CPython's grammar
// tries first; ok is false, the tokens untouched, when the parenthesis belongs to an expression
// instead (`with (a, b) as c:`, `with ():`).
func (p *parser) parenWithItems() (items []WithItem, ok bool) {
	save := p.i
	defer func() {
		if r := recover(); r != nil {
			if _, syntax := r.(*SyntaxError); !syntax {
				panic(r)
			}
			p.i, items, ok = save, nil, false
		}
	}()
	if !p.acceptOp("(") {
		return nil, false
	}
	for {
		items = append(items, p.withItem())
		if !p.acceptOp(",") || p.isOp(")") {
			break
		}
	}
	if !p.acceptOp(")") || !p.isOp(":") {
		p.i = save
		return nil, false
	}
	return items, true
}
