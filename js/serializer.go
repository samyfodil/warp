package js

import (
	"encoding/binary"
	"math"
	"math/big"
	"strconv"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// V8's ValueSerializer and ValueDeserializer (src/objects/value-serializer.cc, V8 12.9): the
// structured clone wire format, version 15, byte for byte. Where the engine keeps no such state the
// observable rule stands in: a string is one-byte when every code unit fits a byte (V8: when its
// representation is one-byte), and an array is dense when it has no holes and, if all its elements
// are numbers, never had any (V8: when its elements kind is packed).

const serializerVersion = 15

// serializerMinimumVersion is the oldest version V8 12's ReadHeader takes; data read without a header
// is version 0's.
const serializerMinimumVersion = 13

// Serialization tags.
const (
	tagVersion              = 0xFF
	tagPadding              = 0x00
	tagVerifyObjectCount    = '?'
	tagTheHole              = '-'
	tagUndefined            = '_'
	tagNull                 = '0'
	tagTrue                 = 'T'
	tagFalse                = 'F'
	tagInt32                = 'I'
	tagUint32               = 'U'
	tagDouble               = 'N'
	tagBigInt               = 'Z'
	tagUtf8String           = 'S'
	tagOneByteString        = '"'
	tagTwoByteString        = 'c'
	tagObjectReference      = '^'
	tagBeginJSObject        = 'o'
	tagEndJSObject          = '{'
	tagBeginSparseJSArray   = 'a'
	tagEndSparseJSArray     = '@'
	tagBeginDenseJSArray    = 'A'
	tagEndDenseJSArray      = '$'
	tagDate                 = 'D'
	tagTrueObject           = 'y'
	tagFalseObject          = 'x'
	tagNumberObject         = 'n'
	tagBigIntObject         = 'z'
	tagStringObject         = 's'
	tagRegExp               = 'R'
	tagBeginJSMap           = ';'
	tagEndJSMap             = ':'
	tagBeginJSSet           = '\''
	tagEndJSSet             = ','
	tagArrayBuffer          = 'B'
	tagResizableArrayBuffer = '~'
	tagArrayBufferTransfer  = 't'
	tagArrayBufferView      = 'V'
	tagSharedArrayBuffer    = 'u'
	tagSharedObject         = 'p'
	tagHostObject           = '\\'
	tagError                = 'r'
	tagWasmModuleTransfer   = 'w'
	tagWasmMemoryTransfer   = 'm'
)

// Array buffer view tags.
var viewTags = map[string]byte{
	"Int8Array": 'b', "Uint8Array": 'B', "Uint8ClampedArray": 'C', "Int16Array": 'w', "Uint16Array": 'W',
	"Int32Array": 'd', "Uint32Array": 'D', "Float16Array": 'h', "Float32Array": 'f', "Float64Array": 'F',
	"BigInt64Array": 'q', "BigUint64Array": 'Q',
}

const dataViewTag = '?'

// Error tags.
const (
	errEvalErrorPrototype      = 'E'
	errRangeErrorPrototype     = 'R'
	errReferenceErrorPrototype = 'F'
	errSyntaxErrorPrototype    = 'S'
	errTypeErrorPrototype      = 'T'
	errURIErrorPrototype       = 'U'
	errMessage                 = 'm'
	errCause                   = 'c'
	errStack                   = 's'
	errEnd                     = '.'
)

var errorTags = []struct {
	name string
	tag  byte
}{
	{"EvalError", errEvalErrorPrototype}, {"RangeError", errRangeErrorPrototype},
	{"ReferenceError", errReferenceErrorPrototype}, {"SyntaxError", errSyntaxErrorPrototype},
	{"TypeError", errTypeErrorPrototype}, {"URIError", errURIErrorPrototype},
}

// JSRegExp::Flags bits.
var regExpFlagBits = []struct {
	ch  byte
	bit uint32
}{{'g', 1}, {'i', 2}, {'m', 4}, {'y', 8}, {'u', 16}, {'s', 32}, {'l', 64}, {'d', 128}, {'v', 256}}

const (
	regExpFlagCount = 9
	regExpLinear    = 64
	regExpUnicode   = 16
	regExpUnicodeV  = 256
)

const (
	viewLengthTracking = 1
	viewBackedByRAB    = 2
)

// ValueSerializerDelegate is V8's ValueSerializer::Delegate. Embed SerializerDelegateDefaults for
// V8's own behavior where a delegate has none.
type ValueSerializerDelegate interface {
	// ThrowDataCloneError is the error a value that cannot be cloned throws.
	ThrowDataCloneError(s *ValueSerializer, message string) error
	// HasCustomHostObject says IsHostObject decides which objects are host objects; otherwise an
	// object a host made (NewHostObject, SetHostData) is one, as V8 takes one with embedder fields.
	// IsHostObject is asked about error objects too, as a host may make its own kinds of exception
	// errors with Reflect.construct(Error, ...).
	HasCustomHostObject() bool
	IsHostObject(s *ValueSerializer, object Value) (bool, error)
	WriteHostObject(s *ValueSerializer, object Value) error
	GetSharedArrayBufferID(s *ValueSerializer, sab Value) (uint32, error)
	// GetWasmModuleTransferID is the id a WebAssembly.Module goes by; with none (ok false) the
	// serializer writes nothing for it, as V8's does.
	GetWasmModuleTransferID(s *ValueSerializer, module Value) (id uint32, ok bool, err error)
}

// WasmObject is implemented by the Go data of the WebAssembly objects an embedder makes, which V8
// makes itself: ValueSerializer takes one as V8 takes its own, never as a host object. A module goes
// by its delegate's GetWasmModuleTransferID; any other cannot be cloned.
type WasmObject interface {
	IsWasmModule() bool
}

// WasmMemory is implemented by the Go data of an embedder's WebAssembly.Memory objects. A shared
// memory is written as V8 writes one (kWasmMemoryTransfer): its maximum, whether it is a memory64, and
// its buffer, which the delegate gives an id as any SharedArrayBuffer; the deserializer makes a memory
// over that buffer with the maker SetWasmMemoryMaker set. An unshared memory cannot be cloned.
type WasmMemory interface {
	WasmObject
	// SharedMemory is the memory o's SharedArrayBuffer, its maximum in pages (-1 for none) and whether
	// it is a memory64; buffer is undefined for an unshared memory.
	SharedMemory(o Value) (buffer Value, maximumPages int32, memory64 bool, err error)
}

// SetWasmMemoryMaker sets how the embedder makes a WebAssembly.Memory over a shared memory's buffer,
// which V8 does itself (WasmMemoryObject::New) when it deserializes one. Without it, a shared memory
// cannot be deserialized.
func (r *Runtime) SetWasmMemoryMaker(f func(buffer Value, maximumPages int32, memory64 bool) (Value, error)) {
	r.newWasmMemory = f
}

// SerializerDelegateDefaults is V8's ValueSerializer::Delegate defaults: a data clone error is an
// Error, and a host object or SharedArrayBuffer cannot be cloned.
type SerializerDelegateDefaults struct{}

func (SerializerDelegateDefaults) ThrowDataCloneError(s *ValueSerializer, message string) error {
	return s.r.throwError("Error", message)
}

func (SerializerDelegateDefaults) HasCustomHostObject() bool { return false }

func (SerializerDelegateDefaults) IsHostObject(*ValueSerializer, Value) (bool, error) {
	return false, nil
}

func (SerializerDelegateDefaults) WriteHostObject(s *ValueSerializer, object Value) error {
	return s.r.throwError("Error", s.r.NoSideEffectsToString(object)+" could not be cloned.")
}

func (SerializerDelegateDefaults) GetSharedArrayBufferID(s *ValueSerializer, sab Value) (uint32, error) {
	return 0, s.r.throwError("Error", s.r.NoSideEffectsToString(sab)+" could not be cloned.")
}

func (SerializerDelegateDefaults) GetWasmModuleTransferID(*ValueSerializer, Value) (uint32, bool, error) {
	return 0, false, nil
}

func (r *Runtime) throwError(ctor, message string) error {
	e, err := r.NewError(ctor, message)
	if err != nil {
		return err
	}
	return r.Throw(e)
}

// ValueSerializer is V8's ValueSerializer.
type ValueSerializer struct {
	r           *Runtime
	d           ValueSerializerDelegate
	buf         []byte
	ids         map[value.Value]uint32
	nextID      uint32
	transfers   map[value.Value]uint32
	viewsAsHost bool
	held        []Value
}

// NewValueSerializer is a serializer writing for d; a nil d is V8's serializer with no delegate.
func (r *Runtime) NewValueSerializer(d ValueSerializerDelegate) *ValueSerializer {
	if d == nil {
		d = SerializerDelegateDefaults{}
	}
	return &ValueSerializer{r: r, d: d, ids: map[value.Value]uint32{}, transfers: map[value.Value]uint32{}}
}

// Runtime is the serializer's Runtime.
func (s *ValueSerializer) Runtime() *Runtime { return s.r }

// WriteHeader writes the version.
func (s *ValueSerializer) WriteHeader() {
	s.buf = append(s.buf, tagVersion)
	s.WriteUint32(serializerVersion)
}

// SetTreatArrayBufferViewsAsHostObjects makes a TypedArray or DataView a host object.
func (s *ValueSerializer) SetTreatArrayBufferViewsAsHostObjects(on bool) { s.viewsAsHost = on }

// WriteValue writes v.
func (s *ValueSerializer) WriteValue(v Value) error {
	if s.r.faultErr != nil {
		return s.r.faultErr
	}
	if v.r != nil && v.r != s.r {
		return &EngineError{ErrForeignValue}
	}
	return s.writeObject(v)
}

// Release returns the bytes written and empties the serializer.
func (s *ValueSerializer) Release() []byte {
	b := s.buf
	s.buf = nil
	return b
}

// TransferArrayBuffer has ab written as transfer id rather than by its bytes.
func (s *ValueSerializer) TransferArrayBuffer(id uint32, ab Value) {
	s.hold(ab)
	s.transfers[ab.val()] = id
}

// WriteUint32, WriteUint64, WriteDouble and WriteRawBytes write for a delegate's host object.
func (s *ValueSerializer) WriteUint32(n uint32) { s.buf = binary.AppendUvarint(s.buf, uint64(n)) }

func (s *ValueSerializer) WriteUint64(n uint64) { s.buf = binary.AppendUvarint(s.buf, n) }

func (s *ValueSerializer) WriteDouble(f float64) {
	bits := math.Float64bits(f)
	if f != f {
		bits = 0x7FF8000000000000 // the engine's NaN, as V8 holds it
	}
	s.buf = binary.LittleEndian.AppendUint64(s.buf, bits)
}

func (s *ValueSerializer) WriteRawBytes(b []byte) { s.buf = append(s.buf, b...) }

func (s *ValueSerializer) hold(v Value) { s.held = append(s.held, v) }

func (s *ValueSerializer) cloneError(message string) error {
	return s.d.ThrowDataCloneError(s, message)
}

func (s *ValueSerializer) cannotClone(v Value) error {
	return s.cloneError(s.r.NoSideEffectsToString(v) + " could not be cloned.")
}

func isSmi(f float64) bool {
	return f == math.Trunc(f) && f >= math.MinInt32 && f <= math.MaxInt32 && !(f == 0 && math.Signbit(f))
}

func (s *ValueSerializer) writeSmi(n int32) {
	s.buf = append(s.buf, tagInt32)
	s.WriteUint32(uint32(n<<1) ^ uint32(n>>31))
}

func (s *ValueSerializer) writeObject(v Value) error {
	switch {
	case v.r == nil || v.IsUndefined():
		s.buf = append(s.buf, tagUndefined)
		return nil
	case v.IsNull():
		s.buf = append(s.buf, tagNull)
		return nil
	case v.IsBool():
		if v.ToBoolean() {
			s.buf = append(s.buf, tagTrue)
		} else {
			s.buf = append(s.buf, tagFalse)
		}
		return nil
	case v.IsNumber():
		f, _ := v.ToNumber()
		if isSmi(f) {
			s.writeSmi(int32(f))
			return nil
		}
		s.buf = append(s.buf, tagDouble)
		s.WriteDouble(f)
		return nil
	case v.IsBigInt():
		s.buf = append(s.buf, tagBigInt)
		s.writeBigIntContents(v.ToBigInt())
		return nil
	case v.IsString():
		s.writeString(v.String())
		return nil
	case !v.IsObject():
		return s.cannotClone(v)
	}
	if !s.viewsAsHost {
		if _, seen := s.ids[v.val()]; !seen {
			if buffer, _, _, _, _, _, ok := s.r.vm.ViewInfo(v.val()); ok {
				b, err := s.r.wrap(buffer)
				if err != nil {
					return err
				}
				if err := s.writeReceiver(b); err != nil {
					return err
				}
			}
		}
	}
	return s.writeReceiver(v)
}

func (s *ValueSerializer) writeBigIntContents(n *big.Int) {
	mag := n.Bytes() // big-endian
	byteLength := (len(mag) + 7) / 8 * 8
	sign := uint32(0)
	if n.Sign() < 0 {
		sign = 1
	}
	s.WriteUint32(uint32(byteLength)*2 + sign)
	for i := len(mag) - 1; i >= 0; i-- {
		s.buf = append(s.buf, mag[i])
	}
	for i := len(mag); i < byteLength; i++ {
		s.buf = append(s.buf, 0)
	}
}

func (s *ValueSerializer) writeString(str string) {
	units := wtf8.Decode(str)
	oneByte := true
	for _, u := range units {
		if u > 0xFF {
			oneByte = false
			break
		}
	}
	if oneByte {
		s.buf = append(s.buf, tagOneByteString)
		s.WriteUint32(uint32(len(units)))
		for _, u := range units {
			s.buf = append(s.buf, byte(u))
		}
		return
	}
	byteLength := uint32(len(units) * 2)
	if (len(s.buf)+1+varintSize(byteLength))&1 != 0 {
		s.buf = append(s.buf, tagPadding)
	}
	s.buf = append(s.buf, tagTwoByteString)
	s.WriteUint32(byteLength)
	for _, u := range units {
		s.buf = append(s.buf, byte(u), byte(u>>8))
	}
}

func varintSize(n uint32) int {
	size := 1
	for n >= 0x80 {
		n >>= 7
		size++
	}
	return size
}

func (s *ValueSerializer) writeReceiver(o Value) error {
	if id, seen := s.ids[o.val()]; seen {
		s.buf = append(s.buf, tagObjectReference)
		s.WriteUint32(id)
		return nil
	}
	s.hold(o)
	s.ids[o.val()] = s.nextID
	s.nextID++
	r := s.r
	cls := r.InternalClass(o)
	if cls == "Function" || r.IsModuleNamespace(o) {
		return s.cannotClone(o)
	}
	if _, _, isProxy, err := r.ProxyParts(o); err != nil {
		return err
	} else if isProxy {
		return s.cannotClone(o)
	}
	if g, err := r.GlobalObject(); err == nil && g.SameAs(o) {
		return s.cannotClone(o)
	}
	if isArray, _ := r.vm.IsArray(o.val()); isArray {
		return s.writeArray(o)
	}
	if r.vm.IsIntercepted(o.val()) {
		return s.writeHostObject(o)
	}
	switch cls {
	case "":
		data, hasData := r.HostData(o)
		if w, ok := data.(WasmObject); ok {
			return s.writeWasmObject(o, w)
		}
		host, err := s.isHostObject(o, hasData)
		if err != nil {
			return err
		}
		if host {
			return s.writeHostObject(o)
		}
		return s.writeJSObject(o)
	case "Date":
		ms, _ := r.vm.DateValue(o.val())
		s.buf = append(s.buf, tagDate)
		s.WriteDouble(ms)
		return nil
	case "PrimitiveWrapper":
		return s.writePrimitiveWrapper(o)
	case "RegExp":
		source, flags, _ := r.vm.RegExpParts(o.val())
		s.buf = append(s.buf, tagRegExp)
		s.writeString(source)
		bits := uint32(0)
		for i := 0; i < len(flags); i++ {
			for _, f := range regExpFlagBits {
				if f.ch == flags[i] {
					bits |= f.bit
				}
			}
		}
		s.WriteUint32(bits)
		return nil
	case "Map", "Set":
		entries, _, _, err := r.CollectionEntries(o)
		if err != nil {
			return err
		}
		begin, end := byte(tagBeginJSMap), byte(tagEndJSMap)
		if cls == "Set" {
			begin, end = tagBeginJSSet, tagEndJSSet
		}
		s.buf = append(s.buf, begin)
		for _, e := range entries {
			if err := s.writeObject(e); err != nil {
				return err
			}
		}
		s.buf = append(s.buf, end)
		s.WriteUint32(uint32(len(entries)))
		return nil
	case "ArrayBuffer":
		return s.writeArrayBuffer(o)
	case "TypedArray", "DataView":
		return s.writeView(o)
	case "ErrorData":
		if s.d.HasCustomHostObject() {
			host, err := s.d.IsHostObject(s, o)
			if err != nil {
				return err
			}
			if host {
				return s.writeHostObject(o)
			}
		}
		return s.writeError(o)
	}
	if r.IsSharedArrayBuffer(o) {
		return s.writeArrayBuffer(o)
	}
	return s.cannotClone(o)
}

// writeWasmObject is V8's WriteWasmModule and WriteWasmMemory, and their refusal of the other
// WebAssembly objects.
func (s *ValueSerializer) writeWasmObject(o Value, w WasmObject) error {
	if m, ok := w.(WasmMemory); ok {
		buf, maxPages, memory64, err := m.SharedMemory(o)
		if err != nil {
			return err
		}
		if buf.IsUndefined() {
			return s.cannotClone(o)
		}
		s.buf = append(s.buf, tagWasmMemoryTransfer)
		s.WriteUint32(uint32(maxPages<<1) ^ uint32(maxPages>>31))
		if memory64 {
			s.buf = append(s.buf, 1)
		} else {
			s.buf = append(s.buf, 0)
		}
		return s.writeObject(buf)
	}
	if !w.IsWasmModule() {
		return s.cannotClone(o)
	}
	id, ok, err := s.d.GetWasmModuleTransferID(s, o)
	if err != nil || !ok {
		return err
	}
	s.buf = append(s.buf, tagWasmModuleTransfer)
	s.WriteUint32(id)
	return nil
}

// isHostObject says whether o, which carries Go data when hasData, is a host object.
func (s *ValueSerializer) isHostObject(o Value, hasData bool) (bool, error) {
	if s.d.HasCustomHostObject() {
		return s.d.IsHostObject(s, o)
	}
	return hasData, nil
}

func (s *ValueSerializer) writeHostObject(o Value) error {
	s.buf = append(s.buf, tagHostObject)
	return s.d.WriteHostObject(s, o)
}

// isArrayIndex reports whether key is an array index, and which.
func isArrayIndex(key string) (uint32, bool) {
	if key == "" || len(key) > 10 || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(key, 10, 64)
	if err != nil || n > math.MaxUint32-1 {
		return 0, false
	}
	return uint32(n), true
}

// ownEnumerableKeys are o's own enumerable string keys, an array index as a number (V8's
// GetKeysConversion::kKeepNumbers).
func (s *ValueSerializer) ownEnumerableKeys(o Value, skipIndices bool) ([]Value, error) {
	keys, err := o.OwnPropertyNames(OnlyEnumerable|SkipSymbols, skipIndices)
	if err != nil {
		return nil, err
	}
	for i, k := range keys {
		if n, ok := isArrayIndex(k.String()); ok {
			if keys[i], err = s.r.ToValue(float64(n)); err != nil {
				return nil, err
			}
		}
	}
	return keys, nil
}

// writeProperties is WriteJSObjectPropertiesSlow: each key still own, with its value.
func (s *ValueSerializer) writeProperties(o Value, keys []Value) (uint32, error) {
	written := uint32(0)
	for _, k := range keys {
		v, isData, found, err := s.ownProperty(o, k)
		if err != nil {
			return 0, err
		}
		if !found {
			continue
		}
		if !isData {
			if v, err = o.GetKey(k); err != nil {
				return 0, err
			}
		}
		if err := s.writeObject(k); err != nil {
			return 0, err
		}
		if err := s.writeObject(v); err != nil {
			return 0, err
		}
		written++
	}
	return written, nil
}

func (s *ValueSerializer) ownProperty(o, k Value) (v Value, isData, found bool, err error) {
	return o.OwnDataProperty(k)
}

func (s *ValueSerializer) writeJSObject(o Value) error {
	keys, err := s.ownEnumerableKeys(o, false)
	if err != nil {
		return err
	}
	s.buf = append(s.buf, tagBeginJSObject)
	n, err := s.writeProperties(o, keys)
	if err != nil {
		return err
	}
	s.buf = append(s.buf, tagEndJSObject)
	s.WriteUint32(n)
	return nil
}

func (s *ValueSerializer) writeArray(a Value) error {
	r := s.r
	lv, err := a.Get("length")
	if err != nil {
		return err
	}
	lf, _ := lv.ToNumber()
	length := uint32(lf)
	elems := make([]Value, length)
	dense, numbers, anyDouble := true, length > 0, false
	for i := uint32(0); i < length && dense; i++ {
		k, err := r.ToValue(float64(i))
		if err != nil {
			return err
		}
		v, isData, found, err := s.ownProperty(a, k)
		if err != nil {
			return err
		}
		if !found || !isData {
			dense = false
			break
		}
		elems[i] = v
		if !v.IsNumber() {
			numbers = false
		} else if f, _ := v.ToNumber(); !isSmi(f) {
			anyDouble = true
		}
	}
	if dense && numbers && r.vm.ArrayHoley(a.val()) {
		dense = false
	}
	if !dense {
		s.buf = append(s.buf, tagBeginSparseJSArray)
		s.WriteUint32(length)
		keys, err := s.ownEnumerableKeys(a, false)
		if err != nil {
			return err
		}
		n, err := s.writeProperties(a, keys)
		if err != nil {
			return err
		}
		s.buf = append(s.buf, tagEndSparseJSArray)
		s.WriteUint32(n)
		s.WriteUint32(length)
		return nil
	}
	s.buf = append(s.buf, tagBeginDenseJSArray)
	s.WriteUint32(length)
	if numbers && anyDouble {
		for _, e := range elems {
			f, _ := e.ToNumber()
			s.buf = append(s.buf, tagDouble)
			s.WriteDouble(f)
		}
	} else {
		for i := uint32(0); i < length; i++ {
			k, err := r.ToValue(float64(i))
			if err != nil {
				return err
			}
			v, isData, found, err := s.ownProperty(a, k)
			if err != nil {
				return err
			}
			if !found {
				// An array dense to begin with went sparse while it was written.
				s.buf = append(s.buf, tagTheHole)
				continue
			}
			if !isData {
				if v, err = a.GetKey(k); err != nil {
					return err
				}
			}
			if err := s.writeObject(v); err != nil {
				return err
			}
		}
	}
	keys, err := s.ownEnumerableKeys(a, true)
	if err != nil {
		return err
	}
	n, err := s.writeProperties(a, keys)
	if err != nil {
		return err
	}
	s.buf = append(s.buf, tagEndDenseJSArray)
	s.WriteUint32(n)
	s.WriteUint32(length)
	return nil
}

func (s *ValueSerializer) writePrimitiveWrapper(o Value) error {
	prim, _, err := s.r.BoxedPrimitive(o)
	if err != nil {
		return err
	}
	switch {
	case prim.IsBool():
		if prim.ToBoolean() {
			s.buf = append(s.buf, tagTrueObject)
		} else {
			s.buf = append(s.buf, tagFalseObject)
		}
	case prim.IsNumber():
		f, _ := prim.ToNumber()
		s.buf = append(s.buf, tagNumberObject)
		s.WriteDouble(f)
	case prim.IsBigInt():
		s.buf = append(s.buf, tagBigIntObject)
		s.writeBigIntContents(prim.ToBigInt())
	case prim.IsString():
		s.buf = append(s.buf, tagStringObject)
		s.writeString(prim.String())
	default:
		return s.cannotClone(o)
	}
	return nil
}

func (s *ValueSerializer) writeArrayBuffer(ab Value) error {
	r := s.r
	if r.IsSharedArrayBuffer(ab) {
		id, err := s.d.GetSharedArrayBufferID(s, ab)
		if err != nil {
			return err
		}
		s.buf = append(s.buf, tagSharedArrayBuffer)
		s.WriteUint32(id)
		return nil
	}
	if id, ok := s.transfers[ab.val()]; ok {
		s.buf = append(s.buf, tagArrayBufferTransfer)
		s.WriteUint32(id)
		return nil
	}
	byteLength, maxByteLength, resizable, detached, _ := r.vm.ArrayBufferInfo(ab.val())
	if detached {
		return s.cloneError("An ArrayBuffer is detached and could not be cloned.")
	}
	if resizable {
		s.buf = append(s.buf, tagResizableArrayBuffer)
		s.WriteUint32(byteLength)
		s.WriteUint32(maxByteLength)
	} else {
		s.buf = append(s.buf, tagArrayBuffer)
		s.WriteUint32(byteLength)
	}
	b, _ := r.Bytes(ab)
	s.buf = append(s.buf, b[:byteLength]...)
	return nil
}

func (s *ValueSerializer) writeView(v Value) error {
	if s.viewsAsHost {
		return s.writeHostObject(v)
	}
	_, byteOffset, byteLength, tracking, resizable, outOfBounds, _ := s.r.vm.ViewInfo(v.val())
	if outOfBounds {
		return s.cannotClone(v)
	}
	tag := byte(dataViewTag)
	if name := s.r.TypedArrayName(v); name != "" {
		tag = viewTags[name]
	}
	s.buf = append(s.buf, tagArrayBufferView)
	s.WriteUint32(uint32(tag))
	s.WriteUint32(byteOffset)
	s.WriteUint32(byteLength)
	flags := uint32(0)
	if tracking {
		flags |= viewLengthTracking
	}
	if resizable && !s.r.vm.IsSharedArrayBuffer(s.viewBuffer(v)) {
		flags |= viewBackedByRAB
	}
	s.WriteUint32(flags)
	return nil
}

func (s *ValueSerializer) viewBuffer(v Value) value.Value {
	buffer, _, _, _, _, _, _ := s.r.vm.ViewInfo(v.val())
	return buffer
}

func (s *ValueSerializer) writeError(o Value) error {
	r := s.r
	messageKey, err := r.ToValue("message")
	if err != nil {
		return err
	}
	causeKey, err := r.ToValue("cause")
	if err != nil {
		return err
	}
	message, messageData, _, err := s.ownProperty(o, messageKey)
	if err != nil {
		return err
	}
	cause, causeData, _, err := s.ownProperty(o, causeKey)
	if err != nil {
		return err
	}
	s.buf = append(s.buf, tagError)
	nameV, err := o.Get("name")
	if err != nil {
		return err
	}
	name, err := nameV.ToString()
	if err != nil {
		return err
	}
	for _, e := range errorTags {
		if e.name == name {
			s.WriteUint32(uint32(e.tag))
			break
		}
	}
	if messageData {
		m, err := message.ToString()
		if err != nil {
			return err
		}
		s.WriteUint32(errMessage)
		s.writeString(m)
	}
	stack, err := o.Get("stack")
	if err != nil {
		return err
	}
	if stack.IsString() {
		s.WriteUint32(errStack)
		s.writeString(stack.String())
	}
	if causeData {
		s.WriteUint32(errCause)
		if err := s.writeObject(cause); err != nil {
			return err
		}
	}
	s.WriteUint32(errEnd)
	return nil
}

// ValueDeserializerDelegate is V8's ValueDeserializer::Delegate. Embed DeserializerDelegateDefaults
// for V8's own behavior where a delegate has none.
type ValueDeserializerDelegate interface {
	ReadHostObject(d *ValueDeserializer) (Value, error)
	GetSharedArrayBufferFromID(d *ValueDeserializer, id uint32) (Value, error)
	// GetWasmModuleFromID is the WebAssembly.Module the serializer's delegate gave id.
	GetWasmModuleFromID(d *ValueDeserializer, id uint32) (Value, error)
}

// DeserializerDelegateDefaults is V8's ValueDeserializer::Delegate defaults: neither a host object
// nor a SharedArrayBuffer can be read.
type DeserializerDelegateDefaults struct{}

func (DeserializerDelegateDefaults) ReadHostObject(d *ValueDeserializer) (Value, error) {
	return Value{}, d.r.throwError("Error", "Unable to deserialize cloned data.")
}

func (DeserializerDelegateDefaults) GetSharedArrayBufferFromID(d *ValueDeserializer, _ uint32) (Value, error) {
	return Value{}, d.r.throwError("Error", "Unable to deserialize cloned data.")
}

func (DeserializerDelegateDefaults) GetWasmModuleFromID(d *ValueDeserializer, _ uint32) (Value, error) {
	return Value{}, d.r.throwError("Error", "Unable to deserialize cloned data.")
}

// ValueDeserializer is V8's ValueDeserializer.
type ValueDeserializer struct {
	r         *Runtime
	d         ValueDeserializerDelegate
	data      []byte
	pos       int
	version   uint32
	ids       map[uint32]Value
	nextID    uint32
	transfers map[uint32]Value
	broken13  bool
}

// NewValueDeserializer reads data, which it copies, for d; a nil d is V8's deserializer with no
// delegate.
func (r *Runtime) NewValueDeserializer(data []byte, d ValueDeserializerDelegate) *ValueDeserializer {
	if d == nil {
		d = DeserializerDelegateDefaults{}
	}
	return &ValueDeserializer{r: r, d: d, data: append([]byte(nil), data...), ids: map[uint32]Value{}, transfers: map[uint32]Value{}}
}

// Runtime is the deserializer's Runtime.
func (d *ValueDeserializer) Runtime() *Runtime { return d.r }

// WireFormatVersion is the version ReadHeader read, 0 before.
func (d *ValueDeserializer) WireFormatVersion() uint32 { return d.version }

// Position is how many bytes have been read.
func (d *ValueDeserializer) Position() int { return d.pos }

// ReadHeader reads the version the data starts with, which must be one from 13 to 15, as V8 12's:
// data with no version, or another, fails with the version it read kept.
func (d *ValueDeserializer) ReadHeader() error {
	if d.pos < len(d.data) && d.data[d.pos] == tagVersion {
		d.pos++
		v, ok := d.varintLoop(32)
		if !ok {
			return d.versionError()
		}
		d.version = uint32(v)
	}
	if d.version < serializerMinimumVersion || d.version > serializerVersion {
		return d.versionError()
	}
	return nil
}

func (d *ValueDeserializer) versionError() error {
	return d.r.throwError("Error", "Unable to deserialize cloned data due to invalid or unsupported version.")
}

// TransferArrayBuffer has transfer id read as ab, an ArrayBuffer or SharedArrayBuffer.
func (d *ValueDeserializer) TransferArrayBuffer(id uint32, ab Value) { d.transfers[id] = ab }

// ReadUint32, ReadUint64, ReadDouble and ReadRawBytes read for a delegate's host object; ok is
// false past the end.
func (d *ValueDeserializer) ReadUint32() (uint32, bool) {
	v, ok := d.varint(32)
	return uint32(v), ok
}

func (d *ValueDeserializer) ReadUint64() (uint64, bool) { return d.varintLoop(64) }

func (d *ValueDeserializer) ReadDouble() (float64, bool) {
	if len(d.data)-d.pos < 8 {
		return 0, false
	}
	f := math.Float64frombits(binary.LittleEndian.Uint64(d.data[d.pos:]))
	d.pos += 8
	return f, true
}

func (d *ValueDeserializer) ReadRawBytes(n int) ([]byte, bool) {
	if n < 0 || n > len(d.data)-d.pos {
		return nil, false
	}
	b := d.data[d.pos : d.pos+n]
	d.pos += n
	return b, true
}

// ReadValue reads one value.
func (d *ValueDeserializer) ReadValue() (Value, error) {
	if d.r.faultErr != nil {
		return Value{}, d.r.faultErr
	}
	start := d.pos
	v, ok, err := d.readObject()
	if err != nil {
		return Value{}, err
	}
	if !ok && d.version == 13 {
		d.broken13 = true
		d.pos = start
		if v, ok, err = d.readObject(); err != nil {
			return Value{}, err
		}
	}
	if !ok {
		return Value{}, d.r.throwError("Error", "Unable to deserialize cloned data.")
	}
	return v, nil
}

func (d *ValueDeserializer) peekTag() (byte, bool) {
	for p := d.pos; p < len(d.data); p++ {
		if d.data[p] != tagPadding {
			return d.data[p], true
		}
	}
	return 0, false
}

func (d *ValueDeserializer) readTag() (byte, bool) {
	for d.pos < len(d.data) {
		t := d.data[d.pos]
		d.pos++
		if t != tagPadding {
			return t, true
		}
	}
	return 0, false
}

// varint is ReadVarint<T> for a T of bits (8 or 32): its unrolled read when T's widest encoding
// fits before the end, else ReadVarintLoop. Both drop the bits past T.
func (d *ValueDeserializer) varint(bits uint) (uint64, bool) {
	if d.pos+int(bits/8)+1 >= len(d.data) {
		return d.varintLoop(bits)
	}
	v := uint64(0)
	for shift := uint(0); shift < bits; shift += 7 {
		b := d.data[d.pos]
		d.pos++
		v |= uint64(b&0x7F) << shift
		if b < 0x80 {
			break
		}
	}
	return v & (1<<bits - 1), true
}

func (d *ValueDeserializer) varintLoop(bits uint) (uint64, bool) {
	v, shift := uint64(0), uint(0)
	for {
		if d.pos >= len(d.data) {
			return 0, false
		}
		b := d.data[d.pos]
		if shift >= bits {
			break
		}
		v |= uint64(b&0x7F) << shift
		shift += 7
		d.pos++
		if b&0x80 == 0 {
			break
		}
	}
	if bits < 64 {
		v &= 1<<bits - 1
	}
	return v, true
}

func (d *ValueDeserializer) uint32() (uint32, bool) {
	v, ok := d.varint(32)
	return uint32(v), ok
}

func (d *ValueDeserializer) add(id uint32, v Value) { d.ids[id] = v }

func (d *ValueDeserializer) num(f float64) (Value, bool, error) {
	v, err := d.r.ToValue(f)
	return v, err == nil, err
}

func (d *ValueDeserializer) readObject() (Value, bool, error) {
	v, ok, err := d.readObjectInternal()
	if err != nil || !ok {
		return v, ok, err
	}
	if _, _, _, _, isAB := d.r.vm.ArrayBufferInfo(v.val()); isAB || d.r.IsSharedArrayBuffer(v) {
		if t, ok := d.peekTag(); ok && t == tagArrayBufferView {
			d.readTag()
			return d.readView(v)
		}
	}
	return v, true, nil
}

func (d *ValueDeserializer) readObjectInternal() (Value, bool, error) {
	r := d.r
	tag, ok := d.readTag()
	if !ok {
		return Value{}, false, nil
	}
	switch tag {
	case tagVerifyObjectCount:
		if _, ok := d.uint32(); !ok {
			return Value{}, false, nil
		}
		return d.readObject()
	case tagUndefined:
		return Value{r: r, v: value.Undefined}, true, nil
	case tagNull:
		v, err := r.ToValue(nil)
		return v, err == nil, err
	case tagTrue, tagFalse:
		v, err := r.ToValue(tag == tagTrue)
		return v, err == nil, err
	case tagInt32:
		u, ok := d.uint32()
		if !ok {
			return Value{}, false, nil
		}
		return d.num(float64(int32(u>>1) ^ -int32(u&1)))
	case tagUint32:
		u, ok := d.uint32()
		if !ok {
			return Value{}, false, nil
		}
		return d.num(float64(u))
	case tagDouble:
		f, ok := d.ReadDouble()
		if !ok {
			return Value{}, false, nil
		}
		return d.num(f)
	case tagBigInt:
		n, ok := d.readBigInt()
		if !ok {
			return Value{}, false, nil
		}
		v, err := r.NewBigInt(n)
		return v, err == nil, err
	case tagUtf8String:
		return d.readUtf8String()
	case tagOneByteString:
		return d.readOneByteString()
	case tagTwoByteString:
		return d.readTwoByteString()
	case tagObjectReference:
		id, ok := d.uint32()
		if !ok {
			return Value{}, false, nil
		}
		v, ok := d.ids[id]
		return v, ok, nil
	case tagBeginJSObject:
		return d.readJSObject()
	case tagBeginSparseJSArray:
		return d.readSparseArray()
	case tagBeginDenseJSArray:
		return d.readDenseArray()
	case tagDate:
		return d.readDate()
	case tagTrueObject, tagFalseObject, tagNumberObject, tagBigIntObject, tagStringObject:
		return d.readPrimitiveWrapper(tag)
	case tagRegExp:
		return d.readRegExp()
	case tagBeginJSMap:
		return d.readCollection(true)
	case tagBeginJSSet:
		return d.readCollection(false)
	case tagArrayBuffer:
		return d.readArrayBuffer(false)
	case tagResizableArrayBuffer:
		return d.readArrayBuffer(true)
	case tagArrayBufferTransfer:
		return d.readTransferred()
	case tagSharedArrayBuffer:
		return d.readSharedArrayBuffer()
	case tagError:
		return d.readError()
	case tagHostObject:
		return d.readHostObject()
	case tagWasmModuleTransfer:
		return d.readWasmModuleTransfer()
	case tagWasmMemoryTransfer:
		return d.readWasmMemory()
	case tagSharedObject:
		if d.version >= 15 {
			if _, ok := d.uint32(); !ok {
				return Value{}, false, nil
			}
			return Value{}, false, r.throwError("Error", "Unable to deserialize cloned data.")
		}
	}
	if d.version < 13 {
		// Before there was a tag for host objects, every unknown tag was the host's.
		d.pos--
		return d.readHostObject()
	}
	return Value{}, false, nil
}

func (d *ValueDeserializer) readString() (Value, bool, error) {
	if d.version < 12 {
		return d.readUtf8String()
	}
	v, ok, err := d.readObject()
	if err != nil || !ok || !v.IsString() {
		return Value{}, false, err
	}
	return v, true, nil
}

func (d *ValueDeserializer) readBigInt() (*big.Int, bool) {
	bitfield, ok := d.uint32()
	if !ok {
		return nil, false
	}
	b, ok := d.ReadRawBytes(int(bitfield >> 1 & 0x3FFFFFFF))
	if !ok {
		return nil, false
	}
	mag := make([]byte, len(b))
	for i := range b {
		mag[len(b)-1-i] = b[i]
	}
	n := new(big.Int).SetBytes(mag)
	if bitfield&1 != 0 {
		n.Neg(n)
	}
	return n, true
}

func (d *ValueDeserializer) str(s string) (Value, bool, error) {
	v, err := d.r.ToValue(s)
	return v, err == nil, err
}

func (d *ValueDeserializer) readUtf8String() (Value, bool, error) {
	n, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	b, ok := d.ReadRawBytes(int(n))
	if !ok {
		return Value{}, false, nil
	}
	return d.str(decodeUTF8(b))
}

// decodeUTF8 is V8's UTF-8 decoding (WHATWG's): each maximal invalid subsequence is one U+FFFD.
func decodeUTF8(b []byte) string {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		c := b[i]
		i++
		if c < 0x80 {
			out = append(out, c)
			continue
		}
		cp, need, lower, upper := rune(0), 0, byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			need, cp = 1, rune(c&0x1F)
		case c >= 0xE0 && c <= 0xEF:
			if c == 0xE0 {
				lower = 0xA0
			}
			if c == 0xED {
				upper = 0x9F
			}
			need, cp = 2, rune(c&0x0F)
		case c >= 0xF0 && c <= 0xF4:
			if c == 0xF0 {
				lower = 0x90
			}
			if c == 0xF4 {
				upper = 0x8F
			}
			need, cp = 3, rune(c&0x07)
		default:
			out = utf8.AppendRune(out, utf8.RuneError)
			continue
		}
		for ; need > 0; need-- {
			if i >= len(b) || b[i] < lower || b[i] > upper {
				cp = utf8.RuneError
				break
			}
			cp = cp<<6 | rune(b[i]&0x3F)
			i++
			lower, upper = 0x80, 0xBF
		}
		out = utf8.AppendRune(out, cp)
	}
	return string(out)
}

