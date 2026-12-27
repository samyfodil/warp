package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The gc module over reference counts and the cycle collector (docs/65 §7): thresholds, debug flags
// and statistics, the collection callbacks, gc.garbage, an object's referents and referrers, every
// tracked object, the PEP 442 finalized flag, freezing, and sys.getrefcount.

const (
	gcDebugStats         = 1
	gcDebugCollectable   = 2
	gcDebugUncollectable = 4
	gcDebugSaveAll       = 32
	gcDebugLeak          = gcDebugCollectable | gcDebugUncollectable | gcDebugSaveAll

	// immortalRefCount is what sys.getrefcount reports for an immortal object, as CPython 3.12 does.
	immortalRefCount = 4294967295
)

// gcState is the module's state on the runtime. count[1] is the collections of generation 0 since
// the last of 1, count[2] those of 1 since the last of 2 (generation 0's count is its list); gen1 is
// generation 1's objects; longTotal is how many objects the last full collection left, longPending
// how many collections of generation 1 moved to generation 2 since.
type gcState struct {
	threshold              [3]int
	count                  [3]int
	debug                  int
	collections            [3]int
	collected              [3]int
	garbage, callbks       Value
	frozen                 int
	gen1                   []mem.Ref
	longTotal, longPending int
	died                   int // objects that died since generation 0 was last collected
	birthsCap              int // the list's length that has deaths compact it (compactBirths)
}

