package runtime

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// Builtin types and exceptions are docs/56 §7.3. A KType value's payload indexes types.

type pyType struct {
	name string
	base int    // -1 for object
	ctor string // the builtin function that constructs one, "" for an exception or none
}

const (
	tyObject = iota
	tyType
	tyNone
	tyBool
	tyInt
	tyFloat
	tyStr
	tyList
	tyTuple
	tyDict
	tySet
	tyRange
	tyFunction
	tyBuiltin
	tyIterator
	tyMethod
	tyGenerator
	tyModule
	tySlice
	tySuper
	tyNotImplemented
	tyFrozenset
	tyBytes
	tyBytearray
	tyCoroutine
	tyEllipsis
	tyEnumerate
	tyZip
	tyMap
	tyFilter
	tyReversed
	tyComplex
	tyStaticmethod
	tyClassmethod
	tyProperty
	tyBaseException
)

var types = []pyType{
	tyObject:    {"object", -1, ""},
	tyType:      {"type", tyObject, ""},
	tyNone:      {"NoneType", tyObject, ""},
	tyBool:      {"bool", tyInt, "bool"},
	tyInt:       {"int", tyObject, "int"},
	tyFloat:     {"float", tyObject, "float"},
	tyStr:       {"str", tyObject, "str"},
	tyList:      {"list", tyObject, "list"},
	tyTuple:     {"tuple", tyObject, "tuple"},
	tyDict:      {"dict", tyObject, "dict"},
	tySet:       {"set", tyObject, "set"},
	tyRange:     {"range", tyObject, "range"},
	tyFunction:  {"function", tyObject, ""},
	tyBuiltin:   {"builtin_function_or_method", tyObject, ""},
	tyIterator:  {"iterator", tyObject, ""},
	tyMethod:    {"method", tyObject, ""},
	tyGenerator: {"generator", tyObject, ""},
	tyModule:    {"module", tyObject, ""},
	tySlice:     {"slice", tyObject, "slice"},
	tySuper:     {"super", tyObject, ""},

	tyNotImplemented: {"NotImplementedType", tyObject, ""},
	tyFrozenset:      {"frozenset", tyObject, "frozenset"},
	tyBytes:          {"bytes", tyObject, "bytes"},
	tyBytearray:      {"bytearray", tyObject, "bytearray"},
	tyCoroutine:      {"coroutine", tyObject, ""},
	tyEllipsis:       {"ellipsis", tyObject, ""},
	tyEnumerate:      {"enumerate", tyObject, "enumerate"},
	tyZip:            {"zip", tyObject, "zip"},
	tyMap:            {"map", tyObject, "map"},
	tyFilter:         {"filter", tyObject, "filter"},
	tyReversed:       {"reversed", tyObject, "reversed"},
	tyComplex:        {"complex", tyObject, "complex"},
	tyStaticmethod:   {"staticmethod", tyObject, "staticmethod"},
	tyClassmethod:    {"classmethod", tyObject, "classmethod"},
	tyProperty:       {"property", tyObject, "property"},

	tyBaseException: {"BaseException", tyObject, ""},
}

// typeKinds maps a builtin value type to its values' kind, where its methods are registered.
var typeKinds = map[int]uint64{tyStr: value.KindString, tyList: model.KList, tyDict: model.KDict, tySet: model.KSet,
	tyFrozenset: model.KFrozenSet, tyBytes: model.KBytes, tyBytearray: model.KByteArray, tyGenerator: model.KGen, tyTuple: model.KTuple, tyInt: model.KInt, tyFloat: model.KFloat}

// typeIDs maps a builtin type's name to its index.
var typeIDs = map[string]int{}

func lazyInit110() {
	for _, e := range [][2]string{
		{"SystemExit", "BaseException"}, {"KeyboardInterrupt", "BaseException"}, {"GeneratorExit", "BaseException"},
		{"Exception", "BaseException"}, {"StopIteration", "Exception"}, {"ArithmeticError", "Exception"},
		{"OverflowError", "ArithmeticError"}, {"ZeroDivisionError", "ArithmeticError"}, {"AssertionError", "Exception"},
		{"AttributeError", "Exception"}, {"LookupError", "Exception"}, {"IndexError", "LookupError"},
		{"KeyError", "LookupError"}, {"MemoryError", "Exception"}, {"NameError", "Exception"},
		{"UnboundLocalError", "NameError"}, {"RuntimeError", "Exception"}, {"NotImplementedError", "RuntimeError"},
		{"RecursionError", "RuntimeError"}, {"TypeError", "Exception"}, {"ValueError", "Exception"},
		{"ImportError", "Exception"}, {"ModuleNotFoundError", "ImportError"}, {"UnicodeError", "ValueError"}, {"StopAsyncIteration", "Exception"},
		{"UnicodeDecodeError", "UnicodeError"}, {"UnicodeEncodeError", "UnicodeError"},
		{"BaseExceptionGroup", "BaseException"}, {"ExceptionGroup", "Exception"},
		{"OSError", "Exception"}, {"BlockingIOError", "OSError"}, {"ChildProcessError", "OSError"},
		{"ConnectionError", "OSError"}, {"BrokenPipeError", "ConnectionError"},
		{"ConnectionAbortedError", "ConnectionError"}, {"ConnectionRefusedError", "ConnectionError"},
		{"ConnectionResetError", "ConnectionError"}, {"FileExistsError", "OSError"},
		{"FileNotFoundError", "OSError"}, {"InterruptedError", "OSError"}, {"IsADirectoryError", "OSError"},
		{"NotADirectoryError", "OSError"}, {"PermissionError", "OSError"}, {"ProcessLookupError", "OSError"},
		{"TimeoutError", "OSError"}, {"EOFError", "Exception"}, {"BufferError", "Exception"},
		{"FloatingPointError", "ArithmeticError"}, {"ReferenceError", "Exception"}, {"SystemError", "Exception"},
		{"SyntaxError", "Exception"}, {"IndentationError", "SyntaxError"}, {"TabError", "IndentationError"},
		{"UnicodeTranslateError", "UnicodeError"}, {"Warning", "Exception"}, {"UserWarning", "Warning"},
		{"DeprecationWarning", "Warning"}, {"PendingDeprecationWarning", "Warning"},
		{"SyntaxWarning", "Warning"}, {"RuntimeWarning", "Warning"}, {"FutureWarning", "Warning"},
		{"ImportWarning", "Warning"}, {"UnicodeWarning", "Warning"}, {"BytesWarning", "Warning"},
		{"ResourceWarning", "Warning"}, {"EncodingWarning", "Warning"},
	} {
		for i, t := range types {
			typeIDs[t.name] = i
		}
		types = append(types, pyType{e[0], typeIDs[e[1]], ""})
	}
	// The iterator types CPython names but does not bind as builtins: type() returns them.
	iters := []string{"GenericAlias", "UnionType", "list_iterator", "tuple_iterator", "str_ascii_iterator", "str_iterator", "range_iterator",
		"list_reverseiterator", "dict_keyiterator", "dict_reversekeyiterator", "set_iterator", "bytes_iterator",
		"bytearray_iterator", "dict_keys", "dict_values", "dict_items", "dict_valueiterator", "dict_itemiterator",
		"dict_reversevalueiterator", "dict_reverseitemiterator", "partial", "mappingproxy", "ReferenceType", "lock", "RLock", "member_descriptor",
		"getset_descriptor", "wrapper_descriptor", "method_descriptor", "classmethod_descriptor", "method-wrapper", "cell",
		"async_generator", "async_generator_asend", "async_generator_athrow", "anext_awaitable", "longrange_iterator", "memory_iterator"}
	types = append(types, pyType{"memoryview", tyObject, "memoryview"})
	for _, n := range append(iters, toolNames[:]...) {
		if !hiddenTypes[n] {
			hiddenTypes[n] = true
			types = append(types, pyType{n, tyObject, ""})
		}
	}
	for i, t := range types {
		typeIDs[t.name] = i
	}
	// Aliases CPython keeps of OSError.
	typeIDs["EnvironmentError"], typeIDs["IOError"] = typeIDs["OSError"], typeIDs["OSError"]
	excGroupMethods()
	threadModule()
	partialType()
	descMethods()
	aliasMethods()
	asyncGenMethods()
	structSeqMethods()
	rangeMethods()
	memoryviewMethods()
	descriptorTypeMethods()
	iterPickleMethods()
	itertoolsTypes()
	typeGapMethods()
}

// hiddenTypes are builtin types no global name reaches.
var hiddenTypes = map[string]bool{}

func isSubtype(a, b int) bool {
	// ExceptionGroup's second base, BaseExceptionGroup, beside its first, Exception.
	if types[a].name == "ExceptionGroup" && types[b].name == "BaseExceptionGroup" {
		return true
	}
	for ; a >= 0; a = types[a].base {
		if a == b {
			return true
		}
	}
	return false
}

func isExcType(id int) bool { return isSubtype(id, tyBaseException) }

