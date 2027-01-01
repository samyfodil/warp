package tier2

import (
	"maps"
	"slices"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/value"
)

// MaxVirtualWords bounds, over a function's virtual objects, their prototypes and fields together:
// what a deoptimization's cell for them holds.
const MaxVirtualWords = 63

// A vobj is what a virtual object is at one point: the layout it has (an index of its site's Appends,
// -1 for none), its fields in entry order and the ways its shape has been checked against since the
// last append. Never written in place.
type vobj struct {
	at      int
	fields  []*Value
	checked []uint64
}

// vstate is the virtual objects at a point, by birth; nil for one that differs between the ways
// there.
type vstate map[*Value]*vobj

// escaper is the pass's state: the births still taken to be virtual.
type escaper struct {
	f     *Func
	cands map[*Value]bool
}

// escape makes each object born inline that only this function's field reads and writes, shape checks,
// prototype reads and frame states see be no object (docs/92 §4.7): its birth becomes OpCheckBirth,
// which checks what the birth would and is the prototype, its fields are the values written, and a
// frame state holds it as an OpVirtualObject of the fields it has there, which a deoptimization makes
// it from. Anything else that sees the object keeps it: a safe point's frame, a phi (so no object is
// carried round a loop), a return, a call, a store of it.
func escape(f *Func) {
	e := &escaper{f: f, cands: map[*Value]bool{}}
	var births []*Value
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if v.Op == OpNewObject || v.Op == OpNewInstance {
				e.cands[v] = true
				births = append(births, v)
			}
		}
	}
	if len(births) == 0 {
		return
	}
	e.uses()
	e.walk(false)
	words := 0
	for _, v := range births {
		if !e.cands[v] {
			continue
		}
		if words += 1 + len(f.Births[v.Aux].Appends); words > MaxVirtualWords {
			delete(e.cands, v)
		}
	}
	if len(e.cands) == 0 {
		return
	}
	e.walk(true)
	for v := range e.cands {
		v.Op = OpCheckBirth
	}
	f.Virtual = len(e.cands)
	virtuals.Add(uint64(f.Virtual))
	cleanup(f)
}

// identity makes v a constant when what it asks of a virtual object is known: no value but itself is
// the object (nothing holds one that escaped), and it is an object.
func (e *escaper) identity(v *Value) {
	var holds bool
	switch v.Op {
	case OpStrictEq:
		a, b := e.obj(v.Args[0]), e.obj(v.Args[1])
		if a == nil && b == nil {
			return
		}
		holds = a == b
	case OpIsNullish, OpTruthy, OpKindIs:
		if e.obj(v.Args[0]) == nil {
			return
		}
		holds = v.Op == OpTruthy || v.Op == OpKindIs && v.Aux&(1<<value.KindObject) != 0
	default:
		return
	}
	v.Op, v.Args, v.Aux, v.State = OpConst, nil, 0, nil
	if holds {
		v.Aux = 1
	}
}

// obj is the candidate a is, through copies and the checks that hand it on, nil for none.
func (e *escaper) obj(a *Value) *Value {
	for a.Op == OpCopy || a.Op == OpCheckPlain || a.Op == OpCheckInit {
		a = a.Args[0]
	}
	if e.cands[a] {
		return a
	}
	return nil
}

// keep takes the candidate a is, if any, for an object that must be made.
func (e *escaper) keep(a *Value) {
	if a != nil {
		if o := e.obj(a); o != nil {
			delete(e.cands, o)
		}
	}
}

// inState calls use for each value frame state s holds, its callers' states included.
func inState(s *FrameState, use func(*Value)) {
	for ; s != nil; s = s.Outer {
		for _, r := range s.Regs {
			if r != nil {
				use(r)
			}
		}
		if s.This != nil {
			use(s.This)
		}
		if s.Callee != nil {
			use(s.Callee)
		}
	}
}