func (d *ValueDeserializer) readOneByteString() (Value, bool, error) {
	n, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	b, ok := d.ReadRawBytes(int(n))
	if !ok {
		return Value{}, false, nil
	}
	out := make([]byte, 0, len(b))
	for _, c := range b {
		out = utf8.AppendRune(out, rune(c))
	}
	return d.str(string(out))
}

func (d *ValueDeserializer) readTwoByteString() (Value, bool, error) {
	n, ok := d.uint32()
	if !ok || n%2 != 0 {
		return Value{}, false, nil
	}
	b, ok := d.ReadRawBytes(int(n))
	if !ok {
		return Value{}, false, nil
	}
	units := make([]uint16, n/2)
	for i := range units {
		units[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	return d.str(wtf8.Encode(units))
}

func (d *ValueDeserializer) readJSObject() (Value, bool, error) {
	id := d.nextID
	d.nextID++
	o, err := d.r.NewObject()
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, o)
	n, ok, err := d.readProperties(o, tagEndJSObject)
	if err != nil || !ok {
		return Value{}, false, err
	}
	if expected, ok := d.uint32(); !ok || expected != n {
		return Value{}, false, nil
	}
	return o, true, nil
}

func (d *ValueDeserializer) newArray(length uint32) (Value, error) {
	a, err := d.r.NewArray()
	if err != nil {
		return Value{}, err
	}
	return a, a.Set("length", float64(length))
}

func (d *ValueDeserializer) readSparseArray() (Value, bool, error) {
	length, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	id := d.nextID
	d.nextID++
	a, err := d.newArray(length)
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, a)
	n, ok, err := d.readProperties(a, tagEndSparseJSArray)
	if err != nil || !ok {
		return Value{}, false, err
	}
	expectedProps, ok1 := d.uint32()
	expectedLength, ok2 := d.uint32()
	if !ok1 || !ok2 || n != expectedProps || length != expectedLength {
		return Value{}, false, nil
	}
	return a, true, nil
}

