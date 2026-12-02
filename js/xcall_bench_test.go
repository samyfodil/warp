package js

import "testing"

const xcallLoop = `(function (n) { let s = 0; for (let i = 0; i < n; i++) s = add(s, i); return s })`

func xcallRun(b *testing.B, r *Runtime) {
	fn, err := r.RunString(xcallLoop)
	if err != nil {
		b.Fatal(err)
	}
	n := must(b)(r.ToValue(1000))
	v, err := r.Call(fn, Value{}, n)
	if err != nil {
		b.Fatal(err)
	}
	if s, err := v.ToNumber(); err != nil || s != 499500 {
		b.Fatalf("sum %v %v", s, err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(fn, Value{}, n); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkXJSLoop is xcallLoop with the call's work inline, to subtract.
func BenchmarkXJSLoop(b *testing.B) {
	r, _ := New()
	defer r.Close()
	fn, err := r.RunString(`(function (n) { let s = 0; for (let i = 0; i < n; i++) s = s + i; return s })`)
	if err != nil {
		b.Fatal(err)
	}
	n := must(b)(r.ToValue(1000))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(fn, Value{}, n); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkXJSToJS(b *testing.B) {
	r, _ := New()
	defer r.Close()
	if _, err := r.RunString(`function add(a, b) { return a + b }`); err != nil {
		b.Fatal(err)
	}
	xcallRun(b, r)
}

func BenchmarkXJSToGoRaw(b *testing.B) {
	r, _ := New()
	defer r.Close()
	f, err := r.NewRawFunction("add", func(c RawCall) (Raw, error) {
		x, _ := c.Arg(0).Number()
		y, _ := c.Arg(1).Number()
		return NumberRaw(x + y), nil
	})
	if err != nil {
		b.Fatal(err)
	}
	r.Set("add", f)
	xcallRun(b, r)
}

func BenchmarkXJSToGoFast(b *testing.B) {
	r, _ := New()
	defer r.Close()
	f, err := r.NewFastFunction("add", func(c FastCall) (Raw, bool) {
		x, okx := c.Arg(0).Number()
		y, oky := c.Arg(1).Number()
		return NumberRaw(x + y), okx && oky
	}, func(c RawCall) (Raw, error) {
		x, _ := c.Arg(0).Number()
		y, _ := c.Arg(1).Number()
		return NumberRaw(x + y), nil
	})
	if err != nil {
		b.Fatal(err)
	}
	r.Set("add", f)
	xcallRun(b, r)
}

func BenchmarkXJSToGoTyped(b *testing.B) {
	r, _ := New()
	defer r.Close()
	r.Set("add", Fn2(func(a, b int) int { return a + b }))
	xcallRun(b, r)
}

func BenchmarkXJSToGoReflect(b *testing.B) {
	r, _ := New()
	defer r.Close()
	r.Set("add", func(a, b int) int { return a + b })
	xcallRun(b, r)
}

func BenchmarkXGoToJS(b *testing.B) {
	r, _ := New()
	defer r.Close()
	f, err := r.RunString(`(a, b) => a + b`)
	if err != nil {
		b.Fatal(err)
	}
	x, y := must(b)(r.ToValue(6)), must(b)(r.ToValue(7))
	b.ReportAllocs()
	for b.Loop() {
		for range 1000 {
			if _, err := r.Call(f, Value{}, x, y); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkXNested is a Go function calling back into JS whose callback calls Go, the shape of a
// JSON.parse reviver or a promise reaction making a host call: per iteration a call into Go, one
// back into JS, and one into Go from there.
func BenchmarkXNested(b *testing.B) {
	r, _ := New()
	defer r.Close()
	add, err := r.NewRawFunction("add", func(c RawCall) (Raw, error) {
		x, _ := c.Arg(0).Number()
		y, _ := c.Arg(1).Number()
		return NumberRaw(x + y), nil
	})
	if err != nil {
		b.Fatal(err)
	}
	apply, err := r.NewRawFunction("apply", func(c RawCall) (Raw, error) {
		return c.Call(c.Arg(0), Raw{}, c.Arg(1), c.Arg(2))
	})
	if err != nil {
		b.Fatal(err)
	}
	r.Set("add", add)
	r.Set("apply", apply)
	fn, err := r.RunString(`(function (n) { let s = 0; const f = (a, b) => add(a, b); for (let i = 0; i < n; i++) s = apply(f, s, i); return s })`)
	if err != nil {
		b.Fatal(err)
	}
	n := must(b)(r.ToValue(1000))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(fn, Value{}, n); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkXJSToGoFunc(b *testing.B) {
	r, _ := New()
	defer r.Close()
	f, err := r.NewFunction("add", func(c FunctionCall) (Value, error) {
		x, _ := c.Argument(0).ToNumber()
		y, _ := c.Argument(1).ToNumber()
		return r.ToValue(x + y)
	})
	if err != nil {
		b.Fatal(err)
	}
	r.Set("add", f)
	xcallRun(b, r)
}

func BenchmarkXJSToGoLent(b *testing.B) {
	r, _ := New()
	defer r.Close()
	benchXJSToGoValueAPIOn(b, r, r.NewLentFunction)
}

func BenchmarkXJSToGoScoped(b *testing.B) {
	r, _ := New()
	defer r.Close()
	benchXJSToGoValueAPIOn(b, r, r.NewScopedFunction)
}

func benchXJSToGoValueAPIOn(b *testing.B, r *Runtime, mk func(string, Func) (Value, error)) {
	f, err := mk("add", func(c FunctionCall) (Value, error) {
		x, _ := c.Argument(0).ToNumber()
		y, _ := c.Argument(1).ToNumber()
		return r.ToValue(x + y)
	})
	if err != nil {
		b.Fatal(err)
	}
	r.Set("add", f)
	xcallRun(b, r)
}

const xcallStrLoop = `(function (n) { let s = 0; const t = "hello"; for (let i = 0; i < n; i++) s += len(t); return s })`

func benchXStr(b *testing.B, mk func(*Runtime) (Value, error)) {
	r, _ := New()
	defer r.Close()
	f, err := mk(r)
	if err != nil {
		b.Fatal(err)
	}
	r.Set("len", f)
	fn, err := r.RunString(xcallStrLoop)
	if err != nil {
		b.Fatal(err)
	}
	n := must(b)(r.ToValue(1000))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(fn, Value{}, n); err != nil {
			b.Fatal(err)
		}
	}
}

func strLen(c FunctionCall) (Value, error) {
	return c.This.Runtime().ToValue(len(c.Argument(0).String()))
}

func BenchmarkXStrFunc(b *testing.B) {
	benchXStr(b, func(r *Runtime) (Value, error) { return r.NewFunction("len", strLen) })
}

func BenchmarkXStrLent(b *testing.B) {
	benchXStr(b, func(r *Runtime) (Value, error) { return r.NewLentFunction("len", strLen) })
}
