package runtime

import (
	"encoding/binary"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Per-site attribute and global caches (value.PyIC*), CPython 3.12's specialized LOAD_ATTR,
// STORE_ATTR, LOAD_METHOD and LOAD_GLOBAL. An entry records where the slow path found a name for one
// receiver's class: the instance's own entry at an index, the class's attribute, a data descriptor;
// the globals' entry or the builtins' entry. A later instruction whose receiver passes the entry's
// guards takes that answer, which is what the slow path gives: the class's version tag
// (typeVersion) proves neither it nor a class of its MRO changed since the fill, and an entry index
// is trusted only while the entry there still carries the name. A name the globals lack is proved
// still missing by the watched-dict epoch, which every key added to a dict a cache watches
// (value.ObjAppendProto) moves on.

// icSites is a function's cache cell and the entry each of its instructions uses.
type icSites struct {
	cell mem.Ref
	// site is by instruction: the entry's index plus one, 0 for an instruction with none.
	site []uint16
}

// entry is the body offset of instruction pc's cache entry, -1 for none.
func (s *icSites) entry(pc int) int {
	if s == nil || s.cell == 0 {
		return -1
	}
	n := s.site[pc]
	if n == 0 {
		return -1
	}
	return int(n-1) * value.PyICSize
}

// addrs is each instruction's cache entry's arena offset, which native code reads it at, 0 for an
// instruction with none.
func (s *icSites) addrs() []uint32 {
	if s == nil || s.cell == 0 {
		return nil
	}
	out := make([]uint32, len(s.site))
	for pc, n := range s.site {
		if n != 0 {
			out[pc] = uint32(s.cell) + mem.CellHeaderSize + uint32(n-1)*value.PyICSize
		}
	}
	return out
}

func cachedOp(op bytecode.Op) bool {
	switch op {
	case bytecode.OpPyGetAttr, bytecode.OpPyLoadMethod, bytecode.OpPySetAttr, bytecode.OpPyGetGlobal, bytecode.OpPySetGlobal,
		bytecode.OpPySuperMethod, bytecode.OpPyGetItem, bytecode.OpPySetItem, bytecode.OpPyContains, bytecode.OpPyCallKw:
		return true
	}
	return false
}

// attrNames is, per instruction of function k of art, the interned key of an attribute load's name,
// 0 for another instruction or a name that could not be interned.
func (r *Runtime) attrNames(art *bytecode.Artifact, k int) []uint32 {
	f := &art.Funcs[k]
	words := bytecode.Words(art.Code[f.Entry : f.Entry+f.Length])
	var out []uint32
	for pc, w := range words {
		if bytecode.WordOp(w) != bytecode.OpPyGetAttr {
			continue
		}
		c := int(uint16(w >> 48))
		if c >= len(art.Strings) {
			continue
		}
		key, err := r.internKey(art.Strings[c])
		if err != nil {
			continue
		}
		if out == nil {
			out = make([]uint32, len(words))
		}
		out[pc] = key
	}
	return out
}

// attrSites is function fi's caches, made at its first run: a pinned cell of an entry per attribute
// or global instruction.
func (r *Runtime) attrSites(u *codeUnit, fi int) *icSites {
	k := fi - u.base
	if u.art == nil || k >= len(u.art.Funcs) {
		return nil
	}
	if u.ics == nil {
		u.ics = make([]*icSites, len(u.art.Funcs))
	}
	if s := u.ics[k]; s != nil {
		return s
	}
	s := &icSites{}
	u.ics[k] = s
	f := &u.art.Funcs[k]
	code := u.art.Code[f.Entry : f.Entry+f.Length]
	n := 0
	for off := 0; off < len(code); off += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(code, off); cachedOp(op) && n < 1<<16-1 {
			n++
		}
	}
	if n == 0 {
		return s
	}
	cell, err := r.m.Alloc(value.TagInlineCache, uint32(n*value.PyICSize))
	if err != nil {
		return s
	}
	r.m.Pin(cell)
	s.cell, s.site = cell, make([]uint16, len(code)/bytecode.InstrSize)
	n = 0
	for off := 0; off < len(code); off += bytecode.InstrSize {
		if op, _, _, _ := bytecode.DecodeAt(code, off); cachedOp(op) && n < 1<<16-1 {
			n++
			s.site[off/bytecode.InstrSize] = uint16(n)
		}
	}
	return s
}

// releaseSites unpins a dropped unit's cache cells.
func (r *Runtime) releaseSites(u *codeUnit) {
	for _, s := range u.ics {
		if s != nil && s.cell != 0 {
			r.megaForget(s.cell)
			r.m.Unpin(s.cell)
		}
	}
	u.ics = nil
}

func (r *Runtime) icWord(s *icSites, e, f int) uint32 { return r.m.ReadU32(s.cell, e+f) }

func (r *Runtime) setICWord(s *icSites, e, f int, v uint32) { r.m.WriteU32(s.cell, e+f, v) }

func (r *Runtime) icValue(s *icSites, e int) Value {
	return value.FromPair(r.m.ReadSlot(s.cell + mem.CellHeaderSize + mem.Ref(e+value.PyICValueOff)))
}

// icTakesFills reports whether entry e's site still takes fills: one whose entry other receivers
// keep replacing becomes megamorphic (icSet).
func (r *Runtime) icTakesFills(s *icSites, e int) bool {
	return r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask != value.PyICMega
}

// icSet fills entry e. A fill that replaces an entry of another kind or another owner counts a
// refill (one that only renews a stale tag does not), and the site past PyICMaxRefills is
// megamorphic.
func (r *Runtime) icSet(s *icSites, e int, kind, version, owner, key, index, aux uint32, v Value) {
	w := r.icWord(s, e, value.PyICKindOff)
	n := w >> 8 & value.PyICRefillMask
	if old := w & value.PyICKindMask; old != value.PyICEmpty && (old != kind || r.icWord(s, e, value.PyICOwnerOff) != owner) {
		if n++; n >= value.PyICMaxRefills {
			r.megaSites()
			r.setICWord(s, e, value.PyICKindOff, value.PyICMega)
			return
		}
	}
	r.setICWord(s, e, value.PyICVersionOff, version)
	r.setICWord(s, e, value.PyICOwnerOff, owner)
	r.setICWord(s, e, value.PyICKeyOff, key)
	r.setICWord(s, e, value.PyICIndexOff, index)
	r.setICWord(s, e, value.PyICAuxOff, aux)
	r.m.Barrier(s.cell)
	r.m.WriteSlot(s.cell+mem.CellHeaderSize+mem.Ref(e+value.PyICValueOff), v.Pair())
	r.setICWord(s, e, value.PyICKindOff, kind|n<<8)
}

// icEntryAt is object ref's entry at index i when it is still a visible entry named key.
func (r *Runtime) icEntryAt(ref, i, key uint32) (uint32, int, bool) {
	if i >= r.heap.ReadU32(ref, value.ObjCountOff) {
		return 0, 0, false
	}
	cell, off := r.heap.EntryAt(ref, i)
	if r.heap.ReadU32(cell, off+value.PropNameOff) != key || r.heap.ReadU32(cell, off+value.PropFlagsOff)&(value.PropDeleted|value.PropPrivate) != 0 {
		return 0, 0, false
	}
	return cell, off, true
}

