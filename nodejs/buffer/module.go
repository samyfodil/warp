// Package buffer is Node.js's "buffer" core module, node's lib/buffer.js and lib/internal/buffer.js
// in Go: Buffer, whose instances are FastBuffers (Uint8Arrays whose prototype is Buffer.prototype),
// small ones carved from a shared 8 KiB pool as node carves them, with node's statics, prototype
// methods, encodings and checks.
//
// Byte access goes through js.Runtime.Bytes, a view aliasing the buffer's backing store. A view
// is only valid until the next allocation, so code fetches it again after anything that can
// allocate (making a value, an error, calling JS) and right before it reads or stores.
package buffer

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

const ModuleName = "buffer"

// Builtin is what this package takes from node's builtin loader (internal/builtin), which imports it
// and so sets these: private symbols, builtin modules, option values, the node_modules check and the
// primordials.
var Builtin struct {
	PrivateSymbol       func(r *js.Runtime, name string) (js.Value, error)
	Require             func(r *js.Runtime, id string) (js.Value, error)
	OptionBool          func(r *js.Runtime, name string) bool
	IsInsideNodeModules func(r *js.Runtime, limit int, def bool) bool
	Primordials         func(r *js.Runtime) (js.Value, error)
}

// kMaxLength and kStringMaxLength are V8's limits on a typed array and a string, as node reports them.
const (
	kMaxLength       = 9007199254740991
	kStringMaxLength = 1<<29 - 24
)

type stateKey struct{}

// state is a runtime's buffer module.
type state struct {
	r          *js.Runtime
	uint8Array js.Value
	uint8Proto js.Value
	fastBuffer js.Value // FastBuffer, the class Buffer's instances are
	buffer     js.Value // Buffer
	proto      js.Value // Buffer.prototype, FastBuffer.prototype
	exports    js.Value

	poolSize   int
	allocPool  js.Value // the pool's ArrayBuffer
	poolOffset int

	inspectMaxBytes float64
	warned          bool
	checks          int

	frames            []js.FrameSite       // each bsite's, made on first use
	captureStackTrace js.Value             // primordials' ErrorCaptureStackTrace
	ops               js.Value             // the receiver of the encoding ops' frames
	writers           [encHex + 1]js.Value // the <encoding>Write methods
	slicers           [encHex + 1]js.Value // the <encoding>Slice methods
	readWrites        map[string]js.Value  // the numeric read and write methods, by name
	objectValueOf     js.Value             // Object.prototype.valueOf
	indexOf           js.Value             // Buffer.prototype.indexOf
	subarrayFn        js.Value             // Buffer.prototype.subarray

	kType, kData js.PropKey // toJSON's result keys
	typeName     js.Value   // 'Buffer'
}

func stateOf(r *js.Runtime) (*state, error) {
	if s, ok := r.Data(stateKey{}).(*state); ok {
		return s, nil
	}
	if _, err := require.Require(r, ModuleName); err != nil {
		return nil, err
	}
	s, ok := r.Data(stateKey{}).(*state)
	if !ok {
		return nil, r.ThrowTypeError("the buffer module did not load")
	}
	return s, nil
}

func (s *state) num(n float64) js.Value { return s.r.Number(n) }

// newFast is new FastBuffer(...args).
func (s *state) newFast(args ...js.Value) (js.Value, error) {
	return s.r.Construct(s.uint8Array, s.fastBuffer, args...)
}

// newSized is new FastBuffer(size): zero-filled, of its own memory.
func (s *state) newSized(size int) (js.Value, error) {
	return s.newFast(s.num(float64(size)))
}

// createPool is lib/buffer.js's createPool: a fresh pool of Buffer.poolSize bytes, untransferable.
func (s *state) createPool() error {
	ps, err := s.buffer.Get("poolSize")
	if err != nil {
		return err
	}
	n, err := ps.ToInteger()
	if err != nil {
		return err
	}
	s.poolSize = int(n)
	b, err := s.newSized(s.poolSize)
	if err != nil {
		return err
	}
	pool, err := b.Get("buffer")
	if err != nil {
		return err
	}
	s.allocPool = pool.Keep()
	untransferable, err := Builtin.PrivateSymbol(s.r, "untransferable_object_private_symbol")
	if err != nil {
		return err
	}
	if err := s.allocPool.SetKey(untransferable, true); err != nil {
		return err
	}
	s.poolOffset = 0
	return nil
}

func (s *state) alignPool() {
	if s.poolOffset&7 != 0 {
		s.poolOffset |= 7
		s.poolOffset++
	}
}

// halfPool is Buffer.poolSize >>> 1, read now, as node reads it.
func (s *state) halfPool() (int, error) {
	ps, err := s.buffer.Get("poolSize")
	if err != nil {
		return 0, err
	}
	n, err := ps.ToNumber()
	if err != nil {
		return 0, err
	}
	return int(toUint32(n) >> 1), nil
}

