package parser

import (
	"fmt"
	"sort"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
)

const (
	err_UnexpectedToken          = "Unexpected token '%v'"
	err_UnexpectedEndOfInput     = "Unexpected end of input"
	err_UnexpectedEscape         = "Unexpected escape"
	err_InvalidOrUnexpectedToken = "Invalid or unexpected token"
)

// A SyntaxError is a description of an ECMAScript syntax error.

// An Error represents a parsing error. It includes the position where the error occurred and a
// message/description, both resolved lazily (see Position/Message): most self.error() calls happen
// inside a checkpoint+reparse probe whose errors restore() discards unread, so a line/column scan and
// an fmt.Sprintf on each would be waste.
type Error struct {
	file *file.File
	base int
	idx  file.Idx
	end  file.Idx // where the failing token ends; 0 for an error at a point
	// last, where end is 0, is where the error's last token begins: site re-scans it for the end.
	last file.Idx

	msg       string
	msgValues []interface{}

	// Cause, when non-nil, lets errors.Is(err, target) reach a sentinel through the ErrorList this
	// Error sits in (see ErrorList.Unwrap) — used for ErrUnsupported: a construct the grammar
	// accepts structurally but this engine's compiler does not yet implement.
	Cause error
}

// Position resolves this error's line/column. See the Error doc comment for why this is lazy.
func (self *Error) Position() file.Position {
	return self.file.Position(int(self.idx) - self.base)
}

// Message resolves this error's formatted text. See the Error doc comment for why this is lazy.
func (self *Error) Message() string {
	if len(self.msgValues) == 0 {
		return self.msg
	}
	return fmt.Sprintf(self.msg, self.msgValues...)
}

// FIXME Should this be "SyntaxError"?

func (self *Error) Error() string {
	position := self.Position()
	filename := position.Filename
	if filename == "" {
		filename = "(anonymous)"
	}
	return fmt.Sprintf("%s: Line %d:%d %s",
		filename,
		position.Line,
		position.Column,
		self.Message(),
	)
}

func (self *_parser) error(place interface{}, msg string, msgValues ...interface{}) *Error {
	idx := file.Idx(0)
	switch place := place.(type) {
	case int:
		idx = self.idxOf(place)
	case file.Idx:
		if place == 0 {
			idx = self.idxOf(self.chrOffset)
		} else {
			idx = place
		}
	default:
		panic(fmt.Errorf("error(%T, ...)", place))
	}

	e := &Error{file: self.file, base: self.base, idx: idx, msg: msg, msgValues: msgValues}
	self.errors = append(self.errors, e)
	return e
}

// errorUnsupported reports a construct the grammar accepts structurally (internal/ast has a real
// node/field for it) but this engine's compiler does not yet implement — e.g. a decorated
// computed/private/accessor class element. It is reported like any early error, tagged so
// errors.Is(err, ErrUnsupported) finds it.
func (self *_parser) errorUnsupported(place interface{}, msg string, msgValues ...interface{}) *Error {
	e := self.error(place, msg, msgValues...)
	e.Cause = ErrUnsupported
	return e
}

func (self *_parser) errorUnexpected(idx file.Idx, chr rune) error {
	if chr == -1 {
		return self.error(idx, err_UnexpectedEndOfInput)
	}
	e := self.error(idx, err_InvalidOrUnexpectedToken)
	// V8's scanner takes an ASCII character it cannot scan as the token; it stops before any other,
	// past the lead unit of a surrogate pair (one UTF-16 column: site counts the cut byte as one).
	if chr < utf8.RuneSelf || chr >= 0x10000 {
		e.end = e.idx + 1
	}
	return e
}

// errorAtPrevToken reports msg at the token just consumed, V8's ReportMessage.
func (self *_parser) errorAtPrevToken(msg string) *Error {
	e := self.error(self.prevIdx, msg)
	e.end = self.prevEnd
	return e
}

