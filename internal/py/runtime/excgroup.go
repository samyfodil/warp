package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// ExceptionGroup and except* are docs/56 §7.33: the group types with CPython's construction rules,
// split, subgroup and derive, and the hidden protocol the parser's desugaring of except* calls,
// ending in CPython 3.12's _PyExc_PrepReraiseStar.

func (r *Runtime) isGroup(v Value) bool {
	return v.Kind == model.KExc && isSubtype(r.excType(mem.Ref(v.Payload)), typeIDs["BaseExceptionGroup"])
}

// pkGroup holds a group's message and its exceptions as a tuple (BaseExceptionGroup's msg and
// excs), set when it is made; its args stay what it was called with.
const pkGroup = "\x00PyGroup"

func (r *Runtime) groupField(v Value, i int) Value {
	if cell, off, ok := r.privateEntry(mem.Ref(v.Payload), pkGroup); ok {
		return r.tupleItems(r.heap.EntryRaw(cell, off))[i]
	}
	return None
}

// groupExcs is a group's exceptions, as a tuple's items.
func (r *Runtime) groupExcs(v Value) []Value {
	if t := r.groupField(v, 1); t.Kind == model.KTuple {
		return r.tupleItems(t)
	}
	return nil
}

func (r *Runtime) groupMessage(v Value) Value { return r.groupField(v, 0) }

// sequenceCheck is PySequence_Check: a type with an item slot, which no dict has.
func (r *Runtime) sequenceCheck(v Value) bool {
	switch r.unwrap(v).Kind {
	case model.KDict:
		return false
	case model.KList, model.KTuple, value.KindString, model.KBytes, model.KByteArray, model.KRange, model.KMemView:
		return true
	}
	if !isInstance(v) {
		return false
	}
	_, ok := r.special(v, "__getitem__")
	return ok
}

// groupFields is BaseExceptionGroup_new's checks of its arguments: the message, the exceptions as
// a tuple, and whether one of them is not an Exception.
func (r *Runtime) groupFields(args []Value) (Value, Value, bool, error) {
	var msg, excs Value
	if err := r.parseTuple(args, "UO:BaseExceptionGroup.__new__", &msg, &excs); err != nil {
		return Value{}, Value{}, false, err
	}
	if !r.sequenceCheck(excs) {
		return Value{}, Value{}, false, raise("TypeError", "second argument (exceptions) must be a sequence")
	}
	t := excs
	if excs.Kind != model.KTuple {
		xs, err := r.items(excs)
		if err != nil {
			return Value{}, Value{}, false, err
		}
		if t, err = r.newTuple(xs); err != nil {
			return Value{}, Value{}, false, err
		}
		r.hold(t)
	}
	xs := r.tupleItems(t)
	if len(xs) == 0 {
		return Value{}, Value{}, false, raise("ValueError", "second argument (exceptions) must be a non-empty sequence")
	}
	nested := false
	for i, x := range xs {
		if x.Kind != model.KExc && !(x.Kind == model.KObj && r.isExcClass(r.classOf(x))) {
			return Value{}, Value{}, false, raise("ValueError", "Item %d of second argument (exceptions) is not an exception", i)
		}
		ok, err := r.isinstance(x, typeValue(typeIDs["Exception"]))
		if err != nil {
			return Value{}, Value{}, false, err
		}
		nested = nested || !ok
	}
	return msg, t, nested, nil
}

// newGroupExc is BaseExceptionGroup_new for cls, a group type or a class deriving from one: a
// BaseExceptionGroup of Exceptions only is an ExceptionGroup, and an ExceptionGroup (or a class
// deriving from Exception) cannot hold a BaseException.
func (r *Runtime) newGroupExc(cls Value, args []Value) (Value, error) {
	msg, excs, nested, err := r.groupFields(args)
	if err != nil {
		return Value{}, err
	}
	var id int
	if cls.Kind == model.KType {
		id = int(cls.Payload)
		switch {
		case id == typeIDs["ExceptionGroup"] && nested:
			return Value{}, raise("TypeError", "Cannot nest BaseExceptions in an ExceptionGroup")
		case id == typeIDs["BaseExceptionGroup"] && !nested:
			id = typeIDs["ExceptionGroup"]
		}
	} else {
		id = r.clsBase(mem.Ref(cls.Payload))
		if nested && r.isSubclass(cls, typeValue(typeIDs["Exception"])) {
			return Value{}, raise("TypeError", "Cannot nest BaseExceptions in '%s'", r.className(cls))
		}
	}
	e, err := r.newExcObj(id, args)
	if err != nil {
		return Value{}, err
	}
	if cls.Kind == model.KClass {
		if err := r.setClassOf(e, cls); err != nil {
			return Value{}, err
		}
	}
	f, err := r.newTuple([]Value{msg, excs})
	if err != nil {
		return Value{}, err
	}
	k, err := r.internKey(pkGroup)
	if err != nil {
		return Value{}, err
	}
	return e, r.heap.AppendProp(uint32(e.Payload), k, f, value.PropPrivate|value.PropWritable)
}

