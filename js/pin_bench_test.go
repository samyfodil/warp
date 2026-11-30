package js

import "testing"

// BenchmarkHostCallPins is host calls that take and return an object: each pins Values, which share
// pin batches, each batch with a weak pointer.
func BenchmarkHostCallPins(b *testing.B) {
	r, _ := New()
	defer r.Close()
	r.Set("id", func(call FunctionCall) Value { return call.Argument(0) })
	fn, _ := r.RunString(`(function (n) { const o = {}; let k = 0; for (let i = 0; i < n; i++) if (id(o) === o) k++; return k })`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(fn, Value{}, must(b)(r.ToValue(1000))); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTopLevelPins is Go reading an object outside any host call, as an event loop's callbacks
// do: each read pins its Value.
func BenchmarkTopLevelPins(b *testing.B) {
	r, _ := New()
	defer r.Close()
	o, _ := r.RunString(`({ a: {} })`)
	b.ReportAllocs()
	for b.Loop() {
		for range 1000 {
			if _, err := o.Get("a"); err != nil {
				b.Fatal(err)
			}
		}
	}
}
