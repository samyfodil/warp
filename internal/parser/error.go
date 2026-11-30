package parser

import (
	"fmt"
	"sort"

	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
)

const (
	err_UnexpectedToken      = "Unexpected token %v"
	err_UnexpectedEndOfInput = "Unexpected end of input"
	err_UnexpectedEscape     = "Unexpected escape"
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
	return self.error(idx, err_UnexpectedToken, token.ILLEGAL)
}

func (self *_parser) errorUnexpectedToken(tkn token.Token) error {
	switch tkn {
	case token.EOF:
		return self.error(file.Idx(0), err_UnexpectedEndOfInput)
	}
	value := tkn.String()
	switch tkn {
	case token.BOOLEAN, token.NULL:
		value = self.literal
	case token.IDENTIFIER:
		return self.error(self.idx, "Unexpected identifier")
	case token.KEYWORD:
		// TODO Might be a future reserved word
		return self.error(self.idx, "Unexpected reserved word")
	case token.ESCAPED_RESERVED_WORD:
		return self.error(self.idx, "Keyword must not contain escaped characters")
	case token.NUMBER:
		return self.error(self.idx, "Unexpected number")
	case token.STRING:
		return self.error(self.idx, "Unexpected string")
	}
	return self.error(self.idx, err_UnexpectedToken, value)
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
