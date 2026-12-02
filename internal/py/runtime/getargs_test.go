package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestParseTupleGroups: a parenthesized format group (converttuple) takes a sequence of that many
// items into the destinations in turn, and its errors read as CPython's seterror words them.
func TestParseTupleGroups(t *testing.T) {
	art, err := compiler.Compile("", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{MaxStack: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	tuple := func(vs ...Value) Value {
		v, err := r.newTuple(vs)
		if err != nil {
			t.Fatal(err)
		}
		r.hold(v)
		return v
	}
	str, err := r.newStr("x")
	if err != nil {
		t.Fatal(err)
	}
	r.hold(str)
	var cmd uint64
	var ka [3]uint64
	if err := r.parseTuple([]Value{Int(5), tuple(Int(1), Int(2), Int(3))}, "k(kkk):ioctl", &cmd, &ka[0], &ka[1], &ka[2]); err != nil {
		t.Fatal(err)
	}
	if cmd != 5 || ka != [3]uint64{1, 2, 3} {
		t.Fatalf("k(kkk) gave %d %v", cmd, ka)
	}
	var a, b, c int
	if err := r.parseTuple([]Value{tuple(Int(7), tuple(Int(8), Int(9)))}, "(i(ii)):f", &a, &b, &c); err != nil || a != 7 || b != 8 || c != 9 {
		t.Fatalf("(i(ii)) gave %d %d %d %v", a, b, c, err)
	}
	for _, tc := range []struct {
		args   []Value
		format string
		want   string
	}{
		{[]Value{Int(5), Int(1)}, "k(kkk):ioctl", "TypeError: ioctl() argument 2 must be 3-item sequence, not int"},
		{[]Value{Int(5), tuple(Int(1), Int(2))}, "k(kkk):ioctl", "TypeError: ioctl() argument 2 must be sequence of length 3, not 2"},
		{[]Value{Int(5), tuple(str, Int(2), Int(3))}, "k(kkk):ioctl", "TypeError: ioctl() argument 2, item 0 must be int, not str"},
		{[]Value{tuple(Int(1), tuple(Int(2), str))}, "(i(ii)):f", "TypeError: 'str' object cannot be interpreted as an integer"},
		{[]Value{tuple(Int(1), tuple(Int(2), str))}, "(k(kk)):f", "TypeError: f() argument 1, item 1, item 1 must be int, not str"},
		{[]Value{tuple(Int(1), Int(2))}, "(i(ii)):f", "TypeError: f() argument 1, item 1 must be 2-item sequence, not int"},
		{[]Value{Int(5)}, "k(kkk):ioctl", "TypeError: ioctl() takes exactly 2 arguments (1 given)"},
	} {
		dst := []any{&cmd, &ka[0], &ka[1], &ka[2]}
		if tc.format == "(i(ii)):f" {
			dst = []any{&a, &b, &c}
		}
		err := r.parseTuple(tc.args, tc.format, dst...)
		if err == nil || err.Error() != tc.want {
			t.Errorf("%s: %v, want %s", tc.format, err, tc.want)
		}
	}
}
