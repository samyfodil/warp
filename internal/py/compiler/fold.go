package compiler

import (
	"encoding/binary"
	"math"
	"math/big"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/parser"
	"github.com/samyfodil/warp/internal/value"
)

// CPython's ast_opt.c limits on what the optimizer computes at compile time.
const (
	maxFoldIntBits    = 128
	maxFoldCollection = 256
	maxFoldString     = 4096
	maxFoldItems      = 1024
)

type constKind uint8

const (
	cNone constKind = iota
	cBool
	cEllipsis
	cInt
	cFloat
	cComplex
	cStr
	cBytes
	cTuple
	cFrozenSet
)

// pyConst is a constant of CPython's AST optimizer: a literal, or what folding made of literals.
type pyConst struct {
	kind  constKind
	i     *big.Int // cInt, and cBool as 0 or 1
	f, im float64  // cFloat; cComplex's real and imaginary parts
	s     string   // cStr (valid UTF-8), cBytes
	items []*pyConst
}

// constant is e's value when CPython's optimizer reduces e to a constant, nil otherwise.
func (u *unit) constant(e parser.Expr) *pyConst {
	switch e.(type) {
	case *parser.BinOp, *parser.UnaryOp, *parser.Subscript, *parser.Tuple:
		if c, ok := u.folded[e]; ok {
			return c
		}
		c := u.evalConst(e)
		u.folded[e] = c
		return c
	}
	return u.evalConst(e)
}

func (u *unit) evalConst(e parser.Expr) *pyConst {
	switch e := e.(type) {
	case *parser.Int:
		if e.Live != 0 {
			return nil
		}
		if e.Big != nil {
			return &pyConst{kind: cInt, i: e.Big}
		}
		return &pyConst{kind: cInt, i: big.NewInt(e.V)}
	case *parser.Float:
		return &pyConst{kind: cFloat, f: e.V}
	case *parser.Imag:
		if e.Live != 0 {
			return nil
		}
		return &pyConst{kind: cComplex, im: e.V}
	case *parser.Complex:
		if e.Live != 0 {
			return nil
		}
		return &pyConst{kind: cComplex, f: e.Re, im: e.Im}
	case *parser.Str:
		if e.Live != 0 || !validStr(e.S) {
			return nil
		}
		return &pyConst{kind: cStr, s: e.S}
	case *parser.Bytes:
		if e.Live != 0 {
			return nil
		}
		return &pyConst{kind: cBytes, s: e.S}
	case *parser.Const:
		if e.Live != 0 {
			return nil
		}
		switch e.V {
		case "True":
			return &pyConst{kind: cBool, i: big.NewInt(1)}
		case "False":
			return &pyConst{kind: cBool, i: new(big.Int)}
		case "None":
			return &pyConst{kind: cNone}
		case "Ellipsis":
			return &pyConst{kind: cEllipsis}
		}
	case *parser.Name:
		if e.Id == "__debug__" {
			return &pyConst{kind: cBool, i: big.NewInt(int64(b2u(u.optimize == 0)))}
		}
	case *parser.Tuple:
		if e.Live != 0 {
			return nil
		}
		items := make([]*pyConst, len(e.Elts))
		for i, x := range e.Elts {
			if items[i] = u.constant(x); items[i] == nil {
				return nil
			}
		}
		return &pyConst{kind: cTuple, items: items}
	case *parser.UnaryOp:
		if x := u.constant(e.Operand); x != nil {
			return foldUnary(e.Op, x)
		}
	case *parser.BinOp:
		if l := u.constant(e.Left); l != nil {
			if r := u.constant(e.Right); r != nil {
				return foldBinary(e.Op, l, r)
			}
		}
	case *parser.Subscript:
		if x := u.constant(e.Value); x != nil {
			if i := u.constant(e.Index); i != nil {
				return foldSubscript(x, i)
			}
		}
	}
	return nil
}

// validStr reports that s holds only code points Go's strings can slice and join by.
func validStr(s string) bool { return utf8.ValidString(s) }

func (c *pyConst) isInt() bool { return c.kind == cInt || c.kind == cBool }

func (c *pyConst) isNumber() bool { return c.isInt() || c.kind == cFloat || c.kind == cComplex }

func (c *pyConst) truth() bool {
	switch c.kind {
	case cNone:
		return false
	case cBool, cInt:
		return c.i.Sign() != 0
	case cFloat:
		return c.f != 0
	case cComplex:
		return c.f != 0 || c.im != 0
	case cStr, cBytes:
		return c.s != ""
	case cTuple, cFrozenSet:
		return len(c.items) > 0
	}
	return true
}

// float is the int or float c as a float64, false when an int is too large for one.
func (c *pyConst) float() (float64, bool) {
	if c.kind == cFloat {
		return c.f, true
	}
	f, _ := new(big.Float).SetInt(c.i).Float64()
	return f, !math.IsInf(f, 0)
}

