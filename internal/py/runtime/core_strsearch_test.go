//go:build amd64 || arm64

package runtime

import (
	"strings"
	"testing"
)

// TestCoreStrCoercions runs the str builtins that ask Go for a coercion (docs/80): a slice bound that
// is neither an int nor None (CoerceSliceBound) and a join argument that is not a list or a tuple
// (CoerceSeq), and the raise that names the type of a value that is no call argument (%v).
func TestCoreStrCoercions(t *testing.T) {
	r, _ := kernelRuntime(t)
	const src = `
def msg(f, *a, **k):
    try:
        f(*a, **k)
    except Exception as e:
        return type(e).__name__ + ': ' + str(e)
class I:
    def __index__(self): return 1
class L(list): pass
bound = 'TypeError: slice indices must be integers or None or have an __index__ method'
assert 'abcabc'.find('b', I()) == 1
assert 'abcabc'.count('b', 0, I()) == 0
assert msg('abc'.find, 'a', 1.5) == bound
assert msg('abc'.endswith, 'a', 0, 'x') == bound
assert msg('abc'.startswith, ('x', 1)) == 'TypeError: tuple for startswith must only contain str, not int'
assert ','.join(iter(['a', 'b'])) == 'a,b'
assert ','.join(x for x in 'xyz') == 'x,y,z'
assert ','.join({'p': 1, 'q': 2}) == 'p,q'
assert ','.join(L(['m', 'n'])) == 'm,n'
assert msg(','.join, 5) == 'TypeError: can only join an iterable'
assert msg(','.join, ['a', 3]) == 'TypeError: sequence item 1: expected str instance, int found'
assert msg(','.join, (x for x in [None])) == 'TypeError: sequence item 0: expected str instance, NoneType found'
assert msg('abc'.find, 1) == 'TypeError: must be str, not int'
assert msg('abc'.count, 1, 'x') == bound and msg('abc'.rindex, None, 0, 1.5) == bound
assert msg('abc'.partition, 1) == 'TypeError: must be str, not int'
assert msg('abc'.rpartition) == 'TypeError: str.rpartition() takes exactly one argument (0 given)'
assert msg(','.join, 'a', 'b') == 'TypeError: str.join() takes exactly one argument (2 given)'
assert msg('abc'.removesuffix, None) == 'TypeError: removesuffix() argument must be str, not None'
assert msg('abc'.strip, 1, 2) == 'TypeError: strip expected at most 1 argument, got 2'
assert msg('abc'.replace, 'a') == 'TypeError: replace expected at least 2 arguments, got 1'
assert msg('abc'.find) == 'TypeError: find() takes at least 1 argument (0 given)'
assert msg('abc'.split, 'a', sep='b') == "TypeError: argument for split() given by name ('sep') and position (1)"
assert msg('abc'.rsplit, 'a', 1, maxsplit=2) == 'TypeError: rsplit() takes at most 2 arguments (3 given)'
assert 'a b c'.rsplit(maxsplit=1) == ['a b', 'c'] and 'a,b,c'.split(',', maxsplit=1) == ['a', 'b,c']
`
	if err := r.Exec("<strsearch>", src); err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(utf8Asserts), "\n") {
		if err := r.Exec("<strsearch>", line); err != nil {
			t.Errorf("%s: %v", line, err)
		}
	}
}

// utf8Asserts are CPython's answers on texts with characters of two and three bytes.
const utf8Asserts = `
assert 'a\u00a0b c'.split() == ['a', 'b', 'c']
assert 'a\u00a0b c'.rsplit(None, 1) == ['a\u00a0b', 'c']
assert ' \u3000x\u2003 '.strip() == 'x'
assert 'h\u00e9llo'.find('l') == 2 and 'h\u00e9llo'.rfind('l') == 3
assert '\u65e5\u672c\u8a9e'.index('\u8a9e') == 2 and '\u65e5\u672c\u8a9e'.count('') == 4
assert 'h\u00e9llo'.find('l', 3) == 3 and 'h\u00e9llo'.startswith('\u00e9', 1)
assert 'h\u00e9llo'.replace('', '-') == '-h-\u00e9-l-l-o-' and 'h\u00e9llo'.replace('l', 'L', 1) == 'h\u00e9Llo'
assert 'a\u00e9b'.partition('\u00e9') == ('a', '\u00e9', 'b') and 'x'.rpartition('y') == ('', '', 'x')
assert 'abab'.removeprefix('ab') == 'ab' and 'abab'.removesuffix('ab') == 'ab'
assert ', '.join(['a', 'b', 'c']) == 'a, b, c' and ''.join(()) == ''
h = 'a' * 3000 + 'b' * 3000 + 'a' * 3000; n = 'a' * 1000 + 'b' * 40; assert (h.find(n), h.rfind(n), h.count(n), h.index(n, 1999, 3040)) == (2000, 2000, 1, 2000)
n = 'b' * 40 + 'a' * 1000; assert (h.find(n), h.rfind(n), h.find(n, 0, 6999), h.rfind(n, 5961)) == (5960, 5960, -1, -1) and h.replace(n, '-').count('-') == 1
`
