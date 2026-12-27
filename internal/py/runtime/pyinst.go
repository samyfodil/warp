package runtime

import (
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Instances on the shared object layout (docs/56 §7.44 step 6): an instance is an object cell whose
// attributes are its property entries. Its first two entries are private and never deleted, so they
// sit at fixed offsets: entry 0 holds its class, entry 1 its builtin base value (None for a plain
// object). A materialized __dict__ is remembered in a private entry.

const (
	pkClass   = "\x00PyClass"
	pkBase    = "\x00PyBase"
	pkDictObj = "\x00PyDictObj"
)

var (
	instClassOff = value.PyInstClassOff
	instBaseOff  = value.PyInstBaseOff
)

// newInstance makes an instance of cls carrying base (None for a plain object).
func (r *Runtime) newInstance(cls, base Value) (Value, error) {
	var ci *ctorInfo
	if cls.Kind == model.KClass {
		ci, _ = r.ctorOf(cls)
	}
	return r.newInstanceOf(cls, base, ci)
}

// newInstanceOf is newInstance for a class whose ctorInfo is ci (nil for a class with none).
func (r *Runtime) newInstanceOf(cls, base Value, ci *ctorInfo) (Value, error) {
	if r.instKeys[1] == 0 {
		for i, name := range [...]string{pkClass, pkBase} {
			k, err := r.internKey(name)
			if err != nil {
				return Value{}, err
			}
			r.instKeys[i] = k
		}
	}
	obj, err := r.heap.NewObjectProps(value.ObjBodySize, classProto(cls), r.instKeys[:2],
		[]value.Value{cls, base}, value.PropPrivate|value.PropWritable)
	if err != nil {
		return Value{}, err
	}
	inst := r.held(Value{Kind: model.KObj, Payload: uint64(obj)})
	if base.Kind == model.KWeakRef {
		r.setWeakOwner(base, inst)
	}
	if cls.Kind == model.KClass {
		ok := ci != nil
		if ok && ci.hasDel || !ok && r.classHasDel(cls) {
			if err := r.weakListAdd(&r.delFinList, inst); err != nil {
				return Value{}, err
			}
		}
		if ok && !r.opts.NoShapes && base.Kind == model.KNone {
			r.shapeInstance(obj, cls, ci)
		}
		if ok && ci.slots > 0 {
			if _, err := r.slotsCell(inst, true); err != nil {
				return Value{}, err
			}
		}
	}
	return inst, nil
}

// Hidden classes (docs/45): a plain instance is born with the shape of its two private entries in
// its class's tree, the shared root for the class and the instance layout, which lives while the
// class does, and every entry it gains after takes the tree's transition (heap.AppendProp). As the
// class's tags are never reused, a cache keyed by a shape and the receiver's class's tag cannot match
// a later tree's shape born at a dead one's ref. A layout change no transition describes (__dict__
// or __class__ assignment, a delete before the last entry) demotes the instance.

// shapeInstance stamps the new plain instance obj of class cls with its birth shape, ci's.
func (r *Runtime) shapeInstance(obj uint32, cls Value, ci *ctorInfo) {
	if ci.shape == 0 {
		ci.shape = r.birthShape(obj, cls)
	}
	if ci.shape != 0 {
		r.heap.WriteU32(obj, value.ObjShapeOff, ci.shape)
	}
}

// birthShape is the shape of obj, a new instance of class cls with only its private entries, in
// cls's tree; 0 when the shape budget or the arena refuses one.
func (r *Runtime) birthShape(obj uint32, cls Value) uint32 {
	s := r.heap.ShapeRootFor(uint32(cls.Payload), value.ShapeLayout(value.ShapeKindPyInst, uint32(r.heap.DirectCap(obj))))
	for i := range int(r.heap.ReadU32(obj, value.ObjCountOff)) {
		cell, off := r.heap.EntryAt(obj, uint32(i))
		if s == 0 || r.heap.EntryRaw(cell, off).IsBox() {
			return 0
		}
		s = r.heap.ShapeChild(s, r.heap.ReadU32(cell, off+value.PropNameOff), r.heap.ReadU32(cell, off+value.PropFlagsOff)&value.ShapeAttrMask)
	}
	return s
}

// classHasDel reports whether class cls has a __del__.
func (r *Runtime) classHasDel(cls Value) bool {
	if ci, ok := r.ctorOf(cls); ok {
		return ci.hasDel
	}
	_, ok := r.lookup(cls, "__del__")
	return ok
}

// setClassOf gives the object v the class cls: an exception of a user class, made as its builtin
// base, or x.__class__ = cls. Its __del__ is its class's, as CPython's dealloc looks tp_finalize up
// on the type it finds, so v joins the objects whose finalizer runs at their death (delFinList), or
// leaves them, unless its finalizer ran.
func (r *Runtime) setClassOf(v, cls Value) error {
	ref := mem.Ref(v.Payload)
	r.setObjClass(ref, cls)
	w := r.m.CellPrefixWord(ref)
	switch has := cls.Kind == model.KClass && r.classHasDel(cls); {
	case has && *w&(rcFinalizer|rcFinalized) == 0:
		return r.weakListAdd(&r.delFinList, v)
	case !has && *w&rcFinalizer != 0:
		r.weakListRemove(&r.delFinList, v)
		*w &^= rcFinalizer
	}
	return nil
}

func (r *Runtime) instClass(ref mem.Ref) Value {
	return r.heap.ReadCellValue(uint32(ref), instClassOff)
}
func (r *Runtime) instBase(ref mem.Ref) Value {
	return r.heap.ReadCellValue(uint32(ref), instBaseOff)
}

// privateEntry finds an object's private entry named name.
func (r *Runtime) privateEntry(ref mem.Ref, name string) (cell uint32, off int, ok bool) {
	k, found := r.nameKey(name)
	if !found {
		return 0, 0, false
	}
	// The key's first entry is the private one but where a visible entry took the same name.
	if c, o, flags, ok := r.heap.OwnEntry(uint32(ref), k, 0); !ok || flags&value.PropPrivate != 0 {
		return c, o, ok
	}
	r.heap.ForEachEntry(uint32(ref), func(c uint32, o int, n uint32) bool {
		if n == k && r.m.ReadU32(mem.Ref(c), o+value.PropFlagsOff)&value.PropPrivate != 0 {
			cell, off, ok = c, o, true
			return false
		}
		return true
	})
	return
}

// instDictValue is x.__dict__: the dict assigned to it, else its materialized dict over its own
// entries, made on first use. The materialized dict reads and writes them through its internal
// reference, which it does not count, as a CPython instance's dict names nothing of its owner:
// counted both ways, the two kept each other alive until the cycle collector found them, a Django
// request and its response with all they held on each request, and an instance whose __dict__ was
// read ran its __del__ only then. The instance's death lets go of the dict (dictOwnerDied).
func (r *Runtime) instDictValue(inst Value) (Value, error) {
	ref := mem.Ref(inst.Payload)
	if cell, off, ok := r.privateEntry(ref, pkDictObj); ok {
		return r.heap.EntryRaw(cell, off), nil
	}
	if in := r.heap.ObjInternal(uint32(ref)); in != 0 {
		return Value{Kind: model.KDict, Payload: uint64(in)}, nil
	}
	d, err := r.heap.NewObject(value.ObjEntriesOff, 0)
	if err != nil {
		return Value{}, err
	}
	dv := r.held(Value{Kind: model.KDict, Payload: uint64(d)})
	r.heap.SetInternalUncounted(d, uint32(ref))
	k, err := r.internKey(pkDictObj)
	if err != nil {
		return Value{}, err
	}
	return dv, r.heap.AppendProp(uint32(ref), k, dv, value.PropPrivate|value.PropWritable)
}

// dictView is the materialized dict of the instance at inst, while it reads through the instance.
func (r *Runtime) dictView(inst mem.Ref) (mem.Ref, bool) {
	cell, off, ok := r.privateEntry(inst, pkDictObj)
	if !ok {
		return 0, false
	}
	d := mem.Ref(r.heap.EntryRaw(cell, off).Payload)
	return d, d != 0 && mem.Ref(r.heap.ObjInternal(uint32(d))) == inst
}

// isDictView says whether the object at d is an instance's materialized dict reading through the
// instance, a reference it does not count and the tracer does not follow (heap.Tracer.WeakInternal).
// It reads d alone, as the tracer asks while it marks, when a lookup in the instance could build its
// shape's lookup table: such a dict is the one object with no entries of its own whose internal cell
// is an object, as a dict's stores go to its storage, the instance's entries, and every instance has
// its class's and its base's.
func (r *Runtime) isDictView(d mem.Ref) bool {
	in := r.heap.ObjInternal(uint32(d))
	return in != 0 && r.m.Cell(mem.Ref(in)).Tag == value.TagObject && r.m.ReadU32(d, value.ObjCountOff) == 0
}

// dictOwnerDied lets the materialized dict of the instance at inst, which is dying, go of it before
// the instance lets go of its attributes. A dict something else holds takes them as a table of its
// own, as a CPython dict outlives its instance; one only the instance holds dies with it, empty.
func (r *Runtime) dictOwnerDied(inst mem.Ref) {
	d, ok := r.dictView(inst)
	if !ok {
		return
	}
	var t uint32
	if *r.m.CellPrefixWord(d) >= 2*rcOne {
		var err error
		if t, err = r.entriesTable(inst); err != nil {
			r.unraisable(Value{Kind: model.KDict, Payload: uint64(d)}, err)
		}
	}
	r.heap.SetInternalUncounted(uint32(d), t)
}

// relinkDict is the revival of the instance at inst for its materialized dict, which its death let
// go of (dictOwnerDied): an empty one reads through the instance again; one that took the attributes
// keeps them, and the instance reads through it from now on, as after entriesToTable. The attributes
// the instance held, which its death let go of, it holds no more. revive counts the dict it links.
func (r *Runtime) relinkDict(inst mem.Ref) {
	if r.m.Cell(inst).Tag != value.TagObject {
		return
	}
	cell, off, ok := r.privateEntry(inst, pkDictObj)
	if !ok || r.heap.ObjInternal(uint32(inst)) != 0 {
		return
	}
	d := mem.Ref(r.heap.EntryRaw(cell, off).Payload)
	switch in := r.heap.ObjInternal(uint32(d)); {
	case d == 0 || in == uint32(inst):
	case in == 0:
		r.heap.SetInternalUncounted(uint32(d), uint32(inst))
	default:
		r.heap.ForEachEntry(uint32(inst), func(c uint32, o int, _ uint32) bool {
			if r.m.ReadU32(mem.Ref(c), o+value.PropFlagsOff)&value.PropPrivate == 0 {
				r.incRef(r.heap.EntryRaw(c, o))
			}
			return true
		})
		r.dropAttrs(inst)
		r.heap.SetInternalUncounted(uint32(inst), uint32(d))
	}
}

// setInstDict is x.__dict__ = v, v a dict or an instance of a dict subclass whose dict is d: the
// instance reads through d from now on, and x.__dict__ is v. Its materialized dict, if any, keeps
// the attributes as a dict of its own.
func (r *Runtime) setInstDict(inst, v, d Value) error {
	ref := mem.Ref(inst.Payload)
	cur, err := r.instDictValue(inst)
	if err != nil || cur == v || r.dictEntries(mem.Ref(d.Payload)) == r.dictEntries(ref) {
		return err
	}
	if cell, off, ok := r.privateEntry(ref, pkDictObj); ok {
		proxy := mem.Ref(r.heap.EntryRaw(cell, off).Payload)
		if r.heap.ObjInternal(uint32(proxy)) == uint32(ref) {
			t, err := r.entriesTable(ref)
			if err != nil {
				return err
			}
			r.heap.SetInternalUncounted(uint32(proxy), t)
		}
		r.heap.RemoveEntry(uint32(ref), cell, off, r.m.ReadU32(mem.Ref(cell), off+value.PropFlagsOff))
	}
	r.dropAttrs(ref)
	r.heap.SetInternal(uint32(ref), uint32(d.Payload))
	if v == d {
		return nil
	}
	k, err := r.internKey(pkDictObj)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(ref), k, v, value.PropPrivate|value.PropWritable)
}