// errorUnexpectedToken reports the current token, tkn, as V8's ReportUnexpectedToken does: the
// message for its kind, at its extent.
func (self *_parser) errorUnexpectedToken(tkn token.Token) error {
	if tkn == token.EOF {
		return self.error(file.Idx(0), err_UnexpectedEndOfInput)
	}
	var e *Error
	switch tkn {
	case token.NUMBER:
		e = self.error(self.idx, "Unexpected number")
	case token.STRING:
		e = self.error(self.idx, "Unexpected string")
	case token.IDENTIFIER, token.PRIVATE_IDENTIFIER:
		e = self.error(self.idx, "Unexpected identifier '%s'", self.literal)
	case token.KEYWORD, token.AWAIT:
		e = self.error(self.idx, "Unexpected reserved word")
	case token.LET, token.STATIC, token.YIELD:
		if self.isModule || self.strictEval {
			e = self.error(self.idx, "Unexpected strict mode reserved word")
		} else {
			e = self.error(self.idx, "Unexpected identifier '%s'", tkn.String())
		}
	case token.ESCAPED_RESERVED_WORD:
		e = self.error(self.idx, "Keyword must not contain escaped characters")
	case token.BACKTICK:
		e = self.error(self.idx, "Unexpected template string")
	case token.ILLEGAL:
		e = self.error(self.idx, err_InvalidOrUnexpectedToken)
	case token.BOOLEAN, token.NULL:
		e = self.error(self.idx, err_UnexpectedToken, self.literal)
	default:
		e = self.error(self.idx, err_UnexpectedToken, tkn.String())
	}
	e.end = self.idxOf(self.chrOffset)
	return e
}

// ErrorList is a list of *Errors.
type ErrorList []*Error

// Unwrap lets errors.Is(err, target) reach a sentinel any entry's Cause was set to (see
// self.errorUnsupported) — Go 1.20's multi-error Unwrap, one candidate per entry that has a Cause.
func (self ErrorList) Unwrap() []error {
	var out []error
	for _, e := range self {
		if e.Cause != nil {
			out = append(out, e.Cause)
		}
	}
	return out
}

// Reset resets an ErrorList to no errors.
func (self *ErrorList) Reset() { *self = (*self)[0:0] }

func (self ErrorList) Len() int      { return len(self) }
func (self ErrorList) Swap(i, j int) { self[i], self[j] = self[j], self[i] }
func (self ErrorList) Less(i, j int) bool {
	// Sort() is dead code today (see parser.go's `if false { self.errors.Sort() }`); Position's lazy
	// resolution is paid on every call if it is ever turned on.
	x := self[i].Position()
	y := self[j].Position()
	if x.Filename < y.Filename {
		return true
	}
	if x.Filename == y.Filename {
		if x.Line < y.Line {
			return true
		}
		if x.Line == y.Line {
			return x.Column < y.Column
		}
	}
	return false
}

func (self ErrorList) Sort() {
	sort.Sort(self)
}

// Error implements the Error interface.
func (self ErrorList) Error() string {
	switch len(self) {
	case 0:
		return "no errors"
	case 1:
		return self[0].Error()
	}
	return fmt.Sprintf("%s (and %d more errors)", self[0].Error(), len(self)-1)
}

// Err returns an error equivalent to this ErrorList.
// If the list is empty, Err returns nil.
func (self ErrorList) Err() error {
	if len(self) == 0 {
		return nil
	}
	return self
}

// errorSpan reports msg at the extent from idx to end.
func (self *_parser) errorSpan(idx, end file.Idx, msg string) *Error {
	e := self.error(idx, msg)
	e.end = end
	return e
}

// errorToken reports msg at the token that begins at idx: its extent is found when the site is.
func (self *_parser) errorToken(idx file.Idx, msg string, msgValues ...interface{}) *Error {
	e := self.error(idx, msg, msgValues...)
	e.last = idx
	return e
}
