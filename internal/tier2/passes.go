package tier2

import (
	"fmt"
	"math"
	"slices"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/value"
)

// Optimize runs the passes over f, each linear or near-linear in its size: representation
// selection for phis, folding (constants, guards on values of a known representation, branches
// on constants), value numbering over the dominator tree (a value checked once stays checked),
// load forwarding within a block, and dead code removal.
func Optimize(f *Func) error {
	if f.escapes {
		escape(f)
	}
	selectReps(f)
	fold(f)
	gvn(f)
	hoist(f)
	gvn(f)
	forwardLoads(f)
	fold(f)
	cleanup(f)
	// A branch folded away leaves trivial phis, which cleanup turns into what guards fold on.
	fold(f)
	cleanup(f)
	floatArith(f)
	cleanup(f)
	floatCompares(f)
	if err := Check(f); err != nil {
		return fmt.Errorf("tier2: %s: optimized into an invalid function: %v\n%s", f.Fn.Proto.Name, err, f)
	}
	return nil
}

// floatCompares compares on float64 an int32 compare an operand of which is a tagged value's int32
// check that nothing else reads: a tagged Number's payload is a float64, whose int32 check is a round
// trip through the integers where the float64 compare needs only the kind test (OpCheckF64), and the
// other operand widens in an instruction. Uses must be counted.
func floatCompares(f *Func) {
	for _, b := range f.Blocks {
		for i := 0; i < len(b.Values); i++ {
			v := b.Values[i]
			if v.Op < OpLtI32 || v.Op > OpNeI32 {
				continue
			}
			lone := func(a *Value) bool { return a.Op == OpCheckI32 && a.Uses == 1 }
			if !lone(v.Args[0]) && !lone(v.Args[1]) {
				continue
			}
			for k, a := range v.Args {
				switch {
				case lone(a):
					a.Op, a.Rep = OpCheckF64, RepFloat64
				case a.Op == OpConst && a.Uses == 1:
					a.Rep, a.Aux = RepFloat64, int64(math.Float64bits(float64(int32(a.Aux))))
				default:
					w := f.newValue(b, OpI32ToF64, RepFloat64, int(v.PC), []*Value{a})
					w.Uses, w.Call, w.In = 1, v.Call, v.In
					a.Uses--
					v.Args[k] = w
					b.Values = slices.Insert(b.Values, i, w)
					i++
				}
			}
			v.Op += OpLtF64 - OpLtI32
		}
	}
}

// replace makes v a copy of x; cleanup removes it.
func replace(v, x *Value) {
	v.Op, v.Args, v.State, v.Aux = OpCopy, []*Value{x}, nil, 0
}

// cleanup resolves copies, folds trivial phis, drops unreachable blocks and dead values, and
// recounts uses.
func cleanup(f *Func) {
	removeUnreachable(f)
	mergeBlocks(f)
	for changed := true; changed; {
		changed = false
		for _, b := range f.Blocks {
			for _, v := range b.Values {
				for i, a := range v.Args {
					v.Args[i] = resolve(a)
				}
				if v.Op != OpPhi {
					continue
				}
				var same *Value
				trivial := true
				for _, a := range v.Args {
					if a == v || a == same {
						continue
					}
					if same != nil {
						trivial = false
						break
					}
					same = a
				}
				if trivial && same != nil {
					replace(v, same)
					changed = true
				}
			}
		}
	}
	f.epoch++
	var fix func(s *FrameState)
	fix = func(s *FrameState) {
		for ; s != nil && s.visit != f.epoch; s = s.Outer {
			s.visit = f.epoch
			for r, v := range s.Regs {
				if v != nil {
					s.Regs[r] = resolve(v)
				}
			}
			if s.This != nil {
				s.This = resolve(s.This)
			}
			if s.Callee != nil {
				s.Callee = resolve(s.Callee)
			}
		}
	}
	for _, b := range f.Blocks {
		if b.Control != nil {
			b.Control = resolve(b.Control)
		}
		fix(b.State)
		fix(b.Entry)
		for _, v := range b.Values {
			fix(v.State)
		}
		for i, v := range b.Rechecks {
			b.Rechecks[i] = resolve(v)
		}
		b.Rechecks = slices.Compact(b.Rechecks)
	}
	dce(f)
}

