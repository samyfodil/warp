package value

// Python's per-site attribute and global caches (CPython 3.12's specialized LOAD_ATTR, STORE_ATTR
// and LOAD_GLOBAL): each Python function that runs gets one TagInlineCache cell of PyICSize entries,
// one per attribute or global instruction. The interpreter fills an entry from what its slow path
// found and later instructions take the entry's answer while its guards hold; native code reads the
// same entries.
//
//	kind    (+0)  PyIC* below in the low byte; bits 8 and up count the refills that replaced the
//	              entry with one of another kind or owner (past PyICMaxRefills the site is PyICMega).
//	version (+4)  the class's version tag (attribute kinds), the watched-dict epoch (PyICBuiltin) or
//	              the module cell's entry count (PyICModule).
//	owner   (+8)  the receiver's class cell (attribute kinds), the module (PyICModule) or the globals
//	              dict (global kinds; 0 for the program's slot table).
//	key     (+12) the name's interned property key (attribute kinds) or its str cell (global kinds).
//	index   (+16) the entry index of the name in the instance, the globals or the builtins; for a
//	              class attribute that is an instance of a class, that class's version tag.
//	aux     (+20) the dict's table (PyICGlobal, PyICModule), the builtins dict (PyICBuiltin), or
//	              the class of a class attribute that is an instance of one (PyICClassValue,
//	              PyICClassAttr), else 0.
//	value   (+24) the class attribute a PyICClassValue, PyICDataDesc or PyICClassAttr entry found (16
//	              bytes). The cell is untraced: the value is the class's, which the class's version
//	              tag proves unchanged. A global kind keeps a table there instead (PyICTableOff).
//
// With hidden classes (docs/45), an instance kind filled from a shaped receiver keeps that receiver's
// shape, which a receiver of the same shape and a class still of the entry's version tag passes on
// one compare each (the tag is the class's, read through the receiver: tags are never reused):
//
//	PyICInstValue, PyICInstStore: aux the shape (0: filled from an unshaped receiver); the value's
//	              words: PyICLocOff the entry value's byte offset from the receiver's cell ref, or for
//	              an entry in the first extension cell PyICLocExt and the offset from that cell's ref
//	              (0 past it), PyICPrevOff (a store) the shape before the entry's append.
//	PyICInstValue: PyICDescOff the class attribute the entry shadows when it is an instance (a
//	              non-data descriptor, as Django's cached_property), PyICDescClsOff its class,
//	              PyICDescVerOff that class's tag; 0 for none.
//	PyICClassValue whose aux is 0 (the class attribute is no instance): index the shape a receiver
//	              of which has no entry of its own under the name, 0 for none known.
//	PyICDataDesc of a slot member, filled from an instance whose slot values are made: aux the
//	              member's index plus one, index the slot values' private entry's index in the
//	              direct block, key that entry's name; aux 0 for any other descriptor.
//
// The globals and the builtins are dicts, whose entries live in a hash table (value.HT*): a global
// kind's index is the entry's data index in the table and its key the key's str cell, trusted while
// the dict still reads through that table and the entry there still has that key. A PyICGlobal's aux
// is the globals' table; a PyICBuiltin's aux is the builtins dict and PyICTableOff its table.
const (
	PyICKindOff    = 0
	PyICVersionOff = 4
	PyICOwnerOff   = 8
	PyICKeyOff     = 12
	PyICIndexOff   = 16
	PyICAuxOff     = 20
	PyICValueOff   = 24
	PyICTableOff   = PyICValueOff
	PyICSize       = 40

	// PyClsVersionOff is the body offset of a Python class cell's version tag's value: the class's
	// seventh leading entry (py/runtime clsVersion), whose payload is the tag.
	PyClsVersionOff = ObjEntriesOff + 6*PropEntrySize + PropValueOff
	// PyClsPlanOff is the body offset of the value of its construct plan (py/runtime clsPlan), whose
	// payload is the plan cell's body offset, 0 for none.
	PyClsPlanOff = ObjEntriesOff + 7*PropEntrySize + PropValueOff

	// PyModDictOff is the body offset of a Python module cell's dict value: the module's second
	// leading entry (py/runtime moduleDictValue).
	PyModDictOff = ObjEntriesOff + 1*PropEntrySize + PropValueOff

	PyICLocOff     = PyICValueOff
	PyICPrevOff    = PyICValueOff + 4
	PyICDescOff    = PyICValueOff + 4
	PyICDescClsOff = PyICValueOff + 8
	PyICDescVerOff = PyICValueOff + 12

	// The megamorphic cache (V8's megamorphic stub cache): a PyICMega site keeps an entry per class
	// of its receivers' in one table of PyMegaSlots slots, mem.HdrPyMegaIC's, in one of the PyMegaWays
	// slots of the set PyMegaSet gives the site's entry and the class. A slot is its tag, the u64
	// PyMegaTag of the class and the site (PyMegaTagOff; the site entry's arena offset is its high
	// half, at PyMegaSiteOff), then an entry as the site's own (PyMegaEntryOff), which attribute
	// templates take as they take the site's.
	PyMegaSetBits   = 10
	PyMegaWays      = 4
	PyMegaSlots     = PyMegaWays << PyMegaSetBits
	PyMegaSlotSize  = 64
	PyMegaSlotShift = 6
	PyMegaSetShift  = PyMegaSlotShift + 2
	PyMegaTagOff    = 0
	PyMegaSiteOff   = 4
	PyMegaEntryOff  = 8
	PyMegaHash      = 0x9E3779B97F4A7C15

	PyICKindMask   = 0xff
	PyICMaxRefills = 16
	PyICRefillMask = 0xff
	PyICLocExt     = 1 << 31

	// PyICShaped, in the kind word, marks an entry filled from a shaped receiver (its shape words
	// hold); PyICShadow an PyICInstValue whose PyICDesc* words name the class attribute it shadows.
	PyICShaped = 1 << 30
	PyICShadow = 1 << 29
	// PyICSelfMethod marks a PyICClassValue whose class attribute is a builtin method, which a method
	// load gives with the receiver as self, as it gives a function.
	PyICSelfMethod = 1 << 28
)