// poolSlice is a FastBuffer over the next size bytes of the pool, a new pool made first when they
// do not fit, the offset then aligned.
func (s *state) poolSlice(size int) (js.Value, error) {
	if size > s.poolSize-s.poolOffset {
		if err := s.createPool(); err != nil {
			return js.Value{}, err
		}
	}
	b, err := s.newFast(s.allocPool, s.num(float64(s.poolOffset)), s.num(float64(size)))
	if err != nil {
		return js.Value{}, err
	}
	s.poolOffset += size
	s.alignPool()
	return b, nil
}

// allocate is lib/buffer.js's allocate: a pool slice for a small size, else its own memory.
func (s *state) allocate(size int) (js.Value, error) {
	if size <= 0 {
		return s.newFast()
	}
	half, err := s.halfPool()
	if err != nil {
		return js.Value{}, err
	}
	if size < half {
		return s.poolSlice(size)
	}
	return s.newSized(size)
}

// fromBytes is a Buffer holding a copy of data, as fromArrayLike makes one (from the pool when small).
func (s *state) fromBytes(data []byte) (js.Value, error) {
	if len(data) == 0 {
		return s.newFast()
	}
	half, err := s.halfPool()
	if err != nil {
		return js.Value{}, err
	}
	var b js.Value
	if len(data) < half {
		b, err = s.poolSlice(len(data))
	} else {
		b, err = s.newSized(len(data))
	}
	if err != nil {
		return js.Value{}, err
	}
	copy(s.bytes(b), data)
	return b, nil
}

// bytes is a view's bytes (see the package comment).
func (s *state) bytes(v js.Value) []byte {
	b, _ := s.r.Bytes(v)
	return b
}

// isUint8Array is util.types.isUint8Array.
func (s *state) isUint8Array(v js.Value) bool {
	if !v.IsArrayBufferView() {
		return false
	}
	return s.r.TypedArrayName(v) == "Uint8Array"
}

// isAnyArrayBuffer is util.types.isAnyArrayBuffer: an ArrayBuffer or a SharedArrayBuffer.
func (s *state) isAnyArrayBuffer(v js.Value) bool {
	if !v.IsObject() || v.IsArrayBufferView() {
		return false
	}
	return s.r.InternalClass(v) == "ArrayBuffer" || s.r.IsSharedArrayBuffer(v)
}

// isBuffer is b instanceof Buffer.
func (s *state) isBuffer(v js.Value) (bool, error) {
	return s.r.InstanceOf(v, s.buffer)
}

func Require(r *js.Runtime, module js.Value) error {
	s := &state{r: r, inspectMaxBytes: 50}
	var err error
	if s.uint8Array, err = r.Get("Uint8Array"); err != nil {
		return err
	}
	if s.kType, err = r.PropKey("type"); err != nil {
		return err
	}
	if s.kData, err = r.PropKey("data"); err != nil {
		return err
	}
	name, err := r.ToValue("Buffer")
	if err != nil {
		return err
	}
	s.typeName = name.Keep()
	if s.uint8Proto, err = s.uint8Array.Get("prototype"); err != nil {
		return err
	}
	if s.fastBuffer, err = r.NewScopedConstructor("FastBuffer", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, r.ThrowTypeError("Class constructor FastBuffer cannot be invoked without 'new'")
		}
		var v js.Value
		err := s.in(sFastBuffer, js.Value{}, func() (err error) {
			v, err = r.Construct(s.uint8Array, call.NewTarget, call.Argument(0), call.Argument(1), call.Argument(2))
			return err
		})
		return v, err
	}); err != nil {
		return err
	}
	if err := s.fastBuffer.DefineDataProperty("length", s.num(3), false, false, true); err != nil {
		return err
	}
	if err := s.fastBuffer.SetPrototype(s.uint8Array); err != nil {
		return err
	}
	if s.proto, err = s.fastBuffer.Get("prototype"); err != nil {
		return err
	}
	if err := s.proto.SetPrototype(s.uint8Proto); err != nil {
		return err
	}
	if s.buffer, err = r.NewScopedConstructor("Buffer", s.bufferFn); err != nil {
		return err
	}
	if err := s.buffer.DefineDataProperty("length", s.num(3), false, false, true); err != nil {
		return err
	}
	if err := s.proto.DefineDataProperty("constructor", s.buffer, true, false, true); err != nil {
		return err
	}
	if err := s.buffer.Set("prototype", s.proto); err != nil {
		return err
	}
	if err := s.buffer.SetPrototype(s.uint8Array); err != nil {
		return err
	}
	r.SetData(stateKey{}, s)
	if err := s.addReadWriteMethods(); err != nil {
		return err
	}
	if err := s.buffer.Set("poolSize", 8*1024); err != nil {
		return err
	}
	if err := s.createPool(); err != nil {
		return err
	}
	if err := s.installStatics(); err != nil {
		return err
	}
	if err := s.installProto(); err != nil {
		return err
	}
	if s.exports, err = module.Get("exports"); err != nil {
		return err
	}
	return s.installExports()
}

