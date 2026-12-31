package value

// Hidden-class (shape) cell layouts, docs/45. An object's ObjShapeOff word names its TagShape, 0 =
// unshaped: a claim of nothing. A shape S claims, for every object X whose word names it: X's entries
// are, in order, the keys and attributes of the edges from S's root down to S, with no tombstone, X's
// prototype is S's, and X is a plain, extensible object of a plain cell.

// TagShape cell body: one edge of a transition tree.
const (
	ShapeParentOff = 0  // u32: the shape this one extends, 0 = a root
	ShapeKeyOff    = 4  // u32: the edge's key, an interned name or a TagSymbol ref; 0 at a root
	ShapeAttrsOff  = 8  // u32: the added entry's PropFlags (ShapeAttrMask) and ShapeAttrShared
	ShapeNPropsOff = 12 // u32: the entries of an object of this shape; the edge added entry nprops-1
	ShapeFlagsOff  = 16 // u32: ShapeFlag bits over every edge from the root, for one-load predicates
	ShapeProtoOff  = 20 // u32: the prototype of every object of this shape (0 = null)
	ShapeTransOff  = 24 // u32: the outgoing transitions: 0, the one child TagShape, or a TagShapeTrans
	ShapeCountOff  = 28 // u32: at a root, how many shapes its tree holds (ShapeTreeBudget)
	ShapeRootOff   = 32 // u32: the tree's root; a root names itself
	ShapeLayoutOff = 36 // u32: the tree's ShapeLayout, the same in every shape of it
	ShapeLookupOff = 40 // u32: the shape's TagShapeLookup, 0 = none built: written once, immutable after
	// ShapeValueDispOff (u32) is the byte displacement, from an object's cell address (header included),
	// of the value of the edge's entry when that entry is direct (ShapeDirectValueDisp); 0 at a root
	// and when the entry lives in extension storage.
	ShapeValueDispOff = 44
	ShapeBodySize     = 48

	// ShapeTableBytesOff is a root's attributes word, which a root has no edge for: the bytes of its
	// tree's transition and lookup tables, which a kernel that makes a table adds to.
	ShapeTableBytesOff = ShapeAttrsOff

	// ShapeAttrShared marks an edge whose entry's value is a shared slot (a KindBox).
	ShapeAttrShared = 1 << 8
	// ShapeAttrMask is the part of an entry's PropFlags an edge records: all but PropDeleted, which a
	// shaped object never carries.
	ShapeAttrMask = PropWritable | PropEnumerable | PropConfigurable | PropAccessor | PropPrivate

	// MaxShapedProps bounds the entries of a shaped object: past it the object is unshaped.
	MaxShapedProps = 64
	// ShapeTreeBudget bounds the shapes of one tree: past it a new transition demotes, so a stream of
	// objects with ever-new keys (JSON documents) cannot grow a tree without end.
	ShapeTreeBudget = 4096
)

// A tree's layout (ShapeLayoutOff) is part of its root's identity with the prototype: the kind of cell its
// objects have and its direct capacity, so a shape places every entry: index i < capacity is direct, at
// ShapeDirectValueDisp(i), and the rest fill ExtProps-entry extension cells in order.
const (
	ShapeLayoutCapMask   = 0xff
	ShapeLayoutKindShift = 8

	ShapeKindPlain  = 0 // a plain object cell (DirectProps entries)
	ShapeKindPyInst = 1 // a Python instance
	ShapeKindFunc   = 2 // reserved: a function object's named properties
	ShapeKindExotic = 3 // reserved: an exotic object's named properties
)

// ShapeLayout is the layout word of a tree of kind with capacity direct entries.
func ShapeLayout(kind, capacity uint32) uint32 { return kind<<ShapeLayoutKindShift | capacity }

// ShapeLayoutCap is layout's direct capacity.
func ShapeLayoutCap(layout uint32) uint32 { return layout & ShapeLayoutCapMask }

