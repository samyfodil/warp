package tier2

import (
	"math"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/fdlibm"
	"github.com/samyfodil/warp/internal/value"
)

// proveGuards finds the METHODGUARDs of builtins reached through their own object (Math.floor) that
// the compile can guard: the jump after one is then always taken, past the property read.
func (fr *frame) proveGuards() {
	bf, ok := fr.b.fb.(BuiltinFeedback)
	if !ok {
		return
	}
	for ip := 0; ip+1 < fr.n; ip++ {
		op, a, _, c := fr.fn.Instr(ip)
		if op != bytecode.OpMethodGuard || fr.unguarded(ip) || fr.leader[ip+1] {
			continue
		}
		jop, _, jb, _ := fr.fn.Instr(ip + 1)
		rows := bytecode.MethodGuardRows()
		if jop != bytecode.OpJumpIfNotNullish || jb != a || int(c) >= len(rows) || rows[c].Recv != bytecode.MGRecvSelf {
			continue
		}
		if _, ok := bf.Builtin(rows[c].Holder, rows[c].Method); !ok {
			continue
		}
		if fr.proven == nil {
			fr.proven = make([]bool, fr.n)
		}
		fr.proven[ip+1] = true
	}
}

// succs is succIPs without the fall-through of a proven guard's jump.
func (fr *frame) succs(ip int) []int {
	s := succIPs(fr.fn, fr.leader, ip)
	end := ip + 1
	for end < fr.n && !fr.leader[end] {
		end++
	}
	if fr.proven != nil && fr.proven[end-1] {
		return s[1:]
	}
	return s
}

func (fr *frame) builtin(holder, name string) (Builtin, bool) {
	bf, ok := fr.b.fb.(BuiltinFeedback)
	if !ok {
		return Builtin{}, false
	}
	return bf.Builtin(holder, name)
}

// checkBuiltin guards that reading b's property of the receiver recv yields its function, and is
// that function.
func (fr *frame) checkBuiltin(ip int, recv *Value, b Builtin) *Value {
	g := fr.guard(OpCheckIntrinsic, RepNone, ip, fr.tagged(recv))
	g.Aux, g.AuxV = IntrinsicAux(b)
	return fr.constTagged(value.NewFunction(b.Fn), ip)
}

// isBuiltin reports whether v is the constant builtin holder.name a guard before it proved.
func (fr *frame) isBuiltin(v *Value, holder, name string) bool {
	b, ok := fr.builtin(holder, name)
	v = resolve(v)
	return ok && v.Op == OpConst && v.Rep == RepTagged && v.AuxV == value.NewFunction(b.Fn)
}

// constName is the string of name const k, "" for another constant.
func (fr *frame) constName(k uint16) string { return constName(fr.fn.Art, k) }

func constName(art *bytecode.Artifact, k uint16) string {
	if int(k) >= len(art.Constants) || !art.Constants[k].IsStringConst() {
		return ""
	}
	if i := int(art.Constants[k].StringConstIndex()); i < len(art.Strings) {
		return art.Strings[i]
	}
	return ""
}

// loadGlobal builds GETGLOBAL ip (a = the free global named const k) as a guarded load. It reports
// whether it did.
func (fr *frame) loadGlobal(ip int, a, k uint16) bool {
	bf, ok := fr.b.fb.(BuiltinFeedback)
	if !ok || fr.fn.Art != fr.b.f.Fn.Art || !bf.Global(int(k)) {
		return false
	}
	v := fr.guard(OpLoadGlobal, RepTagged, ip)
	v.Aux = int64(k)
	fr.write(a, v)
	return true
}

// builtinRead builds a read of Math.imul or Math.pow, builtins no METHODGUARD precedes, from the
// global Math as its guard. It reports whether it did.
func (fr *frame) builtinRead(ip int, a, b, c uint16) bool {
	name := fr.constName(c)
	if name != "imul" && name != "pow" {
		return false
	}
	bi, ok := fr.builtin("Math", name)
	if !ok {
		return false
	}
	recv := resolve(fr.use(b, ip))
	if recv.Op != OpLoadGlobal || fr.constName(uint16(recv.Aux)) != "Math" {
		return false
	}
	fr.write(a, fr.checkBuiltin(ip, recv, bi))
	return true
}