func (d *ValueDeserializer) readDenseArray() (Value, bool, error) {
	length, ok := d.uint32()
	if !ok || int(length) > len(d.data)-d.pos {
		return Value{}, false, nil
	}
	id := d.nextID
	d.nextID++
	a, err := d.newArray(length)
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, a)
	for i := uint32(0); i < length; i++ {
		if t, ok := d.peekTag(); ok && t == tagTheHole {
			d.readTag()
			continue
		}
		e, ok, err := d.readObject()
		if err != nil || !ok {
			return Value{}, false, err
		}
		if d.version < 11 && e.IsUndefined() {
			continue
		}
		if err := a.DefineDataProperty(float64(i), e, true, true, true); err != nil {
			return Value{}, false, err
		}
	}
	n, ok, err := d.readProperties(a, tagEndDenseJSArray)
	if err != nil || !ok {
		return Value{}, false, err
	}
	expectedProps, ok1 := d.uint32()
	expectedLength, ok2 := d.uint32()
	if !ok1 || !ok2 || n != expectedProps || length != expectedLength {
		return Value{}, false, nil
	}
	return a, true, nil
}

// readProperties is ReadJSObjectProperties: key and value pairs up to endTag, each key new.
func (d *ValueDeserializer) readProperties(o Value, endTag byte) (uint32, bool, error) {
	for n := uint32(0); ; n++ {
		t, ok := d.peekTag()
		if !ok {
			return 0, false, nil
		}
		if t == endTag {
			d.readTag()
			return n, true, nil
		}
		k, ok, err := d.readObject()
		if err != nil || !ok || (!k.IsString() && !k.IsNumber()) {
			return 0, false, err
		}
		v, ok, err := d.readObject()
		if err != nil || !ok {
			return 0, false, err
		}
		has, err := o.hasOwn(k)
		if err != nil || has {
			return 0, false, err
		}
		if err := o.DefineDataProperty(k, v, true, true, true); err != nil {
			return 0, false, err
		}
	}
}

