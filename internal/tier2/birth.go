package tier2

import (
	"maps"
	"slices"
	"strconv"
	"sync/atomic"

	"github.com/samyfodil/warp/internal/liveness"
	"github.com/samyfodil/warp/internal/value"
)

// A BirthSite is a site that births plain objects inline (OpNewObject, OpNewInstance): of direct
// capacity Cap, of %Object.prototype% or, with Ctor, of the constructor's prototype, taking the
// layouts its appends give.
type BirthSite struct {
	Ctor    *Fn
	Cap     int
	Appends []Append
}

// An Append is a layout a site's objects take: that of Appends[Parent] (-1: empty) and the data
// property Key, name constant Const, at the next entry. A Set append is a [[Set]], which needs the
// name absent from the prototype chain.
type Append struct {
	Parent int
	Key    string
	Const  uint16
	Set    bool
}

// MaxBirthSites and MaxAppends bound a compile's birth sites and a site's layouts.
const (
	MaxBirthSites = 16
	MaxAppends    = 16
)

// freshObj is an object born inline since the last safe point: its site, the Appends index of its
// layout (-1: empty) and that layout's names, never written in place.
type freshObj struct {
	site, at int
	keys     []string
}

// ConstructFeedback is Feedback that also has the constructors construct instructions called.
type ConstructFeedback interface {
	// Constructor is the one JS function construct instruction ip of fn constructed, when it
	// constructed only one and the compile may inline it.
	Constructor(fn *Fn, ip int) (callee *Fn, ok bool)
}

func (fr *frame) birthSite(s BirthSite) (int, bool) {
	f := fr.b.f
	if !fr.b.opt.Alloc || len(f.Births) >= MaxBirthSites {
		return 0, false
	}
	f.Births = append(f.Births, s)
	return len(f.Births) - 1, true
}

// setFresh records o as what is known of fresh object v at the current point.
func (fr *frame) setFresh(v *Value, o freshObj) {
	bs := fr.cur.bst()
	m := maps.Clone(bs.fresh)
	if m == nil {
		m = map[*Value]freshObj{}
	}
	m[v] = o
	bs.fresh = m
}

// inheritFresh gives blk, whose predecessors are all built, the fresh objects each of them ends with,
// those with one layout on every way.
func inheritFresh(blk *Block) {
	bs := blk.bst()
	bs.fresh = nil
	if len(blk.Preds) == 0 {
		return
	}
	bs.fresh = blk.Preds[0].bst().fresh
	for _, p := range blk.Preds[1:] {
		other := p.bst().fresh
		same := map[*Value]freshObj{}
		for v, o := range bs.fresh {
			if x, ok := other[v]; ok && x.site == o.site && x.at == o.at {
				same[v] = o
			}
		}
		bs.fresh = same
	}
}

// newLiteral builds instruction ip (a = {}, of b properties) as a birth inline, and reports whether
// it did.
func (fr *frame) newLiteral(ip int, a, b uint16) bool {
	site, ok := fr.birthSite(BirthSite{Cap: value.PlainCap(int(b))})
	if !ok {
		return false
	}
	v := fr.guard(OpNewObject, RepTagged, ip)
	v.Aux = int64(site)
	fr.write(a, v)
	fr.setFresh(v, freshObj{site: site, at: -1})
	births.Add(1)
	return true
}

// appendable reports whether a property named name may be appended to an object born inline with no
// more than its entry and shape written: not an array index, whose append the runtime marks on the
// object (value.ObjHasIndexedEntry), nor "__proto__", which a literal and %Object.prototype% give
// another meaning. The other names whose appends the runtime watches ("length", "return") it watches
// on prototypes, typed arrays and watched objects only, which a plain object born inline is not.
func appendable(name string) bool {
	n, err := strconv.ParseUint(name, 10, 32)
	index := err == nil && n <= uint64(value.MaxArrayIndex) && strconv.FormatUint(n, 10) == name
	return !index && name != "__proto__"
}

