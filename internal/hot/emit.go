//go:build arm64 || amd64

package hot

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/tier2"
	"github.com/samyfodil/warp/internal/value"
)

// ErrDeclined is a function the back end does not take: it keeps its baseline code.
var ErrDeclined = errors.New("hot: function declined")

// inlineDeclined is a decline for a value of the inlined body of flat function callee.
type inlineDeclined struct {
	error
	callee int
}

func (e *inlineDeclined) Unwrap() error { return e.error }

// Values live in registers between safe points: int32s, booleans and box refs in general registers,
// float64s and box values (tagged, whole) in FP registers. Other tagged values live in window slots:
// a register's value read at entry or after a safe point (LoadReg), a tagged phi (in its register's
// slot), this and the running function; constants and boxed numbers are made where they are stored.
// The emitter tracks what each window slot holds (mem): a safe point writes back its frame state (the
// live registers' values, boxed) before it runs, and a guard that fails writes its frame state back
// out of line and jumps to the baseline code of its instruction, which the page carries before the
// body.
//
// Registers are allocated in one scan of the blocks in reverse postorder: a block's entry registers
// are fixed by the first edge the scan emits into it, every other edge moves its values there (a
// parallel move, cycles through the scratch register); inside a block a value takes a register at its
// definition, or at its first use after a safe point, loading from the slot that holds it, and gives
// the register up after its last use.

// payloadOff is a slot's payload word's offset in it, the constant pool's slots too.
const payloadOff = 8

type bitset []uint64

func newBitset(n int) bitset    { return make(bitset, (n+63)/64) }
func (s bitset) has(i int) bool { return s[i/64]&(1<<(i%64)) != 0 }
func (s bitset) add(i int)      { s[i/64] |= 1 << (i % 64) }

func (s bitset) equal(o bitset) bool {
	for i := range s {
		if s[i] != o[i] {
			return false
		}
	}
	return true
}

// A move is one part of an edge's parallel move into register dst: from register src, else constant
// v made, else v loaded from slot.
type move struct {
	dst, src int
	v        *tier2.Value
	slot     uint16
	remat    bool // v made again from its argument in slot (remat)
}

// A store is one part of a frame state's write-back into slot r: from register reg (holding a value
// as held says), else a copy of slot from, else a copy of a constant pool entry, else the tagged constant k.
type store struct {
	r    uint16
	reg  int
	held int
	from int
	pool int // a copy of constant pool entry pool, -1 for none
	k    value.Value
	// remat is a test made again from its argument in slot rslot (rematSlot), when no slot or register
	// holds it.
	remat *tier2.Value
	rslot uint16
	// frame is 0 for the function's own frame, k for the k-th inlined frame a deoptimization pushes
	// (baseline.Deopt), whose slot r is.
	frame uint8
	// spill is the slot of the spill cell a virtual object's value goes to instead (virtuals), 0 for
	// a frame's store.
	spill int
}

// A blockCode is a block's code: its entry registers, once fixed, and the branch sites to it.
type blockCode struct {
	decided bool
	vals    []*tier2.Value
	entry   []int
	main    int
	sites   []int
}

// An osrAt is a loop's back edge: the jump instruction pc, which goes to header.
type osrAt struct {
	pc     int
	header *tier2.Block
	state  *tier2.FrameState
}

// A stub is out-of-line code: a deopt's write-back and jump to the baseline code of pc, or an edge's
// moves and jump to its block.
type stub struct {
	sites  []int
	stores []store
	pc     int
	moves  []move
	to     *tier2.Block
	// park is an OSR entry's failed check that no compile would pass: the function's hotness counter
	// is parked, so the loop does not come back to an entry whose checks fail at every back edge.
	park bool
	// generic is the instructions that made the value an OSR entry's failed check is of: the failure
	// asks for a compile with them generic (countDeopt), which the loop then moves onto.
	generic []int32
	// origin is the instruction a guard's deopt counts against (emitter.deopts), -1 for none.
	origin int32
	// undo, when set, emits first what gives the write-back an operand its guard overwrote back.
	undo func()
	// poll is a back edge's poll that fired: after giving Go the goroutine, the loop goes on in the
	// body, at pc's OSR entry.
	poll bool
	// state is a guard's frame state.
	state *tier2.FrameState
	// birth is the slow path of a birth inline, nil for another stub.
	birth *birthStub
}

// emitter emits a tier2.Func's body.
type emitter struct {
	f       *tier2.Func
	h       *hotAsm
	k       *baseline.Linker
	art     *bytecode.Artifact
	fi      int
	self    int
	base    int
	offsets []int32
	covered []bool
	retStub int
	intr    int
	nregs   int
	// fwdIns is the baseline code's forwarded reads (baseline.Linked.FwdIns), which a deoptimization
	// into one loads first.
	fwdIns []baseline.FwdIn
	// deopts is the cell the deopts count in per instruction and deoptFlag the word set past the limit
	// (baseline.Tier2Request.Deopts), 0 for none.
	deopts, deoptFlag uint32
	// stressAt is baseline.Tier2Request.Stress, stressEvery its StressEvery.
	stressAt, stressEvery uint32
	// callees is baseline.Tier2Request.Callees, resumes the baseline code's call resumes; exits is the
	// deoptimizations of the inlined bodies' guards, numbered from deoptBase, and ranges the inlined
	// bodies' code.
	callees   map[int]*baseline.Tier2Callee
	resumes   []baseline.PCRange
	deoptBase int
	exits     []baseline.Deopt
	ranges    []baseline.InlineRange
	// frames is the templates run on pushed frames (framed), sites and callSites the function's
	// tables, which a callee's template takes the linker off.
	frames           []baseline.InlineFrame
	sites, callSites uint32

	order   []*tier2.Block
	pos     []int // by block ID: its place in order, -1 when unreachable
	nv      int
	byID    []*tier2.Value
	reg     []int
	gpv     [32]*tier2.Value
	fpv     [32]*tier2.Value
	mem     []*tier2.Value
	memIn   [][]*tier2.Value
	liveIn  []bitset
	liveOut []bitset
	last    []int
	code    []blockCode
	stubs   []stub
	pcs     []uint64
	lastIn  baseline.InlineRange
	// osr is, per instruction, where the body takes over an activation stopped there with its frame in
	// its slots (-1: nowhere); polls is the back edges that can be such places.
	osr   []int32
	polls []osrAt
	// yields is the resume offsets of the body's yield exits, whose indexes follow the
	// baseYields of the baseline code.
	yields     []int
	baseYields int
	// births is the body's inline births, numbered from birthBase, birthCache their sites' caches
	// and birthSpill the cell their slow paths keep the registers in (baseline.Tier2Request).
	births                 []baseline.Birth
	birthBase              int
	birthCache, birthSpill uint32
	err                    error
}

func (e *emitter) fail(why string) {
	if e.err == nil {
		e.err = fmt.Errorf("%w: %s", ErrDeclined, why)
	}
}

// How a value in a register is held, and stored to a slot: an int32, a float64, a boolean, a tagged
// value whole (in an FP register), a box's ref (an upvalue's box), or a plain object's ref.
const (
	heldI32 = iota
	heldF64
	heldBool
	heldVec
	heldBoxRef
	heldObjRef
)

// held is how v is held in a register.
func held(v *tier2.Value) int {
	switch {
	case v.Rep == tier2.RepInt32:
		return heldI32
	case v.Rep == tier2.RepFloat64:
		return heldF64
	case v.Rep == tier2.RepBool:
		return heldBool
	case v.Op == tier2.OpUpvalBox:
		return heldBoxRef
	case v.Op == tier2.OpCheckPlain:
		return heldObjRef
	}
	return heldVec
}

// inVec reports whether tagged value v is held whole in an FP register: a box's value, a
// property's, or a merge in an inlined body, whose frame has no slot for it.
func inVec(v *tier2.Value) bool {
	return v.Rep == tier2.RepTagged && (v.Op == tier2.OpPhi && v.In != nil || v.Op == tier2.OpLoadBox || v.Op == tier2.OpCheckInit || v.Op == tier2.OpLoadField || v.Op == tier2.OpLoadProto ||
		v.Op == tier2.OpLoadSlot || v.Op == tier2.OpLoadGlobal || v.Op == tier2.OpLoadElem || v.Op == tier2.OpLoadAccessor ||
		v.Op == tier2.OpCheckBound || v.Op == tier2.OpBoundThis || v.Op == tier2.OpBoundArg || v.Op == tier2.OpNewObject ||
		v.Op == tier2.OpNewInstance || v.Op == tier2.OpCheckBirth || v.Op == tier2.OpReload)
}

func isGP(v *tier2.Value) bool {
	return v.Rep == tier2.RepInt32 || v.Rep == tier2.RepBool || v.Op == tier2.OpUpvalBox || v.Op == tier2.OpCheckPlain
}

func isFP(v *tier2.Value) bool { return v.Rep == tier2.RepFloat64 || inVec(v) }

// inReg reports whether v lives in registers between safe points: a number, a boolean, a box's value
// or ref, a property's value, a checked plain object. The other values live in window slots or are
// made where they are used.
func inReg(v *tier2.Value) bool { return isGP(v) || isFP(v) }

// root is v past its copies and checks that it is a callee: the value v holds.
func root(v *tier2.Value) *tier2.Value {
	for v != nil && (v.Op == tier2.OpCopy || v.Op == tier2.OpCheckCallee || v.Op == tier2.OpProvenCallee) {
		v = v.Args[0]
	}
	return v
}

// unsupported is what of f the back end has no code for, "" for nothing.
func unsupported(f *tier2.Func) (string, *tier2.Value) {
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if why := unsupportedValue(b, v); why != "" {
				return why, v
			}
		}
	}
	return "", nil
}

