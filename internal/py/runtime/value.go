package runtime

import (
	"math"
	"math/big"
	"strconv"
	"unsafe"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Value is one window slot: {kind, payload}, the same two words every tier reads, held in Go as the
// two-field struct JS uses, which Go passes in registers where it passes an array in memory.
type Value = value.Value

// Int is the int v, which must be small (model.IsSmall); Runtime.NewInt takes any int64.
func Int(v int64) Value     { return Value{Kind: model.KInt, Payload: uint64(v)} }
func Float(f float64) Value { return Value{Kind: model.KFloat, Payload: math.Float64bits(f)} }

// Immediate reports whether v is all in its two words, None, a bool, a small int or a float: no
// object of the arena that a root must keep.
func Immediate(v Value) bool { return v.Kind < 64 && immediateKinds>>v.Kind&1 != 0 }

const immediateKinds = 1<<model.KNone | 1<<model.KBool | 1<<model.KInt | 1<<model.KFloat

func Bool(b bool) Value {
	if b {
		return Value{Kind: model.KBool, Payload: 1}
	}
	return Value{Kind: model.KBool, Payload: 0}
}

var None = Value{Kind: model.KNone, Payload: 0}

func (r *Runtime) newBig(b *big.Int) (Value, error) {
	if b.IsInt64() && model.IsSmall(b.Int64()) {
		return Int(b.Int64()), nil
	}
	ref, err := r.heap.NewBigInt(b)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: value.KindBigInt, Payload: uint64(ref)}), nil
}

func (r *Runtime) bigOf(v Value) *big.Int {
	if v.Kind == model.KInt || v.Kind == model.KBool {
		return big.NewInt(int64(v.Payload))
	}
	return r.heap.ReadBigInt(uint32(v.Payload))
}

func (r *Runtime) newStr(s string) (Value, error) {
	ref, err := r.m.AllocStringSlot(value.TagString, s)
	if err != nil {
		return Value{}, err
	}
	r.m.Cell(ref).Aux |= value.StrSlot
	return r.held(Value{Kind: value.KindString, Payload: uint64(ref)}), nil
}

// strValue is v's text when v is a str or an instance of a str subclass (PyUnicode_Check).
func (r *Runtime) strValue(v Value) (string, bool) {
	u := r.unwrap(v)
	if u.Kind != value.KindString {
		return "", false
	}
	return r.m.ReadString(mem.Ref(u.Payload)), true
}

// nameStringMax is the longest string nameString keeps: a name, not text.
const nameStringMax = 64

// nameString is the text of string cell ref, a name. An interned string's text never changes and
// its cell is never freed, so the Go string made of it is kept in a small cache by ref. Any other
// short string is kept too. An entry is trusted only while the cell at ref still holds its text (a
// freed cell's ref is reused), which a compare in place proves without a copy: the constant a getattr
// or a keyword call names is the same cell each time. A short string missing from the cache that has
// the text of an interned one is read through that one's entry.
func (r *Runtime) nameString(ref mem.Ref) string {
	cur := r.m.ViewString(ref)
	if r.m.Cell(ref).Aux&value.StrInterned == 0 {
		if len(cur) > nameStringMax {
			return r.m.ReadString(ref)
		}
		if e := &r.names[uint32(ref)>>3%uint32(len(r.names))]; e.ref == ref && e.s == cur {
			return e.s
		}
		if key, ok, err := r.heap.LookupPropKey(cur); err == nil && ok {
			ref = mem.Ref(key)
		}
	}
	e := &r.names[uint32(ref)>>3%uint32(len(r.names))]
	if e.ref != ref || e.s != cur {
		e.ref, e.s = ref, r.m.ReadString(ref)
	}
	return e.s
}

func isIntLike(v Value) bool {
	return v.Kind == model.KInt || v.Kind == value.KindBigInt || v.Kind == model.KBool
}

// truth is bool(v): an instance's __bool__, else its __len__, else true.
func (r *Runtime) truth(v Value) (bool, error) {
	switch v.Kind {
	case model.KNone, model.KUnbound:
		return false, nil
	case model.KBool, model.KInt:
		return v.Payload != 0, nil
	case model.KFloat:
		return math.Float64frombits(v.Payload) != 0, nil
	case model.KComplex:
		c := r.cplxOf(v)
		return c.re != 0 || c.im != 0, nil
	case value.KindString:
		return r.m.ViewString(mem.Ref(v.Payload)) != "", nil
	case model.KRange:
		_, _, n := r.rangeBig(v)
		return n.Sign() != 0, nil
	case model.KMemView:
		n, err := r.length(v)
		return n != 0, err
	case model.KList, model.KTuple, model.KDict, model.KSet, model.KFrozenSet, model.KBytes, model.KByteArray, model.KDictView, model.KProxy:
		n, _ := r.length(v)
		return n != 0, nil
	case model.KObj, model.KExc:
		if fn, ok := r.special(v, "__bool__"); ok {
			res, err := r.callSpecial(fn, v)
			if err != nil {
				return false, err
			}
			if res.Kind != model.KBool {
				return false, raise("TypeError", "__bool__ should return bool, returned %s", r.typeName(res))
			}
			return res.Payload != 0, nil
		}
		if fn, ok := r.special(v, "__len__"); ok {
			n, err := r.length(v)
			if err == nil && isDequeLen(fn) {
				r.noteDequeTruthPlan(v)
			}
			return n != 0, err
		}
		r.noteTruthPlan(v)
	}
	return true, nil
}