// typeOf is the type id of v.
func (r *Runtime) typeOf(v Value) int {
	switch v.Kind {
	case model.KNone:
		return tyNone
	case model.KBool:
		return tyBool
	case model.KInt, value.KindBigInt:
		return tyInt
	case model.KFloat:
		return tyFloat
	case value.KindString:
		return tyStr
	case model.KList:
		return tyList
	case model.KTuple:
		return tyTuple
	case model.KDict:
		return tyDict
	case model.KSet:
		return tySet
	case model.KFrozenSet:
		return tyFrozenset
	case model.KBytes:
		return tyBytes
	case model.KByteArray:
		return tyBytearray
	case model.KRange:
		return tyRange
	case value.KindFunction:
		return tyFunction
	case model.KBuiltin:
		if k, ok := builtinEntryKind(v.Payload); ok {
			switch k {
			case teWrapper:
				return tyWrapperDesc
			case teMethod:
				return tyMethodDesc
			case teClassMethod:
				return tyClassMethodDesc
			}
		}
		return tyBuiltin
	case model.KType, model.KClass:
		return tyType
	case model.KExc:
		return r.excType(mem.Ref(v.Payload))
	case model.KMeth:
		if f := r.methFunc(v); f.Kind == model.KBuiltin {
			if k, ok := builtinEntryKind(f.Payload); ok && k == teWrapper {
				return tyMethodWrapper
			}
			return tyBuiltin
		}
		return tyMethod
	case model.KGen:
		return tyGenerator
	case model.KCoro:
		return tyCoroutine
	case model.KAsyncGen:
		return tyAsyncGen
	case model.KAGenAwait:
		return map[uint8]int{model.RecASend: tyASend, model.RecAThrow: tyAThrow, model.RecANext: tyANext}[r.variant(mem.Ref(v.Payload))]
	case model.KModule:
		return tyModule
	case model.KSlice:
		return tySlice
	case model.KSuper:
		return tySuper
	case model.KNotImplemented:
		return tyNotImplemented
	case model.KEllipsis:
		return tyEllipsis
	case model.KGlobals:
		return tyDict
	case model.KComplex:
		return tyComplex
	case model.KDesc:
		return [...]int{tyStaticmethod, tyClassmethod, tyProperty, typeIDs["member_descriptor"], typeIDs["getset_descriptor"],
			typeIDs["member_descriptor"], typeIDs["getset_descriptor"], typeIDs["member_descriptor"]}[r.descKind(v)]
	case model.KAlias:
		return typeIDs["GenericAlias"]
	case model.KUnion:
		return typeIDs["UnionType"]
	case model.KDictView:
		return typeIDs[viewNames[r.viewMode(v)]]
	case model.KProxy:
		return typeIDs["mappingproxy"]
	case model.KWeakRef:
		return tyWeakRef
	case model.KMemView:
		return tyMemoryview
	case model.KLock:
		return tyLock
	case model.KRLock:
		return tyRLock
	case model.KPartial:
		return typeIDs["partial"]
	case model.KIter:
		if id, ok := typeIDs[r.iterName(mem.Ref(v.Payload))]; ok {
			return id
		}
	case value.KindBox:
		return typeIDs["cell"]
	}
	return tyIterator
}

func typeValue(id int) Value { return Value{Kind: model.KType, Payload: uint64(id)} }