func unsupportedValue(b *tier2.Block, v *tier2.Value) string {
	switch v.Op {
	case tier2.OpConst, tier2.OpLoadReg, tier2.OpCheckI32, tier2.OpCheckF64, tier2.OpCheckBool,
		tier2.OpF64CheckI32, tier2.OpAddI32, tier2.OpSubI32, tier2.OpMulI32, tier2.OpNegI32, tier2.OpModI32,
		tier2.OpAndI32, tier2.OpOrI32, tier2.OpXorI32, tier2.OpShlI32, tier2.OpSarI32, tier2.OpNotI32,
		tier2.OpAddF64, tier2.OpSubF64, tier2.OpMulF64, tier2.OpDivF64, tier2.OpI32ToF64, tier2.OpNegF64,
		tier2.OpShrUF64,
		tier2.OpBoxI32, tier2.OpBoxF64, tier2.OpBoxBool, tier2.OpNot, tier2.OpGeneric,
		tier2.OpGenericTest, tier2.OpPoll, tier2.OpCopy, tier2.OpThis, tier2.OpFuncObj, tier2.OpKindIs,
		tier2.OpIsNullish, tier2.OpReload:
	case tier2.OpLoadGlobal, tier2.OpAbsF64, tier2.OpFloorF64, tier2.OpCeilF64,
		tier2.OpTruncF64, tier2.OpRoundF64, tier2.OpSqrtF64, tier2.OpPowHalfF64, tier2.OpMinF64, tier2.OpMaxF64,
		tier2.OpImulI32, tier2.OpNewObject, tier2.OpVirtualObject:
	case tier2.OpNewInstance:
		if a := root(v.Args[0]); v.State == nil || !inSlot(a) && !inVec(a) {
			return "a construct of " + a.Op.String()
		}
	case tier2.OpCheckBirth:
		if len(v.Args) > 0 {
			if a := root(v.Args[0]); v.State == nil || !inSlot(a) && !inVec(a) {
				return "a construct of " + a.Op.String()
			}
		}
	case tier2.OpCheckBirthShape:
		if root(v.Args[0]).Op != tier2.OpCheckBirth || v.AuxV.Payload >= 1<<31 {
			return "a virtual shape check of " + root(v.Args[0]).Op.String() + " (or a shape past reach)"
		}
	case tier2.OpAppendProp:
		if a := root(v.Args[0]); a.Op != tier2.OpNewObject && a.Op != tier2.OpNewInstance || int(tier2.PropKey(v.Aux)) > maxConst {
			return "an append to " + a.Op.String() + " (or a name past the pool's reach)"
		}
		if c := content(v.Args[1]); !(inReg(c) && c.Op != tier2.OpUpvalBox && c.Op != tier2.OpCheckPlain || inSlot(c) ||
			c.Op == tier2.OpLoadConst && c.Aux <= maxConst ||
			c.Op == tier2.OpConst && jitcore.PlainKinds&^(1<<value.KindString|1<<value.KindBigInt)&(1<<constTagged(c).Kind) != 0) {
			return "an append of " + c.Op.String()
		}
	case tier2.OpCheckIntrinsic, tier2.OpLoadLength, tier2.OpLoadElem, tier2.OpStoreElem:
		if a := behind(v.Args[0]); v.State == nil || !inSlot(a) && !inVec(a) {
			return "a " + v.Op.String() + " of " + a.Op.String()
		}
		if v.Op == tier2.OpStoreElem {
			if c := content(v.Args[2]); !(inReg(c) && c.Op != tier2.OpUpvalBox && c.Op != tier2.OpCheckPlain || inSlot(behind(c)) || inVec(c) || c.Op == tier2.OpConst || c.Op == tier2.OpLoadConst && c.Aux <= maxConst) {
				return "an element store of " + c.Op.String()
			}
		}
	case tier2.OpLoadConst:
		if v.Aux > maxConst {
			return "a constant past the pool's reach"
		}
	case tier2.OpCheckCallee:
		if a := root(v.Args[0]); v.State == nil || !inSlot(a) && !inVec(a) {
			return "a callee check of " + root(v.Args[0]).Op.String()
		}
	case tier2.OpProvenCallee:
	case tier2.OpIsCallee, tier2.OpCheckBound, tier2.OpBoundThis, tier2.OpBoundArg:
		if a := root(v.Args[0]); !inSlot(a) && !inVec(a) || v.Op == tier2.OpCheckBound && v.State == nil {
			return "a " + v.Op.String() + " of " + a.Op.String()
		}
	case tier2.OpLoadAccessor:
		if root(v.Args[0]).Op != tier2.OpCheckPlain || int(tier2.PropKey(v.Aux)) > maxConst || v.AuxV.Payload >= 1<<31-value.ICWaySize {
			return "an accessor load of " + root(v.Args[0]).Op.String() + " (or a name or shape past reach)"
		}
	case tier2.OpUpvalBox:
		if root(v.Args[0]).Op != tier2.OpFuncObj && checkedCallee(v.Args[0]) == nil {
			return "an upvalue of a closure other than the running function"
		}
	case tier2.OpLoadBox:
		if a := root(v.Args[0]); a.Op != tier2.OpUpvalBox && !inSlot(a) {
			return "a box read of " + a.Op.String()
		}
	case tier2.OpStoreBox:
		if a := root(v.Args[0]); a.Op != tier2.OpUpvalBox && !inSlot(a) {
			return "a box store into " + a.Op.String()
		}
		if c := content(v.Args[1]); !(inReg(c) && c.Op != tier2.OpUpvalBox && c.Op != tier2.OpCheckPlain || (inSlot(c) || inVec(c)) && v.State != nil ||
			c.Op == tier2.OpConst && jitcore.PlainKinds&^(1<<value.KindString|1<<value.KindBigInt)&(1<<constTagged(c).Kind) != 0) {
			return "a box store of " + c.Op.String() + " (or with no frame state for the barrier)"
		}
	case tier2.OpStrictEq:
		if v.State == nil || !eqOperand(root(v.Args[0])) || !eqOperand(root(v.Args[1])) {
			return "a StrictEq of " + root(v.Args[0]).Op.String() + " and " + root(v.Args[1]).Op.String() + " (or with no frame state)"
		}
	case tier2.OpTruthy:
		if a := root(v.Args[0]); !inSlot(a) && !inVec(a) && !isBox(a) || v.State == nil {
			return "a ToBoolean of " + root(v.Args[0]).Op.String() + " (or with no frame state)"
		}
	case tier2.OpCheckInit:
		if a := root(v.Args[0]); !inVec(a) && !inSlot(a) {
			return "a dead-zone check of " + root(v.Args[0]).Op.String()
		}
	case tier2.OpCheckPlain:
		if a := root(v.Args[0]); !inSlot(a) && !inVec(a) {
			return "a plain object check of " + a.Op.String()
		}
	case tier2.OpLoadField:
		if root(v.Args[0]).Op != tier2.OpCheckPlain || int(tier2.PropKey(v.Aux)) > maxConst {
			return "a field load of " + root(v.Args[0]).Op.String() + " (or a name past the pool's reach)"
		}
	case tier2.OpLoadProto:
		if root(v.Args[0]).Op != tier2.OpCheckPlain || int(tier2.PropKey(v.Aux)) > maxConst || v.AuxV.Payload >= 1<<31-value.ICWaySize {
			return "a prototype load of " + root(v.Args[0]).Op.String() + " (or a name or shape past reach)"
		}
	case tier2.OpCheckShape, tier2.OpLoadSlot:
		if root(v.Args[0]).Op != tier2.OpCheckPlain || v.AuxV.Payload >= 1<<31 {
			return "a shaped access of " + root(v.Args[0]).Op.String() + " (or a shape past reach)"
		}
	case tier2.OpStoreField, tier2.OpStoreSlot:
		if root(v.Args[0]).Op != tier2.OpCheckPlain || int(tier2.PropKey(v.Aux)) > maxConst {
			return "a field store into " + root(v.Args[0]).Op.String() + " (or a name past the pool's reach)"
		}
		if c := content(v.Args[1]); !(inReg(c) && c.Op != tier2.OpUpvalBox && c.Op != tier2.OpCheckPlain || inSlot(c) ||
			c.Op == tier2.OpConst && jitcore.PlainKinds&^(1<<value.KindString|1<<value.KindBigInt)&(1<<constTagged(c).Kind) != 0) {
			return "a field store of " + c.Op.String()
		}
	case tier2.OpLtI32, tier2.OpLeI32, tier2.OpGtI32, tier2.OpGeI32, tier2.OpEqI32, tier2.OpNeI32,
		tier2.OpLtF64, tier2.OpLeF64, tier2.OpGtF64, tier2.OpGeF64, tier2.OpEqF64, tier2.OpNeF64:
	case tier2.OpPhi:
		// A merge in an inlined body is held whole in a register (inVec): an edge cannot make one of
		// an unboxed value or a general register's.
		if v.In != nil && inVec(v) {
			for _, a := range v.Args {
				if r := root(a); isBox(r) || isGP(r) {
					return "a merge of " + r.Op.String() + " inside an inlined body"
				}
			}
		}
		if !inReg(v) && b.Depth > 0 {
			return "a tagged merge inside an inlined body"
		}
	default:
		return v.Op.String()
	}
	switch v.Op {
	case tier2.OpCheckI32, tier2.OpCheckF64, tier2.OpCheckBool, tier2.OpKindIs, tier2.OpIsNullish:
		if a := root(v.Args[0]); !inSlot(a) && !inVec(a) {
			return "a " + v.Op.String() + " of " + root(v.Args[0]).Op.String()
		}
	case tier2.OpGenericTest:
		if b.Kind != tier2.BlockIf || root(b.Control) != v || b.Values[len(b.Values)-1] != v {
			return "a generic test that is not its block's branch"
		}
	}
	return ""
}

// inSlot reports whether tagged value v lives in a window slot: a register's value read from the
// frame, a tagged phi, this or the running function.
func inSlot(v *tier2.Value) bool {
	switch v.Op {
	case tier2.OpLoadReg, tier2.OpThis, tier2.OpFuncObj:
		return true
	case tier2.OpPhi:
		return !inReg(v)
	}
	return false
}

// eqOperand reports whether v can be a StrictEq's operand: a value in a slot, the constant pool or
// a constant, or a box's value (stored to its register's slot first, slotted).
func eqOperand(v *tier2.Value) bool {
	return inSlot(v) || inReg(content(v)) || v.Op == tier2.OpLoadConst || v.Op == tier2.OpConst
}

// numEqs and wordEqs count the StrictEqs against a constant (constEq) compiles emitted: a Number's,
// and undefined's, null's or a Boolean's.
var numEqs, wordEqs atomic.Uint64

// NumEqsForTest is how many StrictEqs against a Number constant compiles have emitted so far.
func NumEqsForTest() uint64 { return numEqs.Load() }

// WordEqsForTest is how many StrictEqs against undefined, null or a Boolean compiles have emitted so
// far.
func WordEqsForTest() uint64 { return wordEqs.Load() }

func countEq(k value.Value) {
	if k.Kind == value.KindNumber {
		numEqs.Add(1)
	} else {
		wordEqs.Add(1)
	}
}

// isConstEq reports whether v is a StrictEq against a constant (constEq).
func isConstEq(v *tier2.Value) bool {
	if v.Op != tier2.OpStrictEq {
		return false
	}
	_, _, ok := constEq(v)
	return ok
}

// constEq is StrictEq v's operand other than a constant that equals only its own words (a Number not
// a NaN, undefined, null, a Boolean), the operand a value in a slot or an FP register, and the
// constant; ok is false for any other StrictEq.
func constEq(v *tier2.Value) (x *tier2.Value, k value.Value, ok bool) {
	for i, c := range v.Args {
		c = content(c)
		if c.Op != tier2.OpConst {
			continue
		}
		k := constTagged(c)
		switch k.Kind {
		case value.KindNumber:
			if math.IsNaN(math.Float64frombits(k.Payload)) {
				continue
			}
		case value.KindUndefined, value.KindNull, value.KindBool:
		default:
			continue
		}
		x = content(v.Args[1-i])
		if inSlot(x) || inVec(x) {
			return x, k, true
		}
	}
	return nil, value.Value{}, false
}

// slotted stores v, held in a register (a number, a boolean, a box's value), to a slot frame state s
// says holds it, so code that reads a tagged value from a slot can read it; -1 when s names no such
// register.
func (e *emitter) slotted(v *tier2.Value, s *tier2.FrameState) int {
	if q := e.slotOf(v); q >= 0 {
		return q
	}
	for r, x := range s.Root().Regs {
		if x != nil && content(x) == v {
			e.storeReg(uint16(r), e.use(v), held(v))
			e.mem[r] = v
			return r
		}
	}
	return -1
}

// operand is v, an eqOperand, as the assembler takes it.
func (e *emitter) operand(v *tier2.Value) (hotOperand, bool) {
	if r := e.reg[v.ID]; inVec(v) && r >= 0 {
		return hotOperand{Vec: true, Reg: r}, true
	}
	switch v.Op {
	case tier2.OpLoadConst:
		return hotOperand{Pool: true, At: uint16(v.Aux)}, true
	case tier2.OpConst:
		k := constTagged(v)
		return hotOperand{Imm: true, Word: [2]uint64{uint64(k.Kind), k.Payload}}, true
	}
	q := e.slotOf(v)
	return hotOperand{At: uint16(q)}, q >= 0
}

// orderBlocks puts the reachable blocks in reverse postorder.
func (e *emitter) orderBlocks() {
	n := 0
	for _, b := range e.f.Blocks {
		n = max(n, int(b.ID)+1)
	}
	seen := make([]bool, n)
	var post []*tier2.Block
	type item struct {
		b *tier2.Block
		i int
	}
	stack := []item{{e.f.Blocks[0], 0}}
	seen[e.f.Blocks[0].ID] = true
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.i < len(top.b.Succs) {
			// The last successor first: the first, a loop's body, then follows its block.
			s := top.b.Succs[len(top.b.Succs)-1-top.i]
			top.i++
			if !seen[s.ID] {
				seen[s.ID] = true
				stack = append(stack, item{s, 0})
			}
			continue
		}
		post = append(post, top.b)
		stack = stack[:len(stack)-1]
	}
	e.pos = make([]int, n)
	for i := range e.pos {
		e.pos[i] = -1
	}
	for i := len(post) - 1; i >= 0; i-- {
		e.pos[post[i].ID] = len(e.order)
		e.order = append(e.order, post[i])
	}
}

// isBox reports whether v is a number boxed, which is made where it is used: a use of it is a use of
// the number.
func isBox(v *tier2.Value) bool {
	return v.Op == tier2.OpBoxI32 || v.Op == tier2.OpBoxF64 || v.Op == tier2.OpBoxBool
}

// content is what a slot holding v holds as the emitter tracks it: a boxed number's number, which a
// load from the slot gives back.
func content(v *tier2.Value) *tier2.Value {
	v = root(v)
	if isBox(v) {
		return root(v.Args[0])
	}
	return v
}

