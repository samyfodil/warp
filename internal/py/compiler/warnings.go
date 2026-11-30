package compiler

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/samyfodil/warp/internal/py/parser"
)

// warnings emits the SyntaxWarnings of CPython's compiler over m in source order: check_compare's
// identity tests against a literal, compiler_assert's tuple, and check_caller, check_subscripter
// and check_index's missing commas. A warning its filter makes an error is the SyntaxError at its
// node (compiler_warn).
func (u *unit) warnings(m *parser.Module) {
	if u.warn == nil {
		return
	}
	stores := map[*parser.Subscript]bool{}
	var target func(e parser.Expr)
	target = func(e parser.Expr) {
		switch e := e.(type) {
		case *parser.Subscript:
			stores[e] = true
		case *parser.Tuple:
			for _, x := range e.Elts {
				target(x)
			}
		case *parser.List:
			for _, x := range e.Elts {
				target(x)
			}
		case *parser.Starred:
			target(e.Value)
		}
	}
	parser.Inspect(m, func(n any) bool {
		switch n := n.(type) {
		case *parser.Assign:
			for _, t := range n.Targets {
				target(t)
			}
		case *parser.AugAssign:
			target(n.Target)
		case *parser.For:
			target(n.Target)
		case *parser.Delete:
			for _, t := range n.Targets {
				target(t)
			}
		case *parser.With:
			for _, it := range n.Items {
				if it.Vars != nil {
					target(it.Vars)
				}
			}
		case *parser.ListComp:
			u.compTargets(n.Generators, target)
		case *parser.SetComp:
			u.compTargets(n.Generators, target)
		case *parser.DictComp:
			u.compTargets(n.Generators, target)
		case *parser.GeneratorExp:
			u.compTargets(n.Generators, target)
		case *parser.Assert:
			if t, ok := n.Test.(*parser.Tuple); ok && len(t.Elts) > 0 {
				u.warnAt(n, "assertion is always true, perhaps remove parentheses?")
			}
		case *parser.Compare:
			u.checkCompare(n)
		case *parser.Call:
			if name, ok := callerType(n.Func); ok {
				u.warnAt(n.Func, fmt.Sprintf("'%s' object is not callable; perhaps you missed a comma?", name))
			}
		case *parser.Subscript:
			if stores[n] {
				break
			}
			if name, ok := subscripterType(n.Value); ok {
				u.warnAt(n.Value, fmt.Sprintf("'%s' object is not subscriptable; perhaps you missed a comma?", name))
			}
			if seq, idx, ok := indexTypes(n.Value, n.Index); ok {
				u.warnAt(n.Value, fmt.Sprintf("%s indices must be integers or slices, not %s; perhaps you missed a comma?", seq, idx))
			}
		}
		return true
	})
}

func (u *unit) compTargets(gens []*parser.Comprehension, target func(parser.Expr)) {
	for _, g := range gens {
		target(g.Target)
	}
}

// warnAt is compiler_warn at node n.
func (u *unit) warnAt(n parser.Node, msg string) {
	isCategory, err := u.warn("SyntaxWarning", msg, int(n.Line()))
	if err == nil {
		return
	}
	if isCategory {
		syntaxErr(msg, n)
	}
	panic(&parser.SyntaxError{Line: n.Line(), Msg: msg, Cause: err})
}

// checkCompare is check_compare: an operand of is or is not that is a literal other than None,
// True, False or Ellipsis.
func (u *unit) checkCompare(c *parser.Compare) {
	left, leftOK := c.Left, isArg(c.Left)
	for i, op := range c.Ops {
		right := c.Comparators[i]
		rightOK := isArg(right)
		if (op == "is" || op == "is not") && (!leftOK || !rightOK) {
			lit := right
			if !leftOK {
				lit = left
			}
			name, _ := constType(lit)
			if op == "is" {
				u.warnAt(c, fmt.Sprintf("\"is\" with '%s' literal. Did you mean \"==\"?", name))
			} else {
				u.warnAt(c, fmt.Sprintf("\"is not\" with '%s' literal. Did you mean \"!=\"?", name))
			}
			return
		}
		left, leftOK = right, rightOK
	}
}

// isArg is check_is_arg: not a constant, or one of the named singletons.
func isArg(e parser.Expr) bool {
	name, ok := constType(e)
	return !ok || name == "NoneType" || name == "bool" || name == "ellipsis"
}