// Entry kinds.
const (
	PyICEmpty      = 0
	PyICInstValue  = 1  // the instance's own entry at index
	PyICInstStore  = 2  // a store into the instance's own entry at index
	PyICClassValue = 3  // found on the class, the instance has no entry of its own under the name
	PyICDataDesc   = 4  // a data descriptor on the class (property, slot member, native getset); a store: a member
	PyICClassAttr  = 5  // an attribute of the class itself, a plain value
	PyICGlobal     = 6  // the globals dict's entry at index (read, or stored to)
	PyICBuiltin    = 7  // the builtins' entry at index; the globals lack the name
	PyICMega       = 8  // a site whose receivers vary: never filled again
	PyICModule     = 9  // a module's dict entry: owner the module, version its cell's entry count
	PyICTypeMethod = 10 // a method load's builtin type method: owner the receiver's kind, value the method
	// PyICSuperMethod is super().name's function (OpPySuperMethod) for an instance self of class owner
	// at version and a __class__ of aux: the MRO of owner, after aux, finds it. key is the builtin
	// super's type id, which R[B] must be.
	PyICSuperMethod = 11
	// PyICSubscrBase is a subscript, a store to one or a membership test (OpPyGetItem, OpPySetItem,
	// OpPyContains) of an instance of class owner at version, whose special method is dict's own: the
	// instance's builtin base dict answers.
	PyICSubscrBase = 12
	// PyICCallKw is a keyword call (OpPyCallKw) of a function of code owner with no *args or
	// **kwargs, each keyword naming a parameter past the positionals: the call template moves the
	// positionals to the first parameters, fills the parameters from aux on from the linked defaults,
	// then moves keyword i's value to the parameter byte PyICKeyOff+i of the entry holds (key and
	// index, 8 bytes). aux is the first parameter past the positionals that no keyword names. version
	// is 1, or 2 for a method call whose self slot is unbound.
	PyICCallKw = 13
	// PyCallKwMax is the most keywords a PyICCallKw entry maps.
	PyCallKwMax = 8
)

// PyMegaSet is the megamorphic cache's body offset of the set of the site whose entry is at arena
// offset site and a receiver of class cls: its first slot.
func PyMegaSet(site, cls uint32) uint32 {
	return uint32(PyMegaTag(site, cls)*PyMegaHash>>(64-PyMegaSetBits)) << PyMegaSetShift
}

// PyMegaTag is the tag of the megamorphic cache's slot of the site whose entry is at arena offset
// site for receivers of class cls.
func PyMegaTag(site, cls uint32) uint64 {
	return uint64(cls) | uint64(site)<<32
}