func lazyInit22() {
	spec("gc").consts = func(r *Runtime) ([]moduleConst, error) {
		g, err := r.newList(nil)
		if err != nil {
			return nil, err
		}
		cb, err := r.newList(nil)
		if err != nil {
			return nil, err
		}
		r.forever(g)
		r.forever(cb)
		r.gcs.garbage, r.gcs.callbks = g, cb
		return []moduleConst{{"garbage", g}, {"callbacks", cb},
			{"DEBUG_STATS", Int(gcDebugStats)}, {"DEBUG_COLLECTABLE", Int(gcDebugCollectable)},
			{"DEBUG_UNCOLLECTABLE", Int(gcDebugUncollectable)}, {"DEBUG_SAVEALL", Int(gcDebugSaveAll)},
			{"DEBUG_LEAK", Int(gcDebugLeak)}}, nil
	}
	modFn("gc", "collect", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("collect", args, 0, 1); err != nil {
			return Value{}, err
		}
		gen := 2
		if len(args) == 1 {
			n, err := r.clinicSsize(args[0])
			if err != nil {
				return Value{}, err
			}
			if n < 0 || n > 2 {
				return Value{}, raise("ValueError", "invalid generation")
			}
			gen = n
		}
		return Int(int64(r.collectGen(gen))), nil
	})
	modFn("gc", "enable", func(r *Runtime, args []Value) (Value, error) {
		r.gcDisabled = false
		r.armYoung()
		return None, nil
	})
	modFn("gc", "disable", func(r *Runtime, args []Value) (Value, error) {
		r.gcDisabled = true
		r.armYoung()
		return None, nil
	})
	modFn("gc", "isenabled", func(r *Runtime, args []Value) (Value, error) {
		return Bool(!r.gcDisabled), nil
	})
	modFn("gc", "get_count", func(r *Runtime, args []Value) (Value, error) {
		return r.newTuple([]Value{Int(int64(r.youngCount())), Int(int64(r.gcs.count[1])), Int(int64(r.gcs.count[2]))})
	})
	modFn("gc", "get_threshold", func(r *Runtime, args []Value) (Value, error) {
		t := r.gcs.threshold
		return r.newTuple([]Value{Int(int64(t[0])), Int(int64(t[1])), Int(int64(t[2]))})
	})
	modFn("gc", "set_threshold", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("set_threshold", args, 1, 3); err != nil {
			return Value{}, err
		}
		t := r.gcs.threshold
		for i, a := range args {
			n, err := r.clinicSsize(a)
			if err != nil {
				return Value{}, err
			}
			t[i] = n
		}
		r.gcs.threshold = t
		r.armYoung()
		return None, nil
	})
	modFn("gc", "get_debug", func(r *Runtime, args []Value) (Value, error) {
		return Int(int64(r.gcs.debug)), nil
	})
	modFn("gc", "set_debug", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("set_debug", args, 1, 1); err != nil {
			return Value{}, err
		}
		n, err := r.clinicSsize(args[0])
		if err != nil {
			return Value{}, err
		}
		r.gcs.debug = n
		return None, nil
	})
	modFn("gc", "get_stats", func(r *Runtime, args []Value) (Value, error) {
		var gens []Value
		for g := range 3 {
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			for _, kv := range []struct {
				k string
				v int
			}{{"collections", r.gcs.collections[g]}, {"collected", r.gcs.collected[g]}, {"uncollectable", 0}} {
				if err := r.dictSetStr(mem.Ref(d.Payload), kv.k, Int(int64(kv.v))); err != nil {
					return Value{}, err
				}
			}
			gens = append(gens, d)
		}
		return r.newList(gens)
	})
	modFn("gc", "get_referents", func(r *Runtime, args []Value) (Value, error) {
		var out []Value
		for _, o := range args {
			xs, err := r.referents(o)
			if err != nil {
				return Value{}, err
			}
			out = append(out, xs...)
		}
		return r.newList(out)
	})
	modFn("gc", "is_tracked", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("is_tracked", args, 1, 1); err != nil {
			return Value{}, err
		}
		return Bool(r.isTracked(args[0])), nil
	})
	modFn("gc", "get_referrers", func(r *Runtime, args []Value) (Value, error) {
		want := map[mem.Ref]bool{}
		for _, o := range args {
			if c, ok := counted(o); ok {
				want[c] = true
			}
		}
		var out []Value
		r.forObjects(func(c mem.Ref, v Value) {
			found := false
			r.forChildren(c, func(x Value) {
				if k, ok := counted(x); ok && want[k] {
					found = true
				}
			})
			if found {
				out = append(out, v)
			}
		})
		return r.newList(out)
	})
	modFn("gc", "get_objects", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_objects", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 1 && args[0] != None {
			n, err := r.clinicSsize(args[0])
			if err != nil {
				return Value{}, err
			}
			if n < 0 || n > 2 {
				return Value{}, raise("ValueError", "generation parameter must be less than the number of available generations (3)")
			}
		}
		gen := -1
		if len(args) == 1 && args[0] != None {
			gen, _ = r.clinicSsize(args[0])
		}
		// CPython's order: generation 0 then 1, each as its objects joined it, then the rest.
		young, n := r.listed(1)
		at := make(map[mem.Ref]Value, len(young))
		for _, c := range young {
			at[c] = Value{}
		}
		var out []Value
		r.forObjects(func(c mem.Ref, v Value) {
			if _, ok := at[c]; ok {
				at[c] = v
			} else if gen < 0 || gen == 2 {
				out = append(out, v)
			}
		})
		var listed []Value
		for i, c := range young {
			g := 0
			if i >= n {
				g = 1
			}
			if v := at[c]; v != (Value{}) && (gen < 0 || gen == g) {
				listed = append(listed, v)
			}
		}
		return r.newList(append(listed, out...))
	})
	modFn("gc", "is_finalized", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("is_finalized", args, 1, 1); err != nil {
			return Value{}, err
		}
		c, ok := counted(args[0])
		return Bool(ok && *r.m.CellPrefixWord(c)&rcFinalized != 0), nil
	})
	modFn("gc", "freeze", func(r *Runtime, args []Value) (Value, error) {
		r.forObjects(func(c mem.Ref, _ Value) {
			if w := r.m.CellPrefixWord(c); *w&rcFrozen == 0 {
				*w |= rcFrozen
				r.gcs.frozen++
			}
		})
		r.m.ResetBirths()
		r.armYoung()
		r.gcs.gen1 = nil
		return None, nil
	})
	modFn("gc", "unfreeze", func(r *Runtime, args []Value) (Value, error) {
		r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
			if h.Tag != mem.TagFree {
				*r.m.CellPrefixWord(ref) &^= rcFrozen
			}
			return true
		})
		r.gcs.frozen = 0
		return None, nil
	})
	modFn("gc", "get_freeze_count", func(r *Runtime, args []Value) (Value, error) {
		return Int(int64(r.gcs.frozen)), nil
	})
	modFn("sys", "getrefcount", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("getrefcount", args, 1, 1); err != nil {
			return Value{}, err
		}
		if n, ok := r.refCount(args[0]); ok {
			return Int(int64(n)), nil
		}
		return Int(immortalRefCount), nil
	})
}