// constType is the type of e when CPython's AST optimizer folds it to a constant: a literal, a
// signed number, a tuple of constants, an arithmetic operation on constants.
func constType(e parser.Expr) (string, bool) {
	switch e := e.(type) {
	case *parser.Int:
		return "int", true
	case *parser.Float:
		return "float", true
	case *parser.Imag, *parser.Complex:
		return "complex", true
	case *parser.Str:
		return "str", true
	case *parser.Bytes:
		return "bytes", true
	case *parser.Const:
		switch e.V {
		case "None":
			return "NoneType", true
		case "True", "False":
			return "bool", true
		case "Ellipsis":
			return "ellipsis", true
		}
		if e.Live > 0 {
			return "frozenset", true
		}
	case *parser.UnaryOp:
		t, ok := constType(e.Operand)
		switch {
		case !ok:
		case e.Op == "not":
			return "bool", true
		case t == "int" || t == "bool":
			return "int", true
		case (t == "float" || t == "complex") && e.Op != "~":
			return t, true
		}
	case *parser.Tuple:
		for _, x := range e.Elts {
			if _, ok := constType(x); !ok {
				return "", false
			}
		}
		return "tuple", true
	case *parser.BinOp:
		l, lok := constType(e.Left)
		r, rok := constType(e.Right)
		if !lok || !rok {
			return "", false
		}
		num := map[string]int{"bool": 1, "int": 1, "float": 2, "complex": 3}
		switch {
		case num[l] > 0 && num[r] > 0:
			k := max(num[l], num[r])
			if k == 1 && e.Op == "/" {
				k = 2
			}
			return [...]string{"", "int", "float", "complex"}[k], true
		case l == r && (l == "str" || l == "bytes" || l == "tuple") && e.Op == "+":
			return l, true
		case (l == "str" || l == "bytes" || l == "tuple") && num[r] == 1 && e.Op == "*":
			return l, true
		case l == "str" && e.Op == "%":
			return "str", true
		}
	}
	return "", false
}

// inferType is infer_type: what a display, comprehension, lambda or constant evaluates to.
func inferType(e parser.Expr) (string, bool) {
	switch e.(type) {
	case *parser.Tuple:
		return "tuple", true
	case *parser.List, *parser.ListComp:
		return "list", true
	case *parser.Dict, *parser.DictComp:
		return "dict", true
	case *parser.Set, *parser.SetComp:
		return "set", true
	case *parser.GeneratorExp:
		return "generator", true
	case *parser.Lambda:
		return "function", true
	case *parser.JoinedStr, *parser.FormattedValue:
		return "str", true
	}
	return constType(e)
}

// callerType is check_caller: a callee that is a literal or display.
func callerType(e parser.Expr) (string, bool) {
	switch e.(type) {
	case *parser.Tuple, *parser.List, *parser.ListComp, *parser.Dict, *parser.DictComp, *parser.Set,
		*parser.SetComp, *parser.GeneratorExp, *parser.JoinedStr, *parser.FormattedValue:
		return inferType(e)
	}
	return constType(e)
}

// subscripterType is check_subscripter: a subscripted object that cannot be subscripted.
func subscripterType(e parser.Expr) (string, bool) {
	switch e.(type) {
	case *parser.Set, *parser.SetComp, *parser.GeneratorExp, *parser.Lambda:
		return inferType(e)
	}
	switch t, ok := constType(e); {
	case !ok:
	case t == "NoneType" || t == "ellipsis" || t == "int" || t == "bool" || t == "float" || t == "complex" || t == "frozenset":
		return t, true
	}
	return "", false
}

// indexTypes is check_index: a sequence literal indexed by a literal that is no integer or slice.
func indexTypes(e, index parser.Expr) (seq, idx string, ok bool) {
	idx, ok = inferType(index)
	if !ok || idx == "int" || idx == "bool" {
		return "", "", false
	}
	switch e.(type) {
	case *parser.Tuple, *parser.List, *parser.ListComp, *parser.JoinedStr, *parser.FormattedValue:
		seq, _ = inferType(e)
		return seq, idx, true
	}
	if t, ok := constType(e); ok && (t == "str" || t == "bytes" || t == "tuple") {
		return t, idx, true
	}
	return "", "", false
}

// checkCase is the pattern compiler's checks of a case's pattern, in its order: an irrefutable
// pattern only in a guarded or last case (an or-pattern's last alternative), a name stored once,
// constant mapping keys distinct, class pattern attributes distinct.
func checkCase(p parser.Pattern, allowIrrefutable bool) {
	var stores []string
	checkPattern(p, &stores, allowIrrefutable)
}