// isinstance is isinstance(v, cls) for a class or a tuple of them. A value whose class is cls itself
// is an instance before any __instancecheck__ is asked, as in CPython's PyObject_IsInstance.
func (r *Runtime) isinstance(v, cls Value) (bool, error) {
	if r.classOf(v) == cls {
		return true, nil
	}
	if t := r.unwrap(cls); t.Kind == model.KTuple {
		ref := mem.Ref(t.Payload)
		for i := 0; i < r.tupleLen(ref); i++ {
			if ok, err := r.isinstance(v, r.tupleAt(ref, i)); err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	}
	if fn, ok := r.special(cls, "__instancecheck__"); ok {
		res, err := r.callSpecial(fn, cls, v)
		if err != nil {
			return false, err
		}
		return r.truth(res)
	}
	switch {
	case cls.Kind == model.KUnion:
		for _, m := range r.aliasArgs(cls) {
			if m.Kind == model.KNone {
				m = typeValue(tyNone)
			}
			if ok, err := r.isinstance(v, m); err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	case cls.Kind == model.KAlias:
		return false, raise("TypeError", "isinstance() argument 2 cannot be a parameterized generic")
	case isClass(cls):
		if fn, ok := r.metaSpecial(cls, "__instancecheck__"); ok && !r.isTypeMethod(fn, tyType, "__instancecheck__") {
			res, err := r.callSpecial(fn, cls, v)
			if err != nil {
				return false, err
			}
			return r.truth(res)
		}
		return r.realIsInstance(v, cls)
	}
	return false, raise("TypeError", "isinstance() arg 2 must be a type, a tuple of types, or a union")
}

// isExcClass reports whether c is a builtin exception type or a class deriving from one.
func (r *Runtime) isExcClass(c Value) bool {
	switch c.Kind {
	case model.KType:
		return isExcType(int(c.Payload))
	case model.KClass:
		return isExcType(r.clsBase(mem.Ref(c.Payload)))
	}
	return false
}

// errIs reports whether err is a Python exception of builtin type name or a subclass of it.
func (r *Runtime) errIs(err error, name string) bool {
	pe, ok := err.(*PyError)
	if !ok {
		return false
	}
	want := typeIDs[name]
	if pe.Exc.Kind == model.KExc {
		return isSubtype(r.excType(mem.Ref(pe.Exc.Payload)), want)
	}
	id, known := typeIDs[pe.Type]
	return known && isSubtype(id, want)
}

// excMatch is an except clause's test: cls must be an exception class or a tuple of them.
func (r *Runtime) excMatch(exc, cls Value) (bool, error) {
	var valid func(Value) bool
	valid = func(c Value) bool {
		if c.Kind == model.KTuple {
			ref := mem.Ref(c.Payload)
			for i := 0; i < r.tupleLen(ref); i++ {
				if !valid(r.tupleAt(ref, i)) {
					return false
				}
			}
			return true
		}
		return r.isExcClass(c)
	}
	if !valid(cls) {
		return false, raise("TypeError", "catching classes that do not inherit from BaseException is not allowed")
	}
	return r.isinstance(exc, cls)
}

// Exception instances are object cells (docs/56 §7.44 step 6c) whose leading private entries hold
// their class, args, cause, context, traceback and __suppress_context__ (CPython's C-level members),
// and whose other entries are their attributes.

const (
	excClassF = iota
	excArgsF
	excCauseF
	excContextF
	excTracebackF
	excSuppressF
	excFields
)

var excFieldNames = [excFields]string{"\x00PyClass", "\x00PyArgs", "\x00PyCause", "\x00PyContext", "\x00PyTraceback", "\x00PySuppress"}

func (r *Runtime) excField(ref mem.Ref, f int) Value {
	v := r.heap.ReadCellValue(uint32(ref), leadOff(f))
	if f == excTracebackF && isLazyTB(v) {
		return r.forceTB(ref, v)
	}
	return v
}
func (r *Runtime) setExcField(ref mem.Ref, f int, v Value) {
	if f == excTracebackF {
		r.excDied(ref)
	}
	r.heap.WriteCellValue(uint32(ref), leadOff(f), v)
}

func (r *Runtime) newExc(id int, args []Value) (Value, error) { return r.newExcArgs(id, args, true) }

// newExcArgs makes the exception; fields false leaves the fields a Unicode error's own __init__
// sets unset, for a subclass whose __init__ replaces it.
func (r *Runtime) newExcArgs(id int, args []Value, fields bool) (Value, error) {
	if isGroupType(id) {
		return r.newGroupExc(typeValue(id), args)
	}
	e, err := r.newExcObj(id, args)
	if err != nil {
		return Value{}, err
	}
	if isOSErrorType(id) {
		return e, r.osInit(e, id, args)
	}
	if fields && uniKind(id) != "" {
		return e, r.uniInit(e, id, args)
	}
	if isImportErrorType(id) {
		return e, r.impInit(e, id, args, nil, nil)
	}
	if isSyntaxErrorType(id) {
		return e, r.synInit(e, args)
	}
	return e, nil
}

func isGroupType(id int) bool { return excFamilyOf(id)&famGroup != 0 }

// The exception families whose types lay out fields of their own, a bit each.
const (
	famGroup = 1 << iota
	famOS
	famImport
	famSyntax
	famEncode
	famDecode
	famTranslate
)

var (
	excFamiliesOnce sync.Once
	excFamilies     []uint8
)

// excFamilyOf is the families builtin type id belongs to, worked out once for every type.
func excFamilyOf(id int) uint8 {
	excFamiliesOnce.Do(func() {
		roots := []struct {
			name string
			bit  uint8
		}{{"BaseExceptionGroup", famGroup}, {"OSError", famOS}, {"ImportError", famImport}, {"SyntaxError", famSyntax},
			{"UnicodeEncodeError", famEncode}, {"UnicodeDecodeError", famDecode}, {"UnicodeTranslateError", famTranslate}}
		excFamilies = make([]uint8, len(types))
		for t := range types {
			for _, root := range roots {
				if isSubtype(t, typeIDs[root.name]) {
					excFamilies[t] |= root.bit
				}
			}
		}
	})
	if id < 0 || id >= len(excFamilies) {
		return 0
	}
	return excFamilies[id]
}

// newExcObj is an exception of type id with args and none of its type's own fields.
func (r *Runtime) newExcObj(id int, args []Value) (Value, error) {
	return r.newExcObjNamed(id, args, Value{})
}

// newExcObjNamed is newExcObj with an AttributeError's or NameError's name fields (setNameFields)
// laid out with the object, when names is the tuple of them.
func (r *Runtime) newExcObjNamed(id int, args []Value, names Value) (Value, error) {
	t, err := r.newTuple(args)
	if err != nil {
		return Value{}, err
	}
	if r.excKeys[excFields-1] == 0 {
		for f, name := range excFieldNames {
			if r.excKeys[f], err = r.internKey(name); err != nil {
				return Value{}, err
			}
		}
	}
	var vals [excFields + 1]value.Value
	for f, v := range [excFields]Value{typeValue(id), t, None, None, None, Bool(false)} {
		vals[f] = v
	}
	keys := r.excKeys[:]
	if names.Kind != 0 {
		if r.nameErrKey == 0 {
			if r.nameErrKey, err = r.internKey(pkNameError); err != nil {
				return Value{}, err
			}
		}
		keys = append(append(make([]uint32, 0, excFields+1), keys...), r.nameErrKey)
		vals[excFields] = names
		obj, err := r.heap.NewObjectProps(value.ObjBodySize, 0, keys, vals[:], value.PropPrivate|value.PropWritable)
		if err != nil {
			return Value{}, err
		}
		return r.held(Value{Kind: model.KExc, Payload: uint64(obj)}), nil
	}
	obj, err := r.heap.NewObjectProps(value.ObjBodySize, 0, keys, vals[:excFields], value.PropPrivate|value.PropWritable)
	if err != nil {
		return Value{}, err
	}
	return r.held(Value{Kind: model.KExc, Payload: uint64(obj)}), nil
}

// excType is the builtin exception type an exception is laid out as.
func (r *Runtime) excType(ref mem.Ref) int {
	if t := r.excField(ref, excClassF); t.Kind == model.KClass {
		return r.clsBase(mem.Ref(t.Payload))
	}
	return int(r.excField(ref, excClassF).Payload)
}

func (r *Runtime) excArgs(ref mem.Ref) Value { return r.excField(ref, excArgsF) }

// excStr is str(e): nothing, the one argument, or the argument tuple; a KeyError shows its key's
// repr.
func (r *Runtime) excStr(v Value) string {
	ref := mem.Ref(v.Payload)
	if r.isGroup(v) {
		msg, _ := r.toStr(r.groupMessage(v))
		n := len(r.groupExcs(v))
		s := "s"
		if n == 1 {
			s = ""
		}
		return msg + " (" + strconv.Itoa(n) + " sub-exception" + s + ")"
	}
	if s, ok := r.osStr(v); ok {
		return s
	}
	if s, ok := r.uniStr(v); ok {
		return s
	}
	if s, ok := r.impStr(v); ok {
		return s
	}
	if s, ok := r.synStr(v); ok {
		return s
	}
	args := mem.Ref(r.excArgs(ref).Payload)
	switch r.tupleLen(args) {
	case 0:
		return ""
	case 1:
		if r.excType(ref) == typeIDs["KeyError"] {
			return r.repr(r.tupleAt(args, 0))
		}
		s, err := r.toStr(r.tupleAt(args, 0))
		if err != nil {
			return r.repr(r.tupleAt(args, 0))
		}
		return s
	}
	return r.repr(r.excArgs(ref))
}

func (r *Runtime) excRepr(v Value) string {
	ref := mem.Ref(v.Payload)
	args := r.repr(r.excArgs(ref))
	if r.tupleLen(mem.Ref(r.excArgs(ref).Payload)) == 1 {
		args = strings.TrimSuffix(args, ",)") + ")"
	}
	return r.typeName(v) + args
}

// excError is the error that carries a raised exception while it unwinds.
func (r *Runtime) excError(v Value) error {
	return &PyError{Type: r.typeName(v), Exc: v}
}

// excMessage is the message an embedder gets for exception v: its str(), or the interpreter's own
// rendering when that raises.
func (r *Runtime) excMessage(v Value) string {
	msg, err := r.toStr(v)
	if err != nil {
		return r.excStr(v)
	}
	return msg
}

// caught is the exception a handler receives for err: its own KExc, or one made from a runtime error.
// Only a *PyError is catchable.
func (r *Runtime) caught(err error) (Value, bool) {
	pe, ok := err.(*PyError)
	if !ok {
		return Value{}, false
	}
	// Nothing counts the exception until the handler binds it, and making it and its traceback runs
	// code (a getter, a collection), where another thread may take the GIL.
	r.flying = append(r.flying, pe)
	exc := pe.Exc
	if exc.Kind != model.KExc {
		v, err := r.excOf(pe)
		if err != nil {
			r.landed(pe)
			return Value{}, false
		}
		exc = v
	}
	ok = r.lazyCatch(pe, exc) || r.materialize(pe, exc) == nil
	r.landed(pe)
	return exc, ok
}

// excOf gives a runtime error its exception object, made from its arguments or its message.
func (r *Runtime) excOf(pe *PyError) (Value, error) {
	args := pe.Args
	if args == nil && pe.Msg != "" {
		s, err := r.newStr(pe.Msg)
		if err != nil {
			return Value{}, err
		}
		args = []Value{s}
	}
	id, ok := typeIDs[pe.Type]
	if !ok || !isExcType(id) {
		id = typeIDs["RuntimeError"]
	}
	if fields, _ := nameFields(id); fields != nil && pe.attrName != "" {
		s, err := r.newStr(pe.attrName)
		if err != nil {
			return Value{}, err
		}
		obj := pe.attrObj
		if obj.Kind == 0 {
			obj = None
		}
		t, err := r.newTuple([]Value{s, obj})
		if err != nil {
			return Value{}, err
		}
		v, err := r.newExcObjNamed(id, args, t)
		if err != nil {
			return Value{}, err
		}
		pe.Exc = v
		return v, nil
	}
	v, err := r.newExc(id, args)
	if err != nil {
		return Value{}, err
	}
	pe.Exc = v
	return v, nil
}

// keyError is KeyError(key), whose message is the key's repr.
func (r *Runtime) keyError(key Value) error {
	return &PyError{Type: "KeyError", Args: []Value{key}}
}

// raiseValue is `raise exc from cause`: a class is instantiated, anything else must already be an
// exception.
func (r *Runtime) raiseValue(exc, cause Value, hasCause bool) error {
	inst := func(v Value, what string) (Value, error) {
		switch {
		case isClass(v) && r.isExcClass(v):
			e, err := r.call(v, nil)
			if err == nil && e.Kind != model.KExc {
				return Value{}, raise("TypeError", "calling %s should have returned an instance of BaseException, not %s",
					r.repr(v), r.repr(r.classOf(e)))
			}
			return e, err
		case v.Kind == model.KExc:
			return v, nil
		}
		return Value{}, raise("TypeError", "%s must derive from BaseException", what)
	}
	e, err := inst(exc, "exceptions")
	if err != nil {
		return err
	}
	if hasCause {
		c := None
		if cause.Kind != model.KNone {
			if c, err = inst(cause, "exception causes"); err != nil {
				return err
			}
		}
		if err := r.setAttr(e, "__cause__", c); err != nil {
			return err
		}
	}
	return r.excError(e)
}

// attrNameStr is the str a hook (__getattribute__, __getattr__, __setattr__, __delattr__) receives
// for name: the name's interned cell when it has one, the same cell each time, as CPython passes a
// code's interned name, else a fresh str.
func (r *Runtime) attrNameStr(name string) (Value, error) {
	if k, ok := r.nameKey(name); ok {
		return Value{Kind: value.KindString, Payload: uint64(k)}, nil
	}
	return r.newStr(name)
}

// getAttr is obj.name, falling back to the class's __getattr__ when the ordinary lookup fails.
func (r *Runtime) getAttr(obj Value, name string) (Value, error) {
	var v Value
	var err error
	if fn, ok := r.userGetattribute(obj); ok {
		s, serr := r.attrNameStr(name)
		if serr != nil {
			return Value{}, serr
		}
		if fn.Kind == value.KindFunction {
			r.noteSpecialPlan(r.classOf(obj))
		}
		v, err = r.callSpecial(fn, obj, s)
	} else if v, err = r.plainLookup(obj, name, true); err == errMissing {
		v, err = r.plainLookup(obj, name, false)
	} else if err == errNoAttr {
		if fn, ok := r.getattrHook(obj); ok {
			s, serr := r.attrNameStr(name)
			if serr != nil {
				return Value{}, serr
			}
			v, err = r.callSpecial(fn, obj, s)
			if err != nil {
				r.attrErrorContext(err, obj, name)
			}
			return v, err
		}
		v, err = r.noAttribute(obj, name, false)
	}
	return r.getAttrMissing(obj, name, v, err)
}

// getAttrMissing is getAttr past the lookup: an AttributeError of an instance or a module falls back
// to its __getattr__.
func (r *Runtime) getAttrMissing(obj Value, name string, v Value, err error) (Value, error) {
	if r.errIs(err, "AttributeError") {
		if fn, ok := r.getattrHook(obj); ok {
			s, serr := r.attrNameStr(name)
			if serr != nil {
				return Value{}, serr
			}
			v, err = r.callSpecial(fn, obj, s)
		}
	}
	if err != nil {
		r.attrErrorContext(err, obj, name)
	}
	return v, err
}

// realIsInstance is object_isinstance: v's type is cls or a subclass, or else v's __class__, when
// an instance's class or __getattribute__ answers it with another class, is.
func (r *Runtime) realIsInstance(v, cls Value) (bool, error) {
	c := r.classOf(v)
	if r.isSubclass(c, cls) {
		return true, nil
	}
	if v.Kind != model.KObj {
		return false, nil
	}
	if _, custom := r.userGetattribute(v); !custom && !r.classOverrides(c, "__class__") {
		return false, nil
	}
	ic, err := r.getAttr(v, "__class__")
	if err != nil {
		if r.errIs(err, "AttributeError") {
			return false, nil
		}
		return false, err
	}
	return ic != c && isClass(ic) && r.isSubclass(ic, cls), nil
}

// classOverrides reports whether a Python class in c's MRO defines name.
func (r *Runtime) classOverrides(c Value, name string) bool {
	if c.Kind != model.KClass {
		return false
	}
	var buf [8]Value
	for _, m := range r.linearizationBuf(buf[:], c) {
		if m.Kind == model.KClass {
			if _, ok := r.dictGetStr(r.clsDict(mem.Ref(m.Payload)), name); ok {
				return true
			}
		}
	}
	return false
}

// getattrHook is the __getattr__ that answers what the ordinary lookup of obj's attributes misses: its
// class's for an instance or a module, its metaclass's for a class.
func (r *Runtime) getattrHook(obj Value) (Value, bool) {
	switch {
	case obj.Kind == model.KClass:
		return r.metaSpecial(obj, "__getattr__")
	case isInstance(obj) || obj.Kind == model.KModule:
		return r.special(obj, "__getattr__")
	}
	return Value{}, false
}

// genericGetattr reports whether obj's attributes are read by the generic lookup alone: false for
// an instance whose class has a __getattribute__ or a __getattr__ of its own.
func (r *Runtime) genericGetattr(obj Value) bool {
	if obj.Kind == model.KClass {
		_, ok := r.getattrHook(obj)
		return !ok
	}
	if !isInstance(obj) {
		return true
	}
	if _, ok := r.userGetattribute(obj); ok {
		return false
	}
	_, ok := r.special(obj, "__getattr__")
	return !ok
}

// userGetattribute is an instance's class's own __getattribute__, which every attribute read goes
// through; false when the class keeps object's.
func (r *Runtime) userGetattribute(obj Value) (Value, bool) {
	if !isInstance(obj) {
		return Value{}, false
	}
	if ci, ok := r.ctorOf(r.classOf(obj)); ok {
		return ci.getattribute, ci.customGA
	}
	fn, ok := r.special(obj, "__getattribute__")
	return fn, ok && !r.isTypeMethod(fn, tyObject, "__getattribute__")
}

// getAttrPlain is the ordinary attribute lookup.
func (r *Runtime) getAttrPlain(obj Value, name string) (Value, error) {
	return r.plainLookup(obj, name, false)
}

// errNoAttr is a quiet plainLookup's miss: no attribute, and no AttributeError made for it.
var errNoAttr = errors.New("py: no attribute")

// errMissing is a quiet plainLookup's miss whose AttributeError has a message of its own (a class's,
// a type's, a module's): the lookup is repeated without quiet to raise it.
var errMissing = errors.New("py: no attribute with a message")

// lookupAttr is _PyObject_LookupAttr: obj.name, found false and no error when obj has no such
// attribute. A miss of the generic lookup makes no AttributeError to throw away.
func (r *Runtime) lookupAttr(obj Value, name string) (Value, bool, error) {
	var v Value
	var err error
	if _, custom := r.userGetattribute(obj); custom {
		v, err = r.getAttr(obj, name)
	} else if v, err = r.plainLookup(obj, name, true); err == errNoAttr || err == errMissing {
		if _, ok := r.getattrHook(obj); !ok {
			return Value{}, false, nil
		}
		v, err = r.getAttr(obj, name)
	} else if err != nil {
		v, err = r.getAttrMissing(obj, name, v, err)
	}
	if err != nil {
		if r.errIs(err, "AttributeError") {
			return Value{}, false, nil
		}
		return Value{}, false, err
	}
	return v, true, nil
}

// plainLookup is getAttrPlain; quiet, the lookup's own miss returns errNoAttr.
func (r *Runtime) plainLookup(obj Value, name string, quiet bool) (Value, error) {
	if name == "__class__" {
		// object's __class__, unless the instance's class overrides it (mock's spec does).
		if !isInstance(obj) || !r.classOverrides(r.classOf(obj), name) {
			return r.classOf(obj), nil
		}
	}
	if obj.Kind == model.KObj {
		// super_getattro for a super subclass's instance: the lookup past its type in its object's
		// MRO first, then the instance's own attributes.
		if b, ok := r.baseOf(obj); ok && b.Kind == model.KSuper && isClass(r.methFunc(b)) {
			if v, err := r.getAttr(b, name); err == nil || !r.errIs(err, "AttributeError") {
				return v, err
			}
		}
	}
	switch obj.Kind {
	case model.KExc:
		ref := mem.Ref(obj.Payload)
		if v, ok, err := r.osAttr(obj, name); ok {
			return v, err
		}
		if v, ok, err := r.uniAttr(obj, name); ok {
			return v, err
		}
		if v, ok := r.impAttr(obj, name); ok {
			return v, nil
		}
		if v, ok := r.nameAttr(obj, name); ok {
			return v, nil
		}
		if v, ok := r.synAttr(obj, name); ok {
			return v, nil
		}
		switch name {
		case "args":
			return r.excArgs(ref), nil
		case "__cause__":
			return r.excField(ref, excCauseF), nil
		case "__context__":
			return r.excField(ref, excContextF), nil
		case "__traceback__":
			return r.excField(ref, excTracebackF), nil
		case "__suppress_context__":
			return r.excField(ref, excSuppressF), nil
		case "message", "exceptions":
			if r.isGroup(obj) {
				if name == "message" {
					return r.groupMessage(obj), nil
				}
				return r.groupField(obj, 1), nil
			}
		case "code":
			if isSubtype(r.excType(ref), typeIDs["SystemExit"]) {
				args, err := r.items(r.excArgs(ref))
				if err != nil {
					return Value{}, err
				}
				switch len(args) {
				case 0:
					return None, nil
				case 1:
					return args[0], nil
				}
				return r.excArgs(ref), nil
			}
		case "value":
			if isSubtype(r.excType(ref), typeIDs["StopIteration"]) {
				if args, _ := r.items(r.excArgs(ref)); len(args) > 0 {
					return args[0], nil
				}
				return None, nil
			}
		}
		fallthrough
	case model.KObj:
		if name == "__dict__" {
			if allowed, slotted := r.slotNames(r.classOf(obj)); slotted && !allowed["__dict__"] {
				return Value{}, raise("AttributeError", "'%s' object has no attribute '__dict__'", r.typeName(obj))
			}
			if obj.Kind == model.KObj || obj.Kind == model.KExc {
				return r.instDictValue(obj)
			}
			d, _, err := r.instDict(obj, true)
			if err != nil {
				return Value{}, err
			}
			return Value{Kind: model.KDict, Payload: uint64(d)}, nil
		}
		c := r.classOf(obj)
		cv, inClass := Value{}, false
		if c.Kind == model.KClass {
			cv, inClass = r.lookup(c, name)
		}
		if inClass && r.isDataDesc(cv) {
			return r.dataDescGet(cv, obj, name)
		}
		if !inClass {
			if v, ok, err := r.baseGetSet(obj, c, name); ok || err != nil {
				return v, err
			}
		}
		get, data, desc := r.userDescriptor(cv)
		if desc && data {
			return r.call(get, []Value{cv, obj, c})
		}
		if d, ok, _ := r.instDict(obj, false); ok {
			if v, ok := r.dictGetStr(d, name); ok {
				return v, nil
			}
		}
		if desc {
			return r.call(get, []Value{cv, obj, c})
		}
		if inClass {
			return r.bindAttr(cv, obj, c)
		}
		if c.Kind == model.KType {
			// A builtin exception's methods: add_note, split...
			if v, ok := r.lookupFrom(r.linearization(c), name); ok {
				return r.bindAttr(v, obj, c)
			}
		}
		if v, ok, err := r.instanceBuiltinAttr(obj, c, name); ok || err != nil {
			return v, err
		}
		if obj.Kind == model.KObj {
			if _, based := r.baseOf(obj); !based {
				return r.noAttribute(obj, name, quiet)
			}
		}
	case model.KClass:
		ref := mem.Ref(obj.Payload)
		switch name {
		case "__name__":
			return r.clsField(ref, clsNameF), nil
		case "__qualname__":
			return r.clsField(ref, clsQual), nil
		case "__bases__":
			return r.clsField(ref, clsBases), nil
		case "__module__":
			if v, ok := r.dictGetStr(r.clsDict(ref), name); !ok || r.isNativeAttr(v) {
				if m, ok := r.nativeModules[obj]; ok {
					return r.newStr(m)
				}
			}
		case "__abstractmethods__":
			// type_abstractmethods: the class's own, never one it inherits.
			if v, ok := r.dictGetStr(r.clsDict(ref), name); ok {
				return v, nil
			}
			return Value{}, raise("AttributeError", "__abstractmethods__")
		case "__base__":
			b, err := r.bestBase(r.tupleItems(r.clsField(ref, clsBases)))
			if err == nil && b.Kind == 0 {
				b = typeValue(tyObject)
			}
			return b, err
		case "__mro__":
			return r.clsField(ref, clsMROF), nil
		case "__flags__":
			return Int(int64(r.typeFlags(obj))), nil
		case "__dict__":
			return r.newProxy(Value{Kind: model.KDict, Payload: uint64(ref)})
		case "__type_params__":
			// The class's own, as type's getset reads it: a subclass does not inherit them.
			if v, ok := r.dictGetStr(r.clsDict(ref), name); ok {
				return v, nil
			}
			return r.newTuple(nil)
		}
		// type_getattro: a data descriptor of the metaclass's comes before the class's own attribute.
		if meta := r.metaOf(obj); meta.Kind == model.KClass {
			if mv, ok := r.lookup(meta, name); ok {
				if r.isDataDesc(mv) {
					return r.dataDescGet(mv, obj, name)
				}
				if get, data, desc := r.userDescriptor(mv); desc && data {
					return r.call(get, []Value{mv, obj, meta})
				}
			}
		}
		if v, ok := r.lookup(obj, name); ok {
			if v.Kind == model.KDesc && r.descKind(v) != descProperty || v.Kind == model.KBuiltin {
				return r.bindAttr(v, Value{}, obj)
			}
			if get, _, desc := r.userDescriptor(v); desc {
				return r.call(get, []Value{v, None, obj})
			}
			return v, nil
		}
		if meta := r.metaOf(obj); meta.Kind == model.KClass {
			if v, ok := r.lookup(meta, name); ok {
				if r.isProperty(v) {
					return r.propertyGet(v, obj, name)
				}
				return r.bindAttr(v, obj, meta)
			}
		}
		if v, ok, err := r.classBuiltinAttr(obj, name); ok || err != nil {
			return v, err
		}
		if v, ok, err := r.metaTypeAttr(obj, name); ok || err != nil {
			return v, err
		}
		if quiet {
			return Value{}, errMissing
		}
		return Value{}, raise("AttributeError", "type object '%s' has no attribute '%s'", r.clsName(ref), name)
	case model.KType:
		switch name {
		case "__name__", "__qualname__":
			return r.newStr(types[obj.Payload].name)
		}
		if v, ok, err := r.typeAttr(obj, name); ok || err != nil {
			return v, err
		}
		// CPython's dict of the type and its bases, then type's own entries bound to it (typedesc.go).
		if _, ok := typeEntries[int(obj.Payload)]; ok {
			if v, ok, err := r.builtinTypeAttr(int(obj.Payload), name); ok || err != nil {
				return v, err
			}
			if quiet {
				return Value{}, errMissing
			}
			return Value{}, raise("AttributeError", "type object '%s' has no attribute '%s'", types[obj.Payload].name, name)
		}
		// A type CPython defines outside builtins: its methods and slot dunders, each type in the MRO
		// before its base.
		for _, c := range r.linearization(obj) {
			t := int(c.Payload)
			if id, ok := typeMethods[typeKey{t, name}]; ok {
				return Value{Kind: model.KBuiltin, Payload: uint64(id)}, nil
			}
			if kind, ok := typeKinds[t]; ok {
				if id, ok := methods[methodKey{kind, name}]; ok {
					return Value{Kind: model.KBuiltin, Payload: uint64(id)}, nil
				}
			}
			if name == "__hash__" && mutableTypes[t] {
				return None, nil
			}
			for _, n := range dundersOf(t) {
				if n == name {
					return Value{Kind: model.KBuiltin, Payload: uint64(dunderID(t, n))}, nil
				}
			}
		}
		if v, ok, err := r.typeAttr(obj, name); ok || err != nil {
			return v, err
		}
		if quiet {
			return Value{}, errMissing
		}
		return Value{}, raise("AttributeError", "type object '%s' has no attribute '%s'", types[obj.Payload].name, name)
	case model.KSuper:
		if v, self, owner, ok := r.superLookup(obj, name); ok {
			// super_getattro: any descriptor's __get__, a class's own among them.
			if isInstance(v) {
				if get, ok := r.special(v, "__get__"); ok {
					inst := self
					if inst.Kind == model.KUnbound {
						inst = None
					}
					return r.callSpecial(get, v, inst, owner)
				}
			}
			if r.isDataDesc(v) {
				if self.Kind == model.KUnbound {
					return v, nil
				}
				return r.dataDescGet(v, self, name)
			}
			if r.isNew(name) {
				return v, nil
			}
			return r.bindAttr(v, self, owner)
		}
		// Not found past its type: the super object's own attributes (PyObject_GenericGetAttr).
		self := r.methSelf(obj)
		switch name {
		case "__thisclass__":
			return r.methFunc(obj), nil
		case "__self__":
			if self.Kind == model.KUnbound {
				return None, nil
			}
			return self, nil
		case "__self_class__":
			// super_check's obj_type: the object itself when it is a subclass of the type, else its class.
			switch {
			case self.Kind == model.KUnbound:
				return None, nil
			case isClass(self) && r.isSubclass(self, r.methFunc(obj)):
				return self, nil
			}
			return r.classOf(self), nil
		}
		if v, ok, err := r.builtinValueAttr(obj, name); ok || err != nil {
			return v, err
		}
		if quiet {
			return Value{}, errMissing
		}
		return Value{}, raise("AttributeError", "'super' object has no attribute '%s'", name)
	case model.KRange:
		if i := indexOf([]string{"start", "stop", "step"}, name); i >= 0 {
			return r.field(mem.Ref(obj.Payload), i), nil
		}
	case model.KMemView:
		if v, ok, err := r.mvAttr(obj, name); ok {
			return v, err
		}
	case model.KGen, model.KCoro, model.KAsyncGen:
		if v, ok, err := r.genAttr(obj, name); ok {
			return v, err
		}
	case model.KSlice:
		lo, hi, st := r.sliceParts(obj)
		switch name {
		case "start":
			return lo, nil
		case "stop":
			return hi, nil
		case "step":
			return st, nil
		}
	case value.KindBox:
		if name == "cell_contents" {
			v := r.boxGet(uint32(obj.Payload))
			if v.Kind == model.KUnbound {
				return Value{}, raise("ValueError", "Cell is empty")
			}
			return v, nil
		}
	case model.KPartial:
		if v, ok, err := r.partialAttr(obj, name); ok || err != nil {
			return v, err
		}
	case model.KWeakRef:
		if name == "__callback__" {
			return r.weakCallback(obj), nil
		}
	case model.KDictView:
		if name == "mapping" {
			// A read-only view of the dict (dictview_mapping).
			return r.newProxy(r.viewMapping(obj))
		}
	case model.KModule:
		switch name {
		case "__name__":
			if !isMainModule(r, obj) {
				if v, ok := r.dictGetStr(r.moduleDict(obj), "__name__"); ok {
					return v, nil
				}
			}
			return r.moduleNameValue(obj), nil
		case "__dict__":
			return r.moduleDictValue(obj), nil
		}
		return r.moduleGetAttr(obj, name, quiet)
	case value.KindFunction:
		if d, ok := r.fnProp(obj, pkDict); ok {
			if name == "__dict__" {
				return d, nil
			}
			if v, ok := r.dictGetStr(mem.Ref(d.Payload), name); ok {
				return v, nil
			}
		} else if name == "__dict__" {
			d, err := r.funcDict(obj)
			return Value{Kind: model.KDict, Payload: uint64(d)}, err
		}
		switch name {
		case "__doc__", "__qualname__", "__name__", "__module__":
			if v, ok := r.fnProp(obj, fnAttrProps[name]); ok {
				return v, nil
			}
		}
		q := r.fn(r.funcIndex(obj)).Name
		switch name {
		case "__builtins__":
			return r.builtinsValue(r.fnBuiltins(obj))
		case "__doc__":
			if pf := r.pyFunc(r.funcIndex(obj)); pf.HasDoc {
				return r.newStr(pf.Doc)
			}
			return None, nil
		case "__qualname__":
			return r.newStr(q)
		case "__name__":
			return r.newStr(q[strings.LastIndex(q, ".")+1:])
		case "__module__":
			if g := r.fnGlobals(obj); g != 0 {
				if n, ok := r.dictGetStr(g, "__name__"); ok {
					return n, nil
				}
				return None, nil
			}
			return r.newStr("__main__")
		case "__code__":
			if c, ok := r.fnProp(obj, pkCode); ok {
				return c, nil
			}
			c, err := r.codeObject(r.funcIndex(obj))
			if err != nil {
				return Value{}, err
			}
			return c, r.setFnProp(obj, pkCode, c)
		case "__defaults__", "__kwdefaults__":
			fi := r.funcIndex(obj)
			pos, kw := r.defaults(obj, fi)
			if name == "__defaults__" {
				if len(pos) == 0 {
					return None, nil
				}
				return r.newTuple(pos)
			}
			if len(kw) == 0 {
				return None, nil
			}
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			pf := r.pyFunc(fi)
			kwonly := pf.Params[len(pf.Params)-int(pf.KwOnly)-b2i(pf.VarArgs)-b2i(pf.VarKw) : len(pf.Params)-b2i(pf.VarArgs)-b2i(pf.VarKw)]
			for _, k := range kwonly {
				if v, ok := kw[k]; ok {
					if err := r.dictSetStr(mem.Ref(d.Payload), k, v); err != nil {
						return Value{}, err
					}
				}
			}
			return d, nil
		case "__closure__":
			return r.closureTuple(obj)
		case "__globals__":
			return globalsValue(r.fnGlobals(obj)), nil
		case "__type_params__":
			if t, ok := r.fnProp(obj, pkTypeParams); ok {
				return t, nil
			}
			return r.newTuple(nil)
		case "__annotations__":
			if a, ok := r.fnProp(obj, pkAnnotations); ok && a.Kind != model.KNone {
				return a, nil
			}
			// Made empty on first read when the def gave none, as CPython does.
			d, err := r.newDict()
			if err != nil {
				return Value{}, err
			}
			return d, r.setAttr(obj, name, d)
		}
	case model.KDesc:
		if k := r.descKind(obj); k == descGetSet || k == descBuiltinMember {
			if v, ok, err := r.builtinAttrDescAttr(obj, name); ok {
				return v, err
			}
			break
		}
		if r.isNativeAttr(obj) {
			if v, ok, err := r.nativeAttrAttr(obj, name); ok {
				return v, err
			}
			break
		}
		fns := []Value{r.descFn(obj, 0), r.descFn(obj, 1), r.descFn(obj, 2)}
		if r.descKind(obj) == descMember {
			switch name {
			case "__name__":
				return fns[0], nil
			case "__objclass__":
				return fns[1], nil
			case "__qualname__":
				return r.newStr(r.className(fns[1]) + "." + r.memberName(obj))
			case "__doc__":
				return r.field(mem.Ref(obj.Payload), descDocF), nil
			}
			break
		}
		switch name {
		case "__set__", "__delete__":
			if r.descKind(obj) != descProperty {
				return Value{}, raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), name)
			}
		case "__func__", "__wrapped__":
			if r.descKind(obj) != descProperty {
				return fns[0], nil
			}
		case "fget", "fset", "fdel":
			if r.descKind(obj) == descProperty {
				return fns[map[string]int{"fget": 0, "fset": 1, "fdel": 2}[name]], nil
			}
		case "__isabstractmethod__":
			for _, f := range fns {
				if f.Kind == model.KNone || f.Kind == 0 {
					continue
				}
				v, err := r.getAttr(f, name)
				if err != nil {
					continue
				}
				if t, err := r.truth(v); err != nil || t {
					return Bool(t), err
				}
			}
			return Bool(false), nil
		case "__doc__":
			if r.descKind(obj) == descProperty {
				return r.field(mem.Ref(obj.Payload), descDocF), nil
			}
			if d := r.field(mem.Ref(obj.Payload), descDocF); d.Kind != model.KNone {
				return d, nil
			}
			if fns[0].Kind != model.KNone && fns[0].Kind != 0 {
				return r.getAttr(fns[0], name)
			}
			return None, nil
		}
	case model.KCached:
		switch name {
		case "__wrapped__":
			return r.cs(obj, 0), nil
		case "__name__", "__qualname__", "__doc__", "__module__":
			return r.getAttr(r.cs(obj, 0), name)
		}
	case model.KBuiltin:
		if d := descOf(obj.Payload); d.entry != nil {
			if v, ok, err := r.builtinDescAttr(d, name); ok {
				return v, err
			}
			break
		}
		switch name {
		case "__name__", "__qualname__":
			return r.newStr(builtins[obj.Payload].name)
		case "__module__":
			mod := r.builtinModuleName(obj.Payload)
			if mod == "" {
				if builtins[obj.Payload].owner != 0 {
					return None, nil
				}
				mod = "builtins"
			}
			return r.newStr(mod)
		case "__doc__", "__text_signature__":
			return r.builtinDoc(obj.Payload, name)
		case "__self__":
			if c, ok := r.newOwners[obj.Payload]; ok {
				return c, nil
			}
			if builtins[obj.Payload].owner == 0 {
				mod := r.builtinModuleName(obj.Payload)
				if mod == "" {
					mod = "builtins"
				}
				return r.importModule(mod)
			}
		}
	case model.KMeth:
		if f := r.methFunc(obj); f.Kind == model.KBuiltin {
			if v, ok, err := r.boundBuiltinAttr(obj, f, name); ok {
				return v, err
			}
			break
		}
		switch name {
		case "__func__":
			return r.methFunc(obj), nil
		case "__self__":
			return r.methSelf(obj), nil
		case "__doc__", "__name__", "__qualname__", "__module__":
			return r.getAttrPlain(r.methFunc(obj), name)
		}
		if _, isMethod := methods[methodKey{obj.Kind, name}]; !isMethod && name != "__call__" && !slices.Contains(objectDunders, name) {
			// A bound method reads its function's attributes (decorators mark functions).
			if v, err := r.getAttrPlain(r.methFunc(obj), name); err == nil {
				return v, nil
			}
		}
	}
	// The kind's methods are property's for a descriptor; the other descriptor types' come from
	// their own dicts below.
	if id, ok := methods[methodKey{obj.Kind, name}]; ok && !sharedKinds[obj.Kind] && (obj.Kind != model.KDesc || r.descKind(obj) == descProperty) {
		return r.newMethod(model.KMeth, Value{Kind: model.KBuiltin, Payload: uint64(id)}, obj)
	}
	if b, ok := r.baseOf(obj); ok {
		if id, ok := methods[methodKey{b.Kind, name}]; ok {
			return r.newMethod(model.KMeth, Value{Kind: model.KBuiltin, Payload: uint64(id)}, obj)
		}
	}
	if !isInstance(obj) && obj.Kind != model.KExc {
		if _, ok := typeEntries[r.typeOf(obj)]; ok {
			if v, ok, err := r.builtinValueAttr(obj, name); ok || err != nil {
				return v, err
			}
		}
	}
	if !isInstance(obj) && obj.Kind != model.KExc && !strings.HasPrefix(name, "_") {
		// A builtin type's static and class methods read through a value: 'a'.maketrans, {}.fromkeys.
		if id, ok := typeMethods[typeKey{r.typeOf(obj), name}]; ok {
			return Value{Kind: model.KBuiltin, Payload: uint64(id)}, nil
		}
	}
	if !isInstance(obj) && strings.HasPrefix(name, "__") {
		// A builtin value's slot dunders, bound: (1).__add__, [].__len__ (docs/56 §7.27).
		t := r.typeOf(obj)
		if name == "__hash__" && mutableTypes[t] {
			return None, nil
		}
		for _, n := range dundersOf(t) {
			if n == name {
				return r.newMethod(model.KMeth, Value{Kind: model.KBuiltin, Payload: uint64(dunderID(t, n))}, obj)
			}
		}
		// A dunder the builtin type's own dict has (weakref.ReferenceType's __init__ and __hash__), bound
		// as its slot wrapper is; its __new__ stays a static method. Not any typeMethods entry: the
		// runtime registers dunders there that the type does not define (int's __matmul__).
		if id, ok := typeMethods[typeKey{t, name}]; ok && name != "__new__" && typeDictHas(t, name) {
			return r.newMethod(model.KMeth, Value{Kind: model.KBuiltin, Payload: uint64(id)}, obj)
		}
	}
	if obj.Kind == model.KBuiltin {
		if id, ok := builtinAttrs[builtinAttr{int(obj.Payload), name}]; ok {
			return Value{Kind: model.KBuiltin, Payload: uint64(id)}, nil
		}
	}
	if a := r.unwrap(obj); a.Kind == model.KAlias || a.Kind == model.KUnion {
		if v, ok, err := r.aliasAttr(a, name); ok || err != nil {
			return v, err
		}
		if a.Kind == model.KAlias && aliasForwards(name) {
			return r.getAttr(r.aliasOrigin(a), name)
		}
	}
	if obj.Kind == model.KComplex {
		switch c := r.cplxOf(obj); name {
		case "real":
			return Float(c.re), nil
		case "imag":
			return Float(c.im), nil
		}
	}
	if isIntLike(obj) || obj.Kind == model.KFloat {
		switch name {
		case "real", "numerator":
			if name == "numerator" && obj.Kind == model.KFloat {
				break
			}
			if obj.Kind == model.KBool {
				return Int(int64(obj.Payload)), nil
			}
			return obj, nil
		case "imag":
			if obj.Kind == model.KFloat {
				return Float(0), nil
			}
			return Int(0), nil
		case "denominator":
			if obj.Kind != model.KFloat {
				return Int(1), nil
			}
		}
	}
	// A builtin object's __new__ is its type's static method.
	if name == "__new__" && !isInstance(obj) {
		return r.getAttr(r.classOf(obj), "__new__")
	}
	return r.noAttribute(obj, name, quiet)
}