// entryIndex is the index (heap.EntryAt) of object ref's entry at cell and off.
func (r *Runtime) entryIndex(ref, cell uint32, off int) uint32 {
	if cell == ref {
		return uint32((off - value.ObjEntriesOff) / value.PropEntrySize)
	}
	i := uint32(r.heap.DirectCap(ref))
	for c := r.heap.ReadU32(ref, value.ObjNextOff); c != cell; c = r.heap.ReadU32(c, value.ExtNextOff) {
		i += value.ExtProps
	}
	return i + uint32((off-value.ExtEntriesOff)/value.PropEntrySize)
}

// cacheableName reports whether a name's lookup is the generic one the caches record: dunders have
// paths of their own (__class__, __dict__, a module's or the main program's names).
func cacheableName(name string) bool {
	return !(strings.HasPrefix(name, "__") && strings.HasSuffix(name, "__"))
}

// instCacheableName reports whether an instance's read of a name is the generic one the caches
// record: all but __class__ and __dict__, plainLookup's own.
func instCacheableName(name string) bool {
	return name != "__class__" && name != "__dict__"
}

// typeVersion is class ref's version tag, 0 for none: a cache entry made from the class's attributes
// (and its MRO's) holds while the class keeps the tag the entry recorded. A class that changes loses
// its tag and its subclasses theirs (typeModified); a class gets a fresh one when a cache next needs
// it (assignVersion). As CPython's tp_version_tag, a class with a tag has bases with tags, so the
// walk that takes them stops at a class without one.
func (r *Runtime) typeVersion(ref mem.Ref) uint32 { return uint32(r.clsField(ref, clsVersion).Payload) }

func (r *Runtime) setTypeVersion(ref mem.Ref, v uint32) {
	r.heap.WriteCellValue(uint32(ref), leadOff(clsVersion), Int(int64(v)))
}

// assignVersion is class cls's version tag, given to it and to the classes of its MRO that lack one
// first; 0 once the tags have run out.
func (r *Runtime) assignVersion(cls Value) uint32 {
	ref := mem.Ref(cls.Payload)
	if v := r.typeVersion(ref); v != 0 {
		return v
	}
	mro := r.clsMRO(ref)
	for i := r.tupleLen(mro) - 1; i >= 0; i-- {
		m := r.tupleAt(mro, i)
		if m.Kind != model.KClass || r.typeVersion(mem.Ref(m.Payload)) != 0 {
			continue
		}
		if r.nextVersion == 1<<32-1 {
			return 0
		}
		r.nextVersion++
		r.setTypeVersion(mem.Ref(m.Payload), r.nextVersion)
	}
	return r.typeVersion(ref)
}

// typeModified takes class ref's version tag, and its subclasses', away.
func (r *Runtime) typeModified(ref mem.Ref) {
	if r.typeVersion(ref) == 0 {
		return
	}
	r.setTypeVersion(ref, 0)
	for _, w := range r.subclasses[Value{Kind: model.KClass, Payload: uint64(ref)}] {
		if c := r.weakTarget(w); c.Kind == model.KClass {
			r.typeModified(mem.Ref(c.Payload))
		}
	}
}

// attrClass is obj's class when obj is a plain instance whose attributes are its own cell's entries
// (no builtin base value, no __dict__ assigned): the receivers the attribute caches serve.
func (r *Runtime) attrClass(obj Value) (Value, bool) {
	if obj.Kind != model.KObj {
		return Value{}, false
	}
	ref := mem.Ref(obj.Payload)
	cls := r.instClass(ref)
	if cls.Kind != model.KClass || r.heap.ObjInternal(uint32(ref)) != 0 {
		return Value{}, false
	}
	if _, ok := r.baseOf(obj); ok {
		return Value{}, false
	}
	return cls, true
}

// readClass is obj's class when obj is an instance whose attributes are its own cell's entries, a
// plain one or one of a builtin subclass but super's: the receivers the attribute read caches serve.
// A builtin base takes part in a read only through its getset and member descriptors (baseShadows).
func (r *Runtime) readClass(obj Value) (Value, bool) {
	if obj.Kind != model.KObj {
		return Value{}, false
	}
	ref := mem.Ref(obj.Payload)
	cls := r.instClass(ref)
	if cls.Kind != model.KClass || r.heap.ObjInternal(uint32(ref)) != 0 || r.superBased(obj) {
		return Value{}, false
	}
	return cls, true
}

// superBased reports whether instance obj is of a subclass of super, whose reads look past its type
// first (plainLookup).
func (r *Runtime) superBased(obj Value) bool {
	b, ok := r.baseOf(obj)
	return ok && b.Kind == model.KSuper
}

// baseShadows reports whether instance obj of class cls has a builtin base whose getset or member
// descriptor of name comes before an own entry of the name (plainLookup's baseGetSet).
func (r *Runtime) baseShadows(obj, cls Value, name string) bool {
	if _, based := r.baseOf(obj); !based {
		return false
	}
	at, ok := r.builtinMROEntry(cls, name, true)
	return ok && (at.entry.kind == teGetSet || at.entry.kind == teMember)
}

// icInstance reports whether obj passes entry e's instance guards: an instance of the entry's class
// (readClass's), which still has the version tag the entry recorded.
func (r *Runtime) icInstance(s *icSites, e int, obj Value) bool {
	if obj.Kind != model.KObj {
		return false
	}
	ref, owner := mem.Ref(obj.Payload), r.icWord(s, e, value.PyICOwnerOff)
	if r.instClass(ref) != (Value{Kind: model.KClass, Payload: uint64(owner)}) || r.typeVersion(mem.Ref(owner)) != r.icWord(s, e, value.PyICVersionOff) ||
		r.heap.ObjInternal(uint32(ref)) != 0 {
		return false
	}
	return !r.superBased(obj)
}

// icShaped reports whether obj is an instance of the shape entry e recorded (aux, 0 for none) whose
// class still has the entry's tag: what icInstance and the entry's key at its index prove, on two
// compares, as a shaped instance is plain and the shape fixes its entries.
func (r *Runtime) icShaped(s *icSites, e int, obj Value, shape uint32) bool {
	if shape == 0 || obj.Kind != model.KObj {
		return false
	}
	ref := uint32(obj.Payload)
	return r.heap.Shape(ref) == shape && r.typeVersion(mem.Ref(r.heap.ReadU32(ref, value.ObjProtoOff))) == r.icWord(s, e, value.PyICVersionOff)
}

// icShapeStale reports whether entry e, filled from a shaped receiver, holds another shape than
// shaped instance obj's: a hit the attribute templates miss, which a refill from obj makes theirs.
func (r *Runtime) icShapeStale(s *icSites, e int, obj Value) bool {
	w := r.icWord(s, e, value.PyICKindOff)
	if w&value.PyICShaped == 0 || obj.Kind != model.KObj {
		return false
	}
	off := value.PyICAuxOff
	if w&value.PyICKindMask == value.PyICClassValue {
		off = value.PyICIndexOff
	}
	shape := r.heap.Shape(uint32(obj.Payload))
	return shape != 0 && shape != r.icWord(s, e, off)
}

// icShapeLoc is the PyICLocOff of entry i of shaped instance ref: the value's byte offset from the
// cell ref in the direct block; in the first extension cell, PyICLocExt and the offset from that
// cell's ref; 0 past it.
func (r *Runtime) icShapeLoc(ref, i uint32) uint32 {
	c := uint32(r.heap.DirectCap(ref))
	switch {
	case i < c:
		return uint32(mem.CellHeaderSize + value.ObjEntriesOff + int(i)*value.PropEntrySize + value.PropValueOff)
	case i < c+value.ExtProps:
		return value.PyICLocExt | uint32(mem.CellHeaderSize+value.ExtEntriesOff+int(i-c)*value.PropEntrySize+value.PropValueOff)
	}
	return 0
}