// appendProp builds write ip of name constant key of register val into obj, an object born since the
// last safe point, as an append of its next entry, and reports whether it did: not for another
// object, a name it holds already or may not have appended (appendable), or past its capacity.
func (fr *frame) appendProp(ip int, obj *Value, key, val uint16, set bool) bool {
	o, ok := fr.cur.bst().fresh[obj]
	if !ok || fr.fn.Art != fr.b.f.Fn.Art {
		return false
	}
	name := fr.constName(key)
	site := &fr.b.f.Births[o.site]
	if !appendable(name) || slices.Contains(o.keys, name) || len(o.keys) >= site.Cap {
		return false
	}
	at := slices.IndexFunc(site.Appends, func(x Append) bool { return x.Parent == o.at && x.Key == name && x.Set == set })
	if at < 0 {
		if len(site.Appends) >= MaxAppends {
			return false
		}
		at = len(site.Appends)
		site.Appends = append(site.Appends, Append{Parent: o.at, Key: name, Const: key, Set: set})
	}
	x := fr.tagged(fr.use(val, ip))
	v := fr.val(OpAppendProp, RepNone, ip, obj, x)
	v.Aux, v.AuxV = PropAux(key, len(o.keys), -1), value.Value{Payload: uint64(o.site<<8 | at)}
	fr.setFresh(obj, freshObj{site: o.site, at: at, keys: append(slices.Clip(o.keys), name)})
	fr.stIP = -1
	return true
}

// constructible reports whether callee's body can be built in as a construct's: a small base
// constructor whose frame holds nothing but its registers, with no field to initialize outside it.
func constructible(callee *Fn, opt Options) bool {
	p := callee.Proto
	return declineFn(callee, opt.MaxInlineInstrs) == "" && !p.UsesArguments && !p.HasRest && !p.UsesSuper &&
		!p.UsesNewTarget && !p.DerivedCtor && !p.NoPrototype && (p.FieldInit == 0 || p.FieldInitsInBody) &&
		!p.HasEnvSlots() && !p.UsesContext
}

// inlineConstruct builds construct instruction ip (R[a] = new R[base+1](args)) as the constructor's
// body built in, its this the instance born inline, when feedback names one constructor, and reports
// whether it did. The body's guards deopt into a construct's frame: slot base holds the instance.
func (fr *frame) inlineConstruct(ip int, a, base, argc uint16) bool {
	cf, ok := fr.b.fb.(ConstructFeedback)
	if !ok || !fr.b.opt.Alloc || int(base)+1 >= fr.nregs {
		return false
	}
	callee, ok := cf.Constructor(fr.fn, ip)
	if !ok || !constructible(callee, fr.b.opt) || !fr.fits(callee) {
		return false
	}
	st := fr.state(ip)
	fv := fr.tagged(fr.use(base+1, ip))
	args := make([]*Value, argc)
	for i := range args {
		args[i] = fr.use(base+2+uint16(i), ip)
	}
	return fr.attempt(func() bool {
		site, ok := fr.birthSite(BirthSite{Ctor: callee, Cap: value.PlainCap(liveness.ThisProps(callee.Art, callee.Idx))})
		if !ok {
			return false
		}
		chk := fr.checkCallee(ip, st, callee, fv)
		obj := fr.val(OpNewInstance, RepTagged, ip, chk)
		obj.Aux, obj.State = int64(site), st
		fr.setFresh(obj, freshObj{site: site, at: -1})
		inner := *st
		inner.Regs = slices.Clone(st.Regs)
		inner.Regs[base], inner.Regs[base+1] = obj, fv
		fr.body(callee, ip, &inner, false, obj, chk, args, a, true, true)
		fr.write(base, obj)
		fr.write(a, obj)
		births.Add(1)
		constructs.Add(1)
		return true
	})
}

// instanceReturn reports whether a constructor returning v makes the instance inst: v is it, or no
// object.
func instanceReturn(v, inst *Value) bool {
	v = resolve(v)
	switch {
	case v == inst || v.Rep != RepTagged || v.Op == OpLoadConst:
		return true
	case v.Op == OpConst:
		return v.AuxV.Kind != value.KindObject && v.AuxV.Kind != value.KindFunction
	}
	return false
}

// births and constructs count the birth sites and the constructors builds inlined.
var births, constructs atomic.Uint64

// BirthsForTest is how many literals and constructs builds have made births inline so far.
func BirthsForTest() uint64 { return births.Load() }

// ConstructsForTest is how many constructors builds have inlined so far.
func ConstructsForTest() uint64 { return constructs.Load() }
