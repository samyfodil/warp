//go:build arm64 || amd64

package hot

import (
	"sync/atomic"

	"github.com/samyfodil/warp/internal/baseline"
	"github.com/samyfodil/warp/internal/tier2"
)

// Global is tier2.BuiltinFeedback's: the request's snapshot of the free globals.
func (u *unitFeedback) Global(k int) bool { return u.globals[k] }

// rounds is the builtins whose code needs HotRounds.
var rounds = map[string]bool{"floor": true, "ceil": true, "trunc": true, "round": true}

// Builtin is tier2.BuiltinFeedback's: the request's snapshot of the builtins.
func (u *unitFeedback) Builtin(holder, name string) (tier2.Builtin, bool) {
	if rounds[name] && !hotRounds() {
		return tier2.Builtin{}, false
	}
	b, ok := u.builtins[holder+"."+name]
	return tier2.Builtin(b), ok
}

func (u *unitFeedback) recv(fn *tier2.Fn, ip int) uint32 {
	if s := u.sites[fn.Proto].Site(int32(ip)); s != nil {
		return s.Recv
	}
	return 0
}

// Length is tier2.ElemFeedback's: the property read saw no plain object.
func (u *unitFeedback) Length(fn *tier2.Fn, ip int) bool { return u.recv(fn, ip) == baseline.RecvOther }

// Dense is tier2.ElemFeedback's.
func (u *unitFeedback) Dense(fn *tier2.Fn, ip int) bool { return u.recv(fn, ip) == baseline.RecvDense }

// Counters of what compiles emitted, for tests: guarded global reads, builtin checks, length and
// element reads, element writes and Math ops.
var globalLoads, builtinChecks, lengthLoads, elemLoads, elemStores, mathOps atomic.Uint64

// GlobalLoadsForTest, BuiltinChecksForTest, LengthLoadsForTest, ElemLoadsForTest, ElemStoresForTest
// and MathOpsForTest are those counts.
func GlobalLoadsForTest() uint64   { return globalLoads.Load() }
func BuiltinChecksForTest() uint64 { return builtinChecks.Load() }
func LengthLoadsForTest() uint64   { return lengthLoads.Load() }
func ElemLoadsForTest() uint64     { return elemLoads.Load() }
func ElemStoresForTest() uint64    { return elemStores.Load() }
func MathOpsForTest() uint64       { return mathOps.Load() }

func (e *emitter) globalCache() uint32 { return uint32(e.art.GlobalCacheConst()) }

// behind is the value a tagged operand holds: v past its copies and the checks that leave it the
// same value.
func behind(v *tier2.Value) *tier2.Value {
	v = root(v)
	for v.Op == tier2.OpCheckPlain {
		v = root(v.Args[0])
	}
	return v
}

// ref is tagged operand v of a guard: in its FP register, else in the slot holding it.
func (e *emitter) ref(v *tier2.Value) (hotOperand, bool) {
	a := behind(v)
	if inVec(a) {
		return hotOperand{Vec: true, Reg: e.use(a)}, true
	}
	q := e.slotOf(a)
	return hotOperand{At: uint16(q)}, q >= 0
}

// boxed is value c whole in an FP register: its own, else scratchFP2 made from it. It uses the
// registers c is in before it writes the scratch ones.
func (e *emitter) boxed(c *tier2.Value) (int, bool) {
	switch {
	case c.Op == tier2.OpConst:
		k := constTagged(c)
		e.h.Tagged(scratchFP2, uint64(k.Kind), k.Payload)
	case c.Op == tier2.OpLoadConst:
		e.h.LoadPool(scratchFP2, uint16(c.Aux))
	case inVec(c):
		return e.use(c), true
	case isGP(c) && held(c) == heldI32:
		x := e.use(c)
		e.h.I32ToF64(scratchFP, x)
		e.h.Number(scratchFP2, scratchFP)
	case c.Rep == tier2.RepFloat64:
		x := e.use(c)
		e.h.Number(scratchFP2, x)
	case c.Rep == tier2.RepBool:
		e.h.Bool(scratchFP2, e.use(c))
	default:
		q := e.slotOf(behind(c))
		if q < 0 {
			return 0, false
		}
		e.h.LoadVec(scratchFP2, uint16(q))
	}
	return scratchFP2, true
}

// math1 is d = the one-operand Math op of x.
func (e *emitter) math1(op tier2.Op, d, x int) {
	switch op {
	case tier2.OpAbsF64:
		e.h.Abs(d, x)
	case tier2.OpFloorF64:
		e.h.Floor(d, x)
	case tier2.OpCeilF64:
		e.h.Ceil(d, x)
	case tier2.OpTruncF64:
		e.h.Trunc(d, x)
	case tier2.OpRoundF64:
		e.h.Round(d, x)
	case tier2.OpSqrtF64:
		e.h.Sqrt(d, x)
	default:
		e.h.PowHalf(d, x)
	}
}