func (v Value) hasOwn(k Value) (bool, error) {
	_, _, found, err := v.OwnDataProperty(k)
	return found, err
}

func (d *ValueDeserializer) readDate() (Value, bool, error) {
	ms, ok := d.ReadDouble()
	if !ok {
		return Value{}, false, nil
	}
	id := d.nextID
	d.nextID++
	r := d.r
	v, err := r.op(func() (value.Value, error) { return r.vm.NewDate(ms) })
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, v)
	return v, true, nil
}

func (d *ValueDeserializer) readPrimitiveWrapper(tag byte) (Value, bool, error) {
	id := d.nextID
	d.nextID++
	r := d.r
	var prim Value
	var err error
	switch tag {
	case tagTrueObject, tagFalseObject:
		prim, err = r.ToValue(tag == tagTrueObject)
	case tagNumberObject:
		f, ok := d.ReadDouble()
		if !ok {
			return Value{}, false, nil
		}
		prim, err = r.ToValue(f)
	case tagBigIntObject:
		n, ok := d.readBigInt()
		if !ok {
			return Value{}, false, nil
		}
		prim, err = r.NewBigInt(n)
	default:
		var ok bool
		if prim, ok, err = d.readString(); err != nil || !ok {
			return Value{}, false, err
		}
	}
	if err != nil {
		return Value{}, false, err
	}
	o, err := r.op(func() (value.Value, error) { return r.vm.ToObject(prim.val()) })
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, o)
	return o, true, nil
}