func (c *pyConst) complex() (re, im float64, ok bool) {
	if c.kind == cComplex {
		return c.f, c.im, true
	}
	re, ok = c.float()
	return re, 0, ok
}

func newInt(i *big.Int) *pyConst { return &pyConst{kind: cInt, i: i} }

func foldUnary(op string, x *pyConst) *pyConst {
	if op == "not" {
		if x.truth() {
			return &pyConst{kind: cBool, i: new(big.Int)}
		}
		return &pyConst{kind: cBool, i: big.NewInt(1)}
	}
	switch {
	case x.isInt():
		switch op {
		case "-":
			return newInt(new(big.Int).Neg(x.i))
		case "+":
			return newInt(x.i)
		case "~":
			if x.kind == cInt {
				return newInt(new(big.Int).Not(x.i))
			}
		}
	case x.kind == cFloat:
		switch op {
		case "-":
			return &pyConst{kind: cFloat, f: -x.f}
		case "+":
			return x
		}
	case x.kind == cComplex:
		switch op {
		case "-":
			return &pyConst{kind: cComplex, f: -x.f, im: -x.im}
		case "+":
			return x
		}
	}
	return nil
}

func foldBinary(op string, l, r *pyConst) *pyConst {
	switch {
	case l.isInt() && r.isInt():
		return foldInts(op, l, r)
	case l.isNumber() && r.isNumber():
		return foldNumbers(op, l, r)
	}
	switch op {
	case "+":
		if l.kind == r.kind {
			switch l.kind {
			case cStr, cBytes:
				return &pyConst{kind: l.kind, s: l.s + r.s}
			case cTuple:
				return &pyConst{kind: cTuple, items: append(append([]*pyConst(nil), l.items...), r.items...)}
			}
		}
	case "*":
		switch {
		case r.isInt():
			return foldRepeat(l, r.i)
		case l.isInt():
			return foldRepeat(r, l.i)
		}
	}
	return nil
}

func foldInts(op string, l, r *pyConst) *pyConst {
	a, b := l.i, r.i
	z := new(big.Int)
	switch op {
	case "+":
		return newInt(z.Add(a, b))
	case "-":
		return newInt(z.Sub(a, b))
	case "*":
		if a.Sign() != 0 && b.Sign() != 0 && a.BitLen()+b.BitLen() > maxFoldIntBits {
			return nil
		}
		return newInt(z.Mul(a, b))
	case "/":
		if b.Sign() == 0 {
			return nil
		}
		f, _ := new(big.Rat).SetFrac(a, b).Float64()
		if math.IsInf(f, 0) {
			return nil
		}
		if f == 0 && (a.Sign() < 0) != (b.Sign() < 0) {
			f = math.Copysign(0, -1)
		}
		return &pyConst{kind: cFloat, f: f}
	case "//", "%":
		if b.Sign() == 0 {
			return nil
		}
		q, m := new(big.Int).QuoRem(a, b, new(big.Int))
		if m.Sign() != 0 && m.Sign() != b.Sign() {
			q.Sub(q, big.NewInt(1))
			m.Add(m, b)
		}
		if op == "//" {
			return newInt(q)
		}
		return newInt(m)
	case "**":
		switch {
		case b.Sign() < 0:
			return nil
		case b.Sign() == 0:
			return newInt(big.NewInt(1))
		case a.Sign() == 0:
			return newInt(z)
		case !b.IsInt64() || b.Int64() > maxFoldIntBits || a.BitLen() > maxFoldIntBits/int(b.Int64()):
			return nil
		}
		return newInt(z.Exp(a, b, nil))
	case "<<":
		switch {
		case b.Sign() < 0:
			return nil
		case a.Sign() == 0 || b.Sign() == 0:
			return newInt(a)
		case !b.IsInt64() || b.Int64() > maxFoldIntBits || a.BitLen() > maxFoldIntBits-int(b.Int64()):
			return nil
		}
		return newInt(z.Lsh(a, uint(b.Int64())))
	case ">>":
		if b.Sign() < 0 || !b.IsInt64() {
			return nil
		}
		return newInt(z.Rsh(a, uint(b.Int64())))
	case "|", "^", "&":
		switch op {
		case "|":
			z.Or(a, b)
		case "^":
			z.Xor(a, b)
		default:
			z.And(a, b)
		}
		if l.kind == cBool && r.kind == cBool {
			return &pyConst{kind: cBool, i: z}
		}
		return newInt(z)
	}
	return nil
}