// newGroup makes a group of the given exceptions under message, as CPython's default derive does.
func (r *Runtime) newGroup(message Value, xs []Value) (Value, error) {
	l, err := r.newList(xs)
	if err != nil {
		return Value{}, err
	}
	return r.construct(typeIDs["BaseExceptionGroup"], []Value{message, l})
}

// subset is exceptiongroup_subset: g.derive(xs) carrying g's traceback, context, cause and a copy
// of its notes; None for no exceptions.
func (r *Runtime) subset(g Value, xs []Value) (Value, error) {
	if len(xs) == 0 {
		return None, nil
	}
	l, err := r.newList(xs)
	if err != nil {
		return Value{}, err
	}
	r.hold(l)
	d, err := r.callMethod(g, "derive", l)
	if err != nil {
		return Value{}, err
	}
	r.hold(d) // across the __notes__ lookup and copy, which can run Python
	if !r.isGroup(d) {
		return Value{}, raise("TypeError", "derive must return an instance of BaseExceptionGroup")
	}
	src, dst := mem.Ref(g.Payload), mem.Ref(d.Payload)
	if tb := r.excField(src, excTracebackF); tb.Kind != model.KNone {
		r.setExcField(dst, excTracebackF, tb)
	}
	r.setExcField(dst, excContextF, r.excField(src, excContextF))
	r.setExcField(dst, excCauseF, r.excField(src, excCauseF))
	notes, err := r.getAttr(g, "__notes__")
	if err != nil && !r.errIs(err, "AttributeError") {
		return Value{}, err
	}
	if err == nil && r.sequenceCheck(notes) {
		// A copy, so the parts have independent notes lists; notes of another type are ignored.
		items, err := r.items(notes)
		if err != nil {
			return Value{}, err
		}
		cp, err := r.newList(items)
		if err != nil {
			return Value{}, err
		}
		if err := r.setAttr(d, "__notes__", cp); err != nil {
			return Value{}, err
		}
	}
	return d, nil
}

func (r *Runtime) excAttr(e Value, name string) (Value, bool) {
	if d, ok, _ := r.instDict(e, false); ok {
		return r.dictGetStr(d, name)
	}
	return Value{}, false
}

// addNote is BaseException.add_note: note appended to exc's __notes__, made a list when missing.
func (r *Runtime) addNote(exc, note Value) error {
	notes, ok := r.excAttr(exc, "__notes__")
	if !ok {
		l, err := r.newList(nil)
		if err != nil {
			return err
		}
		if err := r.setAttr(exc, "__notes__", l); err != nil {
			return err
		}
		notes = l
	}
	if notes.Kind != model.KList {
		return raise("TypeError", "Cannot add note: __notes__ is not a list")
	}
	return r.listAppend(mem.Ref(notes.Payload), note)
}

// formatNote is _PyErr_FormatNote: err's exception gets the note; an error making or adding it is
// raised instead, err its context.
func (r *Runtime) formatNote(err error, note func() (string, error)) error {
	exc, ok := r.caught(err)
	if !ok {
		return err
	}
	// The note's making and adding can run code, where the exception, which nothing counts, stays
	// alive.
	pe := r.fly(err)
	defer r.landed(pe)
	s, nerr := note()
	if nerr == nil {
		var v Value
		if v, nerr = r.newStr(s); nerr == nil {
			nerr = r.addNote(exc, v)
		}
	}
	if nerr != nil {
		if _, ok := nerr.(*PyError); ok {
			r.chainContext(nerr, err)
		}
		return nerr
	}
	return err
}

// matcher is get_matcher_type's condition: a predicate (a callable other than a class), an
// exception type or a tuple of them.
func (r *Runtime) matcher(cond Value) (func(Value) (bool, error), error) {
	if r.isCallable(cond) && !isClass(cond) {
		return func(e Value) (bool, error) {
			v, err := r.call(cond, []Value{e})
			if err != nil {
				return false, err
			}
			return r.truth(v)
		}, nil
	}
	if r.isExcClassValue(cond) {
		return func(e Value) (bool, error) { return r.excMatch(e, cond) }, nil
	}
	if cond.Kind == model.KTuple {
		items, _ := r.items(cond)
		for _, c := range items {
			if !r.isExcClassValue(c) {
				return nil, raise("TypeError", "expected a function, exception type or tuple of exception types")
			}
		}
		return func(e Value) (bool, error) { return r.excMatch(e, cond) }, nil
	}
	return nil, raise("TypeError", "expected a function, exception type or tuple of exception types")
}