func (d *ValueDeserializer) readRegExp() (Value, bool, error) {
	id := d.nextID
	d.nextID++
	pattern, ok, err := d.readString()
	if err != nil || !ok {
		return Value{}, false, err
	}
	bits, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	if bits>>regExpFlagCount != 0 || bits&regExpLinear != 0 || (bits&regExpUnicode != 0 && bits&regExpUnicodeV != 0) {
		return Value{}, false, nil
	}
	flags := make([]byte, 0, regExpFlagCount)
	for _, c := range "dgimsuvy" {
		for _, f := range regExpFlagBits {
			if f.ch == byte(c) && bits&f.bit != 0 {
				flags = append(flags, f.ch)
			}
		}
	}
	r := d.r
	re, err := r.op(func() (value.Value, error) { return r.vm.NewRegExp(pattern.String(), string(flags)) })
	if err != nil {
		if _, thrown := err.(*Exception); thrown {
			return Value{}, false, nil // an invalid pattern is invalid data
		}
		return Value{}, false, err
	}
	d.add(id, re)
	return re, true, nil
}

func (d *ValueDeserializer) readCollection(isMap bool) (Value, bool, error) {
	id := d.nextID
	d.nextID++
	r := d.r
	c, err := r.op(func() (value.Value, error) {
		if isMap {
			return r.vm.NewMap()
		}
		return r.vm.NewSet()
	})
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, c)
	end := byte(tagEndJSSet)
	if isMap {
		end = tagEndJSMap
	}
	length := uint32(0)
	for {
		t, ok := d.peekTag()
		if !ok {
			return Value{}, false, nil
		}
		if t == end {
			d.readTag()
			break
		}
		k, ok, err := d.readObject()
		if err != nil || !ok {
			return Value{}, false, err
		}
		if isMap {
			v, ok, err := d.readObject()
			if err != nil || !ok {
				return Value{}, false, err
			}
			if err := r.opErr(func() error { return r.vm.MapSet(c.val(), k.val(), v.val()) }); err != nil {
				return Value{}, false, err
			}
			length += 2
		} else {
			if err := r.opErr(func() error { return r.vm.SetAdd(c.val(), k.val()) }); err != nil {
				return Value{}, false, err
			}
			length++
		}
	}
	if expected, ok := d.uint32(); !ok || expected != length {
		return Value{}, false, nil
	}
	return c, true, nil
}

