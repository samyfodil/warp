package js

import (
	"encoding/hex"
	"testing"
)

// hostDelegate writes a host object as the number it carries and reads it back as one.
type hostDelegate struct {
	SerializerDelegateDefaults
	DeserializerDelegateDefaults
	proto Value
}

func (d *hostDelegate) WriteHostObject(s *ValueSerializer, o Value) error {
	n, _ := s.Runtime().HostData(o)
	s.WriteUint32(n.(uint32))
	return nil
}

func (d *hostDelegate) ReadHostObject(vd *ValueDeserializer) (Value, error) {
	n, _ := vd.ReadUint32()
	return vd.Runtime().NewHostObject(d.proto, n)
}

// TestValueSerializer: the bytes are V8's (as node v23 writes them), they read back to equal values,
// and a delegate's host objects make the round trip.
func TestValueSerializer(t *testing.T) {
	r := newRT(t)
	for _, c := range []struct{ src, hex string }{
		{`({ a: 1, b: 'x' })`, "ff0f6f22016149022201622201787b02"},
		{`[1, 2, 3]`, "ff0f4103490249044906240003"},
		{`new Array(3).fill(1)`, "ff0f6103490049024902490249044902400303"},
		{`[1.5, 2]`, "ff0f41024e000000000000f83f4e0000000000000040240002"},
		{`'a€'`, "ff0f63046100ac20"},
		{`new Map([[1, 'a']])`, "ff0f3b49022201613a02"},
		{`new Uint8Array(new ArrayBuffer(4, { maxByteLength: 8 }))`, "ff0f7e0408000000005642000003"},
		{`Object(5n)`, "ff0f7a100500000000000000"},
		{`new Date(NaN)`, "ff0f44000000000000f87f"},
	} {
		v := must(t)(r.RunString(c.src))
		s := r.NewValueSerializer(nil)
		s.WriteHeader()
		if err := s.WriteValue(v); err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		b := s.Release()
		if got := hex.EncodeToString(b); got != c.hex {
			t.Errorf("%s:\n got %s\nwant %s", c.src, got, c.hex)
		}
		d := r.NewValueDeserializer(b, nil)
		if err := d.ReadHeader(); err != nil {
			t.Fatal(err)
		}
		back, err := d.ReadValue()
		if err != nil {
			t.Fatalf("%s: %v", c.src, err)
		}
		if err := r.Set("back", back); err != nil {
			t.Fatal(err)
		}
		if err := r.Set("orig", v); err != nil {
			t.Fatal(err)
		}
		same := must(t)(r.RunString(`(() => {
			const show = (x) => x instanceof Map || ArrayBuffer.isView(x) ? JSON.stringify([...x]) :
				Array.isArray(x) || Object.getPrototypeOf(x) === Object.prototype ? JSON.stringify(x) :
				Object.prototype.toString.call(x) + String(x.valueOf());
			return show(back) === show(orig);
		})()`))
		if !same.ToBoolean() {
			t.Errorf("%s did not read back as itself", c.src)
		}
	}

	proto := must(t)(r.NewObject())
	h := &hostDelegate{proto: proto}
	host := must(t)(r.NewHostObject(proto, uint32(42)))
	if err := r.Set("host", host); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`[host, host, { k: host }]`))
	s := r.NewValueSerializer(h)
	s.WriteHeader()
	if err := s.WriteValue(v); err != nil {
		t.Fatal(err)
	}
	d := r.NewValueDeserializer(s.Release(), h)
	if err := d.ReadHeader(); err != nil {
		t.Fatal(err)
	}
	back := must(t)(d.ReadValue())
	if err := r.Set("back", back); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`back[0] === back[1] && back[2].k === back[0] && back[0] !== host`)); !got.ToBoolean() {
		t.Error("the host object did not read back as one object")
	}
	if n, _ := r.HostData(must(t)(r.RunString(`back[0]`))); n != uint32(42) {
		t.Errorf("host data: got %v", n)
	}

	fn := must(t)(r.RunString(`(function f() {})`))
	if err := r.NewValueSerializer(nil).WriteValue(fn); err == nil || err.Error() == "" {
		t.Error("a function serialized")
	} else if ex, ok := err.(*Exception); !ok || ex.Message() != "Error: function f() {} could not be cloned." {
		t.Errorf("function: %v", err)
	}
}

// errorDelegate takes the errors named HostError for host objects, written as their message.
type errorDelegate struct {
	SerializerDelegateDefaults
	DeserializerDelegateDefaults
	asked int
}

func (*errorDelegate) HasCustomHostObject() bool { return true }

func (d *errorDelegate) IsHostObject(s *ValueSerializer, o Value) (bool, error) {
	d.asked++
	name, err := o.Get("name")
	return err == nil && name.String() == "HostError", err
}

func (d *errorDelegate) WriteHostObject(s *ValueSerializer, o Value) error {
	m, err := o.Get("message")
	if err != nil {
		return err
	}
	return s.WriteValue(m)
}

func (d *errorDelegate) ReadHostObject(vd *ValueDeserializer) (Value, error) {
	m, err := vd.ReadValue()
	if err != nil {
		return Value{}, err
	}
	return vd.Runtime().ToValue("host: " + m.String())
}

