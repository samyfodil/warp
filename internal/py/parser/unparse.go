package parser

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/py/model"
)

// Unparse is an expression's source as CPython's ast.unparse writes it, the string an annotation
// becomes under `from __future__ import annotations` (docs/56 §7.11); ok is false for a kind of
// expression it does not write (a lambda, a comprehension, an f-string).
func Unparse(e Expr) (s string, ok bool) {
	var sb strings.Builder
	defer func() {
		if r := recover(); r != nil {
			if _, bad := r.(unparseGap); !bad {
				panic(r)
			}
			s, ok = "", false
		}
	}()
	unparse(&sb, e, precTest)
	return sb.String(), true
}

type unparseGap struct{}

// Precedences, lowest first, as ast.unparse's _Precedence.
const (
	precTuple = iota
	precTest
	precOr
	precAnd
	precNot
	precCmp
	precBor
	precBxor
	precBand
	precShift
	precArith
	precTerm
	precFactor
	precPower
	precAtom
)

var binPrec = map[string]int{"|": precBor, "^": precBxor, "&": precBand, "<<": precShift, ">>": precShift,
	"+": precArith, "-": precArith, "*": precTerm, "/": precTerm, "//": precTerm, "%": precTerm, "@": precTerm,
	"**": precPower}

func pyStrRepr(s string) string {
	q := byte('\'')
	if strings.IndexByte(s, '\'') >= 0 && strings.IndexByte(s, '"') < 0 {
		q = '"'
	}
	var sb strings.Builder
	sb.WriteByte(q)
	for _, c := range s {
		switch {
		case c == rune(q) || c == '\\':
			sb.WriteByte('\\')
			sb.WriteRune(c)
		case c == '\n':
			sb.WriteString(`\n`)
		case c == '\t':
			sb.WriteString(`\t`)
		case c == '\r':
			sb.WriteString(`\r`)
		case c < 0x20 || c == 0x7f:
			sb.WriteString(`\x` + strconv.FormatInt(int64(c)+0x100, 16)[1:])
		default:
			sb.WriteRune(c)
		}
	}
	sb.WriteByte(q)
	return sb.String()
}

func unparseList(sb *strings.Builder, es []Expr) {
	for i, x := range es {
		if i > 0 {
			sb.WriteString(", ")
		}
		unparse(sb, x, precTest)
	}
}

func unparse(sb *strings.Builder, e Expr, outer int) {
	paren := func(p int, body func()) {
		if p < outer {
			sb.WriteByte('(')
			body()
			sb.WriteByte(')')
			return
		}
		body()
	}
	switch e := e.(type) {
	case *Name:
		if e.Src != "" {
			sb.WriteString(e.Src)
		} else {
			sb.WriteString(e.Id)
		}
	case *Const:
		if e.V == "Ellipsis" {
			sb.WriteString("...")
		} else {
			sb.WriteString(e.V)
		}
	case *Int:
		if e.Big != nil {
			sb.WriteString(e.Big.String())
		} else {
			sb.WriteString(strconv.FormatInt(e.V, 10))
		}
	case *Float:
		sb.WriteString(model.FloatRepr(e.V))
	case *Imag:
		sb.WriteString(strings.TrimSuffix(model.FloatRepr(e.V), ".0") + "j")
	case *Str:
		sb.WriteString(pyStrRepr(e.S))
	case *Bytes:
		sb.WriteString("b" + pyStrRepr(e.S))
	case *Attribute:
		unparse(sb, e.Value, precAtom)
		if e.Src != "" {
			sb.WriteString("." + e.Src)
		} else {
			sb.WriteString("." + e.Attr)
		}
	case *Subscript:
		unparse(sb, e.Value, precAtom)
		sb.WriteByte('[')
		if t, ok := e.Index.(*Tuple); ok && len(t.Elts) > 0 {
			unparseList(sb, t.Elts)
		} else {
			unparse(sb, e.Index, precTuple)
		}
		sb.WriteByte(']')
	case *Slice:
		if e.Lower != nil {
			unparse(sb, e.Lower, precTest)
		}
		sb.WriteByte(':')
		if e.Upper != nil {
			unparse(sb, e.Upper, precTest)
		}
		if e.Step != nil {
			sb.WriteByte(':')
			unparse(sb, e.Step, precTest)
		}
	case *Tuple:
		paren(precAtom+1, func() {
			unparseList(sb, e.Elts)
			if len(e.Elts) == 1 {
				sb.WriteByte(',')
			}
		})
	case *List:
		sb.WriteByte('[')
		unparseList(sb, e.Elts)
		sb.WriteByte(']')
	case *Set:
		sb.WriteByte('{')
		unparseList(sb, e.Elts)
		sb.WriteByte('}')
	case *Dict:
		sb.WriteByte('{')
		for i := range e.Keys {
			if i > 0 {
				sb.WriteString(", ")
			}
			if e.Keys[i] == nil {
				sb.WriteString("**")
				unparse(sb, e.Values[i], precBor)
				continue
			}
			unparse(sb, e.Keys[i], precTest)
			sb.WriteString(": ")
			unparse(sb, e.Values[i], precTest)
		}
		sb.WriteByte('}')
	case *BinOp:
		p := binPrec[e.Op]
		paren(p, func() {
			left, right := p, p+1
			if e.Op == "**" {
				left, right = p+1, p
			}
			unparse(sb, e.Left, left)
			sb.WriteString(" " + e.Op + " ")
			unparse(sb, e.Right, right)
		})
	case *UnaryOp:
		p := precFactor
		if e.Op == "not" {
			p = precNot
		}
		paren(p, func() {
			if e.Op == "not" {
				sb.WriteString("not ")
			} else {
				sb.WriteString(e.Op)
			}
			unparse(sb, e.Operand, p)
		})
	case *BoolOp:
		p := precOr
		if e.Op == "and" {
			p = precAnd
		}
		paren(p, func() {
			for i, v := range e.Values {
				if i > 0 {
					sb.WriteString(" " + e.Op + " ")
				}
				unparse(sb, v, p+1)
			}
		})
	case *Compare:
		paren(precCmp, func() {
			unparse(sb, e.Left, precCmp+1)
			for i, op := range e.Ops {
				sb.WriteString(" " + op + " ")
				unparse(sb, e.Comparators[i], precCmp+1)
			}
		})
	case *Call:
		unparse(sb, e.Func, precAtom)
		sb.WriteByte('(')
		n := 0
		for _, a := range e.Args {
			if n > 0 {
				sb.WriteString(", ")
			}
			n++
			if s, ok := a.(*Starred); ok {
				sb.WriteByte('*')
				unparse(sb, s.Value, precTest)
				continue
			}
			unparse(sb, a, precTest)
		}
		for _, k := range e.Keywords {
			if n > 0 {
				sb.WriteString(", ")
			}
			n++
			if k.Arg == "" {
				sb.WriteString("**")
			} else {
				sb.WriteString(k.Arg + "=")
			}
			unparse(sb, k.Value, precTest)
		}
		sb.WriteByte(')')
	case *IfExp:
		paren(precTest, func() {
			unparse(sb, e.Body, precTest+1)
			sb.WriteString(" if ")
			unparse(sb, e.Test, precTest+1)
			sb.WriteString(" else ")
			unparse(sb, e.Else, precTest)
		})
	case *Starred:
		sb.WriteByte('*')
		unparse(sb, e.Value, precBor)
	default:
		panic(unparseGap{})
	}
}