// collectGen is a collection of generation gen (gc.collect(gen)): the callbacks with "start", the
// collection, then "stop"; what it found unreachable. The next generation counts it, and it and the
// younger ones start counting again (gc_collect_main).
func (r *Runtime) collectGen(gen int) int {
	if r.gcBusy {
		return 0 // already collecting: a callback's or finalizer's collection does nothing
	}
	r.gcBusy = true
	defer func() { r.gcBusy = false }()
	r.gcCallbacks("start", gen, 0)
	if gen == 2 {
		r.gc()
	} else {
		r.collectYoung(gen)
	}
	found := r.gcFound
	r.gcs.collections[gen]++
	r.gcs.collected[gen] += found
	if gen+1 < 3 {
		r.gcs.count[gen+1]++
	}
	for i := 1; i <= gen; i++ {
		r.gcs.count[i] = 0
	}
	r.gcCallbacks("stop", gen, found)
	return found
}

// gcCallbacks calls each of gc.callbacks with phase and the info dict CPython passes.
func (r *Runtime) gcCallbacks(phase string, gen, collected int) {
	if r.gcs.callbks.Kind == 0 || r.listLen(mem.Ref(r.gcs.callbks.Payload)) == 0 {
		return
	}
	p, err := r.newStr(phase)
	if err != nil {
		return
	}
	info, err := r.newDict()
	if err != nil {
		return
	}
	for _, kv := range []struct {
		k string
		v int
	}{{"generation", gen}, {"collected", collected}, {"uncollectable", 0}} {
		if r.dictSetStr(mem.Ref(info.Payload), kv.k, Int(int64(kv.v))) != nil {
			return
		}
	}
	cbs := r.listItemsCopy(mem.Ref(r.gcs.callbks.Payload))
	r.hold(cbs...)
	for _, cb := range cbs {
		if _, err := r.call(cb, []Value{p, info}); err != nil {
			r.unraisable(cb, err)
		}
	}
}

// listItemsCopy is a list's items, copied out.
func (r *Runtime) listItemsCopy(ref mem.Ref) []Value {
	out := make([]Value, r.listLen(ref))
	for i := range out {
		out[i] = r.listAt(ref, i)
	}
	return out
}

// forObjects calls fn with every live object the runtime tracks (a container: what holds references),
// as a value of the kind something references it by.
func (r *Runtime) forObjects(fn func(mem.Ref, Value)) {
	kinds := map[mem.Ref]uint64{}
	note := func(v Value) {
		if c, ok := counted(v); ok {
			if _, seen := kinds[c]; !seen {
				kinds[c] = v.Kind
			}
		}
	}
	r.goRoots(note, false)
	for k := range r.frames {
		f := &r.frames[k]
		for i, n := 0, r.frameRegs(f); i < n; i++ {
			note(r.get(f.frame, i))
		}
	}
	for i := range r.art.Strings {
		note(r.globalAt(i))
	}
	var cells []mem.Ref
	r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == mem.TagFree {
			return true
		}
		if w := *r.m.CellPrefixWord(ref); w&rcDead == 0 && (w >= rcOne || w&(rcImmortal|rcWeak|rcFinalizer) != 0) {
			cells = append(cells, ref)
		}
		return true
	})
	for _, c := range cells {
		r.forChildren(c, note)
	}
	for _, c := range cells {
		k, ok := kinds[c]
		if !ok {
			continue
		}
		switch k {
		case model.KTuple, model.KList, model.KDict, model.KSet, model.KFrozenSet, model.KObj, model.KClass, model.KExc,
			model.KModule, model.KGen, model.KCoro, model.KAsyncGen, model.KMeth, value.KindFunction, value.KindObject,
			model.KIter, model.KPartial, model.KCached, model.KDictView, model.KByteArray, model.KDesc:
			fn(c, Value{Kind: k, Payload: uint64(c)})
		}
	}
}

func init() { lazyInits = append(lazyInits, lazyInit22) }