// mergeBlocks folds each block that is its predecessor's only successor, and that predecessor its
// only predecessor, into the predecessor.
func mergeBlocks(f *Func) {
	gone := map[*Block]bool{}
	for _, b := range f.Blocks {
		if gone[b] {
			continue
		}
		for b.Kind == BlockPlain && len(b.Succs) == 1 {
			s := b.Succs[0]
			if len(s.Preds) != 1 || s == f.Blocks[0] || s == b {
				break
			}
			for _, v := range s.Values {
				if v.Op == OpPhi {
					replace(v, v.Args[0])
				}
				v.Block = b
			}
			b.Values = append(b.Values, s.Values...)
			b.Kind, b.Control, b.State, b.Succs = s.Kind, s.Control, s.State, s.Succs
			for _, t := range s.Succs {
				for i, p := range t.Preds {
					if p == s {
						t.Preds[i] = b
					}
				}
			}
			gone[s] = true
		}
	}
	if len(gone) == 0 {
		return
	}
	kept := f.Blocks[:0]
	for _, b := range f.Blocks {
		if !gone[b] {
			kept = append(kept, b)
		}
	}
	f.Blocks = kept
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			for i, a := range v.Args {
				v.Args[i] = resolve(a)
			}
		}
		if b.Control != nil {
			b.Control = resolve(b.Control)
		}
	}
}

// removeUnreachable drops the blocks the entry does not reach, and their edges and phi arguments.
func removeUnreachable(f *Func) {
	reach := map[*Block]bool{f.Blocks[0]: true}
	work := []*Block{f.Blocks[0]}
	for len(work) > 0 {
		b := work[len(work)-1]
		work = work[:len(work)-1]
		for _, s := range b.Succs {
			if !reach[s] {
				reach[s] = true
				work = append(work, s)
			}
		}
	}
	if len(reach) == len(f.Blocks) {
		return
	}
	kept := f.Blocks[:0]
	for _, b := range f.Blocks {
		if !reach[b] {
			continue
		}
		for i := 0; i < len(b.Preds); {
			if reach[b.Preds[i]] {
				i++
				continue
			}
			removePred(b, i)
		}
		kept = append(kept, b)
	}
	f.Blocks = kept
}

// removePred drops b's predecessor i and the matching phi arguments.
func removePred(b *Block, i int) {
	b.Preds = append(b.Preds[:i], b.Preds[i+1:]...)
	for _, v := range b.Values {
		if v.Op == OpPhi {
			v.Args = append(v.Args[:i], v.Args[i+1:]...)
		}
	}
}

// dce removes the values nothing live uses and recounts uses.
func dce(f *Func) {
	live := make([]bool, f.NumValues())
	var work []*Value
	mark := func(v *Value) {
		if v != nil && !live[v.ID] {
			live[v.ID] = true
			work = append(work, v)
		}
	}
	f.epoch++
	markState := func(s *FrameState) {
		for ; s != nil && s.visit != f.epoch; s = s.Outer {
			s.visit = f.epoch
			for _, v := range s.Regs {
				mark(v)
			}
			mark(s.This)
			mark(s.Callee)
		}
	}
	for _, b := range f.Blocks {
		mark(b.Control)
		markState(b.State)
		markState(b.Entry)
		for _, v := range b.Values {
			if v.Op.HasEffect() {
				mark(v)
			}
		}
	}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		for _, a := range v.Args {
			mark(a)
		}
		markState(v.State)
	}
	for _, b := range f.Blocks {
		kept := b.Values[:0]
		for _, v := range b.Values {
			if live[v.ID] && v.Op != OpCopy {
				kept = append(kept, v)
			}
		}
		clear(b.Values[len(kept):])
		b.Values = kept
	}
	countUses(f)
}

// countUses recounts every value's Uses.
func countUses(f *Func) {
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			v.Uses = 0
		}
	}
	f.epoch++
	use := func(v *Value) {
		if v != nil {
			v.Uses++
		}
	}
	useState := func(s *FrameState) {
		for ; s != nil && s.visit != f.epoch; s = s.Outer {
			s.visit = f.epoch
			for _, v := range s.Regs {
				use(v)
			}
			use(s.This)
			use(s.Callee)
		}
	}
	for _, b := range f.Blocks {
		use(b.Control)
		useState(b.State)
		useState(b.Entry)
		for _, v := range b.Values {
			for _, a := range v.Args {
				use(a)
			}
			useState(v.State)
		}
	}
}