// TestValueSerializerHostErrors: a delegate with a custom host object check is asked about error
// objects too, and those it takes are its host objects; the others are written as errors.
// ReadHeader takes versions 13 to 15 only, as V8 12's: no version is version 0, refused, and a refused
// version is kept; a read with no header takes the data as version 0's.
func TestValueDeserializerHeader(t *testing.T) {
	r := newRT(t)
	for _, c := range []struct {
		hex     string
		ok      bool
		version uint32
	}{
		{"", false, 0}, {"4902", false, 0}, {"ff", false, 0}, {"ff00", false, 0}, {"ff0c4902", false, 12},
		{"ff0d4902", true, 13}, {"ff0f4902", true, 15}, {"ff104902", false, 16}, {"ff80808080104902", false, 0},
	} {
		b, _ := hex.DecodeString(c.hex)
		d := r.NewValueDeserializer(b, nil)
		err := d.ReadHeader()
		if (err == nil) != c.ok || d.WireFormatVersion() != c.version {
			t.Errorf("%s: err %v, version %d; want ok %v, version %d", c.hex, err, d.WireFormatVersion(), c.ok, c.version)
		}
	}
	d := r.NewValueDeserializer([]byte{0x53, 0x01, 0x61}, nil)
	if v, err := d.ReadValue(); err != nil || v.String() != "a" {
		t.Errorf("a version 0 string with no header: %v, %v", v, err)
	}
}

func TestValueSerializerHostErrors(t *testing.T) {
	r := newRT(t)
	v := must(t)(r.RunString(`class HostError extends Error { get name() { return 'HostError'; } }
		[new HostError('a'), new RangeError('b'), { e: new HostError('c') }]`))
	d := &errorDelegate{}
	s := r.NewValueSerializer(d)
	s.WriteHeader()
	if err := s.WriteValue(v); err != nil {
		t.Fatal(err)
	}
	vd := r.NewValueDeserializer(s.Release(), d)
	if err := vd.ReadHeader(); err != nil {
		t.Fatal(err)
	}
	back := must(t)(vd.ReadValue())
	if err := r.Set("back", back); err != nil {
		t.Fatal(err)
	}
	got := must(t)(r.RunString(`[back[0], back[1] instanceof RangeError && back[1].message, back[2].e].join()`))
	if got.String() != "host: a,b,host: c" {
		t.Errorf("got %q", got.String())
	}
	if d.asked != 4 {
		t.Errorf("the delegate was asked about %d objects, want 4: the errors and the object", d.asked)
	}
}

// wasmData stands for an embedder's WebAssembly object.
type wasmData struct{ module bool }

func (w *wasmData) IsWasmModule() bool { return w.module }

// wasmDelegate gives each module the id 7 and reads id 7 back as a new module.
type wasmDelegate struct {
	hostDelegate
	modules int
}

func (d *wasmDelegate) GetWasmModuleTransferID(*ValueSerializer, Value) (uint32, bool, error) {
	d.modules++
	return 7, true, nil
}

func (d *wasmDelegate) GetWasmModuleFromID(vd *ValueDeserializer, id uint32) (Value, error) {
	return vd.Runtime().NewHostObject(d.proto, &wasmData{module: id == 7})
}

// TestValueSerializerWasm: a WebAssembly module goes by the id its delegate gives (V8's
// kWasmModuleTransfer, once per object), and with no delegate as nothing at all; the other
// WebAssembly objects cannot be cloned, even by a delegate that takes host objects.
func TestValueSerializerWasm(t *testing.T) {
	r := newRT(t)
	protos := must(t)(r.RunString(`[class Module {}.prototype, class Memory {}.prototype]`))
	mproto, memproto := must(t)(protos.Get("0")), must(t)(protos.Get("1"))
	mod := must(t)(r.NewHostObject(mproto, &wasmData{module: true}))
	mem := must(t)(r.NewHostObject(memproto, &wasmData{}))
	if err := r.Set("mod", mod); err != nil {
		t.Fatal(err)
	}
	v := must(t)(r.RunString(`[mod, mod]`))
	d := &wasmDelegate{hostDelegate: hostDelegate{proto: mproto}}
	s := r.NewValueSerializer(d)
	s.WriteHeader()
	if err := s.WriteValue(v); err != nil {
		t.Fatal(err)
	}
	b := s.Release()
	if got, want := hex.EncodeToString(b), "ff0f410277075e012400"+"02"; got != want || d.modules != 1 {
		t.Errorf("modules: got %s (%d ids), want %s", got, d.modules, want)
	}
	vd := r.NewValueDeserializer(b, d)
	if err := vd.ReadHeader(); err != nil {
		t.Fatal(err)
	}
	back := must(t)(vd.ReadValue())
	if err := r.Set("back", back); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`back[0] === back[1] && back[0] !== mod`)); !got.ToBoolean() {
		t.Error("the module did not read back as one new object")
	}
	if w, _ := r.HostData(must(t)(back.Get("0"))); w == nil || !w.(*wasmData).module {
		t.Errorf("module data: got %v", w)
	}

	s = r.NewValueSerializer(nil)
	s.WriteHeader()
	if err := s.WriteValue(mod); err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(s.Release()); got != "ff0f" {
		t.Errorf("a module with no delegate: got %s, want ff0f", got)
	}
	vd = r.NewValueDeserializer([]byte{0xff, 0x0f, 'w', 7}, nil)
	if err := vd.ReadHeader(); err != nil {
		t.Fatal(err)
	}
	if _, err := vd.ReadValue(); err == nil || err.(*Exception).Message() != "Error: Unable to deserialize cloned data." {
		t.Errorf("a module read with no delegate: %v", err)
	}

	for _, dlg := range []ValueSerializerDelegate{nil, d} {
		err := r.NewValueSerializer(dlg).WriteValue(mem)
		if ex, ok := err.(*Exception); !ok || ex.Message() != "Error: #<Memory> could not be cloned." {
			t.Errorf("a memory: %v", err)
		}
	}
}