// ShapePlainLayout is the layout of plain objects' trees.
const ShapePlainLayout = ShapeKindPlain<<ShapeLayoutKindShift | DirectProps

// shapeCellHeader is mem.CellHeaderSize, which this package cannot import (heap's tests hold them equal).
const shapeCellHeader = 8

// ShapeDirectValueDisp is the byte displacement, from an object's cell address (header included), of
// the value of its direct entry i: an inline cache's way keeps it, and a hit loads the value at once.
func ShapeDirectValueDisp(i uint32) uint32 {
	return shapeCellHeader + ObjEntriesOff + i*PropEntrySize + PropValueOff
}

// ShapeMetaBudget bounds, in bytes, the shape metadata of one VM (shapes, transition and lookup
// tables) across every tree, and an eighth of the arena bounds it further: past it no new shape or
// table is made and objects stay unshaped. A dead tree's bytes return to it.
const ShapeMetaBudget = 4 << 20

// ShapeFlag bits (ShapeFlagsOff), inherited down the tree.
const (
	ShapeHasAccessor = 1 << 0 // some entry is an accessor
	ShapeHasNonEnum  = 1 << 1 // some public string key is not enumerable
	ShapeHasPrivate  = 1 << 2 // some entry is a private element
	ShapeHasSymbol   = 1 << 3 // some key is a symbol
	ShapeHasShared   = 1 << 4 // some entry's value is a shared slot
)

// ShapeClosed, in ShapeFlagsOff but never inherited, marks a shape that gains no more transitions:
// its tree's budget is spent or its objects have MaxShapedProps entries. An append its transitions
// do not answer demotes the object, in machine code as in Go.
const (
	ShapeClosedBit = 31
	ShapeClosed    = 1 << ShapeClosedBit
)

// ShapedObjFlags are the object flags a shaped object may carry: latches and the summary of its names,
// which change no layout.
const ShapedObjFlags = ObjHasIndexedEntry | ObjAppendProto | ObjNamesMask

// TagShapeTrans body: {cap u32, used u32, cap × {key u32, attrs u32, child u32, _ u32}}, open
// addressing with linear probing; key 0 marks an empty way (a real key is never 0).
const (
	ShapeTransCapOff     = 0
	ShapeTransUsedOff    = 4
	ShapeTransEntriesOff = 8
	ShapeTransEntrySize  = 16
)

// TagShapeRoots body: {cap u32, used u32, cap × {proto u32, layout u32, root u32, _ u32}}, probed as a
// transition table by (proto, layout) (ShapeTransHash); root 0 marks an empty way (proto 0 is none).
const (
	ShapeRootsCapOff     = 0
	ShapeRootsUsedOff    = 4
	ShapeRootsEntriesOff = 8
	ShapeRootsEntrySize  = 16
	ShapeRootsRootOff    = 8
	ShapeRootsMinCap     = 64
)

// MirrorPlainRootsOff is the body offset, in the sweep-gen mirror cell (mem.HdrSweepMirror), of the
// running realm's %Object.prototype% roots by direct capacity: a u32 for each capacity 0 through
// PlainExactMax, 0 for one no plain object is born with. A kernel's first append to an empty object
// takes the root of its own capacity there.
const MirrorPlainRootsOff = 20

// MirrorChainEpochOff is the body offset, in the mirror cell, of the chain epoch.
const MirrorChainEpochOff = 16

