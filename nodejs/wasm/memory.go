package wasm

import (
	"math"
	"strconv"
	"unsafe"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy"
	wa "github.com/samyfodil/wazy/api"
)

// memoryObj is a WebAssembly.Memory's Go data: wazy's memory, where it is registered (for an
// importer), and the bytes its current buffer views. The buffer is an external ArrayBuffer over
// wazy's bytes; when the memory has grown (from JS, or from wasm, which JS sees at the next call
// between them) it is detached and the next read of buffer makes another, as V8 does.
type memoryObj struct {
	mem    wa.Memory
	src    source
	viewed []byte
	hasBuf bool
}

func (*memoryObj) IsWasmModule() bool { return false }

var bufferKey = js.NewPrivate("WebAssembly.Memory buffer")

const maxPages = 65536

func (s *realm) memoryOf(v js.Value) (*memoryObj, bool) {
	d, _ := s.r.HostData(v)
	m, ok := d.(*memoryObj)
	return m, ok
}

// memories are the Memory objects JS holds, by memory: one object for one memory wherever it is
// exported, and the ones to check after wasm ran.
func (s *realm) memoryObject(mem wa.Memory, src source) (js.Value, error) {
	if mo, ok := s.memories[mem]; ok {
		if o, ok := s.stored("m:" + mo.src.key()); ok {
			return o, nil
		}
	}
	mo := &memoryObj{mem: mem, src: src}
	o, err := s.r.NewHostObject(s.memory.proto, mo)
	if err != nil {
		return js.Value{}, err
	}
	return o, s.keepMemory(mo, o)
}

// descriptorInt reads an integer property of a descriptor as V8 does (EnforceRange to a uint32):
// ok false when absent.
func (s *realm) descriptorInt(api string, desc js.Value, name string, upper float64) (uint64, bool, error) {
	v, err := desc.Get(name)
	if err != nil {
		return 0, false, err
	}
	if v.IsUndefined() {
		return 0, false, nil
	}
	f, err := v.ToNumber()
	if err != nil {
		return 0, false, err
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false, s.typeError(api, "Property '"+name+"' must be convertible to a valid number")
	}
	f = math.Trunc(f)
	if f < 0 {
		return 0, false, s.typeError(api, "Property '"+name+"' must be non-negative")
	}
	if f > 4294967295 {
		return 0, false, s.typeError(api, "Property '"+name+"' must be in the unsigned long range")
	}
	if f > upper {
		return 0, false, s.rangeError(api, "Property '"+name+"': value "+strconv.FormatFloat(f, 'f', -1, 64)+" is above the upper bound "+strconv.FormatFloat(upper, 'f', -1, 64))
	}
	return uint64(f), true, nil
}

func (s *realm) newMemory(call js.FunctionCall) (js.Value, error) {
	const api = "WebAssembly.Memory()"
	desc := call.Argument(0)
	if !desc.IsObject() {
		return js.Value{}, s.typeError(api, "Argument 0 must be a memory descriptor")
	}
	initial, ok, err := s.descriptorInt(api, desc, "initial", maxPages)
	if err != nil {
		return js.Value{}, err
	}
	if !ok {
		return js.Value{}, s.typeError(api, "Property 'initial' is required")
	}
	maximum, hasMax, err := s.descriptorInt(api, desc, "maximum", maxPages)
	if err != nil {
		return js.Value{}, err
	}
	if hasMax && maximum < initial {
		return js.Value{}, s.rangeError(api, "Property 'maximum': value "+strconv.FormatUint(maximum, 10)+" is below the lower bound "+strconv.FormatUint(initial, 10))
	}
	sharedV, err := desc.Get("shared")
	if err != nil {
		return js.Value{}, err
	}
	shared := sharedV.ToBoolean()
	if shared && !hasMax {
		return js.Value{}, s.typeError(api, "If shared is true, maximum property should be defined.")
	}
	var max *uint64
	if hasMax {
		max = &maximum
	}
	name := s.name("memory")
	mod, err := s.rt.InstantiateWithConfig(s.ctx, memoryModule(initial, max, shared), wazy.NewModuleConfig().WithName(name).WithStartFunctions())
	if err != nil {
		return js.Value{}, s.rangeError(api, "could not allocate memory")
	}
	mem := mod.ExportedMemory("m")
	mo := &memoryObj{mem: mem, src: source{name, "m"}}
	if err := s.keepMemory(mo, call.This); err != nil {
		return js.Value{}, err
	}
	return js.Value{}, s.r.SetHostData(call.This, mo)
}