func (d *ValueDeserializer) readArrayBuffer(resizable bool) (Value, bool, error) {
	id := d.nextID
	d.nextID++
	byteLength, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	maxByteLength := byteLength
	if resizable {
		if maxByteLength, ok = d.uint32(); !ok || byteLength > maxByteLength {
			return Value{}, false, nil
		}
	}
	if int(byteLength) > len(d.data)-d.pos {
		return Value{}, false, nil
	}
	r := d.r
	ab, err := r.op(func() (value.Value, error) {
		if resizable {
			return r.vm.NewResizableArrayBuffer(byteLength, maxByteLength)
		}
		return r.vm.NewArrayBuffer(byteLength)
	})
	if err != nil {
		return Value{}, false, err
	}
	b, _ := r.Bytes(ab)
	copy(b, d.data[d.pos:d.pos+int(byteLength)])
	d.pos += int(byteLength)
	d.add(id, ab)
	return ab, true, nil
}

func (d *ValueDeserializer) readSharedArrayBuffer() (Value, bool, error) {
	id := d.nextID
	d.nextID++
	cloneID, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	sab, err := d.d.GetSharedArrayBufferFromID(d, cloneID)
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, sab)
	return sab, true, nil
}

func (d *ValueDeserializer) readTransferred() (Value, bool, error) {
	id := d.nextID
	d.nextID++
	transferID, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	ab, ok := d.transfers[transferID]
	if !ok {
		return Value{}, false, nil
	}
	d.add(id, ab)
	return ab, true, nil
}