// selectReps unboxes the tagged phis whose every input is an int32 (then a float64) boxed or
// constant, or another such phi: the phi takes the unboxed representation and its old value
// becomes the box of it, which fold then cancels against the uses' checks.
func selectReps(f *Func) {
	for _, rep := range []Rep{RepInt32, RepFloat64, RepBool} {
		cand := map[*Value]bool{}
		for _, b := range f.Blocks {
			for _, v := range b.Values {
				if v.Op == OpPhi && v.Rep == RepTagged {
					cand[v] = true
				}
			}
		}
		for changed := true; changed; {
			changed = false
			for v := range cand {
				for _, a := range v.Args {
					a = resolve(a)
					if !unboxable(a, rep) && !cand[a] {
						delete(cand, v)
						changed = true
						break
					}
				}
			}
		}
		if len(cand) == 0 {
			continue
		}
		unboxed := map[*Value]*Value{}
		for _, b := range f.Blocks {
			for _, v := range b.Values {
				if cand[v] {
					p := f.newValue(b, OpPhi, rep, int(v.PC), nil)
					p.Aux, p.Call, p.In = v.Aux, v.Call, v.In
					unboxed[v] = p
				}
			}
		}
		for _, b := range f.Blocks {
			var phis, boxes, rest []*Value
			for _, v := range b.Values {
				if !cand[v] {
					if v.Op == OpPhi {
						phis = append(phis, v)
					} else {
						rest = append(rest, v)
					}
					continue
				}
				p := unboxed[v]
				for i, a := range v.Args {
					a = resolve(a)
					var u *Value
					if q, ok := unboxed[a]; ok {
						u = q
					} else {
						u = unbox(f, b.Preds[i], a, rep)
					}
					p.Args = append(p.Args, u)
				}
				phis = append(phis, p)
				box := map[Rep]Op{RepInt32: OpBoxI32, RepFloat64: OpBoxF64, RepBool: OpBoxBool}[rep]
				v.Op, v.Args = box, []*Value{p}
				boxes = append(boxes, v)
			}
			b.Values = append(append(phis, boxes...), rest...)
		}
	}
	countUses(f)
}

// unboxable reports whether a (tagged) is a box or a constant of a number rep can hold.
func unboxable(a *Value, rep Rep) bool {
	if rep == RepBool {
		return a.Op == OpBoxBool || a.Op == OpConst && a.Rep == RepTagged && a.AuxV.Kind == value.KindBool
	}
	switch a.Op {
	case OpBoxI32:
		return true
	case OpBoxF64:
		return rep == RepFloat64
	case OpConst:
		if a.Rep != RepTagged || a.AuxV.Kind != value.KindNumber {
			return false
		}
		if rep == RepFloat64 {
			return true
		}
		_, ok := exactI32(math.Float64frombits(a.AuxV.Payload))
		return ok
	}
	return false
}

// unbox is a's rep value (unboxable(a, rep)), made at the end of blk when it needs a new value.
func unbox(f *Func, blk *Block, a *Value, rep Rep) *Value {
	if rep == RepBool {
		if a.Op == OpBoxBool {
			return a.Args[0]
		}
		c := f.NewValueAtEnd(blk, OpConst, RepBool, int(blk.PC))
		c.Aux = int64(a.AuxV.Payload & 1)
		return c
	}
	switch a.Op {
	case OpBoxI32:
		if rep == RepInt32 {
			return a.Args[0]
		}
		return f.NewValueAtEnd(blk, OpI32ToF64, RepFloat64, int(blk.PC), a.Args[0])
	case OpBoxF64:
		return a.Args[0]
	}
	x := math.Float64frombits(a.AuxV.Payload)
	c := f.NewValueAtEnd(blk, OpConst, rep, int(blk.PC))
	if rep == RepInt32 {
		i, _ := exactI32(x)
		c.Aux = int64(i)
	} else {
		c.Aux = int64(math.Float64bits(x))
	}
	return c
}

// exactI32 is x as an int32 when it is one (not -0).
func exactI32(x float64) (int32, bool) {
	i := int32(x)
	if float64(i) != x || (i == 0 && math.Signbit(x)) {
		return 0, false
	}
	return i, true
}

func numberConst(v *Value) (float64, bool) {
	if v.Op != OpConst {
		return 0, false
	}
	switch v.Rep {
	case RepInt32:
		return float64(int32(v.Aux)), true
	case RepFloat64:
		return v.Float(), true
	case RepTagged:
		if v.AuxV.Kind == value.KindNumber {
			return math.Float64frombits(v.AuxV.Payload), true
		}
	}
	return 0, false
}

// fold rewrites values whose result is known from their arguments' ops, and branches on constants.
func fold(f *Func) {
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			foldValue(f, v)
		}
		if b.Kind == BlockIf {
			c := resolve(b.Control)
			for c.Op == OpNot {
				c = resolve(c.Args[0])
				b.Succs[0], b.Succs[1] = b.Succs[1], b.Succs[0]
			}
			b.Control = c
			if c.Op == OpConst {
				taken := 1 - int(c.Aux&1) // true -> Succs[0]
				drop := b.Succs[1-taken]
				b.Kind, b.Control = BlockPlain, nil
				b.Succs = []*Block{b.Succs[taken]}
				for i, p := range drop.Preds {
					if p == b {
						removePred(drop, i)
						break
					}
				}
			}
		}
	}
}

func setConst(v *Value, rep Rep, aux int64) {
	v.Op, v.Rep, v.Args, v.State, v.Aux = OpConst, rep, nil, nil, aux
}