// isExcClassValue is PyExceptionClass_Check.
func (r *Runtime) isExcClassValue(v Value) bool { return isClass(v) && r.isExcClass(v) }

// split is exceptiongroup_split_recursive: the part of e that matches and, when rest is set, the
// part that does not, each a subset keeping e's nesting and metadata, or None.
func (r *Runtime) split(e Value, match func(Value) (bool, error), rest bool) (Value, Value, error) {
	ok, err := match(e)
	if err != nil {
		return Value{}, Value{}, err
	}
	if ok {
		return e, None, nil
	}
	if !r.isGroup(e) {
		if rest {
			return None, e, nil
		}
		return None, None, nil
	}
	var yes, no []Value
	for _, x := range r.groupExcs(e) {
		if err := r.enterC(" in exceptiongroup_split_recursive"); err != nil {
			return Value{}, Value{}, err
		}
		m, rem, err := r.split(x, match, rest)
		r.leaveC()
		if err != nil {
			return Value{}, Value{}, err
		}
		if m.Kind != model.KNone {
			yes = append(yes, m)
		}
		if rem.Kind != model.KNone {
			no = append(no, rem)
		}
	}
	m, err := r.subset(e, yes)
	if err != nil {
		return Value{}, Value{}, err
	}
	if !rest {
		return m, None, nil
	}
	r.hold(m)
	rem, err := r.subset(e, no)
	if err != nil {
		return Value{}, Value{}, err
	}
	return m, rem, nil
}

// leaves is collect_exception_group_leaf_ids: a group's non-group exceptions at any depth (the
// exception itself when it is not one).
func (r *Runtime) leaves(e Value, out map[Value]bool) error {
	if !r.isGroup(e) {
		out[e] = true
		return nil
	}
	for _, x := range r.groupExcs(e) {
		if err := r.enterC(" in collect_exception_group_leaf_ids"); err != nil {
			return err
		}
		err := r.leaves(x, out)
		r.leaveC()
		if err != nil {
			return err
		}
	}
	return nil
}

// egMatch is _PyEval_ExceptionGroupMatch: the part of exc an except* clause of type cond takes (a
// naked exception wrapped in a group) and the rest, through exc's own split().
func (r *Runtime) egMatch(exc, cond Value) (Value, Value, error) {
	if exc.Kind == model.KNone {
		return None, None, nil
	}
	ok, err := r.excMatch(exc, cond)
	if err != nil {
		return Value{}, Value{}, err
	}
	if ok {
		if r.isGroup(exc) {
			return exc, None, nil
		}
		msg, err := r.newStr("")
		if err != nil {
			return Value{}, Value{}, err
		}
		t, err := r.newTuple([]Value{exc})
		if err != nil {
			return Value{}, Value{}, err
		}
		m, err := r.construct(typeIDs["BaseExceptionGroup"], []Value{msg, t})
		return m, None, err
	}
	if !r.isGroup(exc) {
		return None, exc, nil
	}
	pair, err := r.callMethod(exc, "split", cond)
	if err != nil {
		return Value{}, Value{}, err
	}
	if pair.Kind != model.KTuple {
		return Value{}, Value{}, raise("TypeError", "%s.split must return a tuple, not %s", r.typeName(exc), r.typeName(pair))
	}
	items, _ := r.items(pair)
	if len(items) < 2 {
		return Value{}, Value{}, raise("TypeError", "%s.split must return a 2-tuple, got tuple of size %d", r.typeName(exc), len(items))
	}
	return items[0], items[1], nil
}

// checkExceptStarType is check_except_star_type_valid.
func (r *Runtime) checkExceptStarType(cond Value) error {
	cs := []Value{cond}
	if cond.Kind == model.KTuple {
		cs, _ = r.items(cond)
	}
	for _, c := range cs {
		if !r.isExcClassValue(c) {
			return raise("TypeError", "catching classes that do not inherit from BaseException is not allowed")
		}
	}
	for _, c := range cs {
		if r.isSubclass(c, typeValue(typeIDs["BaseExceptionGroup"])) {
			return raise("TypeError", "catching ExceptionGroup with except* is not allowed. Use except instead.")
		}
	}
	return nil
}

// sameMetadata is is_same_exception_metadata: the same traceback, cause and context objects (the
// notes field it also compares is never set).
func (r *Runtime) sameMetadata(a, b Value) bool {
	ra, rb := mem.Ref(a.Payload), mem.Ref(b.Payload)
	for _, f := range []int{excTracebackF, excCauseF, excContextF} {
		if r.excField(ra, f) != r.excField(rb, f) {
			return false
		}
	}
	return true
}