// entriesTable is a dict table holding an object's attribute entries, as insertdict's
// insertion_resize(mp, 0) makes a split dict combined and general.
func (r *Runtime) entriesTable(st mem.Ref) (uint32, error) {
	t, err := r.newKeys(growthLog(r.dictLen(st)), value.PyKeysGeneral)
	if err != nil {
		return 0, err
	}
	g := r.heap.HtGeometry(t)
	used := uint32(0)
	for i := range int(r.m.ReadU32(st, value.ObjCountOff)) {
		k := r.recKey(st, i)
		if k.Kind == 0 {
			continue
		}
		h := r.recHash(st, i)
		r.heap.HtSetKey(t, g.DataBase, g.Stride, used, k)
		r.heap.HtSetValue(t, g.DataBase, g.Stride, used, r.recVal(st, i))
		r.heap.HtSetHash(g, used, h)
		r.heap.HtLink(g, used, uint32(h))
		used++
	}
	r.m.WriteU32(mem.Ref(t), value.HTUsedOff, used)
	r.m.WriteU32(mem.Ref(t), value.HTSizeOff, used)
	return t, nil
}

// dropAttrs deletes an object's attribute entries, leaving its private ones.
func (r *Runtime) dropAttrs(ref mem.Ref) {
	for i := int(r.m.ReadU32(ref, value.ObjCountOff)) - 1; i >= 0; i-- {
		if cell, off, ok := r.entryAt(ref, i); ok {
			r.heap.RemoveEntry(uint32(ref), cell, off, r.m.ReadU32(mem.Ref(cell), off+value.PropFlagsOff))
		}
	}
}

