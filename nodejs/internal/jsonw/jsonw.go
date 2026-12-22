// Package jsonw is node's JSONWriter (src/json_utils.h): JSON written as it goes, laid out as node
// lays out a diagnostic report, a member per line indented two spaces a level, or all on one line
// when compact. Numbers are written as a C++ ostream writes them: an integer in full, a double with
// six significant digits.
package jsonw

import (
	"math"
	"strconv"
	"strings"
)

// Writer writes one JSON document.
type Writer struct {
	b       strings.Builder
	compact bool
	indent  int
	after   bool // a value was written at this level (kAfterValue)
}

// New is a Writer, compact or laid out.
func New(compact bool) *Writer { return &Writer{compact: compact} }

// String is what has been written.
func (w *Writer) String() string { return w.b.String() }

func (w *Writer) advance() {
	if !w.compact {
		for range w.indent {
			w.b.WriteByte(' ')
		}
	}
}

func (w *Writer) space() {
	if !w.compact {
		w.b.WriteByte(' ')
	}
}

func (w *Writer) newline() {
	if !w.compact {
		w.b.WriteByte('\n')
	}
}

// next starts a member or an element on its line.
func (w *Writer) next() {
	if w.after {
		w.b.WriteByte(',')
	}
	w.newline()
	w.advance()
}

func (w *Writer) key(k string) {
	w.next()
	w.str(k)
	w.b.WriteByte(':')
	w.space()
}

func (w *Writer) open(c byte) {
	w.b.WriteByte(c)
	w.indent += 2
	w.after = false
}

func (w *Writer) close(c byte) {
	w.newline()
	w.indent -= 2
	w.advance()
	w.b.WriteByte(c)
	w.after = true
}

// Start opens an object that is an element (json_start), the document's own included.
func (w *Writer) Start() {
	w.next()
	w.open('{')
}

// End closes Start's object (json_end).
func (w *Writer) End() { w.close('}') }

// ObjectStart opens member k's object.
func (w *Writer) ObjectStart(k string) {
	w.key(k)
	w.open('{')
}

// ObjectEnd closes a member's object, or the document's, which ends its line even when compact.
func (w *Writer) ObjectEnd() {
	w.close('}')
	if w.indent == 0 {
		w.b.WriteByte('\n')
	}
}

// ArrayStart opens member k's array.
func (w *Writer) ArrayStart(k string) {
	w.key(k)
	w.open('[')
}

// ArrayEnd closes an array.
func (w *Writer) ArrayEnd() { w.close(']') }

// Str writes member k, a string.
func (w *Writer) Str(k, v string) {
	w.key(k)
	w.str(v)
	w.after = true
}

// Int writes member k, an integer.
func (w *Writer) Int(k string, v int64) {
	w.key(k)
	w.b.WriteString(strconv.FormatInt(v, 10))
	w.after = true
}

// Uint writes member k, an unsigned integer.
func (w *Writer) Uint(k string, v uint64) {
	w.key(k)
	w.b.WriteString(strconv.FormatUint(v, 10))
	w.after = true
}

// Float writes member k, a double.
func (w *Writer) Float(k string, v float64) {
	w.key(k)
	w.b.WriteString(Double(v))
	w.after = true
}

// Bool writes member k, a boolean.
func (w *Writer) Bool(k string, v bool) {
	w.key(k)
	w.b.WriteString(strconv.FormatBool(v))
	w.after = true
}

// Null writes member k, null.
func (w *Writer) Null(k string) {
	w.key(k)
	w.b.WriteString("null")
	w.after = true
}

// Element writes an element of an array, a string.
func (w *Writer) Element(v string) {
	w.next()
	w.str(v)
	w.after = true
}

// Foreign writes an element that is a JSON document of its own (ForeignJSON), its lines indented
// to the current level (Reindent).
func (w *Writer) Foreign(doc string) {
	w.next()
	if w.indent <= 0 {
		w.b.WriteString(doc)
	} else {
		pad := strings.Repeat(" ", w.indent)
		for {
			w.b.WriteString(pad)
			i := strings.IndexByte(doc, '\n')
			if i < 0 {
				w.b.WriteString(doc)
				break
			}
			w.b.WriteString(doc[:i+1])
			doc = doc[i+1:]
		}
	}
	w.after = true
}

// str writes s quoted, with node's escapes (EscapeJsonChars): a backslash, a quote and the control
// characters; every other byte as it is.
func (w *Writer) str(s string) {
	w.b.WriteByte('"')
	last := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		var rep string
		switch {
		case c == '\\':
			rep = `\\`
		case c == '"':
			rep = `\"`
		case c < 0x20:
			rep = controls[c]
		default:
			continue
		}
		w.b.WriteString(s[last:i])
		w.b.WriteString(rep)
		last = i + 1
	}
	w.b.WriteString(s[last:])
	w.b.WriteByte('"')
}

var controls = [0x20]string{
	`\u0000`, `\u0001`, `\u0002`, `\u0003`, `\u0004`, `\u0005`, `\u0006`, `\u0007`, `\b`, `\t`, `\n`,
	`\u000b`, `\f`, `\r`, `\u000e`, `\u000f`, `\u0010`, `\u0011`, `\u0012`, `\u0013`, `\u0014`,
	`\u0015`, `\u0016`, `\u0017`, `\u0018`, `\u0019`, `\u001a`, `\u001b`, `\u001c`, `\u001d`,
	`\u001e`, `\u001f`,
}

// Double is f as an ostream in its default format writes it (%g with six significant digits).
func Double(f float64) string {
	switch {
	case math.IsNaN(f):
		if math.Signbit(f) {
			return "-nan"
		}
		return "nan"
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	}
	return strconv.FormatFloat(f, 'g', 6, 64)
}