func (d *ValueDeserializer) readView(buffer Value) (Value, bool, error) {
	r := d.r
	shared := r.IsSharedArrayBuffer(buffer)
	bufLen, _, resizable, _, _ := r.vm.ArrayBufferInfo(buffer.val())
	if shared {
		if b, ok := r.Bytes(buffer); ok {
			bufLen = uint32(len(b))
		}
	}
	tag, ok1 := d.varint(8)
	byteOffset, ok2 := d.uint32()
	byteLength, ok3 := d.uint32()
	if !ok1 || !ok2 || !ok3 || byteOffset > bufLen || byteLength > bufLen-byteOffset {
		return Value{}, false, nil
	}
	flags := uint32(0)
	if d.version >= 14 || d.broken13 {
		var ok bool
		if flags, ok = d.uint32(); !ok {
			return Value{}, false, nil
		}
	}
	id := d.nextID
	d.nextID++
	tracking, rab := flags&viewLengthTracking != 0, flags&viewBackedByRAB != 0
	if (rab || tracking) && (!resizable || (rab && shared)) {
		return Value{}, false, nil
	}
	if resizable && !shared && !rab {
		return Value{}, false, nil
	}
	name, length := "DataView", byteLength
	if tag != dataViewTag {
		name = ""
		for n, t := range viewTags {
			if uint64(t) == tag {
				name = n
			}
		}
		size := r.vm.TypedArrayElementSize(name)
		if size == 0 || byteOffset%size != 0 || byteLength%size != 0 {
			return Value{}, false, nil
		}
		length = byteLength / size
	}
	v, err := r.op(func() (value.Value, error) { return r.vm.NewView(name, buffer.val(), byteOffset, length, tracking) })
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, v)
	return v, true, nil
}