// entriesToTable moves a mapping with entry storage onto a table, for a key that is not a str. The
// mapping keeps its identity: a materialized __dict__ takes the table and its instance reads through
// it; an instance used as its own mapping gets a new dict.
func (r *Runtime) entriesToTable(ref mem.Ref) error {
	st := r.dictEntries(ref)
	t, err := r.entriesTable(st)
	if err != nil {
		return err
	}
	holder := ref
	if holder == st {
		d, err := r.heap.NewObject(value.ObjEntriesOff, 0)
		if err != nil {
			return err
		}
		r.hold(Value{Kind: model.KDict, Payload: uint64(d)})
		holder = mem.Ref(d)
	}
	if r.isDictView(holder) {
		r.heap.SetInternalUncounted(uint32(holder), t)
	} else {
		r.heap.SetInternal(uint32(holder), t)
	}
	r.dropAttrs(st)
	r.heap.SetInternal(uint32(st), uint32(holder))
	return nil
}

// setInstClass is x.__class__ = c, allowed only between classes whose instances are laid out alike:
// the same builtin base and the same slots.
func (r *Runtime) setInstClass(inst, c Value) error {
	ref := mem.Ref(inst.Payload)
	if err := r.classAssignable(r.instClass(ref), c); err != nil {
		return err
	}
	return r.setClassOf(inst, c)
}