// icShapedEntry is the location of shaped instance ref's entry i, whose PyICLocOff is loc.
func (r *Runtime) icShapedEntry(ref, i, loc uint32) (uint32, int) {
	if loc != 0 && loc&value.PyICLocExt == 0 {
		return ref, int(loc) - mem.CellHeaderSize - value.PropValueOff
	}
	return r.heap.EntryAt(ref, i)
}

// memberSite is, for slot member cv read through instance obj, what a PyICDataDesc entry records for
// native code to read the slot straight from the instance's slot values: the key of their private
// entry (key), that entry's index in obj's direct block (index), and the member's index plus one
// (aux); ok false for any other descriptor, a struct sequence's field, or an instance whose slot
// values are not yet made or not in its direct block.
func (r *Runtime) memberSite(obj, cv Value) (key, j, i uint32, ok bool) {
	if cv.Kind != model.KDesc || r.descKind(cv) != descMember || obj.Kind != model.KObj {
		return 0, 0, 0, false
	}
	m := int64(r.descFn(cv, 2).Payload)
	if m < 0 || m >= 1<<31 {
		return 0, 0, 0, false
	}
	ref := uint32(obj.Payload)
	cell, off, found := r.privateEntry(mem.Ref(ref), pkSlots)
	if !found || cell != ref {
		return 0, 0, 0, false
	}
	key, found = r.nameKey(pkSlots)
	if !found {
		return 0, 0, 0, false
	}
	return key, r.entryIndex(ref, cell, off), uint32(m), true
}

// icDescHolds reports whether the class attribute an instance entry e shadows, when it is an
// instance, is still an instance of the class and tag the entry recorded: whether it is a data
// descriptor, which would come first, is its class's to say.
func (r *Runtime) icDescHolds(s *icSites, e int) bool {
	d := r.icWord(s, e, value.PyICDescOff)
	if d == 0 {
		return true
	}
	c := r.icWord(s, e, value.PyICDescClsOff)
	return r.instClass(mem.Ref(d)) == Value{Kind: model.KClass, Payload: uint64(c)} && r.typeVersion(mem.Ref(c)) == r.icWord(s, e, value.PyICDescVerOff)
}

// icAttrClass reports whether the class attribute entry e found is what it was: when it is an
// instance of a class, the entry records that class and its tag (aux and index), as whether the
// attribute is a descriptor is its class's to say.
func (r *Runtime) icAttrClass(s *icSites, e int, cv Value) bool {
	aux := r.icWord(s, e, value.PyICAuxOff)
	if aux == 0 {
		return true
	}
	return r.instClass(mem.Ref(cv.Payload)) == Value{Kind: model.KClass, Payload: uint64(aux)} && r.typeVersion(mem.Ref(aux)) == r.icWord(s, e, value.PyICIndexOff)
}

// attrValueClass is what an entry records for class attribute cv (icAttrClass): its class and the
// class's tag when it is an instance of a class, ok false when that class has no tag to give.
func (r *Runtime) attrValueClass(cv Value) (aux, version uint32, ok bool) {
	if !isInstance(cv) {
		return 0, 0, true
	}
	c := r.instClass(mem.Ref(cv.Payload))
	if c.Kind != model.KClass {
		return 0, 0, true
	}
	v := r.assignVersion(c)
	return uint32(c.Payload), v, v != 0
}

// getAttrAt is obj.name (getAttr) at an instruction with cache entry e (-1 for none).
func (r *Runtime) getAttrAt(s *icSites, e int, obj Value, name string) (Value, error) {
	s, e = r.megaRoute(s, e, obj)
	if e >= 0 {
		if v, _, err, ok := r.attrHit(s, e, obj, name, false); ok {
			if err == nil && r.icShapeStale(s, e, obj) {
				r.fillAttr(s, e, obj, name, false)
			}
			return v, err
		}
	}
	v, err := r.getAttr(obj, name)
	if err == nil && e >= 0 {
		r.fillAttr(s, e, obj, name, false)
	}
	return v, err
}

// loadMethodAt is loadMethod at an instruction with cache entry e (-1 for none).
func (r *Runtime) loadMethodAt(s *icSites, e int, obj Value, name string) (Value, Value, error) {
	s, e = r.megaRoute(s, e, obj)
	if e >= 0 {
		if v, self, err, ok := r.attrHit(s, e, obj, name, true); ok {
			if err == nil && r.icShapeStale(s, e, obj) {
				r.fillAttr(s, e, obj, name, true)
			}
			return v, self, err
		}
	}
	v, self, err := r.loadMethod(obj, name)
	if err == nil && e >= 0 {
		r.fillAttr(s, e, obj, name, true)
	}
	return v, self, err
}

// attrHit is entry e's answer for obj.name, false when its guards fail. A method load gets the
// callable and the self to pass, as loadMethod does.
func (r *Runtime) attrHit(s *icSites, e int, obj Value, name string, method bool) (Value, Value, error, bool) {
	w := r.icWord(s, e, value.PyICKindOff)
	switch w & value.PyICKindMask {
	case value.PyICInstValue:
		i := r.icWord(s, e, value.PyICIndexOff)
		if w&value.PyICShaped != 0 && r.icShaped(s, e, obj, r.icWord(s, e, value.PyICAuxOff)) {
			if w&value.PyICShadow != 0 && !r.icDescHolds(s, e) {
				break
			}
			cell, off := r.icShapedEntry(uint32(obj.Payload), i, r.icWord(s, e, value.PyICLocOff))
			return r.heap.EntryRaw(cell, off), Value{}, nil, true
		}
		if !r.icInstance(s, e, obj) || w&value.PyICShadow != 0 && !r.icDescHolds(s, e) {
			break
		}
		cell, off, ok := r.icEntryAt(uint32(obj.Payload), i, r.icWord(s, e, value.PyICKeyOff))
		if !ok {
			break
		}
		return r.heap.EntryRaw(cell, off), Value{}, nil, true
	case value.PyICClassValue:
		shaped := w&value.PyICShaped != 0 && r.icShaped(s, e, obj, r.icWord(s, e, value.PyICIndexOff))
		if !shaped && !r.icInstance(s, e, obj) {
			break
		}
		cv, cls := r.icValue(s, e), Value{Kind: model.KClass, Payload: uint64(r.icWord(s, e, value.PyICOwnerOff))}
		if !r.icAttrClass(s, e, cv) {
			break
		}
		if !shaped {
			if _, _, _, own := r.heap.OwnEntry(uint32(obj.Payload), r.icWord(s, e, value.PyICKeyOff), value.PropPrivate); own {
				break
			}
			if sh := r.heap.Shape(uint32(obj.Payload)); sh != 0 && r.icWord(s, e, value.PyICAuxOff) == 0 {
				// The entry's next receivers of this shape skip the search for an entry of their own.
				r.setICWord(s, e, value.PyICIndexOff, sh)
				r.setICWord(s, e, value.PyICKindOff, w|value.PyICShaped)
			}
		}
		if method {
			v, self, err := r.methodOf(cv, obj, cls)
			return v, self, err, true
		}
		v, err := r.bindAttr(cv, obj, cls)
		return v, Value{}, err, true
	case value.PyICDataDesc:
		if !r.icInstance(s, e, obj) {
			break
		}
		// A getter's AttributeError goes to the class's __getattr__, for a method load too.
		v, err := r.dataDescGet(r.icValue(s, e), obj, name)
		v, err = r.getAttrMissing(obj, name, v, err)
		return v, Value{}, err, true
	case value.PyICModule:
		if v, ok := r.moduleHit(s, e, obj); ok {
			return v, Value{}, nil, true
		}
	case value.PyICTypeMethod:
		if method && obj.Kind == uint64(r.icWord(s, e, value.PyICOwnerOff)) {
			return r.icValue(s, e), obj, nil, true
		}
	case value.PyICMega:
		v, self, err, ok := r.attrByPlan(obj, name, method)
		if ok && err == nil && method && self == obj {
			if k, kok := r.nameKey(name); kok {
				r.setICWord(s, e, value.PyICKeyOff, k)
				if cls, cok := r.attrClass(obj); cok {
					r.noteMethodPlan(obj, cls, k, v)
				}
			}
		}
		return v, self, err, ok
	case value.PyICClassAttr:
		owner := r.icWord(s, e, value.PyICOwnerOff)
		if obj != (Value{Kind: model.KClass, Payload: uint64(owner)}) || r.typeVersion(mem.Ref(owner)) != r.icWord(s, e, value.PyICVersionOff) {
			break
		}
		if v := r.icValue(s, e); r.icAttrClass(s, e, v) {
			return v, Value{}, nil, true
		}
	}
	return Value{}, Value{}, nil, false
}