func (d *ValueDeserializer) readError() (Value, bool, error) {
	id := d.nextID
	d.nextID++
	r := d.r
	kind := "Error"
	undef := Value{r: r, v: value.Undefined}
	message, options, stack := undef, undef, undef
	for {
		tag, ok := d.varint(8)
		if !ok {
			return Value{}, false, nil
		}
		switch tag {
		case errEvalErrorPrototype, errRangeErrorPrototype, errReferenceErrorPrototype, errSyntaxErrorPrototype,
			errTypeErrorPrototype, errURIErrorPrototype:
			for _, e := range errorTags {
				if uint64(e.tag) == tag {
					kind = e.name
				}
			}
			continue
		case errMessage:
			m, ok, err := d.readString()
			if err != nil || !ok {
				return Value{}, false, err
			}
			message = m
			continue
		case errStack:
			s, ok, err := d.readString()
			if err != nil || !ok {
				return Value{}, false, err
			}
			stack = s
			continue
		case errCause:
			cause, ok, err := d.readObject()
			if err != nil || !ok {
				return Value{}, false, err
			}
			if options, err = r.NewObject(); err != nil {
				return Value{}, false, err
			}
			if err := options.DefineDataProperty("cause", cause, true, true, true); err != nil {
				return Value{}, false, err
			}
			continue
		case errEnd:
		default:
			return Value{}, false, nil
		}
		break
	}
	e, err := r.op(func() (value.Value, error) {
		e, err := r.vm.ConstructError(kind, message.val(), options.val())
		if err != nil {
			return value.Undefined, err
		}
		return e, r.vm.SetFormattedStack(e, stack.val())
	})
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, e)
	return e, true, nil
}

// readWasmModuleTransfer is V8's ReadWasmModuleTransfer: the module its delegate gives for the id.
func (d *ValueDeserializer) readWasmModuleTransfer() (Value, bool, error) {
	transfer, ok := d.uint32()
	if !ok {
		return Value{}, false, nil
	}
	m, err := d.d.GetWasmModuleFromID(d, transfer)
	if err != nil {
		return Value{}, false, err
	}
	id := d.nextID
	d.nextID++
	d.add(id, m)
	return m, true, nil
}

// readWasmMemory is V8's ReadWasmMemory: a memory over the shared buffer it reads, made by the
// embedder's maker.
func (d *ValueDeserializer) readWasmMemory() (Value, bool, error) {
	id := d.nextID
	d.nextID++
	u, ok := d.uint32()
	if !ok || d.pos >= len(d.data) || d.data[d.pos] > 1 {
		return Value{}, false, nil
	}
	maxPages, memory64 := int32(u>>1)^-int32(u&1), d.data[d.pos] == 1
	d.pos++
	buf, ok, err := d.readObject()
	if err != nil || !ok {
		return Value{}, false, err
	}
	if !d.r.IsSharedArrayBuffer(buf) || d.r.newWasmMemory == nil {
		return Value{}, false, nil
	}
	m, err := d.r.newWasmMemory(buf, maxPages, memory64)
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, m)
	return m, true, nil
}

func (d *ValueDeserializer) readHostObject() (Value, bool, error) {
	id := d.nextID
	d.nextID++
	o, err := d.d.ReadHostObject(d)
	if err != nil {
		return Value{}, false, err
	}
	d.add(id, o)
	return o, true, nil
}
