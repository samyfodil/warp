package js

import "testing"

// A scoped host function reading and writing an object of 30 own properties through PropKeys, as
// node's Go modules read a net.Socket, 8 accesses per call from a JS loop of 1000 calls: none (the
// call alone), a direct entry, an entry past the direct ones, a method on the prototype, and a write
// to a direct entry.
func BenchmarkPropKeyAccess(b *testing.B) {
	r, err := New()
	if err != nil {
		b.Fatal(err)
	}
	defer r.Close()
	o := must(b)(r.RunString(`(() => {
		const o = Object.create({ m() {} });
		for (let i = 0; i < 30; i++) o["p" + i] = i;
		return o;
	})()`))
	key := func(name string) PropKey {
		k, err := r.PropKey(name)
		if err != nil {
			b.Fatal(err)
		}
		return k
	}
	run := func(b *testing.B, touch func(o Value) error) {
		f, err := r.NewScopedFunction("touch", func(c FunctionCall) (Value, error) {
			return Value{}, touch(c.Argument(0))
		})
		if err != nil {
			b.Fatal(err)
		}
		loop := must(b)(r.RunString(`(function (touch, o, n) { for (let i = 0; i < n; i++) touch(o); })`))
		n := must(b)(r.ToValue(1000))
		for b.Loop() {
			if _, err := loop.Call(Value{}, f, o, n); err != nil {
				b.Fatal(err)
			}
		}
	}
	get := func(k PropKey) func(o Value) error {
		return func(o Value) error {
			for range 8 {
				if _, err := o.GetProp(k); err != nil {
					return err
				}
			}
			return nil
		}
	}
	b.Run("none", func(b *testing.B) { run(b, func(Value) error { return nil }) })
	b.Run("direct", func(b *testing.B) { run(b, get(key("p3"))) })
	b.Run("ext", func(b *testing.B) { run(b, get(key("p25"))) })
	b.Run("proto", func(b *testing.B) { run(b, get(key("m"))) })
	b.Run("set", func(b *testing.B) {
		k := key("p3")
		x := must(b)(r.ToValue(7))
		run(b, func(o Value) error {
			for range 8 {
				if err := o.SetProp(k, x); err != nil {
					return err
				}
			}
			return nil
		})
	})
}
