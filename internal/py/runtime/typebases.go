package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// setBases is type_set_bases: cls.__bases__ = v. The class and every class below it get the MRO their
// bases now give, all or none; the class leaves its old bases' subclass lists for the new ones.
func (r *Runtime) setBases(cls, v Value) error {
	ref := mem.Ref(cls.Payload)
	name := r.clsName(ref)
	v = r.unwrap(v)
	if v.Kind != model.KTuple {
		return raise("TypeError", "can only assign tuple to %s.__bases__, not %s", name, r.typeName(v))
	}
	bs := r.tupleItems(v)
	if len(bs) == 0 {
		return raise("TypeError", "can only assign non-empty tuple to %s.__bases__, not ()", name)
	}
	for i, b := range bs {
		for _, prev := range bs[:i] {
			if prev == b {
				return raise("TypeError", "duplicate base class %s", r.className(b))
			}
		}
		if b.Kind != model.KClass && b.Kind != model.KType {
			return raise("TypeError", "%s.__bases__ must be tuple of classes, not '%s'", name, r.typeName(b))
		}
		if r.isSubclass(b, cls) {
			return raise("TypeError", "a __bases__ item causes an inheritance cycle")
		}
	}
	old := r.tupleItems(r.clsField(ref, clsBases))
	oldBest, err := r.bestBase(old)
	if err != nil {
		return err
	}
	newBest, err := r.bestBase(bs)
	if err != nil {
		return err
	}
	if err := r.assignableBases(newBest, oldBest); err != nil {
		return err
	}

	affected := map[Value][]Value{cls: bs}
	order := []Value{cls}
	var collect func(c Value)
	collect = func(c Value) {
		for _, w := range r.subclasses[c] {
			sub := r.weakTarget(w)
			if sub.Kind != model.KClass {
				continue
			}
			if _, seen := affected[sub]; !seen {
				affected[sub] = r.tupleItems(r.clsField(mem.Ref(sub.Payload), clsBases))
				order = append(order, sub)
				collect(sub)
			}
		}
	}
	collect(cls)
	mros := map[Value][]Value{}
	var mroOf func(c Value) ([]Value, bool)
	mroOf = func(c Value) ([]Value, bool) {
		bases, ok := affected[c]
		if !ok {
			return r.linearization(c), true
		}
		if m, done := mros[c]; done {
			return m, true
		}
		seqs := make([][]Value, 0, len(bases)+1)
		for _, b := range bases {
			m, ok := mroOf(b)
			if !ok {
				return nil, false
			}
			seqs = append(seqs, m)
		}
		seqs = append(seqs, append([]Value(nil), bases...))
		merged, ok := c3(seqs)
		if !ok {
			return nil, false
		}
		m := append([]Value{c}, merged...)
		mros[c] = m
		return m, true
	}
	for _, c := range order {
		if _, ok := mroOf(c); !ok {
			names := make([]string, len(affected[c]))
			for i, b := range affected[c] {
				names[i] = r.className(b)
			}
			return raise("TypeError", "Cannot create a consistent method resolution order (MRO) for bases %s", strings.Join(names, ", "))
		}
	}

	tuples := make([]Value, len(order))
	for i, c := range order {
		t, err := r.newTuple(mros[c])
		if err != nil {
			return err
		}
		tuples[i] = t
	}
	for _, b := range old {
		r.removeSubclass(b, cls)
	}
	for _, b := range bs {
		if err := r.addSubclass(b, cls); err != nil {
			return err
		}
	}
	r.setClsField(ref, clsBases, v)
	for i, c := range order {
		r.setClsField(mem.Ref(c.Payload), clsMROF, tuples[i])
	}
	return nil
}

// removeSubclass takes cls out of base's subclass list.
func (r *Runtime) removeSubclass(base, cls Value) {
	ws := r.subclasses[base]
	keep := ws[:0]
	for _, w := range ws {
		if r.weakTarget(w) == cls {
			r.disown(w)
			continue
		}
		keep = append(keep, w)
	}
	r.subclasses[base] = keep
}

// assignableBases is compatible_for_assignment: a class takes new bases only when the base that
// gives its instances their layout is the same kind of object as before.
func (r *Runtime) assignableBases(newBest, oldBest Value) error {
	newBest, oldBest = r.layoutBase(newBest), r.layoutBase(oldBest)
	if newBest == oldBest {
		return nil
	}
	if (newBest.Kind == model.KClass) != (oldBest.Kind == model.KClass) || newBest.Kind == model.KType && oldBest.Kind == model.KType {
		return raise("TypeError", "__bases__ assignment: '%s' deallocator differs from '%s'", r.className(newBest), r.className(oldBest))
	}
	nl, ol := r.layoutOf(newBest), r.layoutOf(oldBest)
	if nl.dict != ol.dict || nl.weak != ol.weak || nl.basic != ol.basic || nl.item != ol.item || nl.solid != ol.solid {
		return raise("TypeError", "__bases__ assignment: '%s' object layout differs from '%s'", r.className(newBest), r.className(oldBest))
	}
	return nil
}

// layoutBase is the class a layout comes from: c, or the best base below it when c adds nothing to it.
func (r *Runtime) layoutBase(c Value) Value {
	for c.Kind == model.KClass {
		base, err := r.bestBase(r.tupleItems(r.clsField(mem.Ref(c.Payload), clsBases)))
		if err != nil {
			return c
		}
		cl, bl := r.layoutOf(c), r.layoutOf(base)
		if cl.dict != bl.dict || cl.weak != bl.weak || cl.basic != bl.basic || cl.item != bl.item || cl.solid != bl.solid {
			return c
		}
		c = base
	}
	return c
}
