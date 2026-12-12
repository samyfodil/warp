package python

import "testing"

// The cross-call benchmarks: per iteration, 1000 calls of add from a Python loop, or 1000 calls
// from Go. BenchmarkXPyLoop is the loop with the call's work inline, to subtract.

const xpyLoop = "def loop(n):\n    s = 0\n    for i in range(n):\n        s = add(s, i)\n    return s\n"

func xpyRT(b *testing.B) *Runtime {
	rt, err := New(WithMemoryLimit(64 << 20))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { rt.Close() })
	return rt
}

func xpyRun(b *testing.B, rt *Runtime, src string) {
	if err := rt.Exec("xloop", src); err != nil {
		b.Fatal(err)
	}
	loop, err := rt.Get("loop")
	if err != nil {
		b.Fatal(err)
	}
	v, err := loop.CallAny(1000)
	if err != nil {
		b.Fatal(err)
	}
	if s, err := v.Int64(); err != nil || s != 499500 {
		b.Fatalf("sum %v %v", s, err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := loop.CallAny(1000); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkXPyLoop(b *testing.B) {
	xpyRun(b, xpyRT(b), "def loop(n):\n    s = 0\n    for i in range(n):\n        s = s + i\n    return s\n")
}

func BenchmarkXPyToPy(b *testing.B) {
	rt := xpyRT(b)
	if err := rt.Exec("xadd", "def add(a, b):\n    return a + b\n"); err != nil {
		b.Fatal(err)
	}
	xpyRun(b, rt, xpyLoop)
}

func BenchmarkXPyToGo(b *testing.B) {
	rt := xpyRT(b)
	f, err := rt.NewFunc("add", func(args []Value, kw map[string]Value) (Value, error) {
		x, err := args[0].Int64()
		if err != nil {
			return Value{}, err
		}
		y, err := args[1].Int64()
		if err != nil {
			return Value{}, err
		}
		return rt.ToValue(x + y)
	})
	if err != nil {
		b.Fatal(err)
	}
	if err := rt.Set("add", f); err != nil {
		b.Fatal(err)
	}
	xpyRun(b, rt, xpyLoop)
}

// BenchmarkXPyToGoInt is BenchmarkXPyToGo with the result made by Int, which boxes nothing.
func BenchmarkXPyToGoInt(b *testing.B) {
	rt := xpyRT(b)
	f, err := rt.NewFunc("add", func(args []Value, kw map[string]Value) (Value, error) {
		x, err := args[0].Int64()
		if err != nil {
			return Value{}, err
		}
		y, err := args[1].Int64()
		if err != nil {
			return Value{}, err
		}
		return rt.Int(x + y)
	})
	if err != nil {
		b.Fatal(err)
	}
	if err := rt.Set("add", f); err != nil {
		b.Fatal(err)
	}
	xpyRun(b, rt, xpyLoop)
}

func BenchmarkXGoToPy(b *testing.B) {
	rt := xpyRT(b)
	if err := rt.Exec("xadd", "def add(a, b):\n    return a + b\n"); err != nil {
		b.Fatal(err)
	}
	add, err := rt.Get("add")
	if err != nil {
		b.Fatal(err)
	}
	x, err := rt.ToValue(6)
	if err != nil {
		b.Fatal(err)
	}
	y, err := rt.ToValue(7)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		for range 1000 {
			if _, err := add.Call(x, y); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkXGoToPyAny is BenchmarkXGoToPy through CallAny, which boxes each Value in an any.
func BenchmarkXGoToPyAny(b *testing.B) {
	rt := xpyRT(b)
	if err := rt.Exec("xadd", "def add(a, b):\n    return a + b\n"); err != nil {
		b.Fatal(err)
	}
	add, err := rt.Get("add")
	if err != nil {
		b.Fatal(err)
	}
	x, err := rt.ToValue(6)
	if err != nil {
		b.Fatal(err)
	}
	y, err := rt.ToValue(7)
	if err != nil {
		b.Fatal(err)
	}
	if v, err := add.CallAny(x, y); err != nil || v.String() != "13" {
		b.Fatalf("add %v %v", v, err)
	}
	b.ReportAllocs()
	for b.Loop() {
		for range 1000 {
			if _, err := add.CallAny(x, y); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkXPyToGoRaw is BenchmarkXPyToGoInt with add a RawFunc.
func BenchmarkXPyToGoRaw(b *testing.B) {
	rt := xpyRT(b)
	f, err := rt.NewRawFunc("add", func(c RawCall) (Raw, error) {
		x, err := c.Int64(c.Arg(0))
		if err != nil {
			return Raw{}, err
		}
		y, err := c.Int64(c.Arg(1))
		if err != nil {
			return Raw{}, err
		}
		return c.Int(x + y)
	})
	if err != nil {
		b.Fatal(err)
	}
	if err := rt.Set("add", f); err != nil {
		b.Fatal(err)
	}
	xpyRun(b, rt, xpyLoop)
}

// BenchmarkXGoToGo is BenchmarkXGoToPy with add a Go function (NewFunc).
func BenchmarkXGoToGo(b *testing.B) {
	rt := xpyRT(b)
	add, err := rt.NewFunc("add", func(args []Value, kw map[string]Value) (Value, error) {
		x, err := args[0].Int64()
		if err != nil {
			return Value{}, err
		}
		y, err := args[1].Int64()
		if err != nil {
			return Value{}, err
		}
		return rt.Int(x + y)
	})
	if err != nil {
		b.Fatal(err)
	}
	x, err := rt.Int(6)
	if err != nil {
		b.Fatal(err)
	}
	y, err := rt.Int(7)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		for range 1000 {
			if _, err := add.Call(x, y); err != nil {
				b.Fatal(err)
			}
		}
	}
}

// BenchmarkXGoToGoRaw is BenchmarkXGoToGo with add a RawFunc.
func BenchmarkXGoToGoRaw(b *testing.B) {
	rt := xpyRT(b)
	add, err := rt.NewRawFunc("add", func(c RawCall) (Raw, error) {
		x, err := c.Int64(c.Arg(0))
		if err != nil {
			return Raw{}, err
		}
		y, err := c.Int64(c.Arg(1))
		if err != nil {
			return Raw{}, err
		}
		return c.Int(x + y)
	})
	if err != nil {
		b.Fatal(err)
	}
	x, err := rt.Int(6)
	if err != nil {
		b.Fatal(err)
	}
	y, err := rt.Int(7)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		for range 1000 {
			if _, err := add.Call(x, y); err != nil {
				b.Fatal(err)
			}
		}
	}
}
