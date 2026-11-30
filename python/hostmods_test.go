package python

import (
	"context"
	_ "embed"
	"errors"
	"testing"

	"github.com/samyfodil/warp/hostmod"
)

//go:embed testdata/kinds.wit
var kindsWIT string

const kindsIface = "test:kinds/all@0.1.0"

func kindsRegistry(t *testing.T) (*hostmod.Registry, map[uint32]int) {
	t.Helper()
	reg := hostmod.New()
	if err := reg.DefineSource("kinds.wit", kindsWIT); err != nil {
		t.Fatal(err)
	}
	counters, next, drops := map[uint32]uint32{}, uint32(1), map[uint32]int{}
	echo := func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) { return []hostmod.Value{a[0]}, nil }
	mk := func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
		rep := next
		next++
		counters[rep] = a[0].(uint32)
		return []hostmod.Value{rep}, nil
	}
	res := func(fail bool, ok, err hostmod.Value) []hostmod.Value {
		if fail {
			return []hostmod.Value{hostmod.ResultValue{IsErr: true, Payload: err}}
		}
		return []hostmod.Value{hostmod.ResultValue{Payload: ok}}
	}
	impls := map[string]hostmod.Func{
		"prims": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{a}, nil
		},
		"echo-point": echo, "echo-shape": echo, "echo-color": echo, "echo-perms": echo,
		"echo-opt": echo, "echo-nested": echo, "r-nested": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{hostmod.ResultValue{Payload: a[0]}}, nil
		},
		"bytes": echo, "words": echo, "strs": echo, "points": echo,
		"r-full": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return res(a[0].(bool), "yes", uint32(7)), nil
		},
		"r-ok-only": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return res(a[0].(bool), "yes", nil), nil
		},
		"r-err-only": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return res(a[0].(bool), nil, "bad"), nil
		},
		"r-bare": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return res(a[0].(bool), nil, nil), nil
		},
		"pair": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			p := a[0].([]hostmod.Value)
			return []hostmod.Value{[]hostmod.Value{p[1], p[0]}}, nil
		},
		"[constructor]counter": mk,
		"[method]counter.bump": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			rep := a[0].(uint32)
			counters[rep] += a[1].(uint32)
			return []hostmod.Value{counters[rep]}, nil
		},
		"[method]counter.get": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{counters[a[0].(uint32)]}, nil
		},
		"[static]counter.zero": func(ctx context.Context, _ []hostmod.Value) ([]hostmod.Value, error) {
			return mk(ctx, []hostmod.Value{uint32(0)})
		},
		"[static]counter.merge": func(ctx context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return mk(ctx, []hostmod.Value{counters[a[0].(uint32)] + counters[a[1].(uint32)]})
		},
		"count-of": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{counters[a[0].(uint32)]}, nil
		},
		"take": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{counters[a[0].(uint32)]}, nil
		},
		"import": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{"from " + a[0].(string)}, nil
		},
		"nothing":   func(context.Context, []hostmod.Value) ([]hostmod.Value, error) { return nil, nil },
		"fail-trap": func(context.Context, []hostmod.Value) ([]hostmod.Value, error) { return nil, errors.New("boom") },
	}
	for name, fn := range impls {
		if err := reg.Implement(kindsIface, name, fn); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.ImplementResource(kindsIface, "counter", func(_ context.Context, rep uint32) error {
		drops[rep]++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return reg, drops
}

func TestHostModules(t *testing.T) {
	reg, drops := kindsRegistry(t)
	rt, out := newRT(t, WithHostModules(reg))
	err := rt.Exec("kinds", `
import gc, sys
from wit_world.imports import all as k
from componentize_py_types import Some, Ok, Err
import warp_host

assert k.prims(True, -128, 255, -32768, 65535, -2**31, 2**32-1, -2**63, 2**64-1, 1.5, 2.5, 'é', 'str') == (True, -128, 255, -32768, 65535, -2**31, 2**32-1, -2**63, 2**64-1, 1.5, 2.5, 'é', 'str')
p = k.echo_point(k.Point(1, -2, 'c'))
assert type(p) is k.Point and (p.x_coord, p.y_coord, p.class_) == (1, -2, 'c'), p
s = k.echo_shape(k.Shape_Square(k.Point(3, 4, '')))
assert type(s) is k.Shape_Square and s.value == k.Point(3, 4, '')
assert k.echo_shape(k.Shape_NotFound()) == k.Shape_NotFound()
assert k.echo_shape(k.Shape_Circle(0.5)).value == 0.5
assert k.echo_color(k.Color.DARK_GREEN) is k.Color.DARK_GREEN
assert k.echo_perms(k.Perms.READ | k.Perms.EXEC_IT) == k.Perms.READ | k.Perms.EXEC_IT
assert k.echo_opt(None) is None and k.echo_opt(5) == 5
assert k.echo_nested(None) is None and k.echo_nested(Some('x')) == Some('x')
assert k.r_full(False) == 'yes'
try:
    k.r_full(True)
except Err as e:
    assert e.value == 7
else:
    raise AssertionError('no Err')
assert k.r_ok_only(False) == 'yes' and k.r_err_only(False) is None and k.r_bare(False) is None
for f, want in ((k.r_ok_only, None), (k.r_err_only, 'bad'), (k.r_bare, None)):
    try:
        f(True)
    except Err as e:
        assert e.value == want, (f, e)
assert k.r_nested(Ok(3)) == Ok(3) and k.r_nested(Err('no')) == Err('no')
b = k.bytes(b'\x00\xff')
assert type(b) is bytes and b == b'\x00\xff'
assert k.words([1, 2**32-1]) == [1, 2**32-1]
assert k.strs(['a', 'b']) == ['a', 'b']
assert k.points([k.Point(1, 2, 'x')]) == [k.Point(1, 2, 'x')]
assert k.pair((1, 'a')) == ('a', 1)
assert k.import_('x') == 'from x'
assert k.nothing() is None

def raises(exc, f, *a):
    try:
        f(*a)
    except exc:
        return
    raise AssertionError((exc, f, a))
raises(warp_host.Trap, k.fail_trap)
assert issubclass(warp_host.Trap, RuntimeError) and not issubclass(warp_host.Trap, Err)
raises(OverflowError, k.words, [2**32])
raises(OverflowError, k.prims, True, 128, 0, 0, 0, 0, 0, 0, 0, 0.0, 0.0, 'a', '')
raises(TypeError, k.words, ['a'])
raises(TypeError, k.words, (1,))
raises(UnicodeEncodeError, k.strs, ['\ud800'])
raises(TypeError, k.echo_shape, k.Point(1, 2, ''))

c = k.Counter(5)
assert c.bump(2) == 7 and c.get() == 7 and k.count_of(c) == 7
z = k.Counter.zero()
assert type(z) is k.Counter and z.get() == 0
with k.Counter(1) as d:
    assert d.get() == 1
m = k.Counter.merge(c, z)
assert m.get() == 7
raises(ValueError, z.get)
assert k.take(m) == 7
raises(ValueError, m.get)
e = k.Counter(9)
assert k.Counter.zero() is not e
del e
gc.collect()
`)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// 1 c lives, 2 z and 4 m moved to the host, 3 d dropped by __exit__, 5 e and 6 collected.
	want := map[uint32]int{1: 0, 2: 0, 3: 1, 4: 0, 5: 1, 6: 1}
	for rep, n := range want {
		if drops[rep] != n {
			t.Errorf("rep %d dropped %d times, want %d (drops %v)", rep, drops[rep], n, drops)
		}
	}
}