// bufferFn is Buffer(arg, encodingOrOffset, length), deprecated: Buffer.alloc for a number, else
// Buffer.from.
func (s *state) bufferFn(call js.FunctionCall) (js.Value, error) {
	r := s.r
	if err := s.showFlaggedDeprecation(); err != nil {
		return js.Value{}, err
	}
	arg := call.Argument(0)
	if arg.IsNumber() {
		if call.Argument(1).IsString() {
			return js.Value{}, errors.ArgType(r, "string", []string{"string"}, arg)
		}
		alloc, err := s.buffer.Get("alloc")
		if err != nil {
			return js.Value{}, err
		}
		return r.Call(alloc, s.buffer, arg)
	}
	from, err := s.buffer.Get("from")
	if err != nil {
		return js.Value{}, err
	}
	return r.Call(from, s.buffer, call.Arguments...)
}

// showFlaggedDeprecation is node's DEP0005 warning for Buffer(): once, and not for code under
// node_modules unless --pending-deprecation.
func (s *state) showFlaggedDeprecation() error {
	if s.warned {
		return nil
	}
	s.checks++
	if s.checks > 10000 {
		return nil
	}
	if !Builtin.OptionBool(s.r, "--pending-deprecation") && Builtin.IsInsideNodeModules(s.r, 100, true) {
		return nil
	}
	s.warned = true
	return emitWarning(s.r, "Buffer() is deprecated due to security and usability issues. Please use the Buffer.alloc(), "+
		"Buffer.allocUnsafe(), or Buffer.from() methods instead.", "DeprecationWarning", "DEP0005")
}

func emitWarning(r *js.Runtime, msg, kind, code string) error {
	process, err := require.Require(r, "process")
	if err != nil {
		return err
	}
	emit, err := process.Get("emitWarning")
	if err != nil {
		return err
	}
	args := make([]js.Value, 3)
	for i, x := range []string{msg, kind, code} {
		if args[i], err = r.ToValue(x); err != nil {
			return err
		}
	}
	_, err = r.Call(emit, process, args...)
	return err
}

// Enable makes Buffer a global.
func Enable(runtime *js.Runtime) error {
	m, err := require.Require(runtime, ModuleName)
	if err != nil {
		return err
	}
	ctor, err := m.Get("Buffer")
	if err != nil {
		return err
	}
	g, err := runtime.GlobalObject()
	if err != nil {
		return err
	}
	return goutil.ExposeGetterAndSetter(runtime, g, "Buffer", ctor)
}

// Bytes returns the bytes of a Buffer, TypedArray or ArrayBuffer (aliased, see the package comment),
// or nil.
func Bytes(r *js.Runtime, v js.Value) []byte {
	b, _ := r.Bytes(v)
	return b
}

// WrapBytes is a Buffer holding a copy of data.
func WrapBytes(r *js.Runtime, data []byte) (js.Value, error) {
	s, err := stateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.fromBytes(data)
}

// New is node's Buffer::New(env, data, length), which takes data: a Buffer over an ArrayBuffer of
// its own holding it, never the pool.
func New(r *js.Runtime, data []byte) (js.Value, error) {
	s, err := stateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	b, err := s.newSized(len(data))
	if err != nil {
		return js.Value{}, err
	}
	copy(s.bytes(b), data)
	return b, nil
}

// Alloc is Buffer.alloc(n): a zero-filled Buffer of n bytes.
func Alloc(r *js.Runtime, n int) (js.Value, error) {
	s, err := stateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.newSized(n)
}

// AllocUnsafeSlow is Buffer.allocUnsafeSlow(size), zero-filled: a Buffer of size bytes over memory of
// its own, size checked as node checks it.
func AllocUnsafeSlow(r *js.Runtime, size js.Value) (js.Value, error) {
	s, err := stateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	if _, err := s.validateSize(size, s.buffer, sAllocSlowSize); err != nil {
		return js.Value{}, err
	}
	return s.newFast(size)
}

// Constructor is the module's Buffer, the one node's own modules require, whatever a program did to
// the global.
func Constructor(r *js.Runtime) (js.Value, error) {
	s, err := stateOf(r)
	if err != nil {
		return js.Value{}, err
	}
	return s.buffer, nil
}

// EncodeBytes is data as buf.toString(enc) gives it, utf8 for an undefined enc.
func EncodeBytes(r *js.Runtime, data []byte, enc js.Value) (js.Value, error) {
	e := encUTF8
	if !enc.IsUndefined() {
		name, err := enc.ToString()
		if err != nil {
			return js.Value{}, err
		}
		var ok bool
		if e, ok = getEncoding(name); !ok {
			return js.Value{}, errors.UnknownEncoding(r, enc)
		}
	}
	return r.ToValue(slice(data, e))
}

var lazyExports []struct {
	name string
	get  func(*js.Runtime) (js.Value, error)
}

// RegisterExport adds name to the module's exports, its value got on first read. It is for the
// exports node's lib/buffer.js takes from modules that themselves need Buffer (Blob, File).
func RegisterExport(name string, get func(*js.Runtime) (js.Value, error)) {
	lazyExports = append(lazyExports, struct {
		name string
		get  func(*js.Runtime) (js.Value, error)
	}{name, get})
}

func init() {
	require.RegisterCoreModule(ModuleName, Require)
}