// attrPlan is how a plain instance of the class with version tag version finds name (megamorphic
// sites, which cannot keep one class's entry): through a data descriptor of the class's, or in the
// instance's own entries and then, when the class has the name, through the class's attribute.
type attrPlan struct {
	version uint32
	method  bool
	name    string
	// kind is PyICDataDesc, PyICClassValue (own entry, else the class's cv) or PyICInstValue (own
	// entry, else the slow path); PyICEmpty for a class whose lookups the slow path does.
	kind uint8
	key  uint32
	cv   Value
}

// attrByPlan is obj.name at a megamorphic site: the plan of obj's class for name (attrPlan), kept in
// a 4096-entry cache by (version tag, name) as the method cache is; false for a receiver the plans do
// not serve, which the slow path reads.
func (r *Runtime) attrByPlan(obj Value, name string, method bool) (Value, Value, error, bool) {
	cls, ok := r.readClass(obj)
	if !ok {
		return Value{}, Value{}, nil, false
	}
	version := r.typeVersion(mem.Ref(cls.Payload))
	if version == 0 {
		return Value{}, Value{}, nil, false
	}
	if r.plans == nil {
		r.plans = new([mcacheSize]attrPlan)
	}
	tag := version<<1 | uint32(b2i(method))
	p := &r.plans[mcacheIndex(tag, name)]
	if p.version != version || p.method != method || p.name != name {
		*p = r.attrPlanOf(obj, cls, version, name, method)
	}
	switch p.kind {
	case value.PyICDataDesc:
		v, err := r.dataDescGet(p.cv, obj, name)
		v, err = r.getAttrMissing(obj, name, v, err)
		return v, Value{}, err, true
	case value.PyICInstValue, value.PyICClassValue:
		if cell, off, _, found := r.heap.OwnEntry(uint32(obj.Payload), p.key, value.PropPrivate); found {
			return r.heap.EntryRaw(cell, off), Value{}, nil, true
		}
		if p.kind == value.PyICInstValue {
			break
		}
		if method {
			v, self, err := r.methodOf(p.cv, obj, cls)
			return v, self, err, true
		}
		v, err := r.bindAttr(p.cv, obj, cls)
		return v, Value{}, err, true
	}
	return Value{}, Value{}, nil, false
}

// attrPlanOf makes class cls's plan for name, from what getAttrPlain and loadMethod do for an
// instance of it readClass serves.
func (r *Runtime) attrPlanOf(obj, cls Value, version uint32, name string, method bool) attrPlan {
	p := attrPlan{version: version, method: method, name: name}
	if !instCacheableName(name) {
		return p
	}
	if _, custom := r.userGetattribute(obj); custom {
		return p
	}
	k, ok := r.nameKey(name)
	if !ok {
		return p
	}
	p.key = k
	cv, inClass := r.lookup(cls, name)
	switch _, _, desc := r.userDescriptor(cv); {
	case inClass && r.isDataDesc(cv):
		p.kind, p.cv = value.PyICDataDesc, cv
	case desc || inClass && isInstance(cv):
		// A descriptor's __get__ to call, or a class attribute whose class could make it one.
	case inClass:
		p.kind, p.cv = value.PyICClassValue, cv
	case !r.baseShadows(obj, cls, name):
		p.kind = value.PyICInstValue
	}
	return p
}

// fillAttr records in entry e where obj.name was found, when the slow path found it in a way the
// entry can answer for obj's class: what getAttrPlain (and loadMethod) do for a plain instance with
// no __getattribute__ of its class's own (a __getattr__ of its own among them), a class's own plain
// attribute.
func (r *Runtime) fillAttr(s *icSites, e int, obj Value, name string, method bool) {
	if method && typeMethodKind(obj.Kind) {
		// loadMethod's answer for a receiver of a kind no class or module stands behind: its builtin
		// type's method, by kind and name, fixed since the runtime's tables were made.
		if id, ok := methods[methodKey{obj.Kind, name}]; ok && r.icTakesFills(s, e) {
			r.icSet(s, e, value.PyICTypeMethod, 0, uint32(obj.Kind), 0, 0, 0, Value{Kind: model.KBuiltin, Payload: uint64(id)})
		}
		return
	}
	if obj.Kind == model.KModule {
		// loadMethod gives a module type method before the module's own attribute.
		if _, ok := methods[methodKey{model.KModule, name}]; !(method && ok) {
			r.fillModuleAttr(s, e, obj, name)
		}
		return
	}
	if obj.Kind == model.KClass {
		// loadMethod gives a class's builtin type method before the class's own attribute.
		if _, ok := methods[methodKey{model.KClass, name}]; !(method && ok) {
			r.fillClassAttr(s, e, obj, name)
		}
		return
	}
	cls, ok := r.readClass(obj)
	if !ok || !instCacheableName(name) {
		return
	}
	if !r.icTakesFills(s, e) {
		return
	}
	// A class's __getattr__ runs only when the lookup an entry records finds nothing, so it leaves the
	// entry's answer as it is; loadMethod's bound method for such an instance calls as the function and
	// self do.
	if _, custom := r.userGetattribute(obj); custom {
		return
	}
	version := r.assignVersion(cls)
	k, ok := r.nameKey(name)
	if version == 0 || !ok {
		return
	}
	owner := uint32(cls.Payload)
	cv, inClass := r.lookup(cls, name)
	if inClass && r.isDataDesc(cv) {
		key, index, aux := k, uint32(0), uint32(0)
		if sk, j, i, ok := r.memberSite(obj, cv); ok {
			key, index, aux = sk, j, i+1
		}
		r.icSet(s, e, value.PyICDataDesc, version, owner, key, index, aux, cv)
		return
	}
	_, data, desc := r.userDescriptor(cv)
	if desc && data {
		return
	}
	if !inClass && r.baseShadows(obj, cls, name) {
		return
	}
	ref := uint32(obj.Payload)
	if cell, off, _, found := r.heap.OwnEntry(ref, k, value.PropPrivate); found {
		// A class attribute the entry shadows could become a data descriptor through its class,
		// which the entry then records with its tag.
		var d, dc, dv uint32
		if inClass && isInstance(cv) {
			var ok bool
			if dc, dv, ok = r.attrValueClass(cv); !ok || dc == 0 {
				return
			}
			d = uint32(cv.Payload)
		}
		i, sh := r.entryIndex(ref, cell, off), r.heap.Shape(ref)
		r.icSet(s, e, value.PyICInstValue, version, owner, k, i, sh, Value{})
		if w := r.icWord(s, e, value.PyICKindOff); w&value.PyICKindMask == value.PyICInstValue {
			if sh != 0 {
				w |= value.PyICShaped
				r.setICWord(s, e, value.PyICLocOff, r.icShapeLoc(ref, i))
			}
			if d != 0 {
				w |= value.PyICShadow
				r.setICWord(s, e, value.PyICDescOff, d)
				r.setICWord(s, e, value.PyICDescClsOff, dc)
				r.setICWord(s, e, value.PyICDescVerOff, dv)
			}
			r.setICWord(s, e, value.PyICKindOff, w)
		}
		return
	}
	if desc || !inClass {
		return
	}
	if aux, auxVersion, ok := r.attrValueClass(cv); ok {
		sh := r.heap.Shape(ref)
		if aux == 0 {
			auxVersion = sh
		}
		r.icSet(s, e, value.PyICClassValue, version, owner, k, auxVersion, aux, cv)
		if w := r.icWord(s, e, value.PyICKindOff); aux == 0 && w&value.PyICKindMask == value.PyICClassValue {
			if sh != 0 {
				w |= value.PyICShaped
			}
			if cv.Kind == model.KBuiltin && isMethod(cv) {
				w |= value.PyICSelfMethod
			}
			r.setICWord(s, e, value.PyICKindOff, w)
		}
	}
}