// setClassClass is C.__class__ = m: a class's metaclass changes between metaclasses laid out alike.
func (r *Runtime) setClassClass(cls, m Value) error {
	old := r.metaOf(cls)
	if old.Kind == 0 {
		old = typeValue(tyType)
	}
	if err := r.classAssignable(old, m); err != nil {
		return err
	}
	r.setClsField(mem.Ref(cls.Payload), clsMeta, m)
	return nil
}

// classAssignable is object_set_class's check that an object of class old may become one of c.
func (r *Runtime) classAssignable(old, c Value) error {
	if !isClass(c) {
		return raise("TypeError", "__class__ must be set to a class, not '%s' object", r.typeName(c))
	}
	if c.Kind != model.KClass || old.Kind != model.KClass {
		return raise("TypeError", "__class__ assignment only supported for mutable types or ModuleType subclasses")
	}
	oldSlots, oldSlotted := r.slotNames(old)
	newSlots, newSlotted := r.slotNames(c)
	same := r.clsBase(mem.Ref(c.Payload)) == r.clsBase(mem.Ref(old.Payload)) && oldSlotted == newSlotted && len(oldSlots) == len(newSlots)
	for n := range oldSlots {
		same = same && newSlots[n]
	}
	if !same {
		return raise("TypeError", "__class__ assignment: '%s' object layout differs from '%s'", r.className(c), r.className(old))
	}
	return nil
}

// setObjClass stamps an instance's or exception's class, the prototype with it.
func (r *Runtime) setObjClass(ref mem.Ref, cls Value) {
	r.heap.ShapeDemote(uint32(ref))
	r.heap.WriteCellValue(uint32(ref), instClassOff, cls)
	old, proto := r.heap.ReadU32(uint32(ref), value.ObjProtoOff), classProto(cls)
	r.heap.WriteU32(uint32(ref), value.ObjProtoOff, proto)
	r.recount(protoValue(old), protoValue(proto))
}

// classProto is the prototype an instance of cls has: the class cell of a class, so a hidden class
// is per class, and none for a builtin type.
func classProto(cls Value) uint32 {
	if cls.Kind == model.KClass {
		return uint32(cls.Payload)
	}
	return 0
}

// isClassCell reports whether ref is a class's cell, whose first entry is its metaclass.
func (r *Runtime) isClassCell(ref mem.Ref) bool {
	if r.clsMetaKey == 0 {
		k, ok, err := r.heap.LookupPropKey(clsFieldNames[clsMeta])
		if err != nil || !ok {
			return false
		}
		r.clsMetaKey = k
	}
	c := r.m.Cell(ref)
	return c.Tag == value.TagObject && int(c.Size) >= mem.CellHeaderSize+value.ObjEntriesOff+value.PropEntrySize &&
		r.heap.ReadU32(uint32(ref), value.ObjEntriesOff+value.PropNameOff) == r.clsMetaKey
}

// classChanged moves the class epoch on, which every cache made before is stale in; it never reads 0.
// Class ref (0 for a class being made) and its subclasses lose their version tags (typeModified).
func (r *Runtime) classChanged(ref mem.Ref) {
	r.attrEpoch = max(r.attrEpoch+1, 1)
	if ref != 0 {
		r.typeModified(ref)
	}
}
