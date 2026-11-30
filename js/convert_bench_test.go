package js

import "testing"

type benchItem struct {
	Name  string   `js:"name"`
	Price float64  `js:"price"`
	Qty   int      `js:"qty"`
	Tags  []string `js:"tags"`
}

func BenchmarkToValueStruct(b *testing.B) {
	r, _ := New()
	defer r.Close()
	it := benchItem{Name: "pen", Price: 1.5, Qty: 3, Tags: []string{"a", "b"}}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.ToValue(it); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExportToStruct(b *testing.B) {
	r, _ := New()
	defer r.Close()
	v, _ := r.RunString(`({name: "pen", price: 1.5, qty: 3, tags: ["a", "b"]})`)
	b.ReportAllocs()
	for b.Loop() {
		var it benchItem
		if err := r.ExportTo(v, &it); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGoFuncCall(b *testing.B) {
	r, _ := New()
	defer r.Close()
	r.Set("add", func(a, b int) int { return a + b })
	fn, _ := r.RunString(`(function (n) { let s = 0; for (let i = 0; i < n; i++) s = add(s, i); return s })`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(fn, Value{}, must(b)(r.ToValue(1000))); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkJSFuncFromGo(b *testing.B) {
	r, _ := New()
	defer r.Close()
	f, _ := r.RunString(`(a, b) => a * b`)
	var mul func(int, int) (int, error)
	r.ExportTo(f, &mul)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := mul(6, 7); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkTypedFuncCall(b *testing.B) {
	r, _ := New()
	defer r.Close()
	r.Set("add", Fn2(func(a, b int) int { return a + b }))
	fn, _ := r.RunString(`(function (n) { let s = 0; for (let i = 0; i < n; i++) s = add(s, i); return s })`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(fn, Value{}, must(b)(r.ToValue(1000))); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkExportAsStruct(b *testing.B) {
	r, _ := New()
	defer r.Close()
	v, _ := r.RunString(`({name: "pen", price: 1.5, qty: 3, tags: ["a", "b"]})`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := ExportAs[benchItem](r, v); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCallAs(b *testing.B) {
	r, _ := New()
	defer r.Close()
	f, _ := r.RunString(`(a, b) => a * b`)
	b.ReportAllocs()
	for b.Loop() {
		if _, err := CallAs[int](r, f, 6, 7); err != nil {
			b.Fatal(err)
		}
	}
}