// noAttribute is plainLookup's miss: errNoAttr when quiet, else the AttributeError.
func (r *Runtime) noAttribute(obj Value, name string, quiet bool) (Value, error) {
	if quiet {
		return Value{}, errNoAttr
	}
	return Value{}, raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), name)
}

// setAttr is obj.name = v, through the class's __setattr__ when it defines one.
func (r *Runtime) setAttr(obj Value, name string, v Value) error {
	if fn, ok := r.metaSpecial(obj, "__setattr__"); ok && !r.isTypeMethod(fn, tyType, "__setattr__") {
		s, err := r.attrNameStr(name)
		if err != nil {
			return err
		}
		_, err = r.callSpecial(fn, obj, s, v)
		return err
	}
	if isInstance(obj) {
		if fn, ok := r.special(obj, "__setattr__"); ok && !r.isTypeMethod(fn, tyObject, "__setattr__") {
			s, err := r.attrNameStr(name)
			if err != nil {
				return err
			}
			_, err = r.callSpecial(fn, obj, s, v)
			return err
		}
	}
	return r.setAttrPlain(obj, name, v)
}

// metaDescSet is a store to class obj's attribute through a data descriptor of its metaclass's,
// which type_setattro's generic store finds before the class's own namespace; false when the
// metaclass has none under name.
func (r *Runtime) metaDescSet(obj Value, name string, v Value) (bool, error) {
	meta := r.metaOf(obj)
	if meta.Kind != model.KClass {
		return false, nil
	}
	p, ok := r.lookup(meta, name)
	if !ok {
		return false, nil
	}
	switch {
	case r.isMember(p):
		return true, r.memberSet(p, obj, v)
	case r.isNativeAttr(p):
		return true, r.nativeAttrSet(p, obj, v, false)
	case r.isProperty(p):
		fset := r.descFn(p, 1)
		if fset.Kind == model.KNone {
			return true, r.propMissing(p, obj, "setter")
		}
		_, err := r.call(fset, []Value{obj, v})
		return true, err
	case isInstance(p):
		if set, ok := r.special(p, "__set__"); ok {
			_, err := r.call(set, []Value{p, obj, v})
			return true, err
		}
		if _, ok := r.special(p, "__delete__"); ok {
			return true, raise("AttributeError", "__set__")
		}
	}
	return false, nil
}

