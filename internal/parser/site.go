package parser

import (
	"errors"
	"strings"
	"unicode/utf8"
)

// Site is where a syntax error points, V8's Message for it: the source's name, the 1-based line,
// the failing token's extent in 0-based UTF-16 columns of that line, and the line's text. An
// embedder draws its source line and underline from it (node's arrow).
type Site struct {
	Name             string
	Line             int
	StartCol, EndCol int
	SourceLine       string
}

// SyntaxError is the message and site of the SyntaxError a parse failure throws, as V8 reports
// it: the first error's text alone, and where it is. An early error found after the parse records
// no site.
func SyntaxError(err error) (string, *Site) {
	var list ErrorList
	if errors.As(err, &list) && len(list) > 0 {
		return list[0].Message(), list[0].site()
	}
	var e *Error
	if errors.As(err, &e) {
		return e.Message(), e.site()
	}
	return strings.TrimPrefix(err.Error(), "SyntaxError: "), nil
}

func (self *Error) site() *Site {
	src := self.file.Source()
	start := min(max(int(self.idx)-self.base, 0), len(src))
	end := start
	switch {
	case self.end != 0:
		end = max(int(self.end)-self.base, start)
	case self.last != 0:
		end = max(tokenEnd(self.file.Name(), src, min(max(int(self.last)-self.base, 0), len(src))), start)
	}
	lineStart := 0
	if i := strings.LastIndexAny(src[:start], "\n\r  "); i >= 0 {
		_, w := utf8.DecodeRuneInString(src[i:])
		lineStart = i + w
	}
	lineEnd := len(src)
	if i := strings.IndexAny(src[lineStart:], "\n\r  "); i >= 0 {
		lineEnd = lineStart + i
	}
	// V8's end column is the start column plus the extent's length, so an extent running past its
	// line, or past the source (a scanner error just after the last character), ends past the line.
	startCol := utf16Len(src[lineStart:start])
	endCol := startCol + utf16Len(src[start:min(end, len(src))]) + max(end-len(src), 0)
	return &Site{
		Name:       self.file.Name(),
		Line:       self.Position().Line,
		StartCol:   startCol,
		EndCol:     endCol,
		SourceLine: src[lineStart:lineEnd],
	}
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// tokenEnd is where the token that begins at offset off of src ends.
func tokenEnd(name, src string, off int) int {
	p := _newParser(name, src, 0)
	p.offset = off
	p.read()
	p.scan()
	return p.chrOffset
}