// memData stands for an embedder's WebAssembly.Memory, shared when buf is a SharedArrayBuffer.
type memData struct {
	wasmData
	buf Value
}

func (m *memData) SharedMemory(Value) (Value, int32, bool, error) { return m.buf, 3, false, nil }

// sabDelegate gives SharedArrayBuffers ids and reads each back as a new buffer over the same bytes.
type sabDelegate struct {
	SerializerDelegateDefaults
	DeserializerDelegateDefaults
	sabs []Value
}

func (d *sabDelegate) GetSharedArrayBufferID(_ *ValueSerializer, sab Value) (uint32, error) {
	d.sabs = append(d.sabs, sab)
	return uint32(len(d.sabs) - 1), nil
}

func (d *sabDelegate) GetSharedArrayBufferFromID(vd *ValueDeserializer, id uint32) (Value, error) {
	return vd.Runtime().CloneSharedArrayBuffer(d.sabs[id])
}

// TestValueSerializerWasmMemory: a shared memory goes as V8's kWasmMemoryTransfer, its maximum and its
// buffer (by the delegate's id), and reads back through the embedder's maker, once per object, over
// the buffer read; with no maker it cannot be read, and an unshared memory cannot be written.
func TestValueSerializerWasmMemory(t *testing.T) {
	r := newRT(t)
	proto := must(t)(r.RunString(`(class Memory {}).prototype`))
	sab := must(t)(r.RunString(`const sab = new SharedArrayBuffer(8); new Uint8Array(sab)[1] = 5; sab`))
	mem := must(t)(r.NewHostObject(proto, &memData{buf: sab}))
	if err := r.Set("mem", mem); err != nil {
		t.Fatal(err)
	}
	made := 0
	r.SetWasmMemoryMaker(func(buf Value, maxPages int32, memory64 bool) (Value, error) {
		made++
		if maxPages != 3 || memory64 {
			t.Errorf("maker got %d pages, memory64 %v", maxPages, memory64)
		}
		return r.NewHostObject(proto, &memData{buf: buf})
	})
	d := &sabDelegate{}
	s := r.NewValueSerializer(d)
	s.WriteHeader()
	if err := s.WriteValue(must(t)(r.RunString(`[mem, mem, sab]`))); err != nil {
		t.Fatal(err)
	}
	b := s.Release()
	if got, want := hex.EncodeToString(b), "ff0f41036d060075005e015e02240003"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	vd := r.NewValueDeserializer(b, d)
	if err := vd.ReadHeader(); err != nil {
		t.Fatal(err)
	}
	back := must(t)(vd.ReadValue())
	m, _ := r.HostData(must(t)(back.Get("0")))
	if err := r.Set("back", back); err != nil {
		t.Fatal(err)
	}
	if err := r.Set("buf", m.(*memData).buf); err != nil {
		t.Fatal(err)
	}
	if got := must(t)(r.RunString(`[back[0] === back[1], back[0] !== mem, buf === back[2], buf !== sab, new Uint8Array(buf)[1]].join()`)).String(); got != "true,true,true,true,5" || made != 1 {
		t.Errorf("read back: %s, %d made", got, made)
	}

	r.SetWasmMemoryMaker(nil)
	vd = r.NewValueDeserializer(b, d)
	if err := vd.ReadHeader(); err != nil {
		t.Fatal(err)
	}
	if _, err := vd.ReadValue(); err == nil || err.(*Exception).Message() != "Error: Unable to deserialize cloned data." {
		t.Errorf("no maker: %v", err)
	}
	for _, c := range []struct {
		data *memData
		dlg  ValueSerializerDelegate
		msg  string
	}{
		{&memData{}, d, "#<Memory> could not be cloned."},
		{&memData{buf: sab}, nil, "#<SharedArrayBuffer> could not be cloned."},
	} {
		o := must(t)(r.NewHostObject(proto, c.data))
		err := r.NewValueSerializer(c.dlg).WriteValue(o)
		if ex, ok := err.(*Exception); !ok || ex.Message() != "Error: "+c.msg {
			t.Errorf("%s: %v", c.msg, err)
		}
	}
}