// fillClassAttr records a class's own plain attribute (getAttrPlain's KClass case found it along the
// class's MRO, neither a descriptor nor a method to bind), for a class whose metaclass is type: a
// metaclass of its own could gain a data descriptor that comes first, which the class's tag does not
// see.
func (r *Runtime) fillClassAttr(s *icSites, e int, cls Value, name string) {
	if !cacheableName(name) || r.metaOf(cls).Kind == model.KClass {
		return
	}
	if !r.icTakesFills(s, e) {
		return
	}
	v, ok := r.lookup(cls, name)
	if !ok || v.Kind == model.KDesc || v.Kind == model.KBuiltin {
		return
	}
	if _, _, desc := r.userDescriptor(v); desc {
		return
	}
	version := r.assignVersion(cls)
	k, ok := r.nameKey(name)
	if version == 0 || !ok {
		return
	}
	if aux, auxVersion, ok := r.attrValueClass(v); ok {
		r.icSet(s, e, value.PyICClassAttr, version, uint32(cls.Payload), k, auxVersion, aux, v)
	}
}

// typeMethodKind reports whether loadMethod finds a method of a receiver of kind k by kind and name
// alone (methods): no instance, class, super, module or descriptor, a kind of one builtin type.
func typeMethodKind(k uint64) bool {
	switch k {
	case model.KObj, model.KExc, model.KClass, model.KType, model.KSuper, model.KModule, model.KDesc:
		return false
	}
	return k < 1<<32 && !sharedKinds[k]
}

// moduleHit is entry e's module attribute for obj: while obj is the entry's module, has gained no
// entry of its own (a class, setModuleClass) and its dict still reads through the entry's table.
func (r *Runtime) moduleHit(s *icSites, e int, obj Value) (Value, bool) {
	ref := r.icWord(s, e, value.PyICOwnerOff)
	if obj != (Value{Kind: model.KModule, Payload: uint64(ref)}) || r.heap.ReadU32(ref, value.ObjCountOff) != r.icWord(s, e, value.PyICVersionOff) {
		return Value{}, false
	}
	d, t := r.moduleDictValue(obj), r.icWord(s, e, value.PyICAuxOff)
	if d.Kind != model.KDict || r.heap.ObjInternal(uint32(d.Payload)) != t {
		return Value{}, false
	}
	return r.icTableValue(t, r.icWord(s, e, value.PyICIndexOff), r.icWord(s, e, value.PyICKeyOff))
}

// fillModuleAttr records a module's own attribute, which moduleGetAttr found in its dict: a module
// of no class of its own, not the program's.
func (r *Runtime) fillModuleAttr(s *icSites, e int, obj Value, name string) {
	if !cacheableName(name) || !r.icTakesFills(s, e) {
		return
	}
	d := r.moduleDictValue(obj)
	if d.Kind != model.KDict {
		return
	}
	if _, _, ok := r.privateEntry(mem.Ref(obj.Payload), pkModClass); ok {
		return
	}
	t := r.dictTable(mem.Ref(d.Payload))
	if t == 0 || r.heap.ObjInternal(uint32(d.Payload)) != t {
		return
	}
	if i, key, ok := r.dictStrIndex(mem.Ref(t), name); ok {
		r.icSet(s, e, value.PyICModule, r.heap.ReadU32(uint32(obj.Payload), value.ObjCountOff), uint32(obj.Payload), key, i, t, Value{})
	}
}

// setAttrAt is obj.name = v (setAttr) at an instruction with cache entry e (-1 for none).
func (r *Runtime) setAttrAt(s *icSites, e int, obj Value, name string, v Value) error {
	s, e = r.megaRoute(s, e, obj)
	if e >= 0 && r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask == value.PyICDataDesc && r.icInstance(s, e, obj) {
		return r.memberSet(r.icValue(s, e), obj, v)
	}
	if e >= 0 && r.icWord(s, e, value.PyICKindOff)&(value.PyICKindMask|value.PyICShaped) == value.PyICInstStore|value.PyICShaped {
		if r.icShaped(s, e, obj, r.icWord(s, e, value.PyICAuxOff)) {
			ref, i := uint32(obj.Payload), r.icWord(s, e, value.PyICIndexOff)
			cell, off := r.icShapedEntry(ref, i, r.icWord(s, e, value.PyICLocOff))
			r.heap.WriteCellValue(cell, off+value.PropValueOff, v)
			return nil
		} else if prev := r.icWord(s, e, value.PyICPrevOff); prev != 0 && r.icShaped(s, e, obj, prev) {
			// The shape the entry's append left its instance with is the transition by this name
			// from prev, whose instances have no entry under it.
			if pv := v; !pv.IsBox() {
				return r.heap.AppendShaped(uint32(obj.Payload), r.icWord(s, e, value.PyICKeyOff), pv, dictEntryFlags, r.icWord(s, e, value.PyICAuxOff))
			}
			return r.heap.AppendProp(uint32(obj.Payload), r.icWord(s, e, value.PyICKeyOff), v, dictEntryFlags)
		}
	}
	if e >= 0 && r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask == value.PyICInstStore && r.icInstance(s, e, obj) {
		ref, i, key := uint32(obj.Payload), r.icWord(s, e, value.PyICIndexOff), r.icWord(s, e, value.PyICKeyOff)
		if cell, off, ok := r.icEntryAt(ref, i, key); ok {
			r.heap.WriteCellValue(cell, off+value.PropValueOff, v)
			return nil
		}
		// The instance's next entry, when it has none under the name: an __init__ giving a new
		// instance its attributes in the order the entry's instance got them, as dictStore appends.
		if r.heap.ReadU32(ref, value.ObjCountOff) == i {
			if _, _, _, found := r.heap.OwnEntry(ref, key, value.PropPrivate); !found {
				return r.heap.AppendProp(ref, key, v, dictEntryFlags)
			}
		}
	}
	if err := r.setAttr(obj, name, v); err != nil {
		return err
	}
	if e >= 0 {
		r.fillSetAttr(s, e, obj, name)
	}
	return nil
}

