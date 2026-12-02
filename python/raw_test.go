package python

import (
	"fmt"
	"strings"
	"testing"
)

// Raw functions called from hot loops, where machine code makes the calls in place: arguments read
// where the runtime holds them, results made and held (ints past the inline ones, strs) or lent (an
// argument), keywords, errors, calls back into Python, and Values kept past the call.
func TestRawFunctions(t *testing.T) {
	rt, _ := newRT(t)
	var kept []Value
	fns := map[string]RawFunc{
		"radd": func(c RawCall) (Raw, error) {
			x, err := c.Int64(c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			y, err := c.Int64(c.Arg(1))
			if err != nil {
				return Raw{}, err
			}
			return c.Int(x + y)
		},
		"rcat": func(c RawCall) (Raw, error) {
			s, err := c.Str(c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			u, err := c.Str(c.Arg(1))
			if err != nil {
				return Raw{}, err
			}
			return c.String(s + u)
		},
		"rscale": func(c RawCall) (Raw, error) {
			x, err := c.Float64(c.Arg(0))
			if err != nil {
				return Raw{}, err
			}
			by := 2.0
			for i := range c.Keywords() {
				name, v := c.Keyword(i)
				if name != "by" {
					return Raw{}, fmt.Errorf("unexpected keyword %s", name)
				}
				if by, err = c.Float64(v); err != nil {
					return Raw{}, err
				}
			}
			return FloatRaw(x * by), nil
		},
		"rfirst": func(c RawCall) (Raw, error) { return c.Arg(0), nil },
		"rkeep": func(c RawCall) (Raw, error) {
			kept = append(kept, c.Value(c.Arg(0)))
			return Raw{}, nil
		},
		"rfail": func(c RawCall) (Raw, error) {
			n, _ := c.Arg(0).Int()
			return Raw{}, fmt.Errorf("bad %d", n)
		},
		"rcall": func(c RawCall) (Raw, error) {
			v, err := c.Lend(c.Arg(0)).CallValues(c.Lend(c.Arg(1)))
			if err != nil {
				return Raw{}, err
			}
			return v.Raw(), nil
		},
	}
	for name, fn := range fns {
		f, err := rt.NewRawFunc(name, fn)
		if err != nil {
			t.Fatal(err)
		}
		if err := rt.Set(name, f); err != nil {
			t.Fatal(err)
		}
	}
	const n = 3000
	src := `
import sys

def ints(n):
    s = 0
    for i in range(n):
        s = radd(s, i)
    assert s == n * (n - 1) // 2, s
    top = (1 << 62) - 1
    for i in range(1, n):
        assert radd(top, i) == top + i
        assert radd(1 << 62, -i) == (1 << 62) - i
        assert radd(True, i) == i + 1

def strs(n):
    s = ""
    for i in range(n):
        s = rcat(s, "x")
    assert s == "x" * n, len(s)
    for i in range(n):
        assert rcat("a", i) == "a%d" % i

def floats(n):
    for i in range(n):
        assert rscale(i + 0.5) == 2 * i + 1.0
        assert rscale(i, by=0.5) == i / 2

T = [1, 2]
BASE = sys.getrefcount(T)

def lent(n):
    for i in range(n):
        assert rfirst(T) is T
    assert sys.getrefcount(T) == BASE, sys.getrefcount(T)
    for i in range(n):
        assert rfirst() is None

def keep(n):
    for i in range(n):
        assert rkeep([i, str(i)]) is None

def fails(n):
    caught = 0
    for i in range(n):
        try:
            rfail(i)
        except RuntimeError as e:
            assert str(e) == "bad %d" % i, str(e)
            caught += 1
    assert caught == n

def sq(x):
    return x * x

def back(n):
    s = 0
    for i in range(n):
        s += rcall(sq, i)
    assert s == sum(i * i for i in range(n)), s

for f in (ints, strs, floats, lent, keep, fails, back):
    f(N)
`
	if err := rt.Exec("raw", strings.ReplaceAll(src, "f(N)", fmt.Sprintf("f(%d)", n))); err != nil {
		t.Fatal(err)
	}
	if len(kept) != n {
		t.Fatalf("%d values kept, want %d", len(kept), n)
	}
	for _, i := range []int{0, n / 2, n - 1} {
		if got, err := kept[i].Repr(); err != nil || got != fmt.Sprintf("[%d, '%d']", i, i) {
			t.Errorf("kept[%d] = %s %v", i, got, err)
		}
	}
}