func (r *Runtime) setAttrPlain(obj Value, name string, v Value) error {
	if name == "__class__" {
		switch obj.Kind {
		case model.KObj, model.KExc, model.KModule, model.KType:
		case model.KClass:
			if err := r.immutableClass(obj, name); err != nil {
				return err
			}
			return r.setClassClass(obj, v)
		default:
			return r.classAssignable(r.classOf(obj), v)
		}
	}
	switch obj.Kind {
	case model.KPartial:
		return r.partialSetAttr(obj, name, &v)
	case model.KGen, model.KCoro, model.KAsyncGen:
		if ok, err := r.setGenAttr(obj, name, v); ok {
			return err
		}
	case value.KindBox:
		if name == "cell_contents" {
			r.boxSet(uint32(obj.Payload), v)
			return nil
		}
	case model.KDesc:
		if name == "__doc__" && r.descKind(obj) != descMember {
			r.setField(mem.Ref(obj.Payload), descDocF, v)
			return nil
		}
	case model.KExc:
		if (name == "message" || name == "exceptions") && r.isGroup(obj) {
			return raise("AttributeError", "readonly attribute")
		}
		if ok, err := r.setOSAttr(obj, name, v); ok {
			return err
		}
		if ok, err := r.setUniAttr(obj, name, v); ok {
			return err
		}
		if ok, err := r.setImpAttr(obj, name, v); ok {
			return err
		}
		if ok, err := r.setNameAttr(obj, name, v); ok {
			return err
		}
		if ok, err := r.setSynAttr(obj, name, v); ok {
			return err
		}
		if f, ok := map[string]int{"__cause__": excCauseF, "__context__": excContextF, "__traceback__": excTracebackF, "__suppress_context__": excSuppressF}[name]; ok {
			switch name {
			case "__cause__", "__context__":
				if v.Kind != model.KNone && v.Kind != model.KExc {
					return raise("TypeError", "exception %s must be None or derive from BaseException", name[2:len(name)-2])
				}
				if name == "__cause__" {
					r.setExcField(mem.Ref(obj.Payload), excSuppressF, Bool(true))
				}
			case "__traceback__":
				if v.Kind != model.KNone {
					if c, err := r.tbClass(tbTraceback); err != nil || r.classOf(v) != c {
						if err != nil {
							return err
						}
						return raise("TypeError", "__traceback__ must be a traceback or None")
					}
				}
			case "__suppress_context__":
				if v.Kind != model.KBool {
					return raise("TypeError", "attribute value type must be bool")
				}
			}
			r.setExcField(mem.Ref(obj.Payload), f, v)
			return nil
		}
		if name == "args" {
			xs, err := r.items(v)
			if err != nil {
				return err
			}
			t, err := r.newTuple(xs)
			if err != nil {
				return err
			}
			r.setExcField(mem.Ref(obj.Payload), excArgsF, t)
			return nil
		}
		fallthrough
	case model.KObj:
		if done, err := r.partialInstWrite(obj, name, false); done {
			return err
		}
		if c := r.classOf(obj); c.Kind == model.KClass {
			if p, ok := r.lookup(c, name); ok && r.isMember(p) {
				return r.memberSet(p, obj, v)
			} else if ok && r.isNativeAttr(p) {
				return r.nativeAttrSet(p, obj, v, false)
			} else if ok && r.isProperty(p) {
				fset := r.descFn(p, 1)
				if fset.Kind == model.KNone {
					return r.propMissing(p, obj, "setter")
				}
				_, err := r.call(fset, []Value{obj, v})
				return err
			} else if ok && isInstance(p) {
				if set, ok := r.special(p, "__set__"); ok {
					_, err := r.call(set, []Value{p, obj, v})
					return err
				}
				if _, ok := r.special(p, "__delete__"); ok {
					return raise("AttributeError", "__set__")
				}
			}
			if allowed, slotted := r.slotNames(c); slotted && name != "__class__" && !allowed[name] && !allowed["__dict__"] {
				return raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), name)
			}
		}
		if obj.Kind == model.KObj || obj.Kind == model.KExc {
			switch name {
			case "__dict__":
				d := r.unwrap(v)
				if d.Kind != model.KDict {
					return raise("TypeError", "__dict__ must be set to a dictionary, not a '%s'", r.typeName(v))
				}
				return r.setInstDict(obj, v, d)
			case "__class__":
				return r.setInstClass(obj, v)
			}
		}
		d, _, err := r.instDict(obj, true)
		if err != nil {
			return err
		}
		return r.dictSetStr(d, name, v)
	case model.KClass:
		if err := r.immutableClass(obj, name); err != nil {
			return err
		}
		if done, err := r.metaDescSet(obj, name, v); done {
			return err
		}
		if name == "__bases__" {
			return r.setBases(obj, v)
		}
		if f, ok := map[string]int{"__name__": clsNameF, "__qualname__": clsQual}[name]; ok {
			if r.unwrap(v).Kind != value.KindString {
				return raise("TypeError", "can only assign string to %s.%s, not '%s'", r.clsName(mem.Ref(obj.Payload)), name, r.typeName(v))
			}
			r.setClsField(mem.Ref(obj.Payload), f, r.unwrap(v))
			return nil
		}
		if name == "__abstractmethods__" {
			t, err := r.truth(v)
			if err != nil {
				return err
			}
			if err := r.setAbstract(obj, t); err != nil {
				return err
			}
		}
		return r.dictSetStr(r.clsDict(mem.Ref(obj.Payload)), name, v)
	case model.KModule:
		if done, err := r.moduleSetAttr(obj, name, v); done {
			return err
		}
		if isMainModule(r, obj) {
			k, err := r.newStr(name)
			if err != nil {
				return err
			}
			return r.globalsSetItem(k, v)
		}
		return r.dictSetStr(r.moduleDict(obj), name, v)
	case model.KType:
		return raise("TypeError", "cannot set '%s' attribute of immutable type '%s'", name, types[obj.Payload].name)
	case value.KindFunction:
		if handled, err := r.setFuncAttr(obj, name, v); handled {
			return err
		}
		d, err := r.funcDict(obj)
		if err != nil {
			return err
		}
		return r.dictSetStr(d, name, v)
	}
	return raise("AttributeError", "'%s' object has no attribute '%s'", r.typeName(obj), name)
}