// foldNumbers folds the + - * of ints, floats and complex numbers, and the / of floats, which are
// exact IEEE operations; the rest is left to run time.
func foldNumbers(op string, l, r *pyConst) *pyConst {
	if l.kind == cComplex || r.kind == cComplex {
		ar, ai, ok := l.complex()
		br, bi, ok2 := r.complex()
		if !ok || !ok2 {
			return nil
		}
		switch op {
		case "+":
			return &pyConst{kind: cComplex, f: ar + br, im: ai + bi}
		case "-":
			return &pyConst{kind: cComplex, f: ar - br, im: ai - bi}
		case "*":
			return &pyConst{kind: cComplex, f: float64(ar*br) - float64(ai*bi), im: float64(ar*bi) + float64(ai*br)}
		}
		return nil
	}
	a, ok := l.float()
	b, ok2 := r.float()
	if !ok || !ok2 {
		return nil
	}
	switch op {
	case "+":
		return &pyConst{kind: cFloat, f: a + b}
	case "-":
		return &pyConst{kind: cFloat, f: a - b}
	case "*":
		return &pyConst{kind: cFloat, f: a * b}
	case "/":
		if b != 0 {
			return &pyConst{kind: cFloat, f: a / b}
		}
	}
	return nil
}

// foldRepeat is seq * n within safe_multiply's limits.
func foldRepeat(seq *pyConst, n *big.Int) *pyConst {
	var size int
	switch seq.kind {
	case cStr:
		size = utf8.RuneCountInString(seq.s)
	case cBytes:
		size = len(seq.s)
	case cTuple:
		size = len(seq.items)
	default:
		return nil
	}
	if !n.IsInt64() {
		return nil
	}
	count := n.Int64()
	if size > 0 {
		limit := int64(maxFoldString)
		if seq.kind == cTuple {
			limit = maxFoldCollection
		}
		if count < 0 || count > limit/int64(size) {
			return nil
		}
		if seq.kind == cTuple && count > 0 && complexity(seq, maxFoldItems/count) < 0 {
			return nil
		}
	}
	if size == 0 {
		return &pyConst{kind: seq.kind, s: seq.s}
	}
	count = max(count, 0)
	switch seq.kind {
	case cStr, cBytes:
		return &pyConst{kind: seq.kind, s: repeat(seq.s, int(count))}
	}
	items := make([]*pyConst, 0, size*int(count))
	for range count {
		items = append(items, seq.items...)
	}
	return &pyConst{kind: cTuple, items: items}
}

func repeat(s string, n int) string {
	b := make([]byte, 0, len(s)*n)
	for range n {
		b = append(b, s...)
	}
	return string(b)
}

// complexity is limit less the items of c, nested collections included, negative when over.
func complexity(c *pyConst, limit int64) int64 {
	if c.kind != cTuple && c.kind != cFrozenSet {
		return limit
	}
	limit -= int64(len(c.items))
	for _, x := range c.items {
		if limit < 0 {
			break
		}
		limit = complexity(x, limit)
	}
	return limit
}

func foldSubscript(x, idx *pyConst) *pyConst {
	if !idx.isInt() || !idx.i.IsInt64() {
		return nil
	}
	i := idx.i.Int64()
	pick := func(n int) (int, bool) {
		if i < 0 {
			i += int64(n)
		}
		return int(i), i >= 0 && i < int64(n)
	}
	switch x.kind {
	case cStr:
		runes := []rune(x.s)
		if i, ok := pick(len(runes)); ok {
			return &pyConst{kind: cStr, s: string(runes[i])}
		}
	case cBytes:
		if i, ok := pick(len(x.s)); ok {
			return newInt(big.NewInt(int64(x.s[i])))
		}
	case cTuple:
		if i, ok := pick(len(x.items)); ok {
			return x.items[i]
		}
	}
	return nil
}

// poolValue is the constant-pool value of c, its items pooled first.
func (u *unit) poolValue(c *pyConst) value.Value {
	switch c.kind {
	case cNone:
		return value.Value{Kind: model.KNone, Payload: 0}
	case cBool:
		return value.Value{Kind: model.KBool, Payload: uint64(c.i.Int64())}
	case cEllipsis:
		return value.Value{Kind: model.KEllipsis, Payload: 0}
	case cInt:
		if c.i.IsInt64() && model.IsSmall(c.i.Int64()) {
			return value.Value{Kind: model.KInt, Payload: uint64(c.i.Int64())}
		}
		return value.Value{Kind: value.KindBigIntConst, Payload: uint64(u.bigConst(c.i.String()))}
	case cFloat:
		return value.Value{Kind: model.KFloat, Payload: math.Float64bits(c.f)}
	case cComplex:
		if math.Float64bits(c.f) == 0 {
			return value.Value{Kind: model.KImagConst, Payload: math.Float64bits(c.im)}
		}
		return u.complexConst(&parser.Complex{Re: c.f, Im: c.im})
	case cStr:
		return value.Value{Kind: value.KindStringConst, Payload: uint64(u.str(c.s))}
	case cBytes:
		return value.Value{Kind: model.KBytesConst, Payload: uint64(u.str(c.s))}
	}
	var idx []byte
	for _, x := range c.items {
		idx = binary.LittleEndian.AppendUint32(idx, uint32(u.konst(u.poolValue(x))))
	}
	kind := model.KTupleConst
	if c.kind == cFrozenSet {
		kind = model.KFrozenSetConst
	}
	return value.Value{Kind: kind, Payload: uint64(u.str(string(idx)))}
}