// fillSetAttr records in entry e the instance entry a store went to, when setAttrPlain stores into
// the instance's own entry for every instance of obj's class: no __setattr__ of the class's own and
// nothing on the class that intercepts the store (a property, a native attribute, a descriptor with
// __set__ or __delete__, or an instance of a class that could become one); or the __slots__ member
// the store went through (PyICDataDesc).
func (r *Runtime) fillSetAttr(s *icSites, e int, obj Value, name string) {
	if !cacheableName(name) {
		return
	}
	cls, ok := r.attrClass(obj)
	if !ok {
		return
	}
	if !r.icTakesFills(s, e) {
		return
	}
	if fn, ok := r.special(obj, "__setattr__"); ok && !r.isTypeMethod(fn, tyObject, "__setattr__") {
		return
	}
	version := r.assignVersion(cls)
	k, ok := r.nameKey(name)
	if version == 0 || !ok {
		return
	}
	if p, ok := r.lookup(cls, name); ok && r.isMember(p) {
		// A __slots__ member: setAttrPlain's memberSet, located in the slot values as a load's is.
		if key, j, i, ok := r.memberSite(obj, p); ok {
			r.icSet(s, e, value.PyICDataDesc, version, uint32(cls.Payload), key, j, i+1, p)
			return
		}
		r.icSet(s, e, value.PyICDataDesc, version, uint32(cls.Payload), k, 0, 0, p)
		return
	} else if ok && (r.isNativeAttr(p) || r.isProperty(p) || isInstance(p)) {
		return
	}
	if allowed, slotted := r.slotNames(cls); slotted && !allowed[name] && !allowed["__dict__"] {
		return
	}
	ref := uint32(obj.Payload)
	if cell, off, _, found := r.heap.OwnEntry(ref, k, value.PropPrivate); found {
		i, sh := r.entryIndex(ref, cell, off), r.heap.Shape(ref)
		r.icSet(s, e, value.PyICInstStore, version, uint32(cls.Payload), k, i, sh, Value{})
		if w := r.icWord(s, e, value.PyICKindOff); sh != 0 && w&value.PyICKindMask == value.PyICInstStore {
			r.setICWord(s, e, value.PyICKindOff, w|value.PyICShaped)
			r.setICWord(s, e, value.PyICLocOff, r.icShapeLoc(ref, i))
			if r.heap.ReadU32(sh, value.ShapeNPropsOff) == i+1 && r.heap.ReadU32(sh, value.ShapeKeyOff) == k {
				r.setICWord(s, e, value.PyICPrevOff, r.heap.ReadU32(sh, value.ShapeParentOff))
			}
		}
	}
}

// builtinsIn is the builtins dict a name the running frame's globals lack is read from
// (frameBuiltin), 0 before the builtins module exists.
func (r *Runtime) builtinsIn() mem.Ref {
	if b := r.curBuiltins(); b != 0 {
		return b
	}
	return r.builtinsDict
}

// watchDict marks dict d (value.ObjAppendProto) so that a key added to it moves the watched-dict
// epoch on (dictGrew); marking moves it on too, as the cell may be a dead watched dict's.
func (r *Runtime) watchDict(d mem.Ref) {
	if f := r.heap.ReadU32(uint32(d), value.ObjFlagsOff); f&value.ObjAppendProto == 0 {
		r.heap.WriteU32(uint32(d), value.ObjFlagsOff, f|value.ObjAppendProto)
		r.bumpDictEpoch()
	}
}

// dictGrew is told that the mapping ref is about to gain a key: when it or a mapping it reads
// through is watched, the watched-dict epoch moves on.
func (r *Runtime) dictGrew(ref mem.Ref) {
	for ref != 0 && r.m.Cell(ref).Tag == value.TagObject {
		if r.heap.ReadU32(uint32(ref), value.ObjFlagsOff)&value.ObjAppendProto != 0 {
			r.bumpDictEpoch()
			return
		}
		ref = mem.Ref(r.heap.ObjInternal(uint32(ref)))
	}
}

// dictTable is the hash table dict d keeps its entries in, 0 for entry storage.
func (r *Runtime) dictTable(d mem.Ref) uint32 {
	if st := r.dictEntries(d); r.isTable(st) {
		return uint32(st)
	}
	return 0
}

// globalSlot is the slot of the cached global of entry e in the module globals g, as setGlobalIn finds
// it: the table cell holding it, and the slot.
func (r *Runtime) globalSlot(s *icSites, e int, g mem.Ref) (uint32, mem.Ref, bool) {
	if g == 0 || r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask != value.PyICGlobal || uint32(g) != r.icWord(s, e, value.PyICOwnerOff) {
		return 0, 0, false
	}
	t, i := r.icWord(s, e, value.PyICAuxOff), r.icWord(s, e, value.PyICIndexOff)
	if r.heap.ObjInternal(uint32(g)) != t {
		return 0, 0, false
	}
	if _, ok := r.icTableValue(t, i, r.icWord(s, e, value.PyICKeyOff)); !ok {
		return 0, 0, false
	}
	gm := r.heap.HtGeometry(t)
	return t, mem.Ref(t) + mem.CellHeaderSize + mem.Ref(gm.DataBase+i*gm.Stride+16), true
}

// icTableValue is table t's entry i's value while its key is still the str cell key.
func (r *Runtime) icTableValue(t, i, key uint32) (Value, bool) {
	if i >= r.heap.ReadU32(t, value.HTUsedOff) {
		return Value{}, false
	}
	g := r.heap.HtGeometry(t)
	if k := r.heap.HtKey(t, g.DataBase, g.Stride, i); k.Kind != value.KindString || uint32(k.Payload) != key {
		return Value{}, false
	}
	return r.heap.HtValue(t, g.DataBase, g.Stride, i), true
}

// globalCached is the global read of Strings[name] (globalIn) at an instruction with cache entry e.
func (r *Runtime) globalCached(s *icSites, e int, u *codeUnit, g mem.Ref, name int) (Value, error) {
	if g == 0 && u.base == 0 {
		// The program's own globals are a slot table already.
		if v := r.globalAt(name); v.Kind != model.KUnbound {
			return v, nil
		}
	}
	if e >= 0 {
		if v, ok := r.globalHit(s, e, u, g, name); ok {
			return v, nil
		}
	}
	v, err := r.globalIn(u, g, name)
	if err == nil && e >= 0 {
		r.fillGlobal(s, e, u, g, name)
	}
	return v, err
}

