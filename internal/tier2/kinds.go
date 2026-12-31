package tier2

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/value"
)

// anyKind is a register nothing is known about.
const anyKind KindSet = 0xFF

const numKinds = SeenInt32 | SeenDouble

// staticKinds is, per instruction, what its register operands B and C can hold by the bytecode
// alone: a forward pass over the blocks from the constants and the ops whose results have a known
// kind (a bitwise op's is an int32 when its operands are numbers, a compare's a bool). Arithmetic on
// int32s is taken to stay int32: the IR's int32 ops deopt when one overflows. It stands in for
// feedback a site does not have (a loop counter is an int32 before any site has run).
func staticKinds(fn *Fn, leader, reach []bool) [][2]KindSet {
	n, nr := fn.Len(), int(fn.Proto.NumRegs)
	out := make([][2]KindSet, n)
	in := make([][]KindSet, n) // block entry states, by leader
	start := make([]KindSet, nr)
	for r := range start {
		start[r] = anyKind
	}
	in[0] = start
	cur := make([]KindSet, nr)
	work := []int{0}
	queued := make([]bool, n)
	queued[0] = true
	get := func(r uint16) KindSet {
		if int(r) < nr {
			return cur[r]
		}
		return anyKind
	}
	set := func(r uint16, k KindSet) {
		if int(r) < nr {
			cur[r] = k
		}
	}
	for len(work) > 0 {
		ip := work[len(work)-1]
		work = work[:len(work)-1]
		queued[ip] = false
		copy(cur, in[ip])
		for {
			op, a, b, c := fn.Instr(ip)
			out[ip] = [2]KindSet{out[ip][0] | get(b), out[ip][1] | get(c)}
			if op == bytecode.OpInc {
				out[ip][0] |= get(b)
			}
			transfer(fn, ip, op, a, b, c, get, set, nr)
			ip++
			if ip >= n || leader[ip] || op.EndsBlock() || op.HasTarget() {
				break
			}
		}
		for _, s := range succIPs(fn, leader, blockStart(leader, ip-1)) {
			if !reach[s] {
				continue
			}
			changed := false
			if in[s] == nil {
				in[s] = append([]KindSet(nil), cur...)
				changed = true
			} else {
				for r, k := range cur {
					if in[s][r]|k != in[s][r] {
						in[s][r] |= k
						changed = true
					}
				}
			}
			if changed && !queued[s] {
				queued[s] = true
				work = append(work, s)
			}
		}
	}
	return out
}

// transfer applies instruction (op, a, b, c) to the register kinds.
func transfer(fn *Fn, ip int, op bytecode.Op, a, b, c uint16, get func(uint16) KindSet, set func(uint16, KindSet), nr int) {
	num := func(k KindSet) bool { return k&^numKinds == 0 && k != 0 }
	arith := func(x, y KindSet) KindSet {
		switch {
		case x == SeenInt32 && y == SeenInt32:
			return SeenInt32
		case num(x) && num(y):
			return numKinds
		}
		return anyKind
	}
	switch op {
	case bytecode.OpLoadSmallInt:
		set(a, SeenInt32)
	case bytecode.OpLoadConst, bytecode.OpLoadWideConst:
		var k value.Value
		if op == bytecode.OpLoadWideConst {
			k = fn.Art.WideConstants[int(b)|int(c)<<16]
		} else {
			k = fn.Art.Constants[b]
		}
		if k.Kind == value.KindNumber {
			set(a, KindOf(k))
		} else {
			set(a, KindOf(k)|SeenString|SeenOther)
		}
	case bytecode.OpLoadUndef:
		set(a, SeenNullish)
	case bytecode.OpMov:
		set(a, get(b))
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul:
		set(a, arith(get(b), get(c)))
	case bytecode.OpDiv, bytecode.OpMod:
		if num(get(b)) && num(get(c)) {
			set(a, numKinds)
		} else {
			set(a, anyKind)
		}
	case bytecode.OpBitAnd, bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr:
		if num(get(b)) && num(get(c)) {
			set(a, SeenInt32)
		} else {
			set(a, anyKind)
		}
	case bytecode.OpUShr:
		if num(get(b)) && num(get(c)) {
			set(a, numKinds)
		} else {
			set(a, anyKind)
		}
	case bytecode.OpInc:
		switch k := get(b); {
		case k == SeenInt32:
			set(a, SeenInt32)
		case num(k):
			set(a, numKinds)
		default:
			set(a, anyKind)
		}
	case bytecode.OpNeg, bytecode.OpToNum, bytecode.OpToNumeric:
		if num(get(b)) {
			set(a, numKinds)
		} else {
			set(a, anyKind)
		}
	case bytecode.OpBitNot:
		if num(get(b)) {
			set(a, SeenInt32)
		} else {
			set(a, anyKind)
		}
	case bytecode.OpMathFloor, bytecode.OpMathCeil, bytecode.OpMathTrunc, bytecode.OpMathAbs, bytecode.OpMathSqrt,
		bytecode.OpMathRound, bytecode.OpMathMax, bytecode.OpMathMin:
		set(a, numKinds)
	case bytecode.OpPow:
		if num(get(b)) && num(get(c)) {
			set(a, numKinds)
		} else {
			set(a, anyKind)
		}
	case bytecode.OpLt, bytecode.OpLte, bytecode.OpGt, bytecode.OpGte, bytecode.OpEq, bytecode.OpNeq,
		bytecode.OpStrictEq, bytecode.OpStrictNeq, bytecode.OpNot, bytecode.OpTypeofIs, bytecode.OpNullishTest:
		set(a, SeenBool)
	case bytecode.OpNop, bytecode.OpReturn:
	default:
		if isJump(op) {
			return
		}
		if !liveness.Effects(fn.Art, fn.Proto, ip, op, a, b, c, func(uint16) {}, func(r uint16) { set(r, anyKind) }) || !exactWrites(op) {
			for r := range nr {
				set(uint16(r), anyKind)
			}
		}
	}
}