// useOf calls use for a, read, and for the number a box reads; a virtual object is read as what it
// is made of.
func useOf(a *tier2.Value, use func(*tier2.Value)) {
	a = root(a)
	if a.Op == tier2.OpVirtualObject {
		for _, x := range a.Args {
			useOf(x, use)
		}
		return
	}
	use(a)
	if isBox(a) {
		use(root(a.Args[0]))
	}
}

// uses calls use for each value v reads: its arguments and its frame state's registers. A box reads
// nothing where it is: its number is read where the box is. So for a virtual object.
func uses(v *tier2.Value, use func(*tier2.Value)) {
	if isBox(v) || v.Op == tier2.OpVirtualObject {
		return
	}
	for _, a := range v.Args {
		useOf(a, use)
	}
	for s := v.State; s != nil; s = s.Outer {
		for _, r := range s.Regs {
			if r != nil {
				useOf(r, use)
			}
		}
		if s.Meta {
			useOf(s.This, use)
			useOf(s.Callee, use)
		}
	}
}

// blockUses calls use for what block b's end reads: its control, and a deopt's frame state.
func blockUses(b *tier2.Block, use func(*tier2.Value)) {
	if b.Control != nil {
		useOf(b.Control, use)
	}
	if b.Kind == tier2.BlockDeopt {
		for s := b.State; s != nil; s = s.Outer {
			for _, r := range s.Regs {
				if r != nil {
					useOf(r, use)
				}
			}
		}
	}
}

func predIndex(s, p *tier2.Block) int {
	for i, q := range s.Preds {
		if q == p {
			return i
		}
	}
	return -1
}

// liveness computes each block's live-in and live-out values.
func (e *emitter) liveness() {
	nb := len(e.order)
	e.liveIn, e.liveOut = make([]bitset, nb), make([]bitset, nb)
	gen, kill := make([]bitset, nb), make([]bitset, nb)
	for i, b := range e.order {
		e.liveIn[i], e.liveOut[i] = newBitset(e.nv), newBitset(e.nv)
		gen[i], kill[i] = newBitset(e.nv), newBitset(e.nv)
		use := func(a *tier2.Value) {
			if !kill[i].has(int(a.ID)) {
				gen[i].add(int(a.ID))
			}
		}
		for _, v := range b.Values {
			if v.Op != tier2.OpPhi {
				uses(v, use)
			}
			kill[i].add(int(v.ID))
		}
		blockUses(b, use)
	}
	tmp := newBitset(e.nv)
	for changed := true; changed; {
		changed = false
		for i := nb - 1; i >= 0; i-- {
			b := e.order[i]
			clear(tmp)
			for _, s := range b.Succs {
				si := e.pos[s.ID]
				for w := range tmp {
					tmp[w] |= e.liveIn[si][w]
				}
				k := predIndex(s, b)
				for _, v := range s.Values {
					if v.Op == tier2.OpPhi {
						useOf(v.Args[k], func(a *tier2.Value) { tmp.add(int(a.ID)) })
					}
				}
			}
			copy(e.liveOut[i], tmp)
			for w := range tmp {
				tmp[w] = gen[i][w] | tmp[w]&^kill[i][w]
			}
			if !tmp.equal(e.liveIn[i]) {
				copy(e.liveIn[i], tmp)
				changed = true
			}
		}
	}
}

// memFlow computes what each window slot holds at each block's entry: the meet over its
// predecessors of what they leave there.
func (e *emitter) memFlow() {
	nb := len(e.order)
	forced := make([]map[int]*tier2.Value, nb)
	for range 4 {
		out := e.memFixpoint(forced)
		if !e.claimSlots(forced, out) {
			return
		}
	}
	e.memFixpoint(forced)
}

// claimSlots gives a tagged value that is live into a block, and in a slot at the end of every
// predecessor but not one slot in all of them, the slot it has at the end of one: the edges from the
// others copy it there (edge), and memFixpoint keeps it there (forced). A loop header's back edges do
// not count: what they leave follows from what the header has. It reports whether it claimed one.
func (e *emitter) claimSlots(forced []map[int]*tier2.Value, out [][]*tier2.Value) bool {
	claimed := false
	for i, b := range e.order {
		if i == 0 {
			continue
		}
		for id := range e.nv {
			v := e.byID[id]
			if v == nil || !e.liveIn[i].has(id) || inReg(v) || !inSlot(v) || inMem(e.memIn[i], v) {
				continue
			}
			everywhere := true
			slot := -1
			for _, p := range b.Preds {
				pi := e.pos[p.ID]
				if pi < 0 || out[pi] == nil || pi >= i {
					// A back edge's end is what the loop leaves, which a slot claimed here makes.
					continue
				}
				at := -1
				for r, x := range out[pi] {
					if x == v {
						at = r
						break
					}
				}
				if at < 0 {
					everywhere = false
					break
				}
				if slot < 0 && e.vacant(i, at) && forced[i][at] == nil {
					slot = at
				}
			}
			if everywhere && slot < 0 {
				// Its slots are all taken (a phi's, say) where it is another register's value too, a MOV's
				// copy the code never made: it lives in that one.
				slot = e.copySlot(v, func(r int) bool { return e.vacant(i, r) && forced[i][r] == nil })
			}
			if !everywhere || slot < 0 || slot >= e.nregs {
				continue
			}
			if forced[i] == nil {
				forced[i] = map[int]*tier2.Value{}
			}
			forced[i][slot] = v
			e.memIn[i][slot] = v
			claimed = true
		}
	}
	return claimed
}

// vacant reports whether slot r holds nothing that is read from block i on: a value may stay in a
// slot past its last use, an outer loop's phi say.
func (e *emitter) vacant(i, r int) bool {
	x := e.memIn[i][r]
	return x == nil || !e.liveIn[i].has(int(x.ID)) && (x.Op != tier2.OpPhi || x.Block != e.order[i])
}

// copySlot is a register whose slot free takes that some frame state says holds v, -1 for none.
func (e *emitter) copySlot(v *tier2.Value, free func(int) bool) int {
	for _, b := range e.f.Blocks {
		for _, x := range b.Values {
			if x.State == nil {
				continue
			}
			for r, s := range x.State.Root().Regs {
				if s != nil && content(s) == v && r < e.nregs && free(r) {
					return r
				}
			}
		}
	}
	return -1
}

// memFixpoint is memFlow's fixpoint with the claimed slots: each block's memIn, and what each block
// leaves in the slots.
func (e *emitter) memFixpoint(forced []map[int]*tier2.Value) [][]*tier2.Value {
	nb := len(e.order)
	e.memIn = make([][]*tier2.Value, nb)
	out := make([][]*tier2.Value, nb)
	for changed := true; changed; {
		changed = false
		for i, b := range e.order {
			in := make([]*tier2.Value, e.nregs+3)
			first := true
			for _, p := range b.Preds {
				pi := e.pos[p.ID]
				if i == 0 || pi < 0 || out[pi] == nil {
					continue // the function's entry knows nothing of the slots
				}
				if first {
					copy(in, out[pi])
					first = false
					continue
				}
				for r := range in {
					if in[r] != out[pi][r] {
						in[r] = nil
					}
				}
			}
			for _, v := range b.Values {
				if v.Op == tier2.OpPhi && !inReg(v) {
					in[v.Aux] = v // a tagged phi lives in its register's slot
				}
			}
			for r, v := range forced[i] {
				in[r] = v
			}
			e.memIn[i] = in
			m := append([]*tier2.Value(nil), in...)
			for _, v := range b.Values {
				e.memEffect(m, v)
			}
			if out[i] == nil || !sameMem(out[i], m) {
				out[i] = m
				changed = true
			}
		}
	}
	return out
}

func sameMem(a, b []*tier2.Value) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// memEffect is what value v does to the slots m describes on the path past it.
func (e *emitter) memEffect(m []*tier2.Value, v *tier2.Value) {
	switch v.Op {
	case tier2.OpLoadReg:
		m[v.Aux] = v
	case tier2.OpThis:
		m[e.nregs+1] = v
	case tier2.OpFuncObj:
		m[e.nregs+2] = v
	case tier2.OpGeneric, tier2.OpGenericTest:
		if e.art.Funcs[e.fi].DerivedCtor {
			m[e.nregs+1] = nil // super() binds this
		}
		for r, x := range v.State.Root().Regs {
			if x != nil {
				m[r] = content(x)
			}
		}
		if v.State.Outer != nil {
			// An inlined body's instruction runs on frames of its own: it writes none of these.
			return
		}
		fn := e.art.Funcs[e.fi]
		op, a, b, c := bytecode.DecodeAt(e.art.Code, int(fn.Entry)+int(v.Aux)*bytecode.InstrSize)
		if !liveness.Effects(e.art, &fn, int(v.Aux), op, a, b, c, func(uint16) {}, func(r uint16) {
			if int(r) < len(m) {
				m[r] = nil
			}
		}) {
			clear(m)
		}
	}
}

// slotOf is a window slot holding v now, -1 for none.
func (e *emitter) slotOf(v *tier2.Value) int {
	for r, x := range e.mem {
		if x == v {
			return r
		}
	}
	return -1
}

// run emits the body.
func (e *emitter) run() error {
	if why, v := unsupported(e.f); why != "" {
		err := fmt.Errorf("%w: %s", ErrDeclined, why)
		if v.In != nil {
			return &inlineDeclined{err, int(v.In.Ref)}
		}
		return err
	}
	e.nv = e.f.NumValues()
	e.byID = make([]*tier2.Value, e.nv)
	for _, b := range e.f.Blocks {
		for _, v := range b.Values {
			e.byID[v.ID] = v
		}
	}
	e.orderBlocks()
	e.liveness()
	e.memFlow()
	e.reg = make([]int, e.nv)
	for i := range e.reg {
		e.reg[i] = -1
	}
	e.last = make([]int, e.nv)
	e.code = make([]blockCode, len(e.order))
	intr := e.h.Entry()
	for i, b := range e.order {
		e.block(b, i)
		if e.err != nil {
			return e.err
		}
	}
	e.osrEntries()
	for k := 0; k < len(e.stubs); k++ { // a birth's stub adds its deopt's
		s := e.stubs[k]
		at := e.h.Len()
		if s.birth != nil {
			e.birthSlow(s.birth)
		} else if s.to != nil {
			e.writeBack(s.stores)
			e.parallel(s.moves)
			si := e.pos[s.to.ID]
			e.code[si].sites = append(e.code[si].sites, e.h.Jump())
		} else {
			if s.undo != nil {
				s.undo()
			}
			counter, counterAt := uint32(e.art.TierCountersConst())*16+payloadOff, uint32(mem.CellHeaderSize)+uint32(e.fi)*4
			park := s.park
			count := func(pc int32, by uint32, now bool) bool {
				at := uint64(e.deopts) + mem.CellHeaderSize + 4*uint64(pc)
				if pc < 0 || int(pc)+1 >= len(e.offsets) || e.deopts == 0 || e.deoptFlag == 0 || at >= 1<<31 {
					return false
				}
				past := e.h.CountDeopt(uint32(at), by, baseline.DeoptLimit, e.deoptFlag)
				if now {
					// The function's counter runs out too: its own next check yields where Go code
					// the activation calls first took the yield request.
					e.h.SetCounter(counter, counterAt, 0)
				}
				e.h.Patch(past, e.h.Len())
				return true
			}
			count(s.origin, 1, true)
			if s.state != nil && (s.state.Outer != nil || spills(s.stores)) {
				if s.poll {
					// The callee's baseline code finishes the loop; the function's own next check
					// yields, and moves it back onto this code.
					e.h.SetCounter(counter, counterAt, 0)
				}
				if !e.deoptExit(&s) {
					return ErrDeclined
				}
				for _, site := range s.sites {
					if !e.h.Patch(site, at) {
						return ErrDeclined
					}
				}
				continue
			}
			// A failed OSR check leaves the counter: its next tick is when the loop tries again,
			// not at every back edge while the compile it asks for runs.
			for _, pc := range s.generic {
				if !count(pc, baseline.DeoptLimit, false) {
					park = true
				}
			}
			e.writeBack(s.stores)
			if park {
				e.h.SetCounter(counter, counterAt, math.MaxInt32)
			}
			if s.poll && e.osr != nil && e.osr[s.pc] >= 0 {
				// An interrupt goes on to the baseline code, whose check takes it.
				intr := e.h.Yield(e.baseYields + len(e.yields))
				e.yields = append(e.yields, int(e.osr[s.pc]))
				e.h.Patch(intr, e.h.Len())
			}
			if !e.toBaseline(s.pc) {
				return ErrDeclined
			}
		}
		for _, site := range s.sites {
			if !e.h.Patch(site, at) {
				return ErrDeclined
			}
		}
	}
	for i := range e.code {
		for _, site := range e.code[i].sites {
			if !e.h.Patch(site, e.code[i].main) {
				return ErrDeclined
			}
		}
	}
	if e.err != nil || !e.h.Patch(intr, e.intr-e.base) {
		return ErrDeclined
	}
	return nil
}