// uses keeps every object something sees that cannot stand for a virtual one.
func (e *escaper) uses() {
	for _, b := range e.f.Blocks {
		for _, v := range b.Values {
			for i, a := range v.Args {
				switch v.Op {
				case OpCopy, OpCheckPlain, OpCheckInit, OpStrictEq, OpIsNullish, OpTruthy, OpKindIs:
				case OpLoadField, OpCheckShape, OpLoadSlot, OpLoadProto, OpStoreField, OpStoreSlot, OpAppendProp:
					if i != 0 {
						e.keep(a)
					}
				default:
					e.keep(a)
				}
			}
			if v.Op.IsSafePoint() {
				inState(v.State, e.keep)
			}
		}
		e.keep(b.Control)
		inState(b.Entry, e.keep)
		for _, v := range b.Rechecks {
			e.keep(v.Args[0])
		}
	}
}

// merge is the virtual objects at the start of b, from what its predecessors end with: at a loop's
// header, whose back edge is not walked yet, none can be followed.
func merge(b *Block, out map[*Block]vstate) vstate {
	in := vstate{}
	if slices.ContainsFunc(b.Preds, func(p *Block) bool { return out[p] == nil }) {
		for _, p := range b.Preds {
			for o := range out[p] {
				in[o] = nil
			}
		}
		return in
	}
	if len(b.Preds) == 0 {
		return in
	}
next:
	for o, s := range out[b.Preds[0]] {
		for _, p := range b.Preds[1:] {
			t, ok := out[p][o]
			switch {
			case !ok:
				continue next
			case s == nil || t == nil || s.at != t.at || !slices.Equal(s.fields, t.fields):
				s = nil
			case !slices.Equal(s.checked, t.checked):
				s = &vobj{at: s.at, fields: s.fields}
			}
		}
		in[o] = s
	}
	return in
}

// layout is the names, by entry, of layout at of site s.
func (s *BirthSite) layout(at int) []string {
	var keys []string
	for ; at >= 0; at = s.Appends[at].Parent {
		keys = append(keys, s.Appends[at].Key)
	}
	slices.Reverse(keys)
	return keys
}

// walk follows every candidate's fields through the function in reverse postorder. The first walk
// keeps the objects it cannot follow; with rewrite, on the ones left, the function is changed.
func (e *escaper) walk(rewrite bool) {
	order := postorder(e.f)
	slices.Reverse(order)
	out := map[*Block]vstate{}
	for _, b := range order {
		out[b] = e.block(b, merge(b, out), rewrite)
	}
}