// The cache of a tier-2 birth site (baseline.Tier2Request.Births), at these offsets of BirthSize
// bytes: what an inline birth checks and writes, as Go last validated it.
const (
	BirthFnOff      = 0  // u32: the constructor, 0 for a literal
	BirthEpochOff   = 4  // u32: the chain epoch
	BirthProtoOff   = 8  // u32: the prototype
	BirthRootOff    = 12 // u32: the root shape a constructor's instance takes
	BirthShapesOff  = 16 // MaxBirthAppends u32s: the shape each append gives
	BirthEntryOff   = BirthShapesOff + 4*MaxBirthAppends
	BirthMissOff    = BirthEntryOff + 4 // u32: fills that found another constructor or prototype
	// BirthExtOff is nonzero when the constructor's "prototype" entry is in its first extension
	// block, BirthEntryOff then from that block and otherwise from the constructor.
	BirthExtOff     = BirthMissOff + 4
	BirthSize       = BirthExtOff + 4
	MaxBirthAppends = 16
)

// MirrorNullRootOff is the body offset, in the sweep-gen mirror cell, of the root of the plain
// objects of no prototype and the default capacity (DirectProps), the ones Object.create(null)
// makes: a u32, 0 while shapes are off.
const MirrorNullRootOff = MirrorPlainRootsOff + 4*(PlainExactMax+1)

// ShapeTransHash is a transition table's probe start for (key, attrs) in a table of capn ways.
func ShapeTransHash(key, attrs, capn uint32) uint32 {
	return ((key ^ attrs<<24) * 0x9E3779B1 >> 7) & (capn - 1)
}

// Shape-keyed inline cache way (TagShapeIC cells are arrays of them), one geometry for JS and Python.
// A way with Shape 0 is empty; a probe rejects an unshaped receiver before comparing. Every guard is
// checked before any write, and an append publishes Next into the receiver's shape word last.
//
//	mode     (+0)  ShapeIC* below in the low byte; bits 8 and up count refills
//	shape    (+4)  the receiver's shape
//	key      (+8)  the name
//	loc      (+12) the value's byte displacement from the holder's cell address (header included)
//	guard    (+16) the arena offset of a u32 guard word, 0 = none: a JS prototype arm's validity word
//	               (nonzero = valid), a Python arm's class version tag
//	version  (+20) the value the guard word must hold (Python)
//	holder   (+24) the object holding the value, 0 = the receiver
//	next     (+28) an append's shape after it
//	owner    (+32) Python: the receiver's class; a JS append: the entry's attributes
//	aux      (+36) Python: the storage guard; a JS append: the object flag bits it ORs in
//	guard2   (+40) a second guard word's offset (a descriptor type, a metaclass), 0 = none
//	version2 (+44) the value guard2 must hold
//	cached   (+48) a borrowed Value (16 bytes), never an owning reference
//
// The cells are weak: after a mark, a way naming a dead shape, holder, next shape or owner, or whose
// cached value's cell died, is zeroed before the sweep (heap.Tracer.ClearDeadShapes).
const (
	ShapeICModeOff     = 0
	ShapeICShapeOff    = 4
	ShapeICKeyOff      = 8
	ShapeICLocOff      = 12
	ShapeICGuardOff    = 16
	ShapeICVersionOff  = 20
	ShapeICHolderOff   = 24
	ShapeICNextOff     = 28
	ShapeICOwnerOff    = 32
	ShapeICAuxOff      = 36
	ShapeICGuard2Off   = 40
	ShapeICVersion2Off = 44
	ShapeICCachedOff   = 48
	ShapeICWaySize     = 64

	ShapeICModeMask = 0xff
)

// ShapeIC way modes.
const (
	ShapeICEmpty      = 0
	ShapeICOwnRead    = 1 // the receiver's own data entry at loc
	ShapeICOwnStore   = 2 // a store into the receiver's own writable data entry at loc
	ShapeICProtoRead  = 3 // holder's data entry at loc, the guard word certifying the lookup
	ShapeICAppend     = 4 // a new entry at loc-PropValueOff, then the receiver takes next
	ShapeICPyInstRead = 5 // a Python instance's own entry at loc under the class version
	ShapeICPyMethod   = 6 // a Python method load: cached is the class's function, the instance shadows none
	ShapeICPyStore    = 7 // a Python store into the instance's own entry at loc
)