// typeName is v's type name as CPython's type(v).__name__ prints it.
func (r *Runtime) typeName(v Value) string {
	if c := r.moduleClass(v); c.Kind == model.KClass {
		return r.className(c)
	}
	switch v.Kind {
	case model.KIter:
		name := r.iterName(mem.Ref(v.Payload))
		if mod := typeModules[name]; mod != "" && r.variant(mem.Ref(v.Payload)) == model.RecTool {
			return mod + "." + name
		}
		return name
	case model.KObj:
		return r.tpName(r.classOf(v))
	case model.KClass:
		// A class's type is its metaclass.
		if m := r.metaOf(v); m.Kind == model.KClass {
			return r.tpName(m)
		}
	case model.KExc:
		return r.className(r.classOf(v))
	case model.KDesc:
		return types[r.typeOf(v)].name
	case model.KAGenAwait:
		return types[r.typeOf(v)].name
	case model.KGetter:
		return [...]string{"operator.itemgetter", "operator.attrgetter", "operator.methodcaller"}[r.intField(mem.Ref(v.Payload), callSubF)]
	}
	return kindName(v)
}

func kindName(v Value) string {
	switch v.Kind {
	case model.KNone:
		return "NoneType"
	case model.KBool:
		return "bool"
	case model.KInt, value.KindBigInt:
		return "int"
	case model.KFloat:
		return "float"
	case value.KindString:
		return "str"
	case value.KindFunction:
		return "function"
	case model.KBuiltin:
		return "builtin_function_or_method"
	case model.KTuple:
		return "tuple"
	case model.KList:
		return "list"
	case model.KDict:
		return "dict"
	case model.KSet:
		return "set"
	case model.KFrozenSet:
		return "frozenset"
	case model.KBytes:
		return "bytes"
	case model.KByteArray:
		return "bytearray"
	case model.KIter:
		return "iterator"
	case model.KRange:
		return "range"
	case model.KType, model.KClass:
		return "type"
	case model.KMeth:
		return "method"
	case model.KSuper:
		return "super"
	case model.KEllipsis:
		return "ellipsis"
	case model.KGlobals:
		return "dict"
	case model.KComplex:
		return "complex"
	case model.KAlias:
		return "types.GenericAlias"
	case model.KUnion:
		return "types.UnionType"
	case model.KNotImplemented:
		return "NotImplementedType"
	case value.KindBox:
		return "cell"
	case model.KCoro:
		return "coroutine"
	case model.KAsyncGen:
		return "async_generator"
	case model.KMemView:
		return "memoryview"
	case model.KLock:
		return "lock"
	case model.KRLock:
		return "RLock"
	case model.KGen:
		return "generator"
	case model.KModule:
		return "module"
	case model.KSlice:
		return "slice"
	case model.KPartial:
		return "partial"
	case model.KCached:
		return "functools._lru_cache_wrapper"
	case model.KCmpKey:
		return "functools.KeyWrapper"

	}
	return "?"
}

// toStr is str(v).
func (r *Runtime) toStr(v Value) (string, error) {
	if err := r.enterC(" while getting the str of an object"); err != nil {
		return "", err
	}
	defer r.leaveC()
	switch v.Kind {
	case model.KProxy:
		return r.toStr(r.proxyTarget(v))
	case model.KNone:
		return "None", nil
	case model.KBool:
		if v.Payload != 0 {
			return "True", nil
		}
		return "False", nil
	case model.KInt:
		return strconv.FormatInt(int64(v.Payload), 10), nil
	case value.KindBigInt:
		return r.bigDecimal(r.bigOf(v))
	case model.KFloat:
		return model.FloatRepr(math.Float64frombits(v.Payload)), nil
	case value.KindString:
		return r.m.ReadString(mem.Ref(v.Payload)), nil
	case model.KBytes, model.KByteArray:
		return r.bytesReprOf(v), nil
	case model.KComplex:
		return complexRepr(r.cplxOf(v)), nil
	case model.KAlias, model.KUnion:
		return r.aliasRepr(v), nil
	case model.KObj, model.KExc:
		if s, ok, err := r.objText(v, "__str__"); ok {
			return s, err
		}
		if v.Kind == model.KExc {
			if _, ok := r.special(v, "__repr__"); !ok {
				return r.excStr(v), nil
			}
		}
	}
	return r.toRepr(v)
}

// slotPtr is the register slot at off, to read and replace in one go; valid until the next Alloc
// that grows the arena.
func (r *Runtime) slotPtr(off mem.Ref) *Value {
	return (*Value)(unsafe.Pointer(r.m.SlotPtr(off)))
}
