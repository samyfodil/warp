//go:build amd64 || arm64

package runtime

import (
	"fmt"
	"github.com/samyfodil/warp/internal/mem"
	"testing"
)

// coreCall runs a core builtin's Go entry on the arguments the Python tuple source src makes, and says
// what it answered or raised.
func coreCall(t *testing.T, r *Runtime, fn func(*Runtime, []Value) (Value, error), src string) string {
	t.Helper()
	if err := r.Exec("<core>", "__core = ("+src+",)"); err != nil {
		t.Fatalf("%s: %v", src, err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	v, err := r.GetAttr(main, "__core")
	if err != nil {
		t.Fatal(err)
	}
	args, err := r.Items(v)
	if err != nil {
		t.Fatal(err)
	}
	ans, err := fn(r, args)
	if pe, ok := err.(*PyError); ok {
		return fmt.Sprintf("%s: %s", pe.Type, pe.Msg)
	} else if err != nil {
		return err.Error()
	}
	return r.repr(ans)
}

// TestCoreBytesCoerce runs the bytes machine code through each coercion it asks Go for, and the raises
// it makes itself, wanting CPython's answers.
func TestCoreBytesCoerce(t *testing.T) {
	r, _ := kernelRuntime(t)
	if err := r.Exec("<core>", "class Ix:\n    def __index__(self): return 3\nclass Bs(bytes): pass\n"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		fn              func(*Runtime, []Value) (Value, error)
		name, src, want string
	}{
		{bytesFindFn, "needle", "b'hello', memoryview(b'll')", "2"},
		{bytesFindFn, "needle int", "b'hello', 108", "2"},
		{bytesFindFn, "needle range", "b'hello', 300", "ValueError: byte must be in range(0, 256)"},
		{bytesFindFn, "needle index", "b'hel\\x03lo', Ix()", "3"},
		{bytesCountFn, "window before needle", "b'hello', 2**70, 'x'", "TypeError: slice indices must be integers or None or have an __index__ method"},
		{bytesFindFn, "needle type", "b'hello', 'l'", "TypeError: argument should be integer or bytes-like object, not 'str'"},
		{bytesFindFn, "window saturates", "b'hello', b'l', -2**70, 2**70", "2"},
		{bytesFindFn, "window index", "b'hello', b'l', Ix()", "3"},
		{bytesFindFn, "window type", "b'hello', b'l', 'x'", "TypeError: slice indices must be integers or None or have an __index__ method"},
		{bytesIndexFn, "index missing", "b'hello', b'z'", "ValueError: subsection not found"},
		{bytesStartswithFn, "tuple converts when reached", "b'hello', (b'x', memoryview(b'he'))", "True"},
		{bytesStartswithFn, "tuple stops at match", "b'hello', (b'he', 5)", "True"},
		{bytesStartswithFn, "tuple item type", "b'hello', (b'x', 5)", "TypeError: a bytes-like object is required, not 'int'"},
		{bytesStartswithFn, "argument type", "b'hello', 5", "TypeError: startswith first arg must be bytes or a tuple of bytes, not int"},
		{bytesEndswithFn, "memoryview", "b'hello', memoryview(b'lo')", "True"},
		{bytesLjustFn, "fill subclass", "b'ab', 5, Bs(b'*')", "b'ab***'"},
		{bytesLjustFn, "fill memoryview", "b'ab', 5, memoryview(b'*')", "TypeError: ljust() argument 2 must be a byte string of length 1, not memoryview"},
		{bytesLjustFn, "fill None", "b'ab', 5, None", "TypeError: ljust() argument 2 must be a byte string of length 1, not None"},
		{bytesCenterFn, "center parity", "b'a', 4", "b' a  '"},
		{bytesCenterFn, "center odd width", "b'ab', 5, b'*'", "b'**ab*'"},
		{bytesCenterFn, "fill length", "b'ab', 5, b'xy'", "TypeError: center() argument 2 must be a byte string of length 1, not bytes"},
		{bytesRjustFn, "fill type", "b'ab', 5, 7", "TypeError: rjust() argument 2 must be a byte string of length 1, not int"},
		{bytesReplaceFn, "old is no needle", "b'hello', 108, b'x'", "TypeError: a bytes-like object is required, not 'int'"},
		{bytesReplaceFn, "empty old counts bytes", "b'\\xc3\\xa9', b'', b'-'", "b'-\\xc3-\\xa9-'"},
		{bytesReplaceFn, "count", "b'aaaa', b'a', b'bb', 2", "b'bbbbaa'"},
		{bytesJoinFn, "iterable converts", "b',', iter([b'a', memoryview(b'b')])", "b'a,b'"},
		{bytesJoinFn, "not iterable", "b',', 5", "TypeError: can only join an iterable"},
		{bytesJoinFn, "item type", "b',', [b'a', 1]", "TypeError: sequence item 1: expected a bytes-like object, int found"},
		{bytesTranslateFn, "table length", "b'abc', b'xy'", "ValueError: translation table must be 256 characters long"},
		{bytesTranslateFn, "delete", "b'hello', None, b'l'", "b'heo'"},
		{bytesZfillFn, "sign", "b'-5', 5", "b'-0005'"},
		{bytesStripFn, "chars", "b'xxabxx', memoryview(b'x')", "b'ab'"},
		{bytearrayExtendFn, "iterable converts", "bytearray(b'ab'), memoryview(b'cd')", "None"},
		{bytearrayExtendFn, "item out of range", "bytearray(b'ab'), [1, 300]", "ValueError: byte must be in range(0, 256)"},
		{bytearrayExtendFn, "str", "bytearray(b'ab'), 'cd'", "TypeError: 'str' object cannot be interpreted as an integer"},
		{bytearrayExtendFn, "empty str", "bytearray(b'ab'), ''", "None"},
		{bytearrayExtendFn, "not iterable", "bytearray(b'ab'), 5", "TypeError: can't extend bytearray with int"},
		{bytearrayExtendFn, "iterator", "bytearray(b'ab'), iter([1, 2])", "None"},
		{bytearrayAppendFn, "index object", "bytearray(b'ab'), Ix()", "None"},
		{bytearrayAppendFn, "range", "bytearray(b'ab'), 256", "ValueError: byte must be in range(0, 256)"},
		{bytearrayPopFn, "empty", "bytearray()", "IndexError: pop from empty bytearray"},
		{bytearrayRemoveFn, "missing", "bytearray(b'ab'), 99", "ValueError: value not found in bytearray"},
	} {
		if got := coreCall(t, r, c.fn, c.src); got != c.want {
			t.Errorf("%s (%s): got %s, want %s", c.name, c.src, got, c.want)
		}
	}
}

// TestCoreByteArrayResize grows a bytearray through append past many reallocations, then changes the
// length of one a memoryview exports: BufferError, as CPython raises, until the view is gone.
func TestCoreByteArrayResize(t *testing.T) {
	r, _ := kernelRuntime(t)
	if err := r.Exec("<core>", "ba = bytearray()\nfor i in range(5000):\n    ba.append(i % 256)\nm = memoryview(ba)\n"); err != nil {
		t.Fatal(err)
	}
	main, _ := r.Main()
	ba, err := r.GetAttr(main, "ba")
	if err != nil {
		t.Fatal(err)
	}
	if n := r.baLen(mem.Ref(ba.Payload)); n != 5000 {
		t.Fatalf("len %d after 5000 appends", n)
	}
	if got := coreCall(t, r, bytearrayAppendFn, "ba, 1"); got != "BufferError: Existing exports of data: object cannot be re-sized" {
		t.Fatalf("append with an export: %s", got)
	}
	if got := coreCall(t, r, bytearrayClearFn, "ba"); got != "BufferError: Existing exports of data: object cannot be re-sized" {
		t.Fatalf("clear with an export: %s", got)
	}
	if got := coreCall(t, r, bytearrayReverseFn, "ba"); got != "None" {
		t.Fatalf("reverse with an export: %s", got)
	}
	if err := r.Exec("<core>", "m.release()\n"); err != nil {
		t.Fatal(err)
	}
	if got := coreCall(t, r, bytearrayAppendFn, "ba, 1"); got != "None" {
		t.Fatalf("append after release: %s", got)
	}
	if n := r.baLen(mem.Ref(ba.Payload)); n != 5001 {
		t.Fatalf("len %d", n)
	}
}
