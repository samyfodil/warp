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