func (s *realm) keepMemory(mo *memoryObj, o js.Value) error {
	if s.memories == nil {
		s.memories = map[wa.Memory]*memoryObj{}
	}
	s.memories[mo.mem] = mo
	return s.keep("m:"+mo.src.key(), o)
}

func (s *realm) defineMemoryProto() error {
	r := s.r
	this := func(call js.FunctionCall, api string) (*memoryObj, error) {
		mo, ok := s.memoryOf(call.This)
		if !ok {
			return nil, s.typeError(api, "Receiver is not a WebAssembly.Memory")
		}
		return mo, nil
	}
	if err := s.method(s.memory.proto, "grow", 1, func(call js.FunctionCall) (js.Value, error) {
		const api = "WebAssembly.Memory.grow()"
		mo, err := this(call, api)
		if err != nil {
			return js.Value{}, err
		}
		f, err := call.Argument(0).ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 4294967295 {
			return js.Value{}, s.typeError(api, "Argument 0 must be non-negative")
		}
		delta := uint64(math.Trunc(f))
		size := uint64(mo.mem.Size()) / 65536
		if max, ok := mo.mem.Definition().Max(); ok && size+delta > uint64(max) {
			return js.Value{}, s.rangeError(api, "Maximum memory size exceeded")
		}
		if size+delta > maxPages {
			return js.Value{}, s.rangeError(api, "Unable to grow instance memory")
		}
		prev, ok := mo.mem.Grow(uint32(delta))
		if !ok {
			return js.Value{}, s.rangeError(api, "Unable to grow instance memory")
		}
		if err := s.detachBuffer(call.This, mo); err != nil {
			return js.Value{}, err
		}
		return s.val(prev), nil
	}); err != nil {
		return err
	}
	get, err := r.NewFunction("get buffer", func(call js.FunctionCall) (js.Value, error) {
		mo, err := this(call, "WebAssembly.Memory.buffer")
		if err != nil {
			return js.Value{}, err
		}
		return s.buffer(call.This, mo)
	})
	if err != nil {
		return err
	}
	return s.memory.proto.DefineAccessorProperty("buffer", get, js.Value{}, true, true)
}

// current is the memory's bytes now.
func current(mem wa.Memory) []byte {
	b, _ := mem.Read(0, mem.Size())
	return b
}

func sameBytes(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	return len(a) == 0 || unsafe.SliceData(a) == unsafe.SliceData(b)
}

// buffer is memory.buffer: the buffer over the current bytes, made once per size.
func (s *realm) buffer(obj js.Value, mo *memoryObj) (js.Value, error) {
	b := current(mo.mem)
	if mo.hasBuf && sameBytes(b, mo.viewed) {
		return obj.GetPrivate(bufferKey)
	}
	if err := s.detachBuffer(obj, mo); err != nil {
		return js.Value{}, err
	}
	ab, err := s.r.NewExternalArrayBuffer(b)
	if err != nil {
		return js.Value{}, err
	}
	mo.viewed, mo.hasBuf = b, true
	return ab, obj.SetPrivate(bufferKey, ab)
}

// detachBuffer detaches the memory's current buffer, if it has made one.
func (s *realm) detachBuffer(obj js.Value, mo *memoryObj) error {
	if !mo.hasBuf {
		return nil
	}
	ab, err := obj.GetPrivate(bufferKey)
	if err != nil || ab.IsUndefined() {
		return err
	}
	if err := s.r.DetachExternalArrayBuffer(ab); err != nil {
		return err
	}
	mo.viewed, mo.hasBuf = nil, false
	return nil
}

// refreshMemories detaches the buffer of every memory that wasm grew, so JS sees the growth as it
// would under V8.
func (s *realm) refreshMemories() error {
	for _, mo := range s.memories {
		if !mo.hasBuf || sameBytes(current(mo.mem), mo.viewed) {
			continue
		}
		obj, ok := s.stored("m:" + mo.src.key())
		if !ok {
			continue
		}
		if err := s.detachBuffer(obj, mo); err != nil {
			return err
		}
	}
	return nil
}