func boolAux(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// constKind is the kind of the tagged value v when its op says it.
func constKind(v *Value) (uint64, bool) {
	switch v.Op {
	case OpConst:
		return v.AuxV.Kind, v.Rep == RepTagged
	case OpBoxI32, OpBoxF64:
		return value.KindNumber, true
	case OpBoxBool:
		return value.KindBool, true
	}
	return 0, false
}

// unit reports whether v is the constant undefined or null, its kind's one value.
func unit(v *Value) bool {
	return v.Op == OpConst && (v.AuxV.Kind == value.KindUndefined || v.AuxV.Kind == value.KindNull)
}

func foldValue(f *Func, v *Value) {
	for i, a := range v.Args {
		v.Args[i] = resolve(a)
	}
	arg := func(i int) *Value { return v.Args[i] }
	switch v.Op {
	case OpCheckI32:
		a := arg(0)
		switch a.Op {
		case OpBoxI32:
			replace(v, a.Args[0])
		case OpBoxF64:
			v.Op, v.Args = OpF64CheckI32, []*Value{a.Args[0]}
		case OpConst:
			if x, ok := numberConst(a); ok {
				if i, ok := exactI32(x); ok {
					setConst(v, RepInt32, int64(i))
				}
			}
		}
	case OpCheckF64:
		a := arg(0)
		switch a.Op {
		case OpBoxF64:
			replace(v, a.Args[0])
		case OpBoxI32:
			v.Op, v.Args, v.State = OpI32ToF64, []*Value{a.Args[0]}, nil
		case OpConst:
			if x, ok := numberConst(a); ok {
				setConst(v, RepFloat64, int64(math.Float64bits(x)))
			}
		}
	case OpF64CheckI32:
		a := arg(0)
		if a.Op == OpI32ToF64 {
			replace(v, a.Args[0])
		} else if x, ok := numberConst(a); ok {
			if i, ok := exactI32(x); ok {
				setConst(v, RepInt32, int64(i))
			}
		}
	case OpStrictEq:
		// An omitted argument's default test: undefined or null against a value of a known kind.
		x, y := arg(0), arg(1)
		if xk, ok := constKind(x); ok {
			if yk, ok := constKind(y); ok && (unit(x) || unit(y)) {
				setConst(v, RepBool, boolAux(xk == yk))
			}
		}
	case OpCheckBool:
		if a := arg(0); a.Op == OpBoxBool {
			replace(v, a.Args[0])
		}
	case OpCheckInit:
		switch a := arg(0); {
		case a.Op == OpBoxI32 || a.Op == OpBoxF64 || a.Op == OpBoxBool:
			replace(v, a)
		case a.Op == OpConst && a.AuxV.Kind != value.KindMissing:
			replace(v, a)
		case a.Op == OpCheckInit:
			replace(v, a)
		}
	case OpI32ToF64:
		if x, ok := numberConst(arg(0)); ok {
			setConst(v, RepFloat64, int64(math.Float64bits(x)))
		}
	case OpBoxI32, OpBoxF64:
		if x, ok := numberConst(arg(0)); ok {
			v.Op, v.Rep, v.Args, v.AuxV = OpConst, RepTagged, nil, value.Number(x)
		}
	case OpBoxBool:
		if a := arg(0); a.Op == OpConst {
			v.Op, v.Rep, v.Args, v.AuxV = OpConst, RepTagged, nil, value.Bool(a.Aux != 0)
		}
	case OpTruthy:
		a := arg(0)
		switch a.Op {
		case OpBoxBool:
			replace(v, a.Args[0])
		case OpConst:
			switch a.AuxV.Kind {
			case value.KindBool:
				setConst(v, RepBool, int64(a.AuxV.Payload&1))
			case value.KindUndefined, value.KindNull:
				setConst(v, RepBool, 0)
			case value.KindNumber:
				x := math.Float64frombits(a.AuxV.Payload)
				setConst(v, RepBool, boolAux(x != 0 && !math.IsNaN(x)))
			}
		}
	case OpNot:
		a := arg(0)
		if a.Op == OpNot {
			replace(v, a.Args[0])
		} else if a.Op == OpConst {
			setConst(v, RepBool, 1-a.Aux&1)
		}
	case OpKindIs, OpIsNullish:
		a := arg(0)
		var kind uint64
		switch {
		case a.Op == OpBoxI32 || a.Op == OpBoxF64:
			kind = value.KindNumber
		case a.Op == OpBoxBool:
			kind = value.KindBool
		case a.Op == OpConst && (!a.AuxV.IsObjectLike() || v.Op == OpIsNullish || !value.UndetectableMatters(uint64(v.Aux))):
			kind = a.AuxV.Kind
		default:
			return
		}
		if v.Op == OpIsNullish {
			setConst(v, RepBool, boolAux(kind == value.KindUndefined || kind == value.KindNull))
		} else {
			setConst(v, RepBool, boolAux(v.Aux&(1<<kind) != 0))
		}
	case OpAddI32, OpSubI32, OpMulI32, OpModI32, OpAndI32, OpOrI32, OpXorI32, OpShlI32, OpSarI32,
		OpLtI32, OpLeI32, OpGtI32, OpGeI32, OpEqI32, OpNeI32:
		x, y := arg(0), arg(1)
		if x.Op != OpConst || y.Op != OpConst {
			return
		}
		if r, ok := evalI32(v.Op, int32(x.Aux), int32(y.Aux)); ok {
			setConst(v, v.Rep, r)
		}
	case OpAddF64, OpSubF64, OpMulF64, OpDivF64, OpModF64,
		OpLtF64, OpLeF64, OpGtF64, OpGeF64, OpEqF64, OpNeF64:
		x, y := arg(0), arg(1)
		if x.Op != OpConst || y.Op != OpConst {
			return
		}
		r := evalF64(v.Op, x.Float(), y.Float())
		setConst(v, v.Rep, r)
	}
}

// evalI32 is an int32 op on constants; false when it would deopt.
func evalI32(op Op, x, y int32) (int64, bool) {
	var r int64
	switch op {
	case OpAddI32:
		r = int64(x) + int64(y)
	case OpSubI32:
		r = int64(x) - int64(y)
	case OpMulI32:
		r = int64(x) * int64(y)
		if r == 0 && (x < 0 || y < 0) {
			return 0, false
		}
	case OpModI32:
		if y == 0 {
			return 0, false
		}
		if y == -1 {
			r = 0
		} else {
			r = int64(x % y)
		}
		if r == 0 && x < 0 {
			return 0, false
		}
	case OpAndI32:
		return int64(x & y), true
	case OpOrI32:
		return int64(x | y), true
	case OpXorI32:
		return int64(x ^ y), true
	case OpShlI32:
		return int64(x << (uint32(y) & 31)), true
	case OpSarI32:
		return int64(x >> (uint32(y) & 31)), true
	case OpLtI32:
		return boolAux(x < y), true
	case OpLeI32:
		return boolAux(x <= y), true
	case OpGtI32:
		return boolAux(x > y), true
	case OpGeI32:
		return boolAux(x >= y), true
	case OpEqI32:
		return boolAux(x == y), true
	case OpNeI32:
		return boolAux(x != y), true
	}
	if r != int64(int32(r)) {
		return 0, false
	}
	return r, true
}

// evalF64 is a float64 op on constants, as the aux of its result.
func evalF64(op Op, x, y float64) int64 {
	switch op {
	case OpAddF64:
		return int64(math.Float64bits(x + y))
	case OpSubF64:
		return int64(math.Float64bits(x - y))
	case OpMulF64:
		return int64(math.Float64bits(x * y))
	case OpDivF64:
		return int64(math.Float64bits(x / y))
	case OpModF64:
		return int64(math.Float64bits(jsMod(x, y)))
	case OpLtF64:
		return boolAux(x < y)
	case OpLeF64:
		return boolAux(x <= y)
	case OpGtF64:
		return boolAux(x > y)
	case OpGeF64:
		return boolAux(x >= y)
	case OpEqF64:
		return boolAux(x == y)
	case OpNeF64:
		return boolAux(x != y)
	}
	return 0
}

// jsMod is JS's % on numbers: math.Mod keeps the dividend's sign, as JS does.
func jsMod(x, y float64) float64 { return math.Mod(x, y) }

// gvnKey identifies a pure value by its op and arguments.
type gvnKey struct {
	op         Op
	rep        Rep
	aux        int64
	auxv       value.Value
	a0, a1, a2 int32
	n          int
}

// gvnable reports whether v is pure: equal arguments give an equal result anywhere it dominates.
// The numeric guards qualify (they check facts of immutable values); loads and the object guards
// do not (a safe point between can change the object).
func gvnable(v *Value) bool {
	switch v.Op {
	case OpPhi, OpLoadReg, OpParam, OpLoadField, OpLoadProto, OpLoadSlot, OpLoadHolder, OpCheckToken, OpCopy, OpLoadBox,
		OpProvenCallee, OpBoundThis, OpBoundArg, OpLoadAccessor, OpReload, OpVirtualObject,
		OpLoadGlobal, OpLoadLength, OpLoadElem:
		return false
	case OpCheckI32, OpCheckF64, OpF64CheckI32, OpCheckBool, OpCheckInit:
		return true // checking an equal value again is checking nothing
	}
	return !v.Op.HasEffect() && len(v.Args) <= 3
}

// gvn merges each pure value with an equal one that dominates it.
func gvn(f *Func) {
	idom := dominators(f)
	children := map[*Block][]*Block{}
	for _, b := range f.Blocks[1:] {
		if d := idom[b]; d != nil {
			children[d] = append(children[d], b)
		}
	}
	table := map[gvnKey]*Value{}
	var walk func(b *Block)
	walk = func(b *Block) {
		var added []gvnKey
		for _, v := range b.Values {
			for i, a := range v.Args {
				v.Args[i] = resolve(a)
			}
			if !gvnable(v) {
				continue
			}
			k := gvnKey{op: v.Op, rep: v.Rep, aux: v.Aux, auxv: v.AuxV, n: len(v.Args), a0: -1, a1: -1, a2: -1}
			for i, a := range v.Args {
				switch i {
				case 0:
					k.a0 = a.ID
				case 1:
					k.a1 = a.ID
				case 2:
					k.a2 = a.ID
				}
			}
			if w, ok := table[k]; ok {
				replace(v, w)
				continue
			}
			table[k] = v
			added = append(added, k)
		}
		for _, c := range children[b] {
			walk(c)
		}
		for _, k := range added {
			delete(table, k)
		}
	}
	walk(f.Blocks[0])
}

// dominators is each block's immediate dominator (Cooper, Harvey and Kennedy), the entry's nil.
func dominators(f *Func) map[*Block]*Block {
	order := postorder(f)
	num := make(map[*Block]int, len(order))
	for i, b := range order {
		num[b] = i
	}
	entry := f.Blocks[0]
	idom := map[*Block]*Block{entry: entry}
	intersect := func(a, b *Block) *Block {
		for a != b {
			for num[a] < num[b] {
				a = idom[a]
			}
			for num[b] < num[a] {
				b = idom[b]
			}
		}
		return a
	}
	for changed := true; changed; {
		changed = false
		for i := len(order) - 1; i >= 0; i-- {
			b := order[i]
			if b == entry {
				continue
			}
			var nd *Block
			for _, p := range b.Preds {
				if idom[p] == nil {
					continue
				}
				if nd == nil {
					nd = p
				} else {
					nd = intersect(p, nd)
				}
			}
			if nd != nil && idom[b] != nd {
				idom[b] = nd
				changed = true
			}
		}
	}
	idom[entry] = nil
	return idom
}

// postorder is f's blocks in depth-first postorder from the entry.
func postorder(f *Func) []*Block {
	var order []*Block
	seen := map[*Block]bool{}
	type item struct {
		b *Block
		i int
	}
	stack := []item{{f.Blocks[0], 0}}
	seen[f.Blocks[0]] = true
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.i < len(top.b.Succs) {
			s := top.b.Succs[top.i]
			top.i++
			if !seen[s] {
				seen[s] = true
				stack = append(stack, item{s, 0})
			}
			continue
		}
		order = append(order, top.b)
		stack = stack[:len(stack)-1]
	}
	return order
}

