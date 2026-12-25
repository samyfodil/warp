package parser

import (
	"errors"
	"fmt"
	"strings"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
)

// earlyError is an early error a check after the parse finds, as V8 reports it: the message, and
// the extent it points at, from pos to end or, where end is 0, to the end of the token at last (at
// pos where last is 0 too). A pos of 0 is an error with no place.
type earlyError struct {
	msg            string
	pos, last, end ast.Pos
}

func (e *earlyError) Error() string { return "SyntaxError: " + e.msg }

// earlyAt is the error msg at the token at pos.
func earlyAt(pos ast.Pos, format string, args ...any) *earlyError {
	return &earlyError{msg: fmt.Sprintf(format, args...), pos: pos}
}

// earlySpan is the error msg from pos to end.
func earlySpan(pos, end ast.Pos, format string, args ...any) *earlyError {
	return &earlyError{msg: fmt.Sprintf(format, args...), pos: pos, end: end}
}

// earlyThrough is the error msg from pos through the token at last.
func earlyThrough(pos, last ast.Pos, format string, args ...any) *earlyError {
	return &earlyError{msg: fmt.Sprintf(format, args...), pos: pos, last: last}
}

// located is err as a parse error of this parser's source where it is an early error with a place,
// so that it has a site.
func (self *_parser) located(err error) error {
	var ee *earlyError
	if !errors.As(err, &ee) || ee.pos == 0 {
		return err
	}
	return ErrorList{ee.in(self.file, self.base)}
}

func (ee *earlyError) in(f *file.File, base int) *Error {
	e := &Error{file: f, base: base, idx: file.Idx(ee.pos), end: file.Idx(ee.end), last: file.Idx(ee.last), msg: ee.msg}
	if e.end == 0 && e.last == 0 {
		e.last = e.idx
	}
	return e
}

// SiteAt is where an error V8 reports from pos to end, or through the token at last where end is 0,
// points in the source text src named name, positions counted from 1.
func SiteAt(name, src string, pos, last, end ast.Pos) *Site {
	if pos == 0 {
		return nil
	}
	ee := &earlyError{pos: pos, last: last, end: end}
	return ee.in(file.NewFile(name, src, 1), 1).site()
}

// reportEarly reports err, an early error a check during the parse found, at its own place or else
// at idx.
func (self *_parser) reportEarly(idx file.Idx, err error) {
	var ee *earlyError
	if errors.As(err, &ee) && ee.pos != 0 {
		self.errors = append(self.errors, ee.in(self.file, self.base))
		return
	}
	self.error(idx, "%s", strings.TrimPrefix(err.Error(), "SyntaxError: "))
}

var octalMessages = [...]string{
	ast.OctalLiteral:       "Octal literals are not allowed in strict mode.",
	ast.LeadingZeroDecimal: "Decimals with leading zeros are not allowed in strict mode.",
	ast.OctalEscape:        "Octal escape sequences are not allowed in strict mode.",
	ast.Escape8Or9:         "\\8 and \\9 are not allowed in strict mode.",
}

// octalErr is the error of strict mode code spelling a literal as o does.
func octalErr(o ast.Octal) error { return earlySpan(o.Pos, o.End, "%s", octalMessages[o.Kind]) }

// numberOctal is the Octal of the number literal raw, which begins at idx.
func numberOctal(raw string, idx file.Idx) ast.Octal {
	if !isLegacyOctalLiteral(raw) {
		return ast.Octal{}
	}
	kind := ast.OctalLiteral
	for i := 1; i < len(raw) && raw[i] >= '0' && raw[i] <= '9'; i++ {
		if raw[i] >= '8' {
			kind = ast.LeadingZeroDecimal
			break
		}
	}
	return ast.Octal{Kind: kind, Pos: ast.Pos(idx), End: ast.Pos(int(idx) + len(raw))}
}

// stringOctal is the Octal of the string literal raw, quotes included, which begins at idx: its last
// legacy octal or \8 \9 escape, where V8's scanner puts it. An octal escape takes up to two more
// octal digits while its value stays below 256, and spans its digits but the last; `\0` is one only
// when a digit follows it.
func stringOctal(raw string, idx file.Idx) ast.Octal {
	if strings.IndexByte(raw, '\\') < 0 {
		return ast.Octal{}
	}
	var o ast.Octal
	at := func(i int) ast.Pos { return ast.Pos(int(idx) + i) }
	for i := 1; i < len(raw)-1; i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		switch c := raw[i]; {
		case c == '8' || c == '9':
			o = ast.Octal{Kind: ast.Escape8Or9, Pos: at(i - 1), End: at(i)}
		case c >= '0' && c <= '7':
			x, j := int(c-'0'), i+1
			for n := 0; n < 2 && raw[j] >= '0' && raw[j] <= '7' && x*8+int(raw[j]-'0') < 256; n++ {
				x = x*8 + int(raw[j]-'0')
				j++
			}
			if c != '0' || j > i+1 || raw[j] == '8' || raw[j] == '9' {
				o = ast.Octal{Kind: ast.OctalEscape, Pos: at(i), End: at(j - 1)}
			}
			i = j - 1
		}
	}
	return o
}

// literalOctal is the Octal of a key or literal token tkn spelled raw at idx.
func literalOctal(tkn token.Token, raw string, idx file.Idx) ast.Octal {
	switch tkn {
	case token.NUMBER:
		return numberOctal(raw, idx)
	case token.STRING:
		return stringOctal(raw, idx)
	}
	return ast.Octal{}
}