// numeric reports whether v can be read as a Number behind a check: not a boolean, nor a constant
// that is no number.
func numeric(v *Value) bool {
	v = resolve(v)
	switch {
	case v.Rep == RepBool:
		return false
	case v.Op == OpLoadConst:
		return false
	case v.Op == OpConst && v.Rep == RepTagged:
		return v.AuxV.Kind == value.KindNumber
	}
	return true
}

var mathFolds = map[bytecode.Op]struct {
	name string
	op   Op
}{
	bytecode.OpMathFloor: {"floor", OpFloorF64}, bytecode.OpMathCeil: {"ceil", OpCeilF64},
	bytecode.OpMathTrunc: {"trunc", OpTruncF64}, bytecode.OpMathRound: {"round", OpRoundF64},
	bytecode.OpMathAbs: {"abs", OpAbsF64}, bytecode.OpMathSqrt: {"sqrt", OpSqrtF64},
	bytecode.OpMathMax: {"max", OpMaxF64}, bytecode.OpMathMin: {"min", OpMinF64},
}

// mathFold builds Math fold ip (R[a] = Math.m(R[b+2], ...)) as float arithmetic, where the function
// in R[b+1] is the builtin a guard proved. It reports whether it did.
func (fr *frame) mathFold(ip int, op bytecode.Op, a, b uint16) bool {
	m := mathFolds[op]
	if !fr.isBuiltin(fr.use(b+1, ip), "Math", m.name) {
		return false
	}
	x := fr.use(b+2, ip)
	if !numeric(x) {
		return false
	}
	switch m.op {
	case OpMinF64, OpMaxF64:
		y := fr.use(b+3, ip)
		if !numeric(y) {
			return false
		}
		xf, yf := fr.f64(x, ip), fr.f64(y, ip)
		fr.write(a, fr.val(m.op, RepFloat64, ip, xf, yf))
		return true
	case OpFloorF64, OpCeilF64, OpTruncF64, OpRoundF64:
		if x.Rep == RepInt32 {
			fr.write(a, x)
			return true
		}
	}
	fr.write(a, fr.val(m.op, RepFloat64, ip, fr.f64(x, ip)))
	return true
}

// builtinCall builds call ip (R[a] = Math.imul(x, y) or Math.pow(x, k)) as arithmetic, where the
// function in R[base+1] is the builtin a guard proved. It reports whether it did.
func (fr *frame) builtinCall(ip int, a, base, argc uint16) bool {
	if argc != 2 {
		return false
	}
	fv := fr.use(base+1, ip)
	switch {
	case fr.isBuiltin(fv, "Math", "imul"):
		x, y := fr.use(base+2, ip), fr.use(base+3, ip)
		if !numeric(x) || !numeric(y) {
			return false
		}
		// An operand is an int32 (a guard), or a constant converted here.
		operand := func(v *Value) *Value {
			if k, ok := numberConst(resolve(v)); ok {
				return fr.constI32(value.ToInt32(k), ip)
			}
			return fr.i32(v, ip)
		}
		xi, yi := operand(x), operand(y)
		fr.write(a, fr.val(OpImulI32, RepInt32, ip, xi, yi))
		return true
	case fr.isBuiltin(fv, "Math", "pow"):
		return fr.power(ip, a, fr.use(base+2, ip), fr.use(base+3, ip))
	}
	return false
}

// power builds a = x ** y for a constant exponent 2 or 0.5, the two that have an exact form
// (fdlibm.JSPow). It reports whether it did.
func (fr *frame) power(ip int, a uint16, x, y *Value) bool {
	k, ok := numberConst(resolve(y))
	if !ok || k != 2 && k != 0.5 || !numeric(x) {
		return false
	}
	xf := fr.f64(x, ip)
	if k == 2 {
		fr.write(a, fr.val(OpMulF64, RepFloat64, ip, xf, xf))
	} else {
		fr.write(a, fr.val(OpPowHalfF64, RepFloat64, ip, xf))
	}
	return true
}