func (e *escaper) block(b *Block, state vstate, rewrite bool) vstate {
	state = maps.Clone(state)
	var values []*Value
	snaps := map[*vobj]*Value{} // the OpVirtualObject of a state of an object, in this block
	// snapshot is s with each virtual object as its fields are now, made ahead of user.
	var snapshot func(s *FrameState, user *Value) *FrameState
	snapshot = func(s *FrameState, user *Value) *FrameState {
		if s == nil {
			return nil
		}
		changed := false
		held := func(x *Value) *Value {
			if x == nil {
				return nil
			}
			o := e.obj(x)
			if o == nil {
				return x
			}
			changed = true
			s := state[o]
			if s == nil {
				delete(e.cands, o)
				return x
			}
			if !rewrite {
				return x
			}
			v := snaps[s]
			if v == nil {
				v = e.f.newValue(b, OpVirtualObject, RepTagged, int(user.PC), append([]*Value{o}, s.fields...))
				v.Aux, v.Call, v.In = o.Aux<<8|int64(s.at+1), user.Call, user.In
				snaps[s] = v
				values = append(values, v)
			}
			return v
		}
		t := *s
		t.Regs, t.visit = slices.Clone(s.Regs), 0
		for r, x := range t.Regs {
			t.Regs[r] = held(x)
		}
		t.This, t.Callee = held(t.This), held(t.Callee)
		t.Outer = snapshot(s.Outer, user)
		if !rewrite || !changed && t.Outer == s.Outer {
			return s
		}
		return &t
	}
	for _, v := range b.Values {
		var o *Value
		if len(v.Args) > 0 {
			switch v.Op {
			case OpCheckPlain, OpCheckInit, OpLoadField, OpCheckShape, OpLoadSlot, OpLoadProto, OpStoreField, OpStoreSlot, OpAppendProp:
				o = e.obj(v.Args[0])
			}
		}
		if rewrite {
			e.identity(v)
		}
		if o == nil {
			if v.State != nil {
				v.State = snapshot(v.State, v)
			}
			values = append(values, v)
			if e.cands[v] {
				state[v] = &vobj{at: -1}
			}
			continue
		}
		s := state[o]
		if s == nil {
			delete(e.cands, o)
			values = append(values, v)
			continue
		}
		site := &e.f.Births[o.Aux]
		// name is the name v's access is of; entry the entry s holds it at, -1 for none.
		name := func() string { return constName(e.f.Fn.Art, PropKey(v.Aux)) }
		entry := func() int { return slices.Index(site.layout(s.at), name()) }
		kept := false
		// load makes v the value of entry i, or, with no such entry, the object one to make.
		load := func(i int) {
			switch {
			case i < 0 || i >= len(s.fields):
				delete(e.cands, o)
				kept = true
			case rewrite:
				replace(v, s.fields[i])
			default:
				kept = true
			}
		}
		// store writes v's value into entry i.
		store := func(i int) {
			if i < 0 || i >= len(s.fields) {
				delete(e.cands, o)
				kept = true
				return
			}
			fields := slices.Clone(s.fields)
			fields[i] = resolve(v.Args[1])
			state[o], kept = &vobj{at: s.at, fields: fields, checked: s.checked}, !rewrite
		}
		// check is the check of the object's shape against way, which v's state deoptimizes, made
		// ahead of v unless it was already.
		check := func(way uint64) (c *Value) {
			if !slices.Contains(s.checked, way) {
				s = &vobj{at: s.at, fields: s.fields, checked: append(slices.Clip(s.checked), way)}
				state[o] = s
				if rewrite {
					c = e.f.newValue(b, OpCheckBirthShape, RepNone, int(v.PC), []*Value{o})
					c.Aux, c.AuxV.Payload, c.Call, c.In, c.State = o.Aux<<8|int64(s.at), way, v.Call, v.In, v.State
				}
			}
			return c
		}
		switch v.Op {
		case OpCheckPlain, OpCheckInit:
			if rewrite {
				replace(v, o)
			}
			kept = !rewrite
		case OpLoadField:
			load(entry())
		case OpLoadSlot:
			load(int(v.Aux))
		case OpStoreField:
			store(entry())
		case OpStoreSlot:
			store(PropOwn(v.Aux))
		case OpAppendProp:
			if PropOwn(v.Aux) != len(s.fields) {
				delete(e.cands, o)
				kept = true
				break
			}
			fields := append(slices.Clip(s.fields), resolve(v.Args[1]))
			state[o], kept = &vobj{at: int(v.AuxV.Payload & 0xFF), fields: fields}, !rewrite
		case OpCheckShape:
			// An object with no property yet has no shape to check.
			if s.at < 0 {
				delete(e.cands, o)
				kept = true
				break
			}
			v.State = snapshot(v.State, v)
			if c := check(v.AuxV.Payload); c != nil {
				values = append(values, c)
			}
			kept = !rewrite
		case OpLoadProto:
			if s.at < 0 || entry() >= 0 {
				delete(e.cands, o)
				kept = true
				break
			}
			v.State = snapshot(v.State, v)
			c := check(v.AuxV.Payload)
			if rewrite {
				if c != nil {
					values = append(values, c)
				}
				p := e.f.newValue(b, OpCheckPlain, RepTagged, int(v.PC), []*Value{o})
				p.Call, p.In, p.State = v.Call, v.In, v.State
				values = append(values, p)
				p.Uses++
				v.Op, v.Args[0], v.AuxV.Payload = OpLoadField, p, 0
			}
			kept = true
		}
		if kept {
			values = append(values, v)
		}
	}
	if b.State != nil {
		last := &Value{PC: b.PC}
		if n := len(b.Values); n > 0 {
			last = b.Values[n-1]
		}
		b.State = snapshot(b.State, last)
	}
	if rewrite {
		b.Values = values
	}
	return state
}

// virtuals counts the births builds made no object.
var virtuals atomic.Uint64

// VirtualObjectsForTest is how many births builds have made virtual so far.
func VirtualObjectsForTest() uint64 { return virtuals.Load() }
