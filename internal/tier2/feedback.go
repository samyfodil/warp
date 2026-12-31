package tier2

import (
	"math"

	"github.com/samyfodil/warp/internal/value"
)

// KindSet is the set of value kinds a site's operand held, as the baseline tier records it.
type KindSet uint8

const (
	SeenInt32   KindSet = 1 << iota // a Number holding an int32 (not -0)
	SeenDouble                      // any other Number
	SeenString                      // a string
	SeenBool                        // a boolean
	SeenNullish                     // undefined or null
	SeenObject                      // an object or a function
	SeenOther                       // anything else (symbol, bigint, the internal kinds)
)

// Int32Only reports whether every operand seen was an int32.
func (k KindSet) Int32Only() bool { return k == SeenInt32 }

// NumberOnly reports whether every operand seen was a Number.
func (k KindSet) NumberOnly() bool { return k != 0 && k&^(SeenInt32|SeenDouble) == 0 }

// KindOf is the KindSet bit of v.
func KindOf(v value.Value) KindSet {
	switch v.Kind {
	case value.KindNumber:
		f := math.Float64frombits(v.Payload)
		if i := int32(f); float64(i) == f && (i != 0 || !math.Signbit(f)) {
			return SeenInt32
		}
		return SeenDouble
	case value.KindSmi:
		return SeenInt32
	case value.KindString:
		return SeenString
	case value.KindBool:
		return SeenBool
	case value.KindUndefined, value.KindNull:
		return SeenNullish
	case value.KindObject, value.KindFunction:
		return SeenObject
	}
	return SeenOther
}

// Feedback is what the baseline tier observed at a function's sites, by instruction index.
type Feedback interface {
	// Operands is the kinds instruction ip of fn's register operands held: B and C for a binary
	// op, a compare or a fused compare-and-jump, B for a unary op (and A's for an increment). Zero
	// means the site never ran. A site whose int32 arithmetic overflowed (its int32 op deopted)
	// should report SeenDouble, or its rebuild deopts again.
	Operands(fn *Fn, ip int) (b, c KindSet)
	// Callee is the one JS function (by its code: any closure of it) call instruction ip of fn
	// called, when it called only one.
	Callee(fn *Fn, ip int) (callee *Fn, ok bool)
}

// PropFeedback is Feedback that also has what property reads found: a Feedback the builder reads
// it from when it is one.
type PropFeedback interface {
	// Prop is the direct entries plain receivers of property read ip of fn held its name at, the
	// last one own and the one before own2 (-1 for none). ok is false when the site has no such
	// feedback: it never read a plain receiver's own property.
	Prop(fn *Fn, ip int) (own, own2 int, ok bool)
	// Proto is, for property read ip of fn whose plain receivers all had one shape and found the name
	// in their prototype's own entries, the arena ref of a shape word holding that shape (OpLoadProto)
	// and the prototype's direct entry the name was at. ok is false for any other site.
	Proto(fn *Fn, ip int) (at uint32, own int, ok bool)
	// Shaped is, for property access ip of fn whose receivers all had one shape and held the name in
	// a direct entry, the arena ref of a shape word holding that shape (OpCheckShape), the shape, and
	// the entry. ok is false for any other site.
	Shaped(fn *Fn, ip int) (at, shape uint32, own int, ok bool)
	// ShapeOwn is the direct entry an object of shape, one of the shapes Shaped gives, holds property
	// access ip's name at as a data property in place (for a write, a writable one). ok is false when
	// the shape has no such entry or is not known.
	ShapeOwn(fn *Fn, ip int, shape uint32, write bool) (own int, ok bool)
}

// ElemFeedback is Feedback that also has what receivers length and element accesses saw.
type ElemFeedback interface {
	// Length reports whether property read ip of fn, of "length", read arrays and strings only.
	Length(fn *Fn, ip int) bool
	// Dense reports whether element access ip of fn saw dense arrays only.
	Dense(fn *Fn, ip int) bool
}