// toBaseline jumps to where the baseline code continues an activation at instruction pc
// (baselineAt), loading the forward registers first where the instruction there reads them; false
// when the jump or the load cannot be made.
func (e *emitter) toBaseline(pc int) bool {
	at := e.baselineAt(pc)
	if i, ok := slices.BinarySearchFunc(e.fwdIns, int32(at), func(f baseline.FwdIn, pc int32) int { return cmp.Compare(f.PC, pc) }); ok {
		code, ok := e.k.FwdReload(e.fwdIns[i])
		if !ok {
			return false
		}
		e.h.Append(code)
	}
	return e.h.Patch(e.h.Jump(), int(e.offsets[at])-e.base)
}

func (e *emitter) baselineAt(pc int) int { return baselineAt(e.art, e.fi, e.offsets, pc) }

// baselineAt is the instruction whose code the baseline code of art's function fi (its instruction
// offsets offsets) continues an activation at instruction pc at: pc, or, for an instruction inside
// a switch chain (whose code is all at the chain's first instruction, and whose later
// instructions' offsets are the chain's end), the chain's first instruction, which tests the cases
// again (pure: a small integer loaded, compared with the discriminant). A chain is made of
// LOADSMALLINTs, JUMPIFSTRICTEQs and JUMPIFSTRICTNEQs: other instructions whose code is empty are
// not in one.
func baselineAt(art *bytecode.Artifact, fi int, offsets []int32, pc int) int {
	inChain := func(pc int) bool {
		op, _, _, _ := bytecode.DecodeAt(art.Code, int(art.Funcs[fi].Entry)+pc*bytecode.InstrSize)
		return op == bytecode.OpLoadSmallInt || op == bytecode.OpJumpIfStrictEq || op == bytecode.OpJumpIfStrictNeq
	}
	off := offsets[pc]
	if off != offsets[pc+1] || !inChain(pc) {
		return pc
	}
	for pc > 0 && offsets[pc-1] == off && inChain(pc-1) {
		pc--
	}
	if pc > 0 {
		return pc - 1
	}
	return pc
}

// forget gives up every register.
func (e *emitter) forget() {
	for r, v := range e.gpv {
		if v != nil {
			e.reg[v.ID], e.gpv[r] = -1, nil
		}
	}
	for r, v := range e.fpv {
		if v != nil {
			e.reg[v.ID], e.fpv[r] = -1, nil
		}
	}
}

func (e *emitter) set(v *tier2.Value, r int) {
	if isFP(v) {
		e.fpv[r] = v
	} else {
		e.gpv[r] = v
	}
	e.reg[v.ID] = r
}

func (e *emitter) free(v *tier2.Value) {
	r := e.reg[v.ID]
	if r < 0 {
		return
	}
	if isFP(v) {
		e.fpv[r] = nil
	} else {
		e.gpv[r] = nil
	}
	e.reg[v.ID] = -1
}

// classKey keys register r of v's class in one map.
func classKey(v *tier2.Value, r int) int {
	if isFP(v) {
		return 64 + r
	}
	return r
}

// take is a free register of v's class, not one claimed; -1 for none.
func (e *emitter) take(v *tier2.Value, claimed map[int]bool) int {
	if isFP(v) {
		for r := range numFP {
			if e.fpv[r] == nil && !claimed[classKey(v, r)] {
				return r
			}
		}
		return -1
	}
	for _, r := range gpRegs {
		if e.gpv[r] == nil && !claimed[classKey(v, r)] {
			return r
		}
	}
	return -1
}

// load puts v in register r: a constant or an upvalue's box made again, else a load from a slot
// holding it.
func (e *emitter) load(v *tier2.Value, r int) {
	if v.Op == tier2.OpConst {
		e.konst(v, r)
		return
	}
	if v.Op == tier2.OpUpvalBox {
		e.upvalBox(v, r)
		return
	}
	q := e.slotOf(v)
	if q < 0 {
		if q = e.rematSlot(e.mem, v); q >= 0 {
			e.remat(v, r, uint16(q))
			return
		}
		e.fail("a value to load that no slot holds: " + v.Op.String() + " " + v.Rep.String())
		return
	}
	e.loadSlot(held(v), r, uint16(q))
}

// rematSlot is the slot of m holding the argument of v when v is a check or a test made again from
// it (remat), -1 otherwise: a value a safe point took the register of, and no slot holds.
func (e *emitter) rematSlot(m []*tier2.Value, v *tier2.Value) int {
	switch v.Op {
	case tier2.OpCheckI32, tier2.OpCheckF64, tier2.OpCheckBool, tier2.OpCheckPlain, tier2.OpTruthy, tier2.OpKindIs,
		tier2.OpIsNullish:
		a := content(v.Args[0])
		for r, x := range m {
			if x == a {
				return r
			}
		}
	}
	return -1
}

// remat makes v in register r again from slot q, which holds its argument (rematSlot): the argument
// passed v's check before, so it passes again.
func (e *emitter) remat(v *tier2.Value, r int, q uint16) {
	switch v.Op {
	case tier2.OpTruthy:
		e.h.Patch(e.h.Truthy(r, q), e.h.Len())
	case tier2.OpKindIs:
		e.h.KindIn(r, q, uint64(v.Aux))
	case tier2.OpIsNullish:
		e.h.KindIn(r, q, 1<<value.KindUndefined|1<<value.KindNull)
	default:
		e.loadSlot(held(v), r, q)
	}
}

// upvalBox makes upvalue box v into general register r from the closure: the register or slot
// holding it.
func (e *emitter) upvalBox(v *tier2.Value, r int) {
	a := root(v.Args[0])
	if x := e.reg[a.ID]; x >= 0 && inVec(a) {
		e.h.UpvalBoxVec(r, x, uint16(v.Aux))
		return
	}
	fn := e.slotOf(a)
	if fn < 0 {
		e.fail("an upvalue of a closure no slot holds")
		return
	}
	e.h.UpvalBox(r, uint16(fn), uint16(v.Aux))
}

func (e *emitter) loadSlot(how, r int, q uint16) {
	switch how {
	case heldI32:
		e.h.LoadI32(r, q)
	case heldF64:
		e.h.LoadNum(r, q)
	case heldVec:
		e.h.LoadVec(r, q)
	default:
		e.h.LoadBool(r, q) // a boolean's 0 or 1, a box's ref: the payload
	}
}

func (e *emitter) konst(v *tier2.Value, r int) {
	switch v.Rep {
	case tier2.RepInt32, tier2.RepBool:
		e.h.ConstI(r, uint32(v.Aux))
	case tier2.RepFloat64:
		e.h.Const(r, canonBits(uint64(v.Aux)))
	}
}

func canonBits(b uint64) uint64 {
	if f := math.Float64frombits(b); f != f {
		return 0x7ff8000000000000
	}
	return b
}

// use puts v, an operand, in a register and returns it.
func (e *emitter) use(v *tier2.Value) int {
	v = root(v)
	if r := e.reg[v.ID]; r >= 0 {
		return r
	}
	r := e.take(v, nil)
	if r < 0 {
		e.fail("out of registers")
		return 0
	}
	e.load(v, r)
	e.set(v, r)
	return r
}

// vecOf is tagged operand v in an FP register: its own, else the second scratch one, loaded from the
// slot holding it (the first is the templates').
func (e *emitter) vecOf(v *tier2.Value) (int, bool) {
	a := root(v)
	if inVec(a) {
		return e.use(a), true
	}
	q := e.slotOf(a)
	if q < 0 {
		e.fail("a value no slot holds: " + a.Op.String())
		return 0, false
	}
	e.h.LoadVec(scratchFP2, uint16(q))
	return scratchFP2, true
}

// defAt gives v, being defined, general register r when it is free (an operand's, given up), else
// another.
func (e *emitter) defAt(v *tier2.Value, r int) int {
	if !isFP(v) && e.gpv[r] == nil {
		e.set(v, r)
		return r
	}
	return e.def(v)
}

// def gives v, being defined, a register.
func (e *emitter) def(v *tier2.Value) int {
	r := e.take(v, nil)
	if r < 0 {
		e.fail("out of registers")
		return 0
	}
	e.set(v, r)
	return r
}

// stores is the write-back of frame state s: each live register of the function's own frame whose
// slot does not hold its value, and, under an inlined body, each inlined frame's live registers.
func (e *emitter) stores(s *tier2.FrameState) []store {
	var out []store
	for r, x := range s.Root().Regs {
		if x == nil {
			continue
		}
		src := content(x)
		if e.mem[r] == src || src.Op == tier2.OpVirtualObject {
			continue
		}
		if st, ok := e.storeOf(uint16(r), src); ok {
			out = append(out, st)
		}
	}
	for k, f := range frameChain(s) {
		for r, x := range f.Regs {
			if x == nil || x.Op == tier2.OpVirtualObject {
				continue
			}
			if st, ok := e.storeOf(uint16(r), content(x)); ok {
				st.frame = uint8(k + 1)
				out = append(out, st)
			}
		}
		if f.Meta {
			// The frame's this and function object, past its registers and call record.
			for j, x := range [2]*tier2.Value{f.This, f.Callee} {
				if x.Op == tier2.OpVirtualObject {
					continue
				}
				if st, ok := e.storeOf(f.Fn.Proto.NumRegs+1+uint16(j), content(x)); ok {
					st.frame = uint8(k + 1)
					out = append(out, st)
				}
			}
		}
	}
	_, vals := e.virtuals(s)
	for i, x := range vals {
		if st, ok := e.storeOf(0, x); ok {
			st.spill = i + 1
			out = append(out, st)
		}
	}
	return out
}

// storeOf is the store of value src, as the emitter tracks slot contents (content), into slot r.
func (e *emitter) storeOf(r uint16, src *tier2.Value) (store, bool) {
	st := store{r: r, reg: -1, from: -1, pool: -1}
	switch {
	case inReg(src) && e.reg[src.ID] >= 0:
		st.reg, st.held = e.reg[src.ID], held(src)
	case src.Op == tier2.OpConst:
		st.k = constTagged(src)
	case src.Op == tier2.OpLoadConst:
		st.pool = int(src.Aux)
	default:
		if st.from = e.slotOf(src); st.from >= 0 {
			break
		}
		q := e.rematSlot(e.mem, src)
		switch {
		case q < 0:
			e.fail("a value to store that no slot or register holds: " + src.Op.String())
			return st, false
		case held(src) == heldBool && src.Op != tier2.OpCheckBool:
			st.remat, st.rslot = src, uint16(q)
		default:
			st.from = q // a check stores the value it checked
		}
	}
	return st, true
}

// constTagged is constant v as a tagged value.
func constTagged(v *tier2.Value) value.Value {
	switch v.Rep {
	case tier2.RepInt32:
		return value.Number(float64(int32(v.Aux)))
	case tier2.RepFloat64:
		return value.NumberFromBits(canonBits(uint64(v.Aux)))
	case tier2.RepBool:
		return value.Bool(v.Aux != 0)
	}
	return v.AuxV
}

// isConstant reports whether an edge makes v in its destination register, loading no slot.
func isConstant(v *tier2.Value) bool { return v.Op == tier2.OpConst || v.Op == tier2.OpLoadConst }

// fromScratch is a pending copy's source when a cycle's break holds it in the scratch FP register.
const fromScratch = -2

