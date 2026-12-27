package js

import "testing"

// benchHostLoop runs src, a function of n, once per op with n = 1000, src calling the host
// function fn as f.
func benchHostLoop(b *testing.B, fn Func, src string, opts ...Option) {
	r, _ := New(opts...)
	defer r.Close()
	f, err := r.NewLentFunction("f", fn)
	if err != nil {
		b.Fatal(err)
	}
	r.Set("f", f)
	loop, err := r.RunString(src)
	if err != nil {
		b.Fatal(err)
	}
	n := r.Number(1000)
	if _, err := r.Call(loop, Value{}, n); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := r.Call(loop, Value{}, n); err != nil {
			b.Fatal(err)
		}
	}
}

const (
	longArgLoop  = `(function (n) { let k = 0; for (let i = 0; i < n; i++) k += f("a string argument longer than the short ones " + (i & 7)); return k })`
	shortArgLoop = `(function (n) { let k = 0; for (let i = 0; i < n; i++) k += f("name"); return k })`
	resultLoop   = `(function (n) { let k = 0; for (let i = 0; i < n; i++) k += f().length; return k })`
)

var hostResult = "a result string longer than the short ones"

// BenchmarkHostStringArg is host calls each reading a long string argument into a Go string.
func BenchmarkHostStringArg(b *testing.B) {
	benchHostLoop(b, func(c FunctionCall) (Value, error) {
		return c.This.Runtime().Number(float64(len(c.Argument(0).String()))), nil
	}, longArgLoop)
}

// BenchmarkHostStringArgShort is BenchmarkHostStringArg of a short string, the same each call.
func BenchmarkHostStringArgShort(b *testing.B) {
	benchHostLoop(b, func(c FunctionCall) (Value, error) {
		return c.This.Runtime().Number(float64(len(c.Argument(0).String()))), nil
	}, shortArgLoop)
}

// BenchmarkHostStringArgAppend is BenchmarkHostStringArg reading into a reused buffer.
func BenchmarkHostStringArgAppend(b *testing.B) {
	var buf []byte
	benchHostLoop(b, func(c FunctionCall) (Value, error) {
		var err error
		buf, err = c.Argument(0).AppendString(buf[:0])
		return c.This.Runtime().Number(float64(len(buf))), err
	}, longArgLoop)
}

// BenchmarkHostStringResult is host calls each returning a Go string made a Value by String.
func BenchmarkHostStringResult(b *testing.B) {
	benchHostLoop(b, func(c FunctionCall) (Value, error) { return c.This.Runtime().String(hostResult) }, resultLoop)
}

// BenchmarkHostStringResultToValue is host calls each returning a Go string through ToValue.
func BenchmarkHostStringResultToValue(b *testing.B) {
	benchHostLoop(b, func(c FunctionCall) (Value, error) { return c.This.Runtime().ToValue(hostResult) }, resultLoop)
}

// BenchmarkSuperCallArgs is derived constructors calling super with arguments, on the interpreter.
func BenchmarkSuperCallArgs(b *testing.B) {
	benchHostLoop(b, func(c FunctionCall) (Value, error) { return Value{}, nil }, `(function (n) {
	class A { constructor(x, y) { this.x = x; this.y = y } }
	class B extends A { constructor(x) { super(x, 1) } }
	let k = 0; for (let i = 0; i < n; i++) k += new B(i).y; return k })`, WithInterpreterOnly())
}

// BenchmarkProxySetTrap is assignments through a proxy with a set trap.
func BenchmarkProxySetTrap(b *testing.B) {
	benchHostLoop(b, func(c FunctionCall) (Value, error) { return Value{}, nil }, `(function (n) {
	const p = new Proxy({}, { set(t, k, v) { t[k] = v; return true } });
	for (let i = 0; i < n; i++) p.x = i; return p.x })`)
}

// BenchmarkNumericKeyAppend is objects gaining a property under a numeric key past the array
// indices.
func BenchmarkNumericKeyAppend(b *testing.B) {
	benchHostLoop(b, func(c FunctionCall) (Value, error) { return Value{}, nil }, `(function (n) {
	let k = 0; for (let i = 0; i < n; i++) { const o = {}; o[i * 1000003 + 5e9] = i; k++ } return k })`)
}
