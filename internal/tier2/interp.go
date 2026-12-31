package tier2

import (
	"errors"
	"fmt"
	"math"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// Host is the runtime side of the interpreter: the frame of the function being run, and the
// baseline tier's way of running one of its instructions.
type Host interface {
	// Reg and SetReg read and write register r of the function's frame.
	Reg(r uint16) value.Value
	SetReg(r uint16, v value.Value)
	// This is the frame's this.
	This() value.Value
	// Step runs instruction ip of the function on its frame as the baseline tier does and returns
	// the instruction that runs next. An error is a throw from instruction ip.
	Step(ip int) (next int, err error)
	// Truthy is ToBoolean(v); StrictEquals is v === w; KindBit is the bit v tests as in a kind-set
	// mask (its kind's, or value.KindBitUndetectable for an undetectable object).
	Truthy(v value.Value) bool
	KindBit(v value.Value) uint
	StrictEquals(v, w value.Value) bool
	// Resume runs a materialized frame of fn (an inlined callee that deopted) from instruction pc
	// with registers regs, this and function object fnObj, to its return.
	Resume(fn *Fn, pc int, regs []value.Value, this, fnObj value.Value) (value.Value, error)
	// FnOf is the bytecode of a JS function value, for call feedback.
	FnOf(fnVal value.Value) (*Fn, bool)
	// Poll is a back edge's check: interrupts, deadlines and the collector, on the written-back
	// frame. An error ends the activation as a throw from the jump.
	Poll() error
	// Const is constant i of the function's module, as loaded.
	Const(i int) value.Value
	// FuncObj is the frame's running function value; UpvalBox is closure fn's upvalue i's box (a
	// KindBox value); ReadBox and WriteBox read and write a box's value.
	FuncObj() value.Value
	UpvalBox(fn value.Value, i int) value.Value
	ReadBox(box value.Value) value.Value
	WriteBox(box, v value.Value)
}

// Interp runs a Func the way a backend's code would: values in Go variables between safe points,
// the frame written back before each one, guards deopting into the bytecode tier.
type Interp struct {
	// Prof, when set, records operand kinds and callees at the safe points that run instructions
	// generically and at the guards that deopt.
	Prof *Profile
	// Deopts counts guard failures.
	Deopts int
}

// errControl reports an instruction run generically that went somewhere the IR does not say.
var errControl = errors.New("tier2: a generic instruction left the IR's control flow")

// Run runs f on h's frame from its entry. It returns the instruction the frame continues at in the
// bytecode tier, with the frame written back: a return instruction, or where a guard deopted. An
// error is a throw from instruction pc, with the frame written back before it.
func (in *Interp) Run(f *Func, h Host) (pc int, err error) {
	vals := make([]value.Value, f.NumValues())
	get := func(v *Value) value.Value { return vals[v.ID] }
	box := func(v *Value) value.Value { return boxed(v.Rep, vals[v.ID]) }
	writeBack := func(s *FrameState) {
		for r, v := range s.Regs {
			if v != nil {
				h.SetReg(uint16(r), box(v))
			}
		}
	}
	b, prev := f.Blocks[0], (*Block)(nil)
	var phiTmp []value.Value
	for {
		if prev != nil {
			k := predIndex(b, prev)
			phiTmp = phiTmp[:0]
			for _, v := range b.Values {
				if v.Op != OpPhi {
					break
				}
				phiTmp = append(phiTmp, get(v.Args[k]))
			}
			for i, x := range phiTmp {
				vals[b.Values[i].ID] = x
			}
		}
		for _, v := range b.Values {
			if v.Op == OpPhi {
				continue
			}
			x, ok, err := in.eval(f, v, vals, h, writeBack)
			if err != nil {
				return int(v.State.PC), err
			}
			if !ok {
				in.Deopts++
				in.recordDeopt(v, vals)
				return in.deopt(v.State, vals, h, writeBack)
			}
			vals[v.ID] = x
		}
		switch b.Kind {
		case BlockPlain:
			prev, b = b, b.Succs[0]
		case BlockIf:
			if get(b.Control).Payload != 0 {
				prev, b = b, b.Succs[0]
			} else {
				prev, b = b, b.Succs[1]
			}
		case BlockReturn:
			writeBack(b.State)
			return b.State.PC, nil
		case BlockDeopt:
			in.Deopts++
			return in.deopt(b.State, vals, h, writeBack)
		case BlockThrow:
			return 0, fmt.Errorf("tier2: b%d: a throw block ran on", b.ID)
		}
	}
}

func predIndex(b, p *Block) int {
	for i, q := range b.Preds {
		if q == p {
			return i
		}
	}
	panic("tier2: not a predecessor")
}

// boxed is x (held in rep) as a tagged value.
func boxed(rep Rep, x value.Value) value.Value {
	switch rep {
	case RepInt32:
		return value.Number(float64(int32(x.Payload)))
	case RepFloat64:
		return value.Number(math.Float64frombits(x.Payload))
	case RepBool:
		return value.Bool(x.Payload != 0)
	}
	return x
}

// The interpreter holds an unboxed value in a value.Value's payload: an int32's 32 bits, a
// float64's bits, a bool's 0 or 1.
func i32v(i int32) value.Value   { return value.Value{Payload: uint64(uint32(i))} }
func f64v(x float64) value.Value { return value.Value{Payload: math.Float64bits(x)} }
func boolv(b bool) value.Value   { return value.Value{Payload: uint64(boolAux(b))} }

type unboxed value.Value

func (x unboxed) i() int32   { return int32(uint32(x.Payload)) }
func (x unboxed) f() float64 { return math.Float64frombits(x.Payload) }

// eval computes v. ok false means v is a guard that failed.
func (in *Interp) eval(f *Func, v *Value, vals []value.Value, h Host, writeBack func(*FrameState)) (value.Value, bool, error) {
	arg := func(i int) unboxed { return unboxed(vals[v.Args[i].ID]) }
	tag := func(i int) value.Value { return vals[v.Args[i].ID] }
	switch v.Op {
	case OpConst:
		if v.Rep == RepTagged {
			return v.AuxV, true, nil
		}
		return value.Value{Payload: uint64(v.Aux)}, true, nil
	case OpLoadReg:
		return h.Reg(uint16(v.Aux)), true, nil
	case OpLoadConst:
		return h.Const(int(v.Aux)), true, nil
	case OpThis:
		return h.This(), true, nil
	case OpGeneric, OpGenericTest:
		ip := int(v.Aux)
		writeBack(v.State)
		if in.Prof != nil {
			in.Prof.recordFrame(f.Fn, ip, h)
		}
		next, err := h.Step(ip)
		if err != nil {
			return value.Value{}, true, err
		}
		if v.Op == OpGenericTest {
			return boolv(next != ip+1), true, nil
		}
		if next != ip+1 {
			return value.Value{}, true, errControl
		}
		return value.Value{}, true, nil
	case OpAddI32, OpSubI32, OpMulI32, OpModI32:
		r, ok := evalI32(v.Op, arg(0).i(), arg(1).i())
		return i32v(int32(r)), ok, nil
	case OpNegI32:
		x := arg(0).i()
		if x == 0 || x == math.MinInt32 {
			return value.Value{}, false, nil
		}
		return i32v(-x), true, nil
	case OpAndI32, OpOrI32, OpXorI32, OpShlI32, OpSarI32:
		r, _ := evalI32(v.Op, arg(0).i(), arg(1).i())
		return i32v(int32(r)), true, nil
	case OpNotI32:
		return i32v(^arg(0).i()), true, nil
	case OpAddF64, OpSubF64, OpMulF64, OpDivF64, OpModF64:
		return value.Value{Payload: uint64(evalF64(v.Op, arg(0).f(), arg(1).f()))}, true, nil
	case OpNegF64:
		return f64v(-arg(0).f()), true, nil
	case OpAbsF64, OpFloorF64, OpCeilF64, OpTruncF64, OpRoundF64, OpSqrtF64, OpPowHalfF64:
		return f64v(math1(v.Op, arg(0).f())), true, nil
	case OpMinF64, OpMaxF64:
		x, y := arg(0).f(), arg(1).f()
		switch {
		case math.IsNaN(x) || math.IsNaN(y):
			return f64v(math.NaN()), true, nil
		case v.Op == OpMinF64:
			return f64v(math.Min(x, y)), true, nil
		}
		return f64v(math.Max(x, y)), true, nil
	case OpImulI32:
		return i32v(arg(0).i() * arg(1).i()), true, nil
	case OpShrUF64:
		return f64v(float64(uint32(arg(0).i()) >> (uint32(arg(1).i()) & 31))), true, nil
	case OpI32ToF64:
		return f64v(float64(arg(0).i())), true, nil
	case OpF64ToI32:
		return i32v(toInt32(arg(0).f())), true, nil
	case OpCheckI32:
		x := tag(0)
		if !x.IsNumber() {
			return value.Value{}, false, nil
		}
		i, ok := exactI32(x.Number())
		return i32v(i), ok, nil
	case OpCheckF64:
		x := tag(0)
		if !x.IsNumber() {
			return value.Value{}, false, nil
		}
		return f64v(x.Number()), true, nil
	case OpF64CheckI32:
		i, ok := exactI32(arg(0).f())
		return i32v(i), ok, nil
	case OpBoxI32, OpBoxF64, OpBoxBool:
		return boxed(v.Args[0].Rep, tag(0)), true, nil
	case OpCheckBool:
		x := tag(0)
		return boolv(x.Payload != 0), x.Kind == value.KindBool, nil
	case OpTruthy:
		return boolv(h.Truthy(tag(0))), true, nil
	case OpLtI32, OpLeI32, OpGtI32, OpGeI32, OpEqI32, OpNeI32:
		r, _ := evalI32(v.Op, arg(0).i(), arg(1).i())
		return value.Value{Payload: uint64(r)}, true, nil
	case OpLtF64, OpLeF64, OpGtF64, OpGeF64, OpEqF64, OpNeF64:
		return value.Value{Payload: uint64(evalF64(v.Op, arg(0).f(), arg(1).f()))}, true, nil
	case OpNot:
		return boolv(arg(0).Payload == 0), true, nil
	case OpStrictEq:
		return boolv(h.StrictEquals(tag(0), tag(1))), true, nil
	case OpIsNullish:
		k := tag(0).Kind
		return boolv(k == value.KindUndefined || k == value.KindNull), true, nil
	case OpKindIs:
		return boolv(v.Aux&(1<<h.KindBit(tag(0))) != 0), true, nil
	case OpPoll:
		writeBack(v.State)
		return value.Value{}, true, h.Poll()
	case OpFuncObj:
		return h.FuncObj(), true, nil
	case OpUpvalBox:
		return h.UpvalBox(tag(0), int(v.Aux)), true, nil
	case OpLoadBox:
		return h.ReadBox(tag(0)), true, nil
	case OpStoreBox:
		h.WriteBox(tag(0), tag(1))
		return value.Value{}, true, nil
	case OpCheckInit:
		x := tag(0)
		return x, x.Kind != value.KindMissing, nil
	case OpCheckCallee:
		x := tag(0)
		cf, ok := h.FnOf(x)
		return x, ok && cf.Ref == uint32(v.Aux), nil
	}
	return value.Value{}, true, fmt.Errorf("tier2: the interpreter has no %s", v.Op)
}

// toInt32 is ECMAScript ToInt32 of a number.
func toInt32(x float64) int32 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(x), 1<<32))))
}