// forwardLoads reuses, within a block, a register read or a field load whose slot or field
// nothing could have written since: no safe point and, for a field, no store between; and a plain
// object check of a value checked since the last safe point. A block starts with the field loads and
// checks its immediate dominator ends with when every path from there to it runs no safe point and
// no store: each predecessor is the dominator, or a block with neither whose one predecessor is
// such a block or the dominator.
func forwardLoads(f *Func) {
	type fieldKey struct {
		obj int32
		idx int64
	}
	idom := dominators(f)
	out := map[*Block]map[fieldKey]*Value{}
	clean := map[*Block]bool{}
	reaches := func(p, d *Block) bool {
		for p != d {
			if !clean[p] || len(p.Preds) != 1 {
				return false
			}
			p = p.Preds[0]
		}
		return true
	}
	order := postorder(f)
	slices.Reverse(order)
	reached := make(map[*Block]bool, len(order))
	for _, b := range order {
		reached[b] = true
	}
	for _, b := range f.Blocks {
		if !reached[b] {
			order = append(order, b)
		}
	}
	for _, b := range order {
		regs := map[int64]*Value{}
		fields := map[fieldKey]*Value{}
		if d := idom[b]; d != nil && out[d] != nil && len(b.Preds) > 0 {
			inherit := true
			for _, p := range b.Preds {
				inherit = inherit && reaches(p, d)
			}
			for k, v := range out[d] {
				if inherit && k.idx != -1 {
					fields[k] = v
				}
			}
		}
		clean[b] = true
		for _, v := range b.Values {
			for i, a := range v.Args {
				v.Args[i] = resolve(a)
			}
			if v.Op.IsSafePoint() || v.Op == OpStoreField || v.Op == OpStoreBox || v.Op == OpStoreSlot || v.Op == OpAppendProp {
				clean[b] = false
			}
			switch {
			case v.Op == OpAppendProp:
				// An append changes its object's shape: every shape check is forgotten.
				for k := range fields {
					if k.idx < -1<<32 {
						delete(fields, k)
					}
				}
			case v.Op.IsSafePoint():
				clear(regs)
				clear(fields)
			case v.Op == OpLoadReg:
				if w, ok := regs[v.Aux]; ok {
					replace(v, w)
				} else {
					regs[v.Aux] = v
				}
			case v.Op == OpLoadField:
				k := fieldKey{v.Args[0].ID, v.Aux}
				if w, ok := fields[k]; ok {
					replace(v, w)
				} else {
					fields[k] = v
				}
			case v.Op == OpCheckPlain:
				k := fieldKey{v.Args[0].ID, -2}
				if w, ok := fields[k]; ok {
					replace(v, w)
				} else {
					fields[k] = v
				}
			case v.Op == OpLoadBox:
				k := fieldKey{v.Args[0].ID, -1}
				if w, ok := fields[k]; ok {
					replace(v, w)
				} else {
					fields[k] = v
				}
			case v.Op == OpStoreBox:
				// Two box values may be one box: a store forgets every box read.
				for k := range fields {
					if k.idx == -1 {
						delete(fields, k)
					}
				}
				fields[fieldKey{v.Args[0].ID, -1}] = v.Args[1]
			case v.Op == OpStoreField:
				for k := range fields {
					if k.idx >= 0 {
						delete(fields, k)
					}
				}
				fields[fieldKey{v.Args[0].ID, v.Aux}] = v.Args[1]
			case v.Op == OpCheckShape:
				// A store into an entry changes no shape.
				k := fieldKey{v.Args[0].ID, -1<<33 - v.Aux}
				if w, ok := fields[k]; ok {
					replace(v, w)
				} else {
					fields[k] = v
				}
			case v.Op == OpLoadSlot:
				k := fieldKey{v.Args[0].ID, 1<<50 | v.Aux}
				if w, ok := fields[k]; ok {
					replace(v, w)
				} else {
					fields[k] = v
				}
			case v.Op == OpStoreSlot:
				for k := range fields {
					if k.idx >= 0 {
						delete(fields, k)
					}
				}
				fields[fieldKey{v.Args[0].ID, 1<<50 | int64(PropOwn(v.Aux))}] = v.Args[1]
			}
		}
		out[b] = fields
	}
}