// writeBack emits stores: the slot copies in an order that reads each slot before it is
// overwritten, a cycle broken through the scratch FP register, then the rest. Stores into inlined
// frames and the spill cell are deoptExit's.
func (e *emitter) writeBack(sts []store) {
	elsewhere := func(st store) bool { return st.frame != 0 || st.spill != 0 }
	if slices.ContainsFunc(sts, elsewhere) {
		sts = slices.DeleteFunc(slices.Clone(sts), elsewhere)
	}
	var pending []store
	for _, st := range sts {
		if st.from >= 0 && st.from != int(st.r) {
			pending = append(pending, st)
		}
	}
	saved := -1 // the slot whose value a cycle's break holds in the scratch FP register
	for len(pending) > 0 {
		done := false
		for i, st := range pending {
			blocked := false
			for j, o := range pending {
				if j != i && o.from == int(st.r) {
					blocked = true
					break
				}
			}
			if !blocked {
				if st.from == fromScratch {
					e.h.StoreVec(st.r, scratchFP)
					saved = -1
				} else {
					e.h.Copy(st.r, uint16(st.from))
				}
				pending = append(pending[:i], pending[i+1:]...)
				done = true
				break
			}
		}
		if done {
			continue
		}
		if saved >= 0 {
			e.fail("two cycles of slot copies at once")
			return
		}
		// A cycle (a swap of two registers' values, say): one slot's value goes to the scratch FP
		// register, whole, and the copies that read it read it there.
		saved = int(pending[0].r)
		e.h.LoadVec(scratchFP, uint16(saved))
		for i := range pending {
			if pending[i].from == saved {
				pending[i].from = fromScratch
			}
		}
	}
	for _, st := range sts {
		switch {
		case st.from >= 0, st.remat != nil:
		case st.pool >= 0:
			e.h.CopyConst(st.r, uint16(st.pool))
		case st.reg >= 0:
			e.storeReg(st.r, st.reg, st.held)
		default:
			e.h.StoreTagged(st.r, uint64(st.k.Kind), st.k.Payload)
		}
	}
	// The tests made again read their arguments' slots last, after the stores, none of which writes them.
	for _, st := range sts {
		if st.remat == nil {
			continue
		}
		for _, o := range sts {
			if o.r == st.rslot {
				e.fail("a write-back over the slot a test is made again from")
				return
			}
		}
		e.remat(st.remat, gpScratch, st.rslot)
		e.storeReg(st.r, gpScratch, heldBool)
	}
}

// storeReg stores register reg, holding a value as how says, into slot r.
func (e *emitter) storeReg(r uint16, reg, how int) {
	switch how {
	case heldI32:
		e.h.StoreI32(r, reg)
	case heldF64:
		e.h.StoreNum(r, reg)
	case heldBool:
		e.h.StoreBool(r, reg)
	case heldVec:
		e.h.StoreVec(r, reg)
	case heldObjRef:
		e.h.StoreObjRef(r, reg)
	default:
		e.h.StoreBoxRef(r, reg)
	}
}

// safePoint writes frame state s back inline: the slots hold its values from here on.
func (e *emitter) safePoint(s *tier2.FrameState) {
	e.writeBack(e.stores(s))
	for r, x := range s.Regs {
		if x != nil {
			e.mem[r] = content(x)
		}
	}
}

// decide fixes block s's entry registers from the registers now, coming from block p (nil: from no
// registers).
func (e *emitter) decide(s, p *tier2.Block) {
	si := e.pos[s.ID]
	bc := &e.code[si]
	bc.decided = true
	claimed := map[int]bool{}
	live := e.liveIn[si]
	k := -1
	if p != nil {
		k = predIndex(s, p)
	}
	for _, v := range s.Values {
		if v.Op == tier2.OpPhi && v.Uses > 0 && inReg(v) {
			bc.vals = append(bc.vals, v)
		}
	}
	for id := range e.nv {
		if v := e.byID[id]; v != nil && live.has(id) && inReg(v) && v.Op != tier2.OpConst {
			bc.vals = append(bc.vals, v)
		}
	}
	bc.entry = make([]int, len(bc.vals))
	for j, v := range bc.vals {
		bc.entry[j] = -1
		if p == nil {
			continue
		}
		src := v
		if v.Op == tier2.OpPhi && v.Block == s {
			src = root(v.Args[k])
			if live.has(int(src.ID)) {
				continue
			}
		}
		if r := e.reg[src.ID]; r >= 0 && !claimed[classKey(v, r)] {
			bc.entry[j] = r
			claimed[classKey(v, r)] = true
		}
	}
	for j, v := range bc.vals {
		if bc.entry[j] >= 0 || v.Op != tier2.OpPhi || v.Block != s {
			continue
		}
		r := e.take(v, claimed)
		if r < 0 {
			e.fail("out of registers for a phi")
			return
		}
		bc.entry[j] = r
		claimed[classKey(v, r)] = true
	}
	// A value p holds in no register that s's slots do not hold either (a safe point in p wrote it
	// back): its edges load it into a register.
	for j, v := range bc.vals {
		if bc.entry[j] >= 0 || p == nil || v.Op == tier2.OpUpvalBox || inMem(e.memIn[si], v) || e.rematSlot(e.memIn[si], v) >= 0 {
			continue
		}
		r := e.take(v, claimed)
		if r < 0 {
			e.fail("out of registers for a live value")
			return
		}
		bc.entry[j] = r
		claimed[classKey(v, r)] = true
	}
}

// edge is the parallel move from block p, with the registers now, into block s's entry registers,
// fixing them first when no edge has, and the stores of s's tagged phis' inputs into their slots.
func (e *emitter) edge(p, s *tier2.Block) ([]move, []store) {
	si := e.pos[s.ID]
	bc := &e.code[si]
	if !bc.decided {
		e.decide(s, p)
	}
	k := predIndex(s, p)
	var sts []store
	// The slots s expects to hold a value they may not hold here: its tagged phis' (their inputs from
	// p) and the values claimSlots gave a slot.
	for r, want := range e.memIn[si] {
		if want == nil || inReg(want) || want.Op == tier2.OpPhi && want.Block == s && want.Uses == 0 {
			continue
		}
		src := want
		if want.Op == tier2.OpPhi && want.Block == s {
			src = content(want.Args[k])
		}
		if e.mem[r] == src {
			continue
		}
		if st, ok := e.storeOf(uint16(r), src); ok {
			sts = append(sts, st)
		}
	}
	var ms []move
	for j, v := range bc.vals {
		r := bc.entry[j]
		if r < 0 {
			if v.Op == tier2.OpPhi && v.Block == s || v.Op != tier2.OpUpvalBox && !inMem(e.memIn[si], v) && e.rematSlot(e.memIn[si], v) < 0 {
				e.fail("a value live into a block with neither a register nor a slot")
			}
			continue
		}
		src := v
		if v.Op == tier2.OpPhi && v.Block == s {
			src = root(v.Args[k])
		}
		switch cur := e.reg[src.ID]; {
		case cur == r:
		case cur >= 0:
			ms = append(ms, move{dst: r, src: cur, v: v})
		default:
			m := move{dst: r, src: -1, v: src}
			if src.Op == tier2.OpUpvalBox {
				src = root(src.Args[0]) // made again from the closure's slot
			}
			if !isConstant(m.v) {
				q := e.slotOf(src)
				if q < 0 {
					q = e.rematSlot(e.mem, src)
					m.remat = q >= 0
				}
				if q < 0 {
					e.fail("a value an edge needs that no slot holds: " + src.Op.String())
					continue
				}
				m.slot = uint16(q)
			}
			ms = append(ms, m)
		}
	}
	for _, m := range ms {
		if m.src < 0 && !isConstant(m.v) && slices.ContainsFunc(sts, func(st store) bool { return st.r == m.slot }) {
			e.fail("an edge's store over a slot its move loads from")
		}
	}
	return ms, sts
}

func inMem(m []*tier2.Value, v *tier2.Value) bool {
	for _, x := range m {
		if x == v {
			return true
		}
	}
	return false
}

// parallel emits moves as one parallel move: register moves in an order that reads each source
// before it is overwritten, a cycle broken through the scratch register, then the loads.
func (e *emitter) parallel(ms []move) {
	for _, fp := range []bool{false, true} {
		var pending []move
		for _, m := range ms {
			if m.src >= 0 && m.src != m.dst && isFP(m.v) == fp {
				pending = append(pending, m)
			}
		}
		scratch := gpScratch
		if fp {
			scratch = scratchFP
		}
		for len(pending) > 0 {
			done := false
			for i, m := range pending {
				blocked := false
				for j, o := range pending {
					if j != i && o.src == m.dst {
						blocked = true
						break
					}
				}
				if !blocked {
					e.moveReg(fp, m.dst, m.src)
					pending = append(pending[:i], pending[i+1:]...)
					done = true
					break
				}
			}
			if !done {
				d := pending[0].dst
				e.moveReg(fp, scratch, d)
				for i := range pending {
					if pending[i].src == d {
						pending[i].src = scratch
					}
				}
			}
		}
	}
	for _, m := range ms {
		switch {
		case m.src >= 0:
		case m.v.Op == tier2.OpConst && m.v.Rep == tier2.RepTagged:
			k := constTagged(m.v)
			e.h.ConstVec(m.dst, uint64(k.Kind), k.Payload)
		case m.v.Op == tier2.OpLoadConst:
			e.h.LoadConstVec(m.dst, uint16(m.v.Aux))
		case m.v.Op == tier2.OpConst:
			e.konst(m.v, m.dst)
		case m.v.Op == tier2.OpUpvalBox:
			e.h.UpvalBox(m.dst, m.slot, uint16(m.v.Aux))
		case m.remat:
			e.remat(m.v, m.dst, m.slot)
		default:
			e.loadSlot(held(m.v), m.dst, m.slot)
		}
	}
}

func (e *emitter) moveReg(fp bool, d, s int) {
	if fp {
		e.h.Move(d, s)
	} else {
		e.h.MoveI(d, s)
	}
}

// goTo emits the edge from block p into block s inline: its stores and moves, then a jump unless s
// follows.
func (e *emitter) goTo(p, s, next *tier2.Block) {
	ms, sts := e.edge(p, s)
	e.writeBack(sts)
	e.parallel(ms)
	if s != next {
		si := e.pos[s.ID]
		e.code[si].sites = append(e.code[si].sites, e.h.Jump())
	}
}

// branch sends sites to block s from block p: straight to it when the edge needs no moves, else
// through a stub.
func (e *emitter) branch(sites []int, p, s *tier2.Block) {
	ms, sts := e.edge(p, s)
	if len(ms) == 0 && len(sts) == 0 {
		si := e.pos[s.ID]
		e.code[si].sites = append(e.code[si].sites, sites...)
		return
	}
	e.stubs = append(e.stubs, stub{sites: sites, moves: ms, stores: sts, to: s})
}

// cmpSel is a compare's operator, 0..5 for < <= > >= == !=, whether it is on float64s, and whether op
// is a compare.
func cmpSel(op tier2.Op) (int, bool, bool) {
	switch {
	case op >= tier2.OpLtI32 && op <= tier2.OpNeI32:
		return int(op - tier2.OpLtI32), false, true
	case op >= tier2.OpLtF64 && op <= tier2.OpNeF64:
		return int(op - tier2.OpLtF64), true, true
	}
	return 0, false, false
}

// compare emits compare v and returns the branch sites taken when it fails.
func (e *emitter) compare(v *tier2.Value) []int {
	if x, k, ok := constEq(v); ok {
		a, aok := e.operand(x)
		if !aok {
			e.fail("a StrictEq of a value no slot holds")
			return nil
		}
		countEq(k)
		return e.h.StrictNeConst(a, k.Kind, k.Payload)
	}
	sel, fp, _ := cmpSel(v.Op)
	x := e.use(v.Args[0])
	y := e.use(v.Args[1])
	if fp {
		return e.h.CmpF(sel, x, y)
	}
	e.h.CmpI(x, y)
	return []int{e.h.BranchI(sel)}
}

// compareHolds is compare with the branch sites taken when v holds, for an int32 compare; false for
// the others.
func (e *emitter) compareHolds(v *tier2.Value) ([]int, bool) {
	sel, fp, _ := cmpSel(v.Op)
	if isConstEq(v) || fp {
		return nil, false
	}
	x := e.use(v.Args[0])
	y := e.use(v.Args[1])
	e.h.CmpI(x, y)
	return []int{e.h.BranchIHolds(sel)}, true
}

