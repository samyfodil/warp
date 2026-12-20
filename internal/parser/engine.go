// This file holds the parser's core: the _parser struct and low-level navigation helpers
// (slice/next/semicolon/position/expect). See parser.go for this package's own doc comment and its
// entry points (Parse/ParseEval/ParseModule).
package parser

import (
	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
	"github.com/samyfodil/warp/internal/parser/unistring"
)

// A Mode value is a set of flags (or 0). They control optional parser functionality.
type Mode uint

const (
	Module Mode = 1 << iota // Parse as an ES module (allow import/export; top-level await)
)

// The bools before str fill its alignment padding, and the fields only the name inferrer uses go
// last: the scanner's and parser's fields keep offsets below 128, which x86 encodes in one byte.
type _parser struct {
	without  ast.Syntax // Without: the syntax of the features the parse is without
	eagerAll bool       // EagerCompile: no function keeps an inferred name
	// infer runs the name inferrer (fni.go), in a parse for names (InferNames).
	infer bool
	// eval marks the parse of eval code, strictEval eval code a strict caller runs.
	eval, strictEval bool
	scannedAny       bool // a token was taken: past the start of the input, where --> may open a comment
	// lineBreakSeen is set while a scan has crossed a line terminator before its token, where -->
	// opens a comment.
	lineBreakSeen bool
	str           string
	length        int
	base          int

	// sourceURL and sourceMappingURL are the magic comments read so far (magicComment).
	sourceURL, sourceMappingURL magicURL

	chr       rune // The current character
	chrOffset int  // The offset of current character
	offset    int  // The offset after current character (may be greater than 1)

	idx           file.Idx    // The index of token
	token         token.Token // The token
	literal       string      // The literal of the token, if any
	parsedLiteral unistring.String

	// prevEnd is the end of the token just consumed, before any trailing whitespace or comments
	// (self.idx already points past them). Needed where a construct's source text must end at its
	// last token (Function.prototype.toString on a concise-body arrow).
	prevEnd file.Idx
	// prevToken and prevIdx are the token just consumed and where it began.
	prevToken token.Token
	prevIdx   file.Idx

	scope             *_scope
	freeScopes        *_scope // pool of closed scopes available for openScope to reuse; see scope.go
	insertSemicolon   bool    // If we see a newline, then insert an implicit semicolon
	implicitSemicolon bool    // An implicit semicolon exists

	errors ErrorList

	recover struct {
		// Scratch when trying to seek to the next statement, etc.
		idx   file.Idx
		count int
	}

	mode     Mode
	isModule bool // parsing an ES module: import/export allowed, top-level await, implicit strict
	topLevel bool // the next statement is at the module top level (where import/export are legal)
	// inCaseClause marks that the next statement is parsed directly in a switch CaseClause's statement
	// list (not within a nested Block) — where a `using`/`await using` declaration is an early Syntax
	// Error (a CaseClause is not one of the allowed using containers). Cleared on entering a Block.
	inCaseClause bool
	// labelRun is how many of the innermost labels label the statement parseStatement parses next.
	labelRun int

	// sawSuper/sawPrivate are set when scan() produces a token.SUPER / token.PRIVATE_IDENTIFIER;
	// checkSuperContext/checkPrivateNames have work only if the source contains one.
	sawSuper   bool
	sawPrivate bool

	file *file.File

	// The function-name inferrer's (fni.go), from fniStart to fniEnd, which puts what it makes of
	// each function in named. fniTop is the innermost frame that sees the current position, or a
	// scratch frame where none does (or in a replay), and fniMore lists the others that see it, here
	// rather than in fniState so that its operations stay cheap.
	named   Names
	fniTop  *fniFrame
	fniMore []*fniFrame
	*fniState

	idents   slab[ast.Ident]
	binaries slab[ast.BinaryExpr]
	unaries  slab[ast.UnaryExpr]

	// calls, in a ParseExpressionAt, collects where each call starts and ends.
	calls *[]Span
}

// slab hands out the elements of chunks it allocates slabChunk at a time, for the small nodes a parse
// makes most of: one allocation for a chunk costs less than one for each. A chunk lives as long as any
// node in it, and a tree is dropped whole once it is compiled.
type slab[T any] []T

const slabChunk = 128

func (s *slab[T]) new() *T {
	if len(*s) == 0 {
		*s = make([]T, slabChunk)
	}
	p := &(*s)[0]
	*s = (*s)[1:]
	return p
}

func (self *_parser) ident(name string, pos ast.Pos) *ast.Ident {
	n := self.idents.new()
	n.Name, n.Pos = name, pos
	return n
}

func (self *_parser) binary(op string, left, right ast.Expr, pos ast.Pos) *ast.BinaryExpr {
	n := self.binaries.new()
	n.Op, n.Left, n.Right, n.Pos = op, left, right, pos
	return n
}

func (self *_parser) unary(op string, x ast.Expr, pos ast.Pos) *ast.UnaryExpr {
	n := self.unaries.new()
	n.Op, n.X, n.Pos = op, x, pos
	return n
}

func _newParser(filename, src string, base int) *_parser {
	return &_parser{
		chr:    ' ', // This is set so we can start scanning by skipping whitespace
		str:    src,
		length: len(src),
		base:   base,
		file:   file.NewFile(filename, src, base),
	}
}

func newParser(filename, src string) *_parser {
	return _newParser(filename, src, 1)
}

func (self *_parser) slice(idx0, idx1 file.Idx) string {
	from := int(idx0) - self.base
	to := int(idx1) - self.base
	if from >= 0 && to <= len(self.str) {
		return self.str[from:to]
	}

	return ""
}

func (self *_parser) next() {
	// chrOffset is the first character past the outgoing token: its end, before scan() skips trivia.
	self.prevEnd = self.idxOf(self.chrOffset)
	self.prevToken, self.prevIdx = self.token, self.idx
	self.token, self.literal, self.parsedLiteral, self.idx = self.scan()
	self.scannedAny = true
}

func (self *_parser) optionalSemicolon() {
	if self.token == token.SEMICOLON {
		self.next()
		return
	}

	if self.implicitSemicolon {
		self.implicitSemicolon = false
		return
	}

	if self.token != token.EOF && self.token != token.RIGHT_BRACE {
		self.expectSemicolon()
	}
}

func (self *_parser) semicolon() {
	if self.token != token.RIGHT_PARENTHESIS && self.token != token.RIGHT_BRACE {
		if self.implicitSemicolon {
			self.implicitSemicolon = false
			return
		}

		self.expectSemicolon()
	}
}

// expectSemicolon is V8's ExpectSemicolon past ASI: an await in a script that V8 read as an
// identifier is blamed when no semicolon follows it.
func (self *_parser) expectSemicolon() {
	if self.token != token.SEMICOLON && self.awaitIsIdentifier() && self.prevSpelled("await") {
		self.errorToken(self.prevIdx, "await is only valid in async functions and the top level bodies of modules")
	}
	self.expect(token.SEMICOLON)
}

// prevSpelled reports whether the token just consumed is spelled s.
func (self *_parser) prevSpelled(s string) bool {
	return self.str[int(self.prevIdx)-self.base:int(self.prevEnd)-self.base] == s
}

func (self *_parser) idxOf(offset int) file.Idx {
	return file.Idx(self.base + offset)
}

func (self *_parser) expect(value token.Token) file.Idx {
	idx := self.idx
	if self.token != value {
		self.errorUnexpectedToken(self.token)
	}
	self.next()
	return idx
}

func (self *_parser) position(idx file.Idx) file.Position {
	return self.file.Position(int(idx) - self.base)
}