// prepReraiseStar is _PyExc_PrepReraiseStar: what a try/except* re-raises once its clauses ran, from
// the exception caught, orig, and excs, what the clauses raised and the unhandled rest (None
// entries skipped). Parts of orig re-raised as they were come back as one projection of orig; the
// ones raised anew are grouped with it.
func (r *Runtime) prepReraiseStar(orig Value, excs []Value) (Value, error) {
	if len(excs) == 0 {
		return None, nil
	}
	if !r.isGroup(orig) {
		// A naked exception was caught and wrapped: one clause ran at most.
		return excs[0], nil
	}
	var raised, reraised []Value
	for _, e := range excs {
		switch {
		case e.Kind == model.KNone:
		case r.sameMetadata(e, orig):
			reraised = append(reraised, e)
		default:
			raised = append(raised, e)
		}
	}
	keep := map[Value]bool{}
	for _, e := range reraised {
		if err := r.leaves(e, keep); err != nil {
			return Value{}, err
		}
	}
	proj, _, err := r.split(orig, func(e Value) (bool, error) { return keep[e], nil }, false)
	if err != nil {
		return Value{}, err
	}
	if len(raised) == 0 {
		return proj, nil
	}
	if proj.Kind != model.KNone {
		raised = append(raised, proj)
	}
	if len(raised) == 1 {
		return raised[0], nil
	}
	r.hold(proj)
	msg, err := r.newStr("")
	if err != nil {
		return Value{}, err
	}
	return r.newGroup(msg, raised)
}

func excGroupMethods() {
	group := typeIDs["BaseExceptionGroup"]
	defType(group, "split", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("split", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		match, err := r.matcher(args[1])
		if err != nil {
			return Value{}, err
		}
		m, rest, err := r.split(args[0], match, true)
		if err != nil {
			return Value{}, err
		}
		return r.newTuple([]Value{m, rest})
	})
	defType(group, "subgroup", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("subgroup", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		match, err := r.matcher(args[1])
		if err != nil {
			return Value{}, err
		}
		m, _, err := r.split(args[0], match, false)
		return m, err
	})
	defType(group, "derive", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("derive", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		return r.construct(typeIDs["BaseExceptionGroup"], []Value{r.groupMessage(args[0]), args[1]})
	})
	defType(tyBaseException, "add_note", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("add_note", args[1:], 1, 1); err != nil {
			return Value{}, err
		}
		if r.unwrap(args[1]).Kind != value.KindString {
			return Value{}, raise("TypeError", "note must be a str, not '%s'", r.typeName(args[1]))
		}
		return None, r.addNote(args[0], args[1])
	})

	// The except* protocol (CPython's CHECK_EG_MATCH and PREP_RERAISE_STAR). state is [rest,
	// raised, orig, match], a list.
	state := func(v Value) mem.Ref { return mem.Ref(v.Payload) }
	def("__exceptstar_begin", 0, func(r *Runtime, args []Value) (Value, error) {
		raised, err := r.newList(nil)
		if err != nil {
			return Value{}, err
		}
		return r.newList([]Value{args[0], raised, args[0], None})
	})
	def("__exceptstar_match", 0, func(r *Runtime, args []Value) (Value, error) {
		st, cond := state(args[0]), args[1]
		if err := r.checkExceptStarType(cond); err != nil {
			return Value{}, err
		}
		m, rest, err := r.egMatch(r.listAt(st, 0), cond)
		if err != nil {
			return Value{}, err
		}
		r.listSet(st, 0, rest)
		r.listSet(st, 3, m)
		return Bool(m.Kind != model.KNone), nil
	})
	def("__exceptstar_matched", 0, func(r *Runtime, args []Value) (Value, error) {
		return r.listAt(state(args[0]), 3), nil
	})
	def("__exceptstar_raised", 0, func(r *Runtime, args []Value) (Value, error) {
		return None, r.listAppend(mem.Ref(r.listAt(state(args[0]), 1).Payload), args[1])
	})
	def("__exceptstar_end", 0, func(r *Runtime, args []Value) (Value, error) {
		st := state(args[0])
		excs, _ := r.items(r.listAt(st, 1))
		excs = append(excs, r.listAt(st, 0))
		res, err := r.prepReraiseStar(r.listAt(st, 2), excs)
		if err != nil || res.Kind == model.KNone {
			return None, err
		}
		// RERAISE: the frame doing it is not recorded and the context stays.
		return Value{}, r.reraise(res)
	})
}