// deopt continues the frames of state s in the bytecode tier: an inlined callee's frames run to
// their returns (innermost first), each result landing in its caller's call destination; the
// function's own frame is written back and the bytecode tier continues it.
func (in *Interp) deopt(s *FrameState, vals []value.Value, h Host, writeBack func(*FrameState)) (int, error) {
	var chain []*FrameState
	for t := s; t != nil; t = t.Outer {
		chain = append(chain, t)
	}
	root := chain[len(chain)-1]
	if len(chain) == 1 {
		writeBack(root)
		return root.PC, nil
	}
	pc, regs := chain[0].PC, in.regsOf(chain[0], vals)
	var res value.Value
	for i := 0; i < len(chain)-1; i++ {
		t := chain[i]
		var err error
		res, err = h.Resume(t.Fn, pc, regs, boxed(t.This.Rep, vals[t.This.ID]), vals[t.Callee.ID])
		if err != nil {
			writeBack(root)
			return root.PC, err
		}
		o := chain[i+1]
		_, a, _, _ := o.Fn.Instr(o.PC)
		if o == root {
			writeBack(root)
			h.SetReg(a, res)
			return root.PC + 1, nil
		}
		regs = in.regsOf(o, vals)
		regs[a] = res
		pc = o.PC + 1
	}
	panic("unreachable")
}

