package value

// The plain objects of fixed keys a builtin makes, each key CreateDataProperty'd in order on a fresh
// object of %Object.prototype%: an iterator result, setFromBase64's and setFromHex's, and a property
// descriptor of each kind. A kernel makes one from the running realm's words at ResultSlot: the shape
// the keys' appends reach from the realm's root for the object's capacity (0 = unshaped), then the
// keys, interned.
const (
	ResultIter = iota
	ResultReadWritten
	ResultDataDesc
	ResultAccessorDesc
	ResultLayouts
)

// ResultKeys are each layout's keys, in order.
var ResultKeys = [ResultLayouts][]string{
	ResultIter:         {"value", "done"},
	ResultReadWritten:  {"read", "written"},
	ResultDataDesc:     {"value", "writable", "enumerable", "configurable"},
	ResultAccessorDesc: {"get", "set", "enumerable", "configurable"},
}

// ResultMaxKeys is the most keys a layout has, and ResultStride a layout's words.
const (
	ResultMaxKeys = 4
	ResultStride  = 1 + ResultMaxKeys
)

// ResultSlot is the realm word of layout l's shape; its keys follow.
func ResultSlot(l int) uint32 { return RealmResultSlot + uint32(l)*ResultStride }