// shapeAccesses makes each name-checked field access (OpLoadField, OpStoreField) of an object whose
// shape a check proves a slot access at the entry the shape holds the name at (PropFeedback.ShapeOwn):
// an access after the check in its block, or before a later one there that no safe point separates
// it from, which then moves up to the access (a store into an entry changes no shape) and deopts with
// the access's state.
func shapeAccesses(f *Func, pf PropFeedback) {
	base := func(v *Value) *Value {
		if v = resolve(v); v.Op == OpCheckPlain {
			return resolve(v.Args[0])
		}
		return v
	}
	for _, b := range f.Blocks {
		known := map[*Value]*Value{}
		for i := 0; i < len(b.Values); i++ {
			v := b.Values[i]
			switch {
			case v.Op == OpCheckShape:
				known[base(v.Args[0])] = v
				continue
			case v.Op.IsSafePoint() || v.Op == OpAppendProp:
				clear(known)
				continue
			case v.Op != OpLoadField && v.Op != OpStoreField || v.State == nil:
				continue
			}
			o := base(v.Args[0])
			chk, later := known[o], -1
			for j := i + 1; chk == nil && j < len(b.Values) && !b.Values[j].Op.IsSafePoint() && b.Values[j].Op != OpAppendProp; j++ {
				if w := b.Values[j]; w.Op == OpCheckShape && base(w.Args[0]) == o {
					chk, later = w, j
				}
			}
			if chk == nil {
				continue
			}
			own, ok := pf.ShapeOwn(v.State.Fn, int(v.PC), uint32(chk.Aux), v.Op == OpStoreField)
			if !ok {
				continue
			}
			if later >= 0 {
				copy(b.Values[i+1:later+1], b.Values[i:later])
				b.Values[i] = chk
				chk.Args[0], chk.State, chk.PC, chk.Call, chk.In = v.Args[0], v.State, v.PC, v.Call, v.In
				known[o] = chk
				i++
			}
			shapedAccesses.Add(1)
			if v.Op == OpLoadField {
				v.Op, v.Aux, v.State = OpLoadSlot, int64(own), nil
			} else {
				v.Op, v.Aux = OpStoreSlot, PropAux(PropKey(v.Aux), own, -1)
			}
		}
	}
}