// regsOf is an inlined frame's registers: its live values boxed, the rest a fresh window's +0.
func (in *Interp) regsOf(s *FrameState, vals []value.Value) []value.Value {
	regs := make([]value.Value, len(s.Regs))
	for r, v := range s.Regs {
		if v != nil {
			regs[r] = boxed(v.Rep, vals[v.ID])
		}
	}
	return regs
}

// recordDeopt records, when profiling, what the operands of the instruction a guard deopted at held.
func (in *Interp) recordDeopt(g *Value, vals []value.Value) {
	s := g.State
	if in.Prof == nil {
		return
	}
	op, _, b, c := s.Fn.Instr(s.PC)
	reg := func(r uint16) (value.Value, bool) {
		if int(r) >= len(s.Regs) || s.Regs[r] == nil {
			return value.Value{}, false
		}
		v := s.Regs[r]
		return boxed(v.Rep, vals[v.ID]), true
	}
	in.Prof.recordOperands(s.Fn, s.PC, op, b, c, reg)
	if g.Op == OpAddI32 || g.Op == OpSubI32 || g.Op == OpMulI32 || g.Op == OpNegI32 || g.Op == OpModI32 {
		// int32 operands whose result is not one: the site's arithmetic is the doubles'.
		in.Prof.markDouble(s.Fn, s.PC)
	}
}