// funcDict is a function's attribute dict, made at first use (docs/56 §7.26).
func (r *Runtime) funcDict(fn Value) (mem.Ref, error) {
	if d, ok := r.fnProp(fn, pkDict); ok {
		return mem.Ref(d.Payload), nil
	}
	d, err := r.newDict()
	if err != nil {
		return 0, err
	}
	return mem.Ref(d.Payload), r.setFnProp(fn, pkDict, d)
}

// loadMethod is obj.name ready to call: a method and self side by side, or the attribute and no self
// (unbound) when it is not a method of obj's class. An instance whose class has a __getattribute__
// or a __getattr__ of its own reads the attribute as getAttr does, as _PyObject_GetMethod leaves a
// type whose tp_getattro is not the generic one to PyObject_GetAttr.
func (r *Runtime) loadMethod(obj Value, name string) (Value, Value, error) {
	if !r.genericGetattr(obj) {
		v, err := r.getAttr(obj, name)
		return v, Value{}, err
	}
	switch obj.Kind {
	case model.KObj, model.KExc:
		c := r.classOf(obj)
		cv, inClass := Value{}, false
		if c.Kind == model.KClass {
			cv, inClass = r.lookup(c, name)
		}
		if inClass && r.isDataDesc(cv) {
			v, err := r.dataDescGet(cv, obj, name)
			return v, Value{}, err
		}
		get, data, desc := r.userDescriptor(cv)
		if desc && data {
			v, err := r.call(get, []Value{cv, obj, c})
			return v, Value{}, err
		}
		if d, ok, _ := r.instDict(obj, false); ok {
			if v, ok := r.dictGetStr(d, name); ok {
				return v, Value{}, nil
			}
		}
		if desc {
			v, err := r.call(get, []Value{cv, obj, c})
			return v, Value{}, err
		}
		if inClass {
			return r.methodOf(cv, obj, c)
		}
	case model.KClass:
		if v, ok := r.lookup(obj, name); ok && v.Kind == model.KDesc {
			return r.methodOf(v, Value{}, obj)
		}
	case model.KSuper:
		if v, self, owner, ok := r.superLookup(obj, name); ok {
			// super_getattro: any descriptor's __get__, a class's own among them.
			if isInstance(v) {
				if get, ok := r.special(v, "__get__"); ok {
					inst := self
					if inst.Kind == model.KUnbound {
						inst = None
					}
					bound, err := r.callSpecial(get, v, inst, owner)
					return bound, Value{}, err
				}
			}
			if r.isDataDesc(v) {
				if self.Kind == model.KUnbound {
					return v, Value{}, nil
				}
				p, err := r.dataDescGet(v, self, name)
				return p, Value{}, err
			}
			if r.isNew(name) {
				return v, Value{}, nil
			}
			return r.methodOf(v, self, owner)
		}
	}
	if b, ok := r.baseOf(obj); ok {
		if id, ok := methods[methodKey{b.Kind, name}]; ok {
			return Value{Kind: model.KBuiltin, Payload: uint64(id)}, obj, nil
		}
	}
	if id, ok := methods[methodKey{obj.Kind, name}]; ok && !sharedKinds[obj.Kind] && (obj.Kind != model.KDesc || r.descKind(obj) == descProperty) {
		return Value{Kind: model.KBuiltin, Payload: uint64(id)}, obj, nil
	}
	v, err := r.getAttr(obj, name)
	return v, Value{}, err
}