// twoWay ends block b with its two-way branch: to yes when the test holds, else to no. The test
// branches on failing (fails) to no and goes on to yes, unless no comes next and the edge to yes
// needs no moves: then it branches on holding (holds) and falls into no.
func (e *emitter) twoWay(b, yes, no, next *tier2.Block, fails func() []int, holds func() ([]int, bool)) {
	if next == no && yes != no {
		if ms, sts := e.edge(b, yes); len(ms) == 0 && len(sts) == 0 {
			if sites, ok := holds(); ok {
				branchFlips.Add(1)
				e.branch(sites, b, yes)
				e.goTo(b, no, next)
				return
			}
		}
	}
	e.branch(fails(), b, no)
	e.goTo(b, yes, next)
}

// constI32 is v's value when it is an int32 constant.
func constI32(v *tier2.Value) (int32, bool) {
	if v.Op == tier2.OpConst && v.Rep == tier2.RepInt32 {
		return int32(v.Aux), true
	}
	return 0, false
}

// fused reports whether compare v is only its block's control, directly or through a Not used
// nowhere else, so the branch tests it and it is never made a boolean.
func fused(b *tier2.Block, v *tier2.Value) bool {
	if _, _, ok := cmpSel(v.Op); !ok && !isConstEq(v) || v.Uses != 1 || v.Block != b || b.Kind != tier2.BlockIf || b.Control == nil {
		return false
	}
	c := root(b.Control)
	return c == v || c.Op == tier2.OpNot && root(c.Args[0]) == v && c.Uses == 1 && c.Block == b
}

// release gives up the registers of the values v reads that die at index j of block bi.
func (e *emitter) release(bi, j int, v *tier2.Value) {
	uses(v, func(a *tier2.Value) {
		if e.last[a.ID] == j && !e.liveOut[bi].has(int(a.ID)) {
			e.free(a)
		}
	})
}

// block emits block b, the i-th in layout order.
func (e *emitter) block(b *tier2.Block, i int) {
	bc := &e.code[i]
	if !bc.decided {
		e.decide(b, nil)
	}
	e.forget()
	for j, v := range bc.vals {
		if r := bc.entry[j]; r >= 0 {
			e.set(v, r)
		}
	}
	e.mem = append([]*tier2.Value(nil), e.memIn[i]...)
	bc.main = e.h.Len()
	end := len(b.Values)
	var fusedCmp *tier2.Value
	if c := root(b.Control); c != nil {
		switch {
		case fused(b, c):
			fusedCmp = c
		case c.Op == tier2.OpNot && fused(b, root(c.Args[0])):
			fusedCmp = root(c.Args[0])
		}
	}
	for j, v := range b.Values {
		if v == fusedCmp {
			j = end // the branch at the block's end reads its operands
		}
		uses(v, func(a *tier2.Value) { e.last[a.ID] = j })
	}
	blockUses(b, func(a *tier2.Value) { e.last[a.ID] = end })
	var next *tier2.Block
	if i+1 < len(e.order) {
		next = e.order[i+1]
	}
	for j, v := range b.Values {
		if v.Op == tier2.OpPhi || v.Op == tier2.OpCopy {
			continue
		}
		if v.PC >= 0 {
			e.mark(v)
		}
		e.value(b, i, j, v, next)
		if e.err != nil {
			return
		}
		e.release(i, j, v)
		if v.Uses == 0 && inReg(v) {
			e.free(v)
		}
	}
	switch b.Kind {
	case tier2.BlockPlain:
		e.goTo(b, b.Succs[0], next)
	case tier2.BlockIf:
		c := root(b.Control)
		switch {
		case c.Op == tier2.OpGenericTest:
			// generic emitted the template and both edges.
		case fused(b, c):
			e.twoWay(b, b.Succs[0], b.Succs[1], next, func() []int { return e.compare(c) }, func() ([]int, bool) { return e.compareHolds(c) })
		case c.Op == tier2.OpNot && fused(b, root(c.Args[0])):
			x := root(c.Args[0])
			e.twoWay(b, b.Succs[1], b.Succs[0], next, func() []int { return e.compare(x) }, func() ([]int, bool) { return e.compareHolds(x) })
		default:
			g := e.use(c)
			e.twoWay(b, b.Succs[0], b.Succs[1], next, func() []int { return []int{e.h.TestBool(g)} },
				func() ([]int, bool) { return []int{e.h.TestBoolSet(g)}, true })
		}
	case tier2.BlockReturn:
		e.ret(root(b.Control))
	case tier2.BlockDeopt:
		st := e.stores(b.State)
		if spills(st) {
			e.stubs = append(e.stubs, stub{sites: []int{e.h.Jump()}, stores: st, pc: b.State.PC, origin: -1, state: b.State})
			return
		}
		e.writeBack(st)
		if !e.toBaseline(b.State.PC) {
			e.fail("a deopt out of reach")
		}
	case tier2.BlockThrow:
	}
}

// mark records that the code from here is v's instruction's: the function's own, or, for a value of
// an inlined body, the call it was inlined for, and the body's in ranges.
func (e *emitter) mark(v *tier2.Value) {
	off, pc := int32(e.base+e.h.Len()), v.Origin()
	var in baseline.InlineRange
	if v.In != nil {
		op, _, _, _ := v.In.Instr(int(v.PC))
		in = baseline.InlineRange{Fn: int32(v.In.Ref), PC: v.PC, Op: op}
	}
	if n := len(e.pcs); n > 0 && int32(uint32(e.pcs[n-1])) == pc && in == e.lastIn {
		return
	}
	e.lastIn = in
	e.pcs = append(e.pcs, uint64(off)<<32|uint64(uint32(pc)))
	if n := len(e.ranges); n > 0 && e.ranges[n-1].Off == off {
		e.ranges = e.ranges[:n-1]
	}
	if v.In != nil {
		in.Off = off
		e.ranges = append(e.ranges, in)
	}
}

// ret returns tagged value v: into window slot 0, then to the return stub.
func (e *emitter) ret(v *tier2.Value) {
	src := v
	switch v.Op {
	case tier2.OpBoxI32, tier2.OpBoxF64, tier2.OpBoxBool:
		src = root(v.Args[0])
	}
	switch {
	case inReg(src):
		e.storeReg(0, e.use(src), held(src))
	case src.Op == tier2.OpConst:
		k := constTagged(src)
		e.h.StoreTagged(0, uint64(k.Kind), k.Payload)
	case src.Op == tier2.OpLoadConst:
		e.h.CopyConst(0, uint16(src.Aux))
	default:
		q := e.slotOf(src)
		if q < 0 {
			e.fail("a return value no slot holds")
			return
		}
		e.h.Copy(0, uint16(q))
	}
	e.h.Patch(e.h.Jump(), e.retStub-e.base)
}

var intOps = map[tier2.Op]int{tier2.OpAddI32: hotAdd, tier2.OpSubI32: hotSub, tier2.OpMulI32: hotMul,
	tier2.OpAndI32: hotAnd, tier2.OpOrI32: hotOr, tier2.OpXorI32: hotXor, tier2.OpShlI32: hotShl,
	tier2.OpSarI32: hotSar}