// globalFast is globalCached's hit of name, entry e of s, in globals g of unit u (for 0 the program's
// own, a slot table, or for code compiled at run time the dict of the names the program never names)
// or the builtins, reading the cache entry and the table straight from the arena: the hit is a
// handful of loads. builtins is the running frame's.
func (r *Runtime) globalFast(s *icSites, e int, u *codeUnit, g, builtins mem.Ref, name int) (Value, bool) {
	if g == 0 {
		if u.base != 0 {
			if g = r.extraGlobals; g == 0 {
				return Value{}, false
			}
		} else if v := r.globalAt(name); v.Kind != model.KUnbound {
			return v, true
		}
	}
	buf := r.m.Bytes()
	at := int(s.cell) + mem.CellHeaderSize + e
	ent := buf[at : at+value.PyICSize : at+value.PyICSize]
	u32 := func(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }
	cell := func(ref uint32, off int) uint32 {
		return binary.LittleEndian.Uint32(buf[int(ref)+mem.CellHeaderSize+off:])
	}
	if u32(ent[value.PyICOwnerOff:]) != uint32(g) {
		return Value{}, false
	}
	var t uint32
	switch u32(ent[value.PyICKindOff:]) & value.PyICKindMask {
	case value.PyICGlobal:
		if t = u32(ent[value.PyICAuxOff:]); g == 0 || cell(uint32(g), value.ObjInternalOff) != t {
			return Value{}, false
		}
	case value.PyICBuiltin:
		// The program's globals hold no name the builtins entry shadows (globalAt above); a
		// module's must not have grown one since it was cached.
		if g != 0 && (u32(ent[value.PyICVersionOff:]) != r.dictEpoch || cell(uint32(g), value.ObjFlagsOff)&value.ObjAppendProto == 0) {
			return Value{}, false
		}
		b := builtins
		if b == 0 {
			b = r.builtinsDict
		}
		if t = u32(ent[value.PyICTableOff:]); b == 0 || uint32(b) != u32(ent[value.PyICAuxOff:]) || cell(uint32(b), value.ObjInternalOff) != t {
			return Value{}, false
		}
	default:
		return Value{}, false
	}
	i := u32(ent[value.PyICIndexOff:])
	if i >= cell(t, value.HTUsedOff) {
		return Value{}, false
	}
	off := int(t) + mem.CellHeaderSize + int(heap.HtDataBase(cell(t, value.HTBucketCntOff))+i*cell(t, value.HTStrideOff))
	kv := buf[off : off+32 : off+32]
	if binary.LittleEndian.Uint64(kv) != value.KindString || uint32(binary.LittleEndian.Uint64(kv[8:])) != u32(ent[value.PyICKeyOff:]) {
		return Value{}, false
	}
	return Value{Kind: binary.LittleEndian.Uint64(kv[16:]), Payload: binary.LittleEndian.Uint64(kv[24:])}, true
}

// plainInst reads from the arena that obj is an instance of class owner at type version ver without
// internal data, whose builtin base, if any, is not super's (readClass): the receiver an instance
// entry was cached for. buf is the arena.
func (r *Runtime) plainInst(buf []byte, obj Value, owner, ver uint32) bool {
	if obj.Kind != model.KObj {
		return false
	}
	body := int(obj.Payload) + mem.CellHeaderSize
	u64 := func(off int) uint64 { return binary.LittleEndian.Uint64(buf[body+off:]) }
	if u64(instClassOff) != model.KClass || u64(instClassOff+8) != uint64(owner) ||
		uint32(binary.LittleEndian.Uint64(buf[int(owner)+mem.CellHeaderSize+leadOff(clsVersion)+8:])) != ver ||
		uint32(u64(value.ObjInternalOff)) != 0 {
		return false
	}
	return u64(instBaseOff) != model.KSuper
}

// icEntryBytes is entry e of s in the arena buf.
func icEntryBytes(buf []byte, s *icSites, e int) []byte {
	at := int(s.cell) + mem.CellHeaderSize + e
	return buf[at : at+value.PyICSize : at+value.PyICSize]
}

func icU32(b []byte) uint32 { return binary.LittleEndian.Uint32(b) }

// attrFast is attrHit's hit of an instance's own value (PyICInstValue, not shadowed) in its direct
// entries, read straight from the arena, or of a module's own attribute (PyICModule); false for
// anything else, which attrHit takes.
func (r *Runtime) attrFast(s *icSites, e int, obj Value) (Value, bool) {
	buf := r.m.Bytes()
	ent := icEntryBytes(buf, s, e)
	w := icU32(ent[value.PyICKindOff:])
	if w&value.PyICKindMask == value.PyICModule {
		return r.moduleHit(s, e, obj)
	}
	if w&(value.PyICKindMask|value.PyICShaped) == value.PyICInstValue|value.PyICShaped {
		loc := icU32(ent[value.PyICLocOff:])
		if loc == 0 || !r.icShaped(s, e, obj, icU32(ent[value.PyICAuxOff:])) || w&value.PyICShadow != 0 && !r.icDescHolds(s, e) {
			return Value{}, false
		}
		cell := int(obj.Payload)
		if loc&value.PyICLocExt != 0 {
			cell = int(binary.LittleEndian.Uint32(buf[cell+mem.CellHeaderSize+value.ObjNextOff:]))
			loc &^= value.PyICLocExt
		}
		p := cell + int(loc)
		return Value{Kind: binary.LittleEndian.Uint64(buf[p:]), Payload: binary.LittleEndian.Uint64(buf[p+8:])}, true
	}
	if w&(value.PyICKindMask|value.PyICShaped) == value.PyICClassValue|value.PyICShaped {
		// A class attribute that binds to nothing (a number, a string, None) of a shaped instance,
		// whose shape says it has no entry of the name.
		at := int(s.cell) + mem.CellHeaderSize + e + value.PyICValueOff
		cv := Value{Kind: binary.LittleEndian.Uint64(buf[at:]), Payload: binary.LittleEndian.Uint64(buf[at+8:])}
		if icU32(ent[value.PyICAuxOff:]) != 0 || mayCount(cv.Kind) || !r.icShaped(s, e, obj, icU32(ent[value.PyICIndexOff:])) {
			return Value{}, false
		}
		return cv, true
	}
	if w&value.PyICKindMask != value.PyICInstValue || w&(value.PyICShaped|value.PyICShadow) != 0 ||
		!r.plainInst(buf, obj, icU32(ent[value.PyICOwnerOff:]), icU32(ent[value.PyICVersionOff:])) {
		return Value{}, false
	}
	ref := uint32(obj.Payload)
	i := icU32(ent[value.PyICIndexOff:])
	if i >= r.heap.ReadU32(ref, value.ObjCountOff) || int(i) >= r.heap.DirectCap(ref) {
		return Value{}, false
	}
	p := int(ref) + mem.CellHeaderSize + value.ObjEntriesOff + int(i)*value.PropEntrySize
	pe := buf[p : p+value.PropEntrySize : p+value.PropEntrySize]
	if icU32(pe[value.PropNameOff:]) != icU32(ent[value.PyICKeyOff:]) || icU32(pe[value.PropFlagsOff:])&(value.PropDeleted|value.PropPrivate) != 0 {
		return Value{}, false
	}
	return Value{Kind: binary.LittleEndian.Uint64(pe[value.PropValueOff:]), Payload: binary.LittleEndian.Uint64(pe[value.PropValueOff+8:])}, true
}

// storeFast is setAttrAt's hit for a plain instance's own entry (PyICInstStore): the cell the entry
// is in and its value slot.
func (r *Runtime) storeFast(s *icSites, e int, obj Value) (uint32, mem.Ref, bool) {
	switch r.icWord(s, e, value.PyICKindOff) & (value.PyICKindMask | value.PyICShaped) {
	case value.PyICInstStore | value.PyICShaped:
		if !r.icShaped(s, e, obj, r.icWord(s, e, value.PyICAuxOff)) {
			return 0, 0, false
		}
		cell, off := r.icShapedEntry(uint32(obj.Payload), r.icWord(s, e, value.PyICIndexOff), r.icWord(s, e, value.PyICLocOff))
		return cell, mem.Ref(cell) + mem.CellHeaderSize + mem.Ref(off+value.PropValueOff), true
	case value.PyICInstStore:
	default:
		return 0, 0, false
	}
	if !r.icInstance(s, e, obj) {
		return 0, 0, false
	}
	cell, off, ok := r.icEntryAt(uint32(obj.Payload), r.icWord(s, e, value.PyICIndexOff), r.icWord(s, e, value.PyICKeyOff))
	if !ok {
		return 0, 0, false
	}
	return cell, mem.Ref(cell) + mem.CellHeaderSize + mem.Ref(off+value.PropValueOff), true
}