// construct calls a builtin type: an exception gets its arguments, any other type runs its
// constructor.
func (r *Runtime) construct(id int, args []Value) (Value, error) {
	t := types[id]
	switch {
	case isExcType(id):
		if isGroupType(id) {
			return r.newGroupExc(typeValue(id), args)
		}
		return r.newExc(r.osErrorClass(id, args), args)
	case t.name == "mappingproxy" && hiddenTypes[t.name]:
		return r.constructProxy(args)
	case id == tyWeakRef:
		return r.newBasicRef(args)
	case id == tyRLock:
		return r.newLock(model.RecRLock)
	case id == tyGenericAlias:
		if len(args) != 2 {
			return Value{}, raise("TypeError", "GenericAlias expected 2 arguments, got %d", len(args))
		}
		return r.subscriptAlias(args[0], args[1])
	case id == tyLock:
		return Value{}, raise("TypeError", "cannot create '_thread.lock' instances")
	case id == tyType:
		switch {
		case len(args) == 1:
			return r.classOf(args[0]), nil
		case len(args) != 3:
			return Value{}, raise("TypeError", "type() takes 1 or 3 arguments")
		case r.unwrap(args[0]).Kind != value.KindString:
			return Value{}, raise("TypeError", "type.__new__() argument 1 must be str, not %s", r.typeName(args[0]))
		case args[1].Kind != model.KTuple:
			return Value{}, raise("TypeError", "type.__new__() argument 2 must be tuple, not %s", r.typeName(args[1]))
		}
		return r.typeCall(args, nil, nil)
	case types[id].name == "cell":
		if err := arity("cell", args, 0, 1); err != nil {
			return Value{}, err
		}
		if len(args) == 0 {
			return r.newBox(Value{})
		}
		return r.newBox(args[0])
	case id == tyObject:
		if len(args) != 0 {
			return Value{}, raise("TypeError", "object() takes no arguments")
		}
		inst, err := r.newObject(typeValue(tyObject))
		if err == nil {
			r.noteObjectPlan(inst)
		}
		return inst, err
	case id == tySuper:
		// super(type, obj) or super(type), unbound: the zero-argument form is compiled to OpPySuper,
		// so a call that reaches here with none has no code of its own to read.
		if len(args) == 0 {
			return Value{}, raise("RuntimeError", "super(): no arguments")
		}
		if len(args) > 2 {
			return Value{}, checkPositional("super()", len(args), 0, 2)
		}
		if !isClass(args[0]) {
			return Value{}, raise("TypeError", "super() argument 1 must be a type, not %s", r.typeName(args[0]))
		}
		if len(args) == 1 {
			return r.newMethod(model.KSuper, args[0], Value{})
		}
		obj := args[1]
		ok := isClass(obj) && slices.Contains(r.linearization(obj), args[0]) ||
			slices.Contains(r.linearization(r.classOf(obj)), args[0])
		if !ok {
			return Value{}, raise("TypeError", "super(type, obj): obj must be an instance or subtype of type")
		}
		return r.newMethod(model.KSuper, args[0], obj)
	case id == tyMethod:
		if len(args) != 2 {
			return Value{}, raise("TypeError", "method expected 2 arguments, got %d", len(args))
		}
		if !r.isCallable(args[0]) {
			return Value{}, raise("TypeError", "first argument must be callable")
		}
		if args[1].Kind == model.KNone {
			return Value{}, raise("TypeError", "instance must not be None")
		}
		return r.newMethod(model.KMeth, args[0], args[1])
	case id == tyModule:
		if err := arity("module", args, 1, 2); err != nil {
			return Value{}, err
		}
		if r.unwrap(args[0]).Kind != value.KindString {
			return Value{}, raise("TypeError", "module.__init__() argument 'name' must be str, not %s", r.typeName(args[0]))
		}
		doc := None
		if len(args) == 2 {
			doc = args[1]
		}
		return r.newModule(r.unwrap(args[0]), doc)
	case id == tyFunction:
		return r.functionType(args)
	case typeCtors[id] != 0:
		return builtins[typeCtors[id]].fn(r, args)
	case t.ctor != "":
		return builtins[globalBuiltins[t.ctor]].fn(r, args)
	case t.name == "partial":
		return builtins[partialBuiltin].fn(r, args)
	}
	return Value{}, raise("TypeError", "cannot create '%s' instances", t.name)
}