// getLength builds property read ip (a = b.length) of an array or a string. It reports whether it
// did.
func (fr *frame) getLength(ip int, a, b, c uint16) bool {
	if fr.constName(c) != "length" {
		return false
	}
	recv := resolve(fr.use(b, ip))
	if recv.Op == OpLoadConst {
		if s, ok := fr.poolString(recv.Aux); ok {
			fr.write(a, fr.constI32(utf16Len(s), ip))
			return true
		}
		return false
	}
	ef, ok := fr.b.fb.(ElemFeedback)
	if !ok || !ef.Length(fr.fn, ip) || !heapValue(recv) {
		return false
	}
	fr.write(a, fr.guard(OpLoadLength, RepInt32, ip, recv))
	return true
}

// poolString is the string of an OpLoadConst's pool entry at, past the 16-bit indexes too
// (Artifact.WideConstBase); ok false for another constant.
func (fr *frame) poolString(at int64) (string, bool) {
	art := fr.fn.Art
	var k value.Value
	switch w := at - int64(art.WideConstBase()); {
	case at < int64(len(art.Constants)):
		k = art.Constants[at]
	case w >= 0 && w < int64(len(art.WideConstants)):
		k = art.WideConstants[w]
	default:
		return "", false
	}
	if !k.IsStringConst() || int(k.StringConstIndex()) >= len(art.Strings) {
		return "", false
	}
	return art.Strings[k.StringConstIndex()], true
}

// heapValue reports whether tagged value v may hold a heap value a guard reads: no constant and no
// boxed number or boolean.
func heapValue(v *Value) bool {
	if v.Rep != RepTagged {
		return false
	}
	switch resolve(v).Op {
	case OpConst, OpLoadConst, OpBoxI32, OpBoxF64, OpBoxBool:
		return false
	}
	return true
}

// utf16Len is the length of WTF-8 string s in UTF-16 units.
func utf16Len(s string) int32 {
	n := int32(0)
	for i := range len(s) {
		if s[i]&0xC0 != 0x80 {
			n++
			if s[i] >= 0xF0 {
				n++
			}
		}
	}
	return n
}

// elemOperands is the receiver and the int32 index of element access ip, the receiver in register r
// and the index in register k, of kinds kk; ok false when the site did not see dense arrays and
// int32 indexes only.
func (fr *frame) elemOperands(ip int, r, k uint16, kk KindSet) (obj, idx *Value, ok bool) {
	ef, is := fr.b.fb.(ElemFeedback)
	if !is || !ef.Dense(fr.fn, ip) {
		return nil, nil, false
	}
	obj, idx = fr.use(r, ip), fr.use(k, ip)
	if !heapValue(obj) || idx.Rep != RepInt32 && (!numeric(idx) || !kk.Int32Only()) {
		return nil, nil, false
	}
	return obj, fr.i32(idx, ip), true
}

// getElem builds element read ip (a = b[c]) of a dense array. It reports whether it did.
func (fr *frame) getElem(ip int, a, b, c uint16) bool {
	_, kc := fr.operands(ip)
	obj, idx, ok := fr.elemOperands(ip, b, c, kc)
	if !ok {
		return false
	}
	fr.write(a, fr.guard(OpLoadElem, RepTagged, ip, obj, idx))
	return true
}

// setElem builds element write ip (a[b] = c) into a dense array. It reports whether it did.
func (fr *frame) setElem(ip int, a, b, c uint16) bool {
	kb, _ := fr.operands(ip)
	obj, idx, ok := fr.elemOperands(ip, a, b, kb)
	if !ok {
		return false
	}
	fr.guard(OpStoreElem, RepNone, ip, obj, idx, fr.tagged(fr.use(c, ip)))
	return true
}

// roundF64 is Math.round: half up, -0 kept.
func roundF64(x float64) float64 {
	r := math.Ceil(x)
	if r-0.5 > x {
		r--
	}
	return r
}

// math1 is a one-operand Math op of x.
func math1(op Op, x float64) float64 {
	switch op {
	case OpAbsF64:
		return math.Abs(x)
	case OpFloorF64:
		return math.Floor(x)
	case OpCeilF64:
		return math.Ceil(x)
	case OpTruncF64:
		return math.Trunc(x)
	case OpRoundF64:
		return roundF64(x)
	case OpSqrtF64:
		return math.Sqrt(x)
	}
	return fdlibm.JSPow(x, 0.5)
}