// value emits value v, the j-th of block b (the i-th in layout order).
func (e *emitter) value(b *tier2.Block, i, j int, v *tier2.Value, next *tier2.Block) {
	var st []store // a guard's write-back, from the registers before it
	if v.State != nil && (v.Op.IsGuard() || v.Op == tier2.OpPoll || v.Op == tier2.OpTruthy || v.Op == tier2.OpStrictEq && !isConstEq(v) ||
		v.Op == tier2.OpStoreBox) {
		st = e.stores(v.State)
		// A poll is no guard: it does not deoptimize, and Go's preemption already makes it fire.
		// Stress takes a birth's slow path instead (birth).
		if e.stressAt != 0 && v.Op != tier2.OpPoll && v.Op != tier2.OpNewObject && v.Op != tier2.OpNewInstance && v.Op != tier2.OpCheckBirth {
			// Ahead of the guard's code: its stub's write-back, without the guard's undo.
			e.stubs = append(e.stubs, stub{sites: []int{e.h.Stress(e.stressAt, e.stressEvery)}, stores: st, pc: v.State.PC,
				origin: v.Origin(), state: v.State})
		}
	}
	deoptUndo := func(sites []int, undo func()) {
		if len(sites) > 0 {
			if undo != nil {
				overflowUndos.Add(1)
			}
			e.stubs = append(e.stubs, stub{sites: sites, stores: st, pc: v.State.PC, origin: v.Origin(), state: v.State, undo: undo})
		}
	}
	deopt := func(sites []int) { deoptUndo(sites, nil) }
	switch v.Op {
	case tier2.OpConst, tier2.OpLoadConst, tier2.OpBoxI32, tier2.OpBoxF64, tier2.OpBoxBool:
		// Made where they are used or stored.
	case tier2.OpLoadReg, tier2.OpThis, tier2.OpFuncObj:
		e.memEffect(e.mem, v)
	case tier2.OpKindIs, tier2.OpIsNullish:
		mask := uint64(v.Aux)
		if v.Op == tier2.OpIsNullish {
			mask = 1<<value.KindUndefined | 1<<value.KindNull
		}
		if a := root(v.Args[0]); inVec(a) {
			x := e.use(a)
			e.release(i, j, v)
			e.h.KindInVec(e.def(v), x, mask)
			return
		}
		q := e.slotOf(root(v.Args[0]))
		if q < 0 {
			e.fail("a kind test of a value no slot holds")
			return
		}
		e.release(i, j, v)
		e.h.KindIn(e.def(v), uint16(q), mask)
	case tier2.OpNewObject, tier2.OpNewInstance, tier2.OpCheckBirth:
		e.birth(i, j, v, st)
	case tier2.OpCheckBirthShape:
		site, at := uint32(v.Aux>>8), uint32(v.Aux&0xFF)
		deopt([]int{e.h.CheckBirthShape(uint32(v.AuxV.Payload), e.birthCache+site*value.BirthSize+value.BirthShapesOff+4*at)})
	case tier2.OpVirtualObject:
		// Made by a deoptimization (virtuals).
	case tier2.OpAppendProp:
		e.appendProp(v)
	case tier2.OpCheckCallee:
		a, want := root(v.Args[0]), uint32(v.Aux)+1
		if inVec(a) {
			x := e.use(a)
			e.release(i, j, v)
			deopt(e.h.CheckCalleeVec(x, want))
			return
		}
		q := e.slotOf(a)
		if q < 0 {
			e.fail("a callee check of a value no slot holds")
			return
		}
		e.release(i, j, v)
		deopt(e.h.CheckCallee(uint16(q), want))
	case tier2.OpProvenCallee:
		// No code: a test or a check before it proved what it is (root).
	case tier2.OpIsCallee:
		x, ok := e.vecOf(v.Args[0])
		if !ok {
			return
		}
		e.release(i, j, v)
		e.h.IsCallee(e.def(v), x, uint32(v.Aux)+1)
	case tier2.OpCheckBound:
		x, ok := e.vecOf(v.Args[0])
		if !ok {
			return
		}
		e.release(i, j, v)
		deopt(e.h.CheckBound(e.def(v), x, uint32(v.Aux)+1, uint32(v.Aux>>32)))
	case tier2.OpBoundThis, tier2.OpBoundArg:
		x, ok := e.vecOf(v.Args[0])
		if !ok {
			return
		}
		e.release(i, j, v)
		if v.Op == tier2.OpBoundThis {
			e.h.BoundThis(e.def(v), x)
		} else {
			e.h.BoundArg(e.def(v), x, uint32(v.Aux))
		}
	case tier2.OpLoadAccessor:
		g := e.use(v.Args[0])
		e.release(i, j, v)
		deopt(e.h.LoadAccessor(e.def(v), g, tier2.PropKey(v.Aux), tier2.PropOwn(v.Aux), uint32(v.AuxV.Payload), v.Aux&tier2.PropSetter != 0))
	case tier2.OpUpvalBox:
		e.upvalBox(v, e.def(v))
	case tier2.OpLoadBox:
		a := root(v.Args[0])
		g := gpScratch
		if a.Op == tier2.OpUpvalBox {
			g = e.use(a)
		} else if q := e.slotOf(a); q >= 0 {
			e.h.LoadBool(g, uint16(q)) // the box's ref, its payload
		} else {
			e.fail("a box read of a box no slot holds")
			return
		}
		e.release(i, j, v)
		e.h.LoadBox(e.def(v), g)
	case tier2.OpStoreBox:
		a := root(v.Args[0])
		g := gpScratch
		if a.Op == tier2.OpUpvalBox {
			g = e.use(a)
		} else if q := e.slotOf(a); q >= 0 {
			e.h.LoadBool(g, uint16(q)) // the box's ref, its payload
		} else {
			e.fail("a box store into a box no slot holds")
			return
		}
		c := content(v.Args[1])
		if c.Op == tier2.OpConst {
			k := constTagged(c)
			e.h.StoreBoxImm(g, uint32(k.Kind), k.Payload)
			return
		}
		if !inReg(c) || inVec(c) {
			x := scratchFP
			if inVec(c) {
				x = e.use(c)
			} else if q := e.slotOf(c); q >= 0 {
				e.h.LoadVec(x, uint16(q))
			} else {
				e.fail("a box store of a value no slot holds")
				return
			}
			deopt(e.h.StoreBoxVec(g, x))
			return
		}
		x := e.use(c)
		switch held(c) {
		case heldI32:
			e.h.I32ToF64(scratchFP, x)
			e.h.StoreBoxNum(g, value.KindNumber, scratchFP, true)
		case heldF64:
			e.h.StoreBoxNum(g, value.KindNumber, x, true)
		default:
			e.h.StoreBoxNum(g, value.KindBool, x, false)
		}
	case tier2.OpStrictEq:
		if fused(b, v) {
			return
		}
		if x, k, ok := constEq(v); ok {
			a, aok := e.operand(x)
			if !aok {
				e.fail("a StrictEq of a value no slot holds")
				return
			}
			e.release(i, j, v)
			e.h.StrictEqConst(e.def(v), a, k.Kind, k.Payload)
			countEq(k)
			break
		}
		for _, x := range v.Args {
			if c := content(x); inReg(c) && !(inVec(c) && e.reg[c.ID] >= 0) && e.slotted(c, v.State) < 0 {
				e.fail("a StrictEq of a value in a register no register of its state holds")
				return
			}
		}
		a, aok := e.operand(content(v.Args[0]))
		b, bok := e.operand(content(v.Args[1]))
		if !aok || !bok {
			e.fail("a StrictEq of a value no slot holds")
			return
		}
		e.release(i, j, v)
		deopt(e.h.StrictEq(e.def(v), a, b, jitcore.IdentityKinds, jitcore.PlainKinds))
	case tier2.OpTruthy:
		if a := root(v.Args[0]); isBox(a) {
			c := content(a)
			x := e.use(c)
			e.release(i, j, v)
			e.h.TruthyNum(e.def(v), x, held(c) == heldF64)
			return
		}
		if a := root(v.Args[0]); inVec(a) {
			x := e.use(a)
			e.release(i, j, v)
			deopt([]int{e.h.TruthyVec(e.def(v), x)})
			return
		}
		q := e.slotOf(root(v.Args[0]))
		if q < 0 {
			e.fail("a ToBoolean of a value no slot holds")
			return
		}
		e.release(i, j, v)
		deopt([]int{e.h.Truthy(e.def(v), uint16(q))})
	case tier2.OpCheckPlain:
		if a := root(v.Args[0]); inVec(a) {
			x := e.use(a)
			e.release(i, j, v)
			deopt(e.h.CheckPlainVec(e.def(v), x))
			return
		}
		q := e.slotOf(root(v.Args[0]))
		if q < 0 {
			e.fail("a plain object check of a value no slot holds")
			return
		}
		e.release(i, j, v)
		deopt(e.h.CheckPlain(e.def(v), uint16(q)))
	case tier2.OpLoadField:
		g := e.use(v.Args[0])
		e.release(i, j, v)
		deopt(e.h.LoadField(e.def(v), g, tier2.PropKey(v.Aux), tier2.PropOwn(v.Aux), tier2.PropOwn2(v.Aux)))
		fieldLoads.Add(1)
	case tier2.OpLoadProto:
		g := e.use(v.Args[0])
		e.release(i, j, v)
		deopt(e.h.LoadProto(e.def(v), g, tier2.PropKey(v.Aux), tier2.PropOwn(v.Aux), uint32(v.AuxV.Payload)))
		protoLoads.Add(1)
	case tier2.OpCheckShape:
		g := e.use(v.Args[0])
		e.release(i, j, v)
		deopt([]int{e.h.CheckShape(g, uint32(v.AuxV.Payload))})
		shapeChecks.Add(1)
	case tier2.OpLoadSlot:
		g := e.use(v.Args[0])
		e.release(i, j, v)
		e.h.LoadSlot(e.def(v), g, int(v.Aux))
		slotLoads.Add(1)
	case tier2.OpLoadGlobal:
		deopt(e.h.LoadGlobal(e.def(v), e.globalCache(), int(v.Aux)))
		globalLoads.Add(1)
	case tier2.OpCheckIntrinsic:
		o, ok := e.ref(v.Args[0])
		if !ok {
			e.fail("a builtin check of a value no slot holds")
			return
		}
		e.release(i, j, v)
		deopt(e.h.CheckIntrinsic(o, uint32(v.AuxV.Payload), uint32(v.Aux), uint32(v.Aux>>32), uint32(v.AuxV.Payload>>32)))
		builtinChecks.Add(1)
	case tier2.OpLoadLength:
		o, ok := e.ref(v.Args[0])
		if !ok {
			e.fail("a length of a value no slot holds")
			return
		}
		e.release(i, j, v)
		deopt(e.h.LoadLength(e.def(v), o))
		lengthLoads.Add(1)
	case tier2.OpLoadElem:
		o, ok := e.ref(v.Args[0])
		if !ok {
			e.fail("an element of a value no slot holds")
			return
		}
		x := e.use(v.Args[1])
		e.release(i, j, v)
		deopt(e.h.LoadElem(e.def(v), o, x))
		elemLoads.Add(1)
	case tier2.OpStoreElem:
		o, ok := e.ref(v.Args[0])
		if !ok {
			e.fail("an element store into a value no slot holds")
			return
		}
		x := e.use(v.Args[1])
		val, ok := e.boxed(content(v.Args[2]))
		if !ok {
			e.fail("an element store of a value no slot holds")
			return
		}
		e.release(i, j, v)
		deopt(e.h.StoreElem(o, x, val))
		elemStores.Add(1)
	case tier2.OpAbsF64, tier2.OpFloorF64, tier2.OpCeilF64, tier2.OpTruncF64, tier2.OpRoundF64, tier2.OpSqrtF64,
		tier2.OpPowHalfF64:
		x := e.use(v.Args[0])
		e.release(i, j, v)
		e.math1(v.Op, e.def(v), x)
		mathOps.Add(1)
	case tier2.OpMinF64, tier2.OpMaxF64:
		x := e.use(v.Args[0])
		y := e.use(v.Args[1])
		e.release(i, j, v)
		e.h.MinMax(e.def(v), x, y, v.Op == tier2.OpMaxF64)
		mathOps.Add(1)
	case tier2.OpImulI32:
		x := e.use(v.Args[0])
		y := e.use(v.Args[1])
		e.release(i, j, v)
		e.h.Imul(e.def(v), x, y)
		mathOps.Add(1)
	case tier2.OpStoreField, tier2.OpStoreSlot:
		g := e.use(v.Args[0])
		own := tier2.PropOwn(v.Aux)
		c := content(v.Args[1])
		var x int
		switch {
		case c.Op == tier2.OpConst:
		case inVec(c) || isGP(c) || c.Rep == tier2.RepFloat64:
			x = e.use(c)
		default:
			q := e.slotOf(c)
			if q < 0 {
				e.fail("a field store of a value no slot holds")
				return
			}
			x = scratchFP
			e.h.LoadVec(x, uint16(q))
		}
		var fails []int
		if v.Op == tier2.OpStoreSlot {
			fails = []int{e.h.StoreSlotCheck(g, own)}
		} else {
			fails = e.h.StoreFieldCheck(g, tier2.PropKey(v.Aux), own)
		}
		switch {
		case c.Op == tier2.OpConst:
			k := constTagged(c)
			e.h.StoreFieldImm(own, uint32(k.Kind), k.Payload)
		case !isGP(c) && c.Rep != tier2.RepFloat64:
			fails = append(fails, e.h.StoreFieldVec(own, x)...)
		case held(c) == heldI32:
			e.h.I32ToF64(scratchFP, x)
			e.h.StoreFieldNum(own, value.KindNumber, scratchFP, true)
		case held(c) == heldF64:
			e.h.StoreFieldNum(own, value.KindNumber, x, true)
		default:
			e.h.StoreFieldNum(own, value.KindBool, x, false)
		}
		deopt(fails)
		fieldStores.Add(1)
	case tier2.OpCheckInit:
		if a := root(v.Args[0]); !inVec(a) {
			q := e.slotOf(a)
			if q < 0 {
				e.fail("a dead-zone check of a value no slot holds")
				return
			}
			e.release(i, j, v)
			d := e.def(v)
			e.h.LoadVec(d, uint16(q))
			deopt([]int{e.h.CheckInit(d)})
			return
		}
		x := e.use(v.Args[0])
		site := e.h.CheckInit(x)
		deopt([]int{site})
		e.release(i, j, v)
		e.h.Move(e.def(v), x)
	case tier2.OpCheckI32, tier2.OpCheckF64, tier2.OpCheckBool:
		if a := root(v.Args[0]); inVec(a) {
			x := e.use(a)
			e.release(i, j, v)
			d := e.def(v)
			switch v.Op {
			case tier2.OpCheckI32:
				deopt(e.h.CheckI32Vec(d, x))
			case tier2.OpCheckF64:
				deopt([]int{e.h.CheckF64Vec(d, x)})
			default:
				deopt([]int{e.h.CheckBoolVec(d, x)})
			}
			return
		}
		q := e.slotOf(root(v.Args[0]))
		if q < 0 {
			e.fail("a check of a value no slot holds")
			return
		}
		e.release(i, j, v)
		d := e.def(v)
		var sites []int
		switch v.Op {
		case tier2.OpCheckI32:
			sites = e.h.CheckI32(d, uint16(q))
		case tier2.OpCheckF64:
			sites = []int{e.h.GuardNum(uint16(q))}
			e.h.LoadNum(d, uint16(q))
		default:
			sites = []int{e.h.CheckBool(d, uint16(q))}
		}
		deopt(sites)
	case tier2.OpF64CheckI32:
		x := e.use(v.Args[0])
		deopt(e.h.F64CheckI32(e.def(v), x))
	case tier2.OpAddI32, tier2.OpSubI32, tier2.OpMulI32, tier2.OpAndI32, tier2.OpOrI32, tier2.OpXorI32,
		tier2.OpShlI32, tier2.OpSarI32:
		op := intOps[v.Op]
		a, c := root(v.Args[0]), root(v.Args[1])
		if _, ok := constI32(a); ok && op != hotSub && op != hotShl && op != hotSar {
			a, c = c, a
		}
		x := e.use(a)
		if k, ok := constI32(c); ok && e.h.IntImm(op, k) {
			if v.State != nil {
				st = e.stores(v.State) // the operands' registers, before they are given up
			}
			e.release(i, j, v)
			d := e.defAt(v, x)
			sites := e.h.IntOpImm(op, d, x, k)
			if d == x {
				deoptUndo(sites, func() { e.h.IntUndoImm(op, d, k) })
			} else {
				deopt(sites)
			}
			break
		}
		y := e.use(c)
		if v.State != nil {
			st = e.stores(v.State)
		}
		e.release(i, j, v)
		d := e.defAt(v, x)
		switch {
		case op == hotMul && (d == x || d == y), op <= hotSub && x == y && d == x, op == hotSub && d == y:
			deopt(e.h.IntOp(op, d, x, y)) // through the scratch register
		case d == x || d == y:
			o := y
			if d != x {
				o = x
			}
			deoptUndo(e.h.IntOpTo(op, d, x, y), func() { e.h.IntUndo(op, d, o) })
		default:
			deopt(e.h.IntOpTo(op, d, x, y))
		}
	case tier2.OpModI32:
		x := e.use(v.Args[0])
		y := e.use(v.Args[1])
		st = e.stores(v.State)
		e.release(i, j, v)
		deopt(e.h.ModI32(e.def(v), x, y))
	case tier2.OpNegI32:
		x := e.use(v.Args[0])
		st = e.stores(v.State)
		e.release(i, j, v)
		deopt(e.h.NegI(e.def(v), x))
	case tier2.OpNotI32:
		x := e.use(v.Args[0])
		e.release(i, j, v)
		e.h.NotI(e.def(v), x)
	case tier2.OpAddF64, tier2.OpSubF64, tier2.OpMulF64, tier2.OpDivF64:
		x := e.use(v.Args[0])
		y := e.use(v.Args[1])
		e.release(i, j, v)
		d := e.def(v)
		e.h.Arith(int(v.Op-tier2.OpAddF64), d, x, y)
		e.h.Canon(d)
	case tier2.OpI32ToF64:
		x := e.use(v.Args[0])
		e.release(i, j, v)
		e.h.I32ToF64(e.def(v), x)
	case tier2.OpNegF64:
		x := e.use(v.Args[0])
		e.release(i, j, v)
		e.h.NegF(e.def(v), x)
	case tier2.OpShrUF64:
		x := e.use(v.Args[0])
		y := e.use(v.Args[1])
		e.release(i, j, v)
		e.h.ShrU(e.def(v), x, y)
	case tier2.OpNot:
		if root(b.Control) == v && fused(b, root(v.Args[0])) {
			return // the branch tests the compare
		}
		x := e.use(v.Args[0])
		e.release(i, j, v)
		e.h.XorBool(e.def(v), x)
	case tier2.OpGeneric, tier2.OpGenericTest:
		e.generic(b, v, next)
	case tier2.OpReload:
		// framed loads it.
	case tier2.OpPoll:
		// No guard failed: a poll that fires (Go preempting) is no deopt to count, or a long loop's
		// preemptions would compile it again and again. In an inlined body it leaves through its
		// frames (deoptExit), and the baseline code of the callee goes on with the loop.
		e.stubs = append(e.stubs, stub{sites: []int{e.h.BackEdge()}, stores: st, pc: v.State.PC, origin: -1, poll: true, state: v.State})
		if b.Kind == tier2.BlockPlain && e.pos[b.Succs[0].ID] <= i && v.State.Outer == nil {
			e.polls = append(e.polls, osrAt{pc: int(v.State.PC), header: b.Succs[0], state: v.State})
		}
	default:
		sel, fp, ok := cmpSel(v.Op)
		if !ok {
			e.fail(v.Op.String())
			return
		}
		if fused(b, v) {
			return
		}
		x := e.use(v.Args[0])
		y := e.use(v.Args[1])
		if fp {
			sites := e.h.CmpF(sel, x, y)
			e.release(i, j, v)
			e.h.SetBool(e.def(v), sites)
			return
		}
		e.h.CmpI(x, y)
		e.release(i, j, v)
		e.h.SetI(sel, e.def(v))
	}
}