// Profile is Feedback recorded by the interpreter.
type Profile struct {
	ops     map[siteKey][2]KindSet
	callees map[siteKey]calleeSeen
}

type siteKey struct {
	fn *bytecode.FuncProto
	ip int
}

type calleeSeen struct {
	fn   *Fn
	mega bool
}

// NewProfile is an empty profile.
func NewProfile() *Profile {
	return &Profile{ops: map[siteKey][2]KindSet{}, callees: map[siteKey]calleeSeen{}}
}

func (p *Profile) Operands(fn *Fn, ip int) (KindSet, KindSet) {
	k := p.ops[siteKey{fn.Proto, ip}]
	return k[0], k[1]
}

func (p *Profile) Callee(fn *Fn, ip int) (*Fn, bool) {
	c, ok := p.callees[siteKey{fn.Proto, ip}]
	if !ok || c.mega {
		return nil, false
	}
	return c.fn, true
}

// recordFrame records instruction ip's operands, read from h's frame before it runs.
func (p *Profile) recordFrame(fn *Fn, ip int, h Host) {
	op, _, b, c := fn.Instr(ip)
	if op == bytecode.OpCall {
		cf, isJS := h.FnOf(h.Reg(b + 1))
		k := siteKey{fn.Proto, ip}
		seen, ok := p.callees[k]
		switch {
		case !ok:
			p.callees[k] = calleeSeen{fn: cf, mega: !isJS}
		case !isJS || seen.fn == nil || seen.fn.Ref != cf.Ref:
			seen.mega = true
			p.callees[k] = seen
		}
		return
	}
	p.recordOperands(fn, ip, op, b, c, func(r uint16) (value.Value, bool) { return h.Reg(r), true })
}

// markDouble records that instruction ip of fn computed a number no int32 holds.
func (p *Profile) markDouble(fn *Fn, ip int) {
	k := siteKey{fn.Proto, ip}
	cur := p.ops[k]
	cur[0] |= SeenDouble
	cur[1] |= SeenDouble
	p.ops[k] = cur
}

// recordOperands records the operand kinds of an arithmetic, compare or fused-jump instruction.
func (p *Profile) recordOperands(fn *Fn, ip int, op bytecode.Op, b, c uint16, reg func(uint16) (value.Value, bool)) {
	var two bool
	switch op {
	case bytecode.OpAdd, bytecode.OpSub, bytecode.OpMul, bytecode.OpDiv, bytecode.OpMod, bytecode.OpBitAnd,
		bytecode.OpBitOr, bytecode.OpBitXor, bytecode.OpShl, bytecode.OpShr, bytecode.OpUShr, bytecode.OpLt,
		bytecode.OpLte, bytecode.OpGt, bytecode.OpGte, bytecode.OpEq, bytecode.OpNeq, bytecode.OpJumpIfNotLt,
		bytecode.OpJumpIfNotLte, bytecode.OpJumpIfNotGt, bytecode.OpJumpIfNotGte, bytecode.OpStrictEq,
		bytecode.OpStrictNeq, bytecode.OpJumpIfStrictEq, bytecode.OpJumpIfStrictNeq:
		two = true
	case bytecode.OpNeg, bytecode.OpBitNot, bytecode.OpToNum, bytecode.OpToNumeric, bytecode.OpInc:
	default:
		return
	}
	k := siteKey{fn.Proto, ip}
	cur := p.ops[k]
	if x, ok := reg(b); ok {
		cur[0] |= KindOf(x)
	} else {
		cur[0] |= SeenOther
	}
	if two {
		if y, ok := reg(c); ok {
			cur[1] |= KindOf(y)
		} else {
			cur[1] |= SeenOther
		}
	}
	p.ops[k] = cur
}
