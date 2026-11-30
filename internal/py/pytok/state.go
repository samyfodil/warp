package pytok

import (
	"encoding/binary"
	"errors"
)

// Marshal is the tokenizer's state as bytes, its callbacks and pending error left out: a caller
// that keeps its state outside Go (the _tokenize iterator, in the arena) restores it with Unmarshal.
func (t *Tok) Marshal() []byte {
	var e enc
	e.bytes(t.data)
	e.ints(t.buf, t.cur, t.inp, t.start, t.lineStart, t.multiLineStart, t.done, t.tabsize, t.indent, t.pendin, t.lineno,
		t.firstLineno, t.startingColOffset, t.colOffset, t.level, t.asyncDefIndent)
	e.bools(t.atbol, t.decodingErred, t.hasEncoding, t.contLine, t.TypeComments, t.AsyncHacks, t.asyncDef, t.asyncDefNL,
		t.ReportWarnings, t.ExtraTokens, t.commentNewline, t.implicitNewline, t.readlineMode)
	e.bytes([]byte(t.encoding))
	e.bytes([]byte(t.Filename))
	for i := 0; i <= t.indent; i++ {
		e.ints(t.indstack[i], t.altindstack[i])
	}
	for i := 0; i < t.level; i++ {
		e.ints(int(t.parenstack[i]), t.parenlinenostack[i], t.parencolstack[i])
	}
	e.ints(len(t.modes))
	for i := range t.modes {
		m := &t.modes[i]
		e.ints(m.kind, m.curlyDepth, m.curlyExprStartDepth, int(m.quote), m.quoteSize, m.start, m.multiLineStart, m.lineStart, m.lastExprEnd)
		e.bools(m.raw, m.hasLastExpr, m.debug)
		e.bytes(m.lastExpr)
	}
	return e.b
}

// Unmarshal is the tokenizer Marshal wrote.
func Unmarshal(b []byte) (*Tok, error) {
	d := dec{b: b}
	t := &Tok{}
	t.data = d.bytes()
	d.ints(&t.buf, &t.cur, &t.inp, &t.start, &t.lineStart, &t.multiLineStart, &t.done, &t.tabsize, &t.indent, &t.pendin, &t.lineno,
		&t.firstLineno, &t.startingColOffset, &t.colOffset, &t.level, &t.asyncDefIndent)
	d.bools(&t.atbol, &t.decodingErred, &t.hasEncoding, &t.contLine, &t.TypeComments, &t.AsyncHacks, &t.asyncDef, &t.asyncDefNL,
		&t.ReportWarnings, &t.ExtraTokens, &t.commentNewline, &t.implicitNewline, &t.readlineMode)
	t.encoding = string(d.bytes())
	t.Filename = string(d.bytes())
	if t.indent < 0 || t.indent >= maxIndent || t.level < 0 || t.level > maxLevel {
		return nil, errors.New("pytok: corrupt state")
	}
	for i := 0; i <= t.indent; i++ {
		d.ints(&t.indstack[i], &t.altindstack[i])
	}
	for i := 0; i < t.level; i++ {
		var c int
		d.ints(&c, &t.parenlinenostack[i], &t.parencolstack[i])
		t.parenstack[i] = byte(c)
	}
	var n int
	d.ints(&n)
	if n < 1 || n > maxFstringLevel {
		return nil, errors.New("pytok: corrupt state")
	}
	t.modes = make([]mode, n)
	for i := range t.modes {
		m := &t.modes[i]
		var q int
		d.ints(&m.kind, &m.curlyDepth, &m.curlyExprStartDepth, &q, &m.quoteSize, &m.start, &m.multiLineStart, &m.lineStart, &m.lastExprEnd)
		m.quote = byte(q)
		d.bools(&m.raw, &m.hasLastExpr, &m.debug)
		m.lastExpr = d.bytes()
	}
	if d.bad || t.inp > len(t.data) || t.cur > t.inp || t.buf > t.cur {
		return nil, errors.New("pytok: corrupt state")
	}
	return t, nil
}

type enc struct{ b []byte }

func (e *enc) ints(vs ...int) {
	for _, v := range vs {
		e.b = binary.AppendVarint(e.b, int64(v))
	}
}

func (e *enc) bools(vs ...bool) {
	for _, v := range vs {
		var x byte
		if v {
			x = 1
		}
		e.b = append(e.b, x)
	}
}

func (e *enc) bytes(v []byte) {
	e.b = binary.AppendUvarint(e.b, uint64(len(v)))
	e.b = append(e.b, v...)
}

type dec struct {
	b   []byte
	bad bool
}

func (d *dec) ints(ps ...*int) {
	for _, p := range ps {
		v, n := binary.Varint(d.b)
		if n <= 0 {
			d.bad = true
			return
		}
		*p, d.b = int(v), d.b[n:]
	}
}

func (d *dec) bools(ps ...*bool) {
	for _, p := range ps {
		if len(d.b) == 0 {
			d.bad = true
			return
		}
		*p, d.b = d.b[0] != 0, d.b[1:]
	}
}

func (d *dec) bytes() []byte {
	l, n := binary.Uvarint(d.b)
	if n <= 0 || uint64(len(d.b)-n) < l {
		d.bad = true
		return nil
	}
	v := append([]byte(nil), d.b[n:n+int(l)]...)
	d.b = d.b[n+int(l):]
	return v
}