// BuiltinFeedback is Feedback that knows the globals and builtins of the module compiled.
type BuiltinFeedback interface {
	// Global reports whether the free global named by the module's const k reads from the global box
	// cache, with no code run.
	Global(k int) bool
	// Builtin is the builtin function property name of the builtin holder ("Math", "floor"); ok
	// false when the realm's is not known.
	Builtin(holder, name string) (Builtin, bool)
}

// Builtin is a builtin function Fn, the value of the data property named Key in the builtin object
// Holder's entry at arena ref At.
type Builtin struct{ Holder, At, Key, Fn uint32 }

// IntrinsicAux is an OpCheckIntrinsic's Aux and AuxV.
func IntrinsicAux(b Builtin) (int64, value.Value) {
	return int64(uint64(b.At) | uint64(b.Key)<<32), value.Value{Payload: uint64(b.Holder) | uint64(b.Fn)<<32}
}

// SiteFeedback is Feedback from per-site records, as a backend gathers them from the runtime's
// snapshot: operand kinds and single callees by function and instruction. A callee is named by
// its flat function id and resolved in the artifact of the function that calls it.
type SiteFeedback struct {
	ops     map[siteKey][2]KindSet
	callees map[siteKey]*Fn
	props   map[siteKey][2]int
}

// NewSiteFeedback is an empty SiteFeedback.
func NewSiteFeedback() *SiteFeedback {
	return &SiteFeedback{ops: map[siteKey][2]KindSet{}, callees: map[siteKey]*Fn{}, props: map[siteKey][2]int{}}
}

// SetProp records the direct entries property read ip of fn found its name at (PropFeedback.Prop).
func (s *SiteFeedback) SetProp(fn *Fn, ip int, own, own2 int) {
	s.props[siteKey{fn.Proto, ip}] = [2]int{own, own2}
}

func (s *SiteFeedback) Prop(fn *Fn, ip int) (int, int, bool) {
	p, ok := s.props[siteKey{fn.Proto, ip}]
	return p[0], p[1], ok
}

// SetOperands records instruction ip of fn's operand kinds.
func (s *SiteFeedback) SetOperands(fn *Fn, ip int, b, c KindSet) {
	s.ops[siteKey{fn.Proto, ip}] = [2]KindSet{b, c}
}

// SetCallee records that call instruction ip of fn called only the JS function with flat id
// callee. fnBase is the flat id of fn's module's function 0 (Tier2Request.Self - Fi); a callee of
// another module is not recorded.
func (s *SiteFeedback) SetCallee(fn *Fn, ip int, fnBase, callee uint32) {
	idx := int(callee) - int(fnBase)
	if idx < 0 || idx >= len(fn.Art.Funcs) {
		return
	}
	s.callees[siteKey{fn.Proto, ip}] = &Fn{Art: fn.Art, Idx: idx, Ref: callee, Proto: &fn.Art.Funcs[idx]}
}

func (s *SiteFeedback) Operands(fn *Fn, ip int) (KindSet, KindSet) {
	k := s.ops[siteKey{fn.Proto, ip}]
	return k[0], k[1]
}

func (s *SiteFeedback) Callee(fn *Fn, ip int) (*Fn, bool) {
	c, ok := s.callees[siteKey{fn.Proto, ip}]
	return c, ok
}

// CallFeedback is Feedback that also has what call sites that called more than one function alone
// called.
type CallFeedback interface {
	// Targets is what call instruction ip of fn called, when it called two JS functions or bound
	// functions of one.
	Targets(fn *Fn, ip int) (CallTargets, bool)
}

// CallTargets are the two functions A and B a call site called, or, with Bound, the one function
// A whose bound functions of BoundArgs bound arguments it called. A function the compile may not
// inline is nil.
type CallTargets struct {
	A, B      *Fn
	Bound     bool
	BoundArgs int
}

// AccessorFeedback is Feedback that also has the accessors property accesses found.
type AccessorFeedback interface {
	// Accessor is, for property access ip of fn whose receivers all had one shape and found the name
	// an accessor of their prototype, the ref of the shape word of a way as Proto gives it, the
	// prototype's entry, and the getter, a write's setter: nil when it may not be inlined. ok is
	// false for any other site.
	Accessor(fn *Fn, ip int) (at uint32, own int, target *Fn, ok bool)
}