// shapedAccesses counts the field accesses shapeAccesses made slot accesses.
var shapedAccesses atomic.Uint64

// ShapedAccessesForTest is how many field accesses builds made slot accesses by another site's shape
// check so far.
func ShapedAccessesForTest() uint64 { return shapedAccesses.Load() }

// hoist moves the loop-invariant work of each loop with a preheader into the preheader: pure values
// whose arguments come from outside the loop, from any block of it, and the numeric guards of such
// arguments from the blocks every iteration runs (they dominate the back edges). A hoisted guard
// deopts with the loop header's entry state, its phis taken at their preheader inputs: baseline code
// then runs the loop from its first instruction. A loop whose only safe points are its polls (an
// exit to baseline code, which comes back through an OSR entry) changes no object's shape: its shape
// checks of objects from outside it move too, and every header inside it gets them as Rechecks. The
// headers' entry states are dropped after.
func hoist(f *Func) {
	type loop struct {
		in     map[*Block]bool
		checks []*Value
	}
	var shaped []loop
	idom := dominators(f)
	dominates := func(a, b *Block) bool {
		for ; b != nil; b = idom[b] {
			if b == a {
				return true
			}
		}
		return false
	}
	for _, h := range f.Blocks {
		if h.Entry == nil {
			continue
		}
		var latches []*Block
		pre, k := (*Block)(nil), -1
		for i, p := range h.Preds {
			switch {
			case dominates(h, p):
				latches = append(latches, p)
			case pre == nil:
				pre, k = p, i
			default:
				pre = h // two ways in: no preheader
			}
		}
		if len(latches) == 0 || pre == nil || pre == h || len(pre.Succs) != 1 || pre.Kind != BlockPlain {
			continue
		}
		inLoop := map[*Block]bool{h: true}
		work := append([]*Block(nil), latches...)
		for len(work) > 0 {
			b := work[len(work)-1]
			work = work[:len(work)-1]
			if inLoop[b] {
				continue
			}
			inLoop[b] = true
			work = append(work, b.Preds...)
		}
		var st *FrameState
		everyIter := func(b *Block) bool {
			for _, l := range latches {
				if !dominates(b, l) {
					return false
				}
			}
			return true
		}
		polls := true
		for b := range inLoop {
			for _, v := range b.Values {
				polls = polls && (!v.Op.IsSafePoint() || v.Op == OpPoll)
			}
		}
		var checks []*Value
		for _, b := range f.Blocks {
			if !inLoop[b] {
				continue
			}
			kept := b.Values[:0]
			for _, v := range b.Values {
				if !hoistable(v, inLoop, polls) || (v.Op.IsGuard() && !everyIter(b)) {
					kept = append(kept, v)
					continue
				}
				if v.Op.IsGuard() {
					if st == nil {
						if st = entryAt(f, h, pre, k); st == nil {
							kept = append(kept, v)
							continue
						}
					}
					v.State = st
				}
				if v.Op == OpCheckShape {
					hoistedShapes.Add(1)
					checks = append(checks, v)
				}
				v.Block = pre
				pre.Values = append(pre.Values, v)
			}
			clear(b.Values[len(kept):])
			b.Values = kept
		}
		if len(checks) > 0 {
			shaped = append(shaped, loop{inLoop, checks})
		}
	}
	for _, l := range shaped {
		for b := range l.in {
			if b.Entry != nil {
				b.Rechecks = append(b.Rechecks, l.checks...)
			}
		}
	}
	for _, b := range f.Blocks {
		b.Entry = nil
	}
}