// methodFast is attrHit's hit, for a method load, of a Python function a plain instance's class
// holds (PyICClassValue with no class of its own to check), the instance owning no entry of
// the name, or of a builtin type's method (PyICTypeMethod): the function and the receiver it binds to;
// or a module's own attribute (PyICModule), which binds to nothing.
func (r *Runtime) methodFast(s *icSites, e int, obj Value) (Value, Value, bool) {
	buf := r.m.Bytes()
	ent := icEntryBytes(buf, s, e)
	w := icU32(ent[value.PyICKindOff:])
	if w&value.PyICKindMask == value.PyICModule {
		// A module's own attribute: no self.
		v, ok := r.moduleHit(s, e, obj)
		return v, Value{}, ok
	}
	if w&value.PyICKindMask == value.PyICTypeMethod {
		// A builtin type's method, by the receiver's kind.
		if obj.Kind != uint64(icU32(ent[value.PyICOwnerOff:])) {
			return Value{}, Value{}, false
		}
		at := int(s.cell) + mem.CellHeaderSize + e + value.PyICValueOff
		return Value{Kind: binary.LittleEndian.Uint64(buf[at:]), Payload: binary.LittleEndian.Uint64(buf[at+8:])}, obj, true
	}
	if w&(value.PyICKindMask|value.PyICShaped) == value.PyICClassValue|value.PyICShaped {
		// The shape says the instance has no entry of the name.
		if icU32(ent[value.PyICAuxOff:]) != 0 || !r.icShaped(s, e, obj, icU32(ent[value.PyICIndexOff:])) {
			return Value{}, Value{}, false
		}
		at := int(s.cell) + mem.CellHeaderSize + e + value.PyICValueOff
		cv := Value{Kind: binary.LittleEndian.Uint64(buf[at:]), Payload: binary.LittleEndian.Uint64(buf[at+8:])}
		return cv, obj, cv.Kind == value.KindFunction
	}
	if w&value.PyICKindMask != value.PyICClassValue || w&value.PyICShaped != 0 || icU32(ent[value.PyICAuxOff:]) != 0 ||
		!r.plainInst(buf, obj, icU32(ent[value.PyICOwnerOff:]), icU32(ent[value.PyICVersionOff:])) {
		return Value{}, Value{}, false
	}
	at := int(s.cell) + mem.CellHeaderSize + e + value.PyICValueOff
	cv := Value{Kind: binary.LittleEndian.Uint64(buf[at:]), Payload: binary.LittleEndian.Uint64(buf[at+8:])}
	ref := uint32(obj.Payload)
	if cv.Kind != value.KindFunction || r.heap.Shape(ref) != 0 {
		return Value{}, Value{}, false
	}
	if _, _, _, own := r.heap.OwnEntry(ref, icU32(ent[value.PyICKeyOff:]), value.PropPrivate); own {
		return Value{}, Value{}, false
	}
	return cv, obj, true
}

func (r *Runtime) globalHit(s *icSites, e int, u *codeUnit, g mem.Ref, name int) (Value, bool) {
	if g == 0 && u.base != 0 {
		if g = r.extraGlobals; g == 0 {
			return Value{}, false
		}
	}
	switch r.icWord(s, e, value.PyICKindOff) & value.PyICKindMask {
	case value.PyICGlobal:
		if g == 0 || uint32(g) != r.icWord(s, e, value.PyICOwnerOff) || r.heap.ObjInternal(uint32(g)) != r.icWord(s, e, value.PyICAuxOff) {
			break
		}
		return r.icTableValue(r.icWord(s, e, value.PyICAuxOff), r.icWord(s, e, value.PyICIndexOff), r.icWord(s, e, value.PyICKeyOff))
	case value.PyICBuiltin:
		if uint32(g) != r.icWord(s, e, value.PyICOwnerOff) {
			break
		}
		if g == 0 {
			if r.globalAt(name).Kind != model.KUnbound {
				break
			}
		} else if r.icWord(s, e, value.PyICVersionOff) != r.dictEpoch || r.heap.ReadU32(uint32(g), value.ObjFlagsOff)&value.ObjAppendProto == 0 {
			break
		}
		b, t := r.builtinsIn(), r.icWord(s, e, value.PyICTableOff)
		if b == 0 || uint32(b) != r.icWord(s, e, value.PyICAuxOff) || r.heap.ObjInternal(uint32(b)) != t {
			break
		}
		return r.icTableValue(t, r.icWord(s, e, value.PyICIndexOff), r.icWord(s, e, value.PyICKeyOff))
	}
	return Value{}, false
}

// setGlobalIn is the store of v as global name into globals dict g (dictSetStr) at an instruction
// with cache entry e: a PyICGlobal entry names the table entry the name already has.
func (r *Runtime) setGlobalIn(s *icSites, e int, g mem.Ref, name string, v Value) error {
	if e >= 0 && r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask == value.PyICGlobal && uint32(g) == r.icWord(s, e, value.PyICOwnerOff) {
		t, i := r.icWord(s, e, value.PyICAuxOff), r.icWord(s, e, value.PyICIndexOff)
		// The table is read only while g still owns it: one it regrew from may be freed.
		if r.heap.ObjInternal(uint32(g)) == t {
			if _, ok := r.icTableValue(t, i, r.icWord(s, e, value.PyICKeyOff)); ok {
				gm := r.heap.HtGeometry(t)
				r.tableStore(t, int(gm.DataBase+i*gm.Stride+16), v)
				return nil
			}
		}
	}
	if err := r.dictSetStr(g, name, v); err != nil {
		return err
	}
	if e < 0 || !cacheableName(name) || !r.icTakesFills(s, e) {
		return nil
	}
	if t := r.dictTable(g); t != 0 && r.heap.ObjInternal(uint32(g)) == t {
		if i, key, ok := r.dictStrIndex(mem.Ref(t), name); ok {
			r.icSet(s, e, value.PyICGlobal, 0, uint32(g), key, i, t, Value{})
		}
	}
	return nil
}

// fillGlobal records in entry e where global Strings[name] was found: the globals dict's entry, or
// the builtins' entry for a name the globals (a dict, or the program's slot table) lack. Code compiled
// at run time in __main__ caches only the names the program's own code never names, whose globals
// are a dict (globalsExtra).
func (r *Runtime) fillGlobal(s *icSites, e int, u *codeUnit, g mem.Ref, name int) {
	str := u.art.Strings[name]
	if g == 0 {
		if u.base == 0 {
			if r.globalAt(name).Kind != model.KUnbound {
				return
			}
		} else if _, ok := r.nameIndex(str); ok {
			return
		} else {
			x, err := r.globalsExtra()
			if err != nil {
				return
			}
			g = x
		}
	}
	if !cacheableName(str) {
		return
	}
	if !r.icTakesFills(s, e) {
		return
	}
	if g != 0 {
		t := r.dictTable(g)
		if t == 0 || r.heap.ObjInternal(uint32(g)) != t {
			return
		}
		if i, key, ok := r.dictStrIndex(mem.Ref(t), str); ok {
			r.icSet(s, e, value.PyICGlobal, 0, uint32(g), key, i, t, Value{})
			return
		}
	}
	b := r.builtinsIn()
	t := r.dictTable(b)
	if b == 0 || t == 0 || r.heap.ObjInternal(uint32(b)) != t {
		return
	}
	i, key, ok := r.dictStrIndex(mem.Ref(t), str)
	if !ok {
		return
	}
	if g != 0 {
		r.watchDict(g)
	}
	r.icSet(s, e, value.PyICBuiltin, r.dictEpoch, uint32(g), key, i, uint32(b), Value{})
	r.setICWord(s, e, value.PyICTableOff, t)
}