// osrEntries emits, for each loop back edge, where an activation stopped at its jump instruction
// with its frame in its slots (on baseline code) continues on the body: at the loop's header. Only
// the registers live at the jump (its Poll's frame state) hold known values there, and baseline code
// may have changed what the IR takes for a constant (a catch block, which runs on baseline code,
// assigning a variable the IR never sees assigned). So the entry checks that every register the IR
// holds a constant in still holds it, loads the header's entry registers, and checks every number it
// relies on to have its representation (baseline code may have left a double where tier 2 holds an
// int32), and the shapes of the checks hoisted out of the loop (Block.Rechecks), which baseline code
// may have changed: a check that fails goes back to the baseline code of the jump. Then it makes the
// slots hold what the header's code expects of them (copies from the live registers' slots). A
// header that expects a value the jump's live registers do not hold has no entry.
func (e *emitter) osrEntries() {
	for _, p := range e.polls {
		hi := e.pos[p.header.ID]
		bc := &e.code[hi]
		have := map[*tier2.Value]int{}
		for r, x := range p.state.Regs {
			if x != nil {
				if c := content(x); have[c] == 0 {
					have[c] = r + 1
				}
			}
		}
		var at func(*tier2.Value) int
		at = func(v *tier2.Value) int {
			if v.Op == tier2.OpPhi && v.Block == p.header {
				return int(v.Aux) // its register holds the back edge's input there
			}
			if have[v] == 0 {
				switch v.Op {
				case tier2.OpCheckPlain, tier2.OpCheckI32, tier2.OpCheckF64, tier2.OpCheckBool:
					return at(content(v.Args[0])) // checked again from its argument's slot
				case tier2.OpThis:
					return e.nregs + 1
				}
			}
			return have[v] - 1
		}
		// A register the IR holds a constant in is never read again: the slot must hold it.
		type known struct {
			r uint16
			k value.Value
		}
		var consts []known
		for r, x := range p.state.Regs {
			if x == nil {
				continue
			}
			switch c := content(x); c.Op {
			case tier2.OpConst:
				consts = append(consts, known{uint16(r), constTagged(c)})
			case tier2.OpLoadConst:
				consts = append(consts, known{r: 0xFFFF})
			}
		}
		var copies []store
		type check struct {
			v         *tier2.Value
			slot, reg int
			again     bool // a test made again from its argument's slot, not loaded
		}
		var checks []check
		ok := true
		for _, c := range consts {
			ok = ok && c.r != 0xFFFF
		}
		for q, v := range e.memIn[hi] {
			if v == nil || q >= e.nregs {
				continue
			}
			src := at(v)
			if src < 0 {
				// A constant in a dead register, say the undefined this of an inlined call, whose
				// deoptimization reads it there.
				if v.Op == tier2.OpConst && (q >= len(p.state.Regs) || p.state.Regs[q] == nil) {
					copies = append(copies, store{r: uint16(q), reg: -1, from: -1, pool: -1, k: constTagged(v)})
					continue
				}
				// Nothing from the header on reads it, say an array an element was loaded from before
				// the loop: the slot is free to hold anything.
				if v.Op != tier2.OpConst && !e.liveIn[hi].has(int(v.ID)) {
					continue
				}
				ok = false
				break
			}
			if src != q {
				copies = append(copies, store{r: uint16(q), reg: -1, from: src, pool: -1})
			}
			if inReg(v) {
				checks = append(checks, check{v: v, slot: src, reg: -1})
			}
		}
		for j, v := range bc.vals {
			if !ok {
				break
			}
			q, again := at(v), false
			// A test hoisted above the loop that no live register holds, say an array's nullish check:
			// without it the loop has no entry, and a preempted activation stays on baseline code.
			if q < 0 && (v.Op == tier2.OpTruthy || v.Op == tier2.OpKindIs || v.Op == tier2.OpIsNullish) {
				q, again = at(content(v.Args[0])), true
			}
			if v.Op == tier2.OpUpvalBox {
				q = e.nregs + 2 // made again from the running function
				if root(v.Args[0]).Op != tier2.OpFuncObj {
					ok = false // a checked callee's: nothing here checks the callee again
				}
			}
			if q < 0 || q >= e.nregs+3 {
				ok = false
				break
			}
			checks = append(checks, check{v, q, bc.entry[j], again})
		}
		type shape struct {
			slot uint16
			at   uint32
			pc   int32
		}
		var shapes []shape
		for _, s := range p.header.Rechecks {
			q := at(root(s.Args[0]))
			if q < 0 || q >= e.nregs+3 {
				ok = false
				break
			}
			shapes = append(shapes, shape{uint16(q), uint32(s.AuxV.Payload), s.Origin()})
		}
		if !ok {
			continue
		}
		start := e.h.Len()
		// The checks of values some instruction made ask for a compile with it generic when they fail;
		// the others park the loop.
		var parks []int
		failed := func(sites []int, made []int32) {
			if len(made) == 0 {
				parks = append(parks, sites...)
				return
			}
			e.stubs = append(e.stubs, stub{sites: sites, pc: p.pc, origin: -1, generic: made})
		}
		for _, c := range consts {
			failed(e.h.SlotIs(c.r, uint64(c.k.Kind), c.k.Payload), nil)
		}
		for _, s := range shapes {
			failed(append(e.h.CheckPlain(gpScratch, s.slot), e.h.CheckShape(gpScratch, s.at)), []int32{s.pc})
		}
		for _, c := range checks {
			r := c.reg
			if c.again {
				if r >= 0 {
					e.remat(c.v, r, uint16(c.slot))
				}
				continue
			}
			switch held(c.v) {
			case heldVec:
				if r >= 0 {
					e.h.LoadVec(r, uint16(c.slot))
				}
			case heldBoxRef:
				if r >= 0 {
					e.h.UpvalBox(r, uint16(c.slot), uint16(c.v.Aux))
				}
			case heldObjRef:
				if r < 0 {
					r = gpScratch
				}
				failed(e.h.CheckPlain(r, uint16(c.slot)), makers(c.v))
			case heldI32:
				if r < 0 {
					r = gpScratch
				}
				failed(e.h.CheckI32(r, uint16(c.slot)), makers(c.v))
			case heldF64:
				failed([]int{e.h.GuardNum(uint16(c.slot))}, makers(c.v))
				if r >= 0 {
					e.h.LoadNum(r, uint16(c.slot))
				}
			default:
				if r < 0 {
					r = gpScratch
				}
				failed([]int{e.h.CheckBool(r, uint16(c.slot))}, makers(c.v))
			}
		}
		// Last: the checks read the slots as the jump left them, and a failing one goes back to
		// baseline code with them so. A copy may overwrite a slot a check reads, that of a register
		// live at the jump which the header expects to hold another value.
		e.writeBack(copies)
		bc.sites = append(bc.sites, e.h.Jump())
		e.pcs = append(e.pcs, uint64(e.base+start)<<32|uint64(uint32(p.pc)))
		if len(parks) > 0 {
			e.stubs = append(e.stubs, stub{sites: parks, pc: p.pc, park: true, origin: -1})
		}
		if e.osr == nil {
			e.osr = make([]int32, len(e.offsets)-1)
			for i := range e.osr {
				e.osr[i] = -1
			}
		}
		e.osr[p.pc] = int32(e.base + start)
	}
}

// makers is the instructions that made what v holds: v's, or through copies, boxes and phis its
// inputs'. Constants are made by none.
func makers(v *tier2.Value) []int32 {
	var pcs []int32
	seen := map[*tier2.Value]bool{}
	var walk func(*tier2.Value)
	walk = func(v *tier2.Value) {
		v = content(v)
		if seen[v] {
			return
		}
		seen[v] = true
		switch v.Op {
		case tier2.OpPhi:
			for _, a := range v.Args {
				walk(a)
			}
		case tier2.OpConst, tier2.OpLoadConst:
		default:
			if pc := v.Origin(); pc >= 0 && !slices.Contains(pcs, pc) {
				pcs = append(pcs, pc)
			}
		}
	}
	walk(v)
	return pcs
}

// generic emits v, an OpGeneric or OpGenericTest, as its instruction's baseline template: its frame
// state written back first, a safe point. An OpGenericTest ends its block: the template's jump is the
// block's true edge and its fall-through the false one.
func (e *emitter) generic(b *tier2.Block, v *tier2.Value, next *tier2.Block) {
	if v.State.Outer != nil {
		e.framed(b, v)
		return
	}
	e.safePoint(v.State)
	e.forget()
	pc := int(v.Aux)
	fn := e.art.Funcs[e.fi]
	op, _, _, _ := bytecode.DecodeAt(e.art.Code, int(fn.Entry)+pc*bytecode.InstrSize)
	at := e.h.Len()
	t, ok := e.k.InstrTemplate(e.art, e.fi, e.self, pc, e.base+at, e.covered)
	if !ok {
		t = baseline.HandoffTemplate()
	}
	e.h.Append(t.Code)
	after := e.h.Len()
	for _, x := range t.Exits {
		e.h.PatchHandoff(at+x, uint32(pc), int32(e.base+after), op == bytecode.OpCall)
	}
	e.memEffect(e.mem, v)
	var jumped []int
	for _, ed := range t.Edges {
		switch ed.Kind {
		case edgeToNext:
			e.h.PatchTemplateEdge(at+ed.Off, after)
		case edgeToTarget:
			if v.Op != tier2.OpGenericTest {
				e.fail("a generic op that jumps")
				return
			}
			jumped = append(jumped, at+ed.Off)
		case edgeToReturn:
			e.h.PatchTemplateEdge(at+ed.Off, e.retStub-e.base)
		case edgeSite:
			e.h.PatchSite(at+ed.Off, uint32(e.base+at+t.Resume))
		}
	}
	if v.Op == tier2.OpGenericTest {
		if len(jumped) > 0 {
			e.branch(jumped, b, b.Succs[0])
		}
		e.goTo(b, b.Succs[1], next)
	}
}