// hoistedShapes counts the shape checks hoist moved out of a loop.
var hoistedShapes atomic.Uint64

// HoistedShapesForTest is how many shape checks builds moved out of their loops so far.
func HoistedShapesForTest() uint64 { return hoistedShapes.Load() }

// hoistable reports whether v may run before its loop: pure, or a guard on an immutable value's
// representation or a plain object's being one, or, in a loop whose only safe points are polls
// (polls), a shape check, with every argument defined outside the loop.
func hoistable(v *Value, inLoop map[*Block]bool, polls bool) bool {
	switch v.Op {
	case OpCheckI32, OpCheckF64, OpF64CheckI32, OpCheckBool, OpCheckPlain:
	case OpCheckShape:
		if !polls {
			return false
		}
	default:
		if !gvnable(v) || v.Op.IsGuard() || v.Op.HasEffect() || v.Op == OpConst || v.State != nil {
			return false
		}
	}
	for _, a := range v.Args {
		if inLoop[a.Block] {
			return false
		}
	}
	return true
}

// entryAt is header h's entry state as it stands at the end of its preheader pre, predecessor k:
// each of h's phis is its input from k (a phi selectReps unboxed is a box of one: boxed again in
// pre). nil when the state holds another value of the loop.
func entryAt(f *Func, h, pre *Block, k int) *FrameState {
	e := h.Entry
	st := &FrameState{Fn: e.Fn, PC: e.PC, Regs: make([]*Value, len(e.Regs)), This: e.This, Callee: e.Callee, Outer: e.Outer, Meta: e.Meta}
	for r, v := range e.Regs {
		switch {
		case v == nil || v.Block != h:
		case v.Op == OpPhi:
			v = v.Args[k]
		case (v.Op == OpBoxI32 || v.Op == OpBoxF64 || v.Op == OpBoxBool) && v.Args[0].Op == OpPhi && v.Args[0].Block == h:
			v = f.NewValue(pre, v.Op, RepTagged, int(pre.PC), v.Args[0].Args[k])
		default:
			return nil
		}
		st.Regs[r] = v
	}
	return st
}