// issubclass is object_issubclass: a tuple's or a union's members in turn, a __subclasscheck__ the
// type of cls defines (an ABC's), else the class relation.
func (r *Runtime) issubclass(derived, cls Value) (bool, error) {
	if cls.Kind == model.KUnion {
		for _, m := range r.aliasArgs(cls) {
			if m.Kind == model.KNone {
				m = typeValue(tyNone)
			}
			if ok, err := r.issubclass(derived, m); err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	}
	if t := r.unwrap(cls); t.Kind == model.KTuple {
		ref := mem.Ref(t.Payload)
		for i := 0; i < r.tupleLen(ref); i++ {
			if ok, err := r.issubclass(derived, r.tupleAt(ref, i)); err != nil || ok {
				return ok, err
			}
		}
		return false, nil
	}
	fn, ok := r.special(cls, "__subclasscheck__")
	if isClass(cls) {
		fn, ok = r.metaSpecial(cls, "__subclasscheck__")
		ok = ok && !r.isTypeMethod(fn, tyType, "__subclasscheck__")
	}
	if ok {
		res, err := r.callSpecial(fn, cls, derived)
		if err != nil {
			return false, err
		}
		return r.truth(res)
	}
	if !isClass(derived) {
		return false, raise("TypeError", "issubclass() arg 1 must be a class")
	}
	if !isClass(cls) {
		return false, raise("TypeError", "issubclass() arg 2 must be a class, a tuple of classes, or a union")
	}
	return r.isSubclass(derived, cls), nil
}

// typeDictHas reports whether builtin type t's dict, as CPython has it, holds name.
func typeDictHas(t int, name string) bool {
	for _, e := range typeEntries[t] {
		if e.name == name {
			return true
		}
	}
	return false
}

func init() { lazyInits = append(lazyInits, lazyInit110) }