func checkPattern(p parser.Pattern, stores *[]string, allow bool) {
	store := func(name string, at parser.Node) {
		for _, s := range *stores {
			if s == name {
				syntaxErr("multiple assignments to name '"+name+"' in pattern", at)
			}
		}
		*stores = append(*stores, name)
	}
	switch p := p.(type) {
	case *parser.MatchAs:
		if p.Pattern == nil {
			if !allow {
				if p.Name != "" {
					syntaxErr("name capture '"+p.Name+"' makes remaining patterns unreachable", p)
				}
				syntaxErr("wildcard makes remaining patterns unreachable", p)
			}
		} else {
			checkPattern(p.Pattern, stores, allow)
		}
		if p.Name != "" {
			store(p.Name, p)
		}
	case *parser.MatchStar:
		if p.Name != "" {
			store(p.Name, p)
		}
	case *parser.MatchSequence:
		for _, x := range p.Patterns {
			checkPattern(x, stores, true)
		}
	case *parser.MatchMapping:
		seen := map[string]bool{}
		for _, k := range p.Keys {
			if key, repr, ok := constKey(k); ok {
				if seen[key] {
					syntaxErr("mapping pattern checks duplicate key ("+repr+")", p)
				}
				seen[key] = true
			}
		}
		for _, x := range p.Patterns {
			checkPattern(x, stores, true)
		}
		if p.Rest != "" {
			store(p.Rest, p)
		}
	case *parser.MatchClass:
		for i, a := range p.KwdAttrs {
			for j := i + 1; j < len(p.KwdAttrs); j++ {
				if p.KwdAttrs[j] == a {
					syntaxErr("attribute name repeated in class pattern: "+a, p.KwdPatterns[j])
				}
			}
		}
		for _, x := range append(append([]parser.Pattern(nil), p.Patterns...), p.KwdPatterns...) {
			checkPattern(x, stores, true)
		}
	case *parser.MatchOr:
		start := append([]string(nil), *stores...)
		var control []string
		for i, alt := range p.Patterns {
			alts := append([]string(nil), start...)
			checkPattern(alt, &alts, allow && i == len(p.Patterns)-1)
			if i == 0 {
				control = alts
			}
		}
		*stores = control
	}
}

// constKey is a constant mapping key's identity under Python equality (1, 1.0 and True alike) and
// its repr, false for a key that is no constant.
func constKey(e parser.Expr) (key, repr string, ok bool) {
	num := func(f float64) string {
		if f == math.Trunc(f) && !math.IsInf(f, 0) {
			n, _ := new(big.Float).SetFloat64(f).Int(nil)
			return "n" + n.String()
		}
		return "n" + strconv.FormatFloat(f, 'g', -1, 64)
	}
	switch e := e.(type) {
	case *parser.Int:
		v := fmt.Sprint(e.V)
		if e.Big != nil {
			v = e.Big.String()
		}
		return "n" + v, v, true
	case *parser.Float:
		return num(e.V), floatRepr(e.V), true
	case *parser.Str:
		s, _ := parser.Unparse(e)
		return "s" + e.S, s, true
	case *parser.Bytes:
		s, _ := parser.Unparse(e)
		return "b" + e.S, s, true
	case *parser.Const:
		switch e.V {
		case "None":
			return "None", "None", true
		case "True":
			return "n1", "True", true
		case "False":
			return "n0", "False", true
		}
	case *parser.UnaryOp:
		if k, r, ok := constKey(e.Operand); ok && e.Op == "-" && strings.HasPrefix(k, "n") {
			if f, isF := e.Operand.(*parser.Float); isF {
				return num(-f.V), floatRepr(-f.V), true
			}
			if k == "n0" {
				return k, "0", true
			}
			return "n-" + k[1:], "-" + r, true
		}
		if im, isIm := e.Operand.(*parser.Imag); isIm && e.Op == "-" {
			return "c0," + strconv.FormatFloat(-im.V, 'g', -1, 64), "(-0-" + complexPart(im.V) + "j)", true
		}
	case *parser.Imag:
		if e.V == 0 {
			return "n0", "0j", true
		}
		return "c0," + strconv.FormatFloat(e.V, 'g', -1, 64), complexPart(e.V) + "j", true
	case *parser.BinOp:
		re, rr, ok1 := constKey(e.Left)
		im, isIm := e.Right.(*parser.Imag)
		if ok1 && isIm && strings.HasPrefix(re, "n") {
			v := im.V
			if e.Op == "-" {
				v = -v
			}
			sign := "+"
			if v < 0 || v == 0 && math.Signbit(v) {
				sign = "-"
			}
			if v == 0 {
				return re, "(" + rr + sign + "0j)", true
			}
			return "c" + re[1:] + "," + strconv.FormatFloat(v, 'g', -1, 64), "(" + rr + sign + complexPart(math.Abs(v)) + "j)", true
		}
	}
	return "", "", false
}

// floatRepr is repr of a float: its shortest digits, in exponent form below 1e-4 or from 1e16.
func floatRepr(f float64) string {
	switch {
	case math.IsInf(f, 1):
		return "inf"
	case math.IsInf(f, -1):
		return "-inf"
	case math.IsNaN(f):
		return "nan"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±XX
	mant, exp, _ := strings.Cut(e, "e")
	x, _ := strconv.Atoi(exp)
	if x < -4 || x >= 16 {
		return mant + "e" + fmt.Sprintf("%+03d", x)
	}
	s := strconv.FormatFloat(f, 'f', -1, 64)
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	return s
}

// complexPart is a float as complex's repr writes a part: floatRepr without a trailing ".0".
func complexPart(f float64) string {
	return strings.TrimSuffix(floatRepr(f), ".0")
}
