//go:build amd64 || arm64

package runtime

import "testing"

// numCoreChecks defines check(src, want), which wants src's value to equal want in type and value,
// and fails(src, exc, msg), which wants src to raise exc with message msg.
const numCoreChecks = `
def check(src, want):
    got = eval(src)
    assert type(got) is type(want) and (got == want or got != got and want != want) and repr(got) == repr(want), (src, got, want)
def fails(src, exc, msg):
    try:
        eval(src)
    except exc as e:
        assert str(e) == msg, (src, str(e))
    else:
        assert False, src
class _Ord:
    def __init__(self, n): self.n = n
    def __lt__(self, o): return self.n < o.n
    def __gt__(self, o): return self.n > o.n
    def __abs__(self): return _Ord(abs(self.n))
    def __round__(self, nd=None): return ('round', nd)
    def __divmod__(self, o): return ('divmod', o)
    def __add__(self, o): return _Ord(self.n + (o.n if isinstance(o, _Ord) else o))
    __radd__ = __add__
_shrunk = []
class _Shrink(_Ord):
    def __lt__(self, o):
        _shrunk.clear()
        return True
`

// TestCoreNumBuiltins runs abs, min, max, sum, divmod, round and pow (machine code, docs/80) on values
// whose answers are stated here, not taken from the Go bodies: results past a small int, callbacks
// into __lt__, __gt__, __abs__, __round__ and __divmod__, floats summed as CPython sums them, and the
// errors CPython 3.12 raises.
func TestCoreNumBuiltins(t *testing.T) {
	r, _ := kernelRuntime(t)
	for name, src := range map[string]string{"abs": `
check('abs(-2**62)', 2**62); check('abs(2**62 - 1)', 2**62 - 1); check('abs(-5)', 5); check('abs(True)', 1); check('abs(-2**70)', 2**70)
check('abs(-0.0)', 0.0); check('abs(-2.5)', 2.5); check('abs(-1+0j)', 1.0); check('abs(_Ord(-3)).n', 3)
fails('abs()', TypeError, 'abs() takes exactly one argument (0 given)'); fails("abs('a')", TypeError, "bad operand type for abs(): 'str'")
`, "minmax": `
check('min(3, 1, 2)', 1); check('max(3, 1, 2)', 3); check('min([4, 2, 9])', 2); check('max((4, 2, 9))', 9); check("min('bca')", 'a')
check('min(1, 1.0)', 1); check('max(1, 1.0)', 1); check('min(1.0, 1)', 1.0); check('min(True, 2)', True); check('max(0, False)', 0)
check('min(0.0, -0.0)', 0.0); check('min(-0.0, 0.0)', -0.0); check('max(0.0, -0.0)', 0.0); check('max(-0.0, 0.0)', -0.0)
check("min(float('nan'), 1.0)", float('nan')); check("max(1.0, float('nan'))", 1.0); check("max(2.0, float('nan'), 1.0)", 2.0)
check("min(1.0, float('nan'))", 1.0); check('max(1.5, 2.5, -1.5)', 2.5); check('min(-2**62, 2**62 - 1)', -2**62)
check('min([_Ord(3), _Ord(1), _Ord(2)]).n', 1); check('max(_Ord(3), _Ord(1), _Ord(5), _Ord(2)).n', 5); check('max(2, _Ord(1).n)', 2)
check('min(iter([5, 3, 4]))', 3); check('max(x for x in [1, 7, 3])', 7); check('min([2**70, 1])', 1); check('max([2**70, 1])', 2**70)
check('min([1, 2.5, 0.5])', 0.5); check("max(['b', 'a'])", 'b'); check('max([[1], [0]])', [1]); check('min(5, 3.5)', 3.5)
_shrunk.extend([_Ord(5), _Shrink(2), _Ord(7)])
check('min(_shrunk).n', 2); check('len(_shrunk)', 0)
fails('min()', TypeError, 'min expected at least 1 argument, got 0'); fails('max([])', ValueError, 'max() iterable argument is empty')
fails('max(1)', TypeError, "'int' object is not iterable"); fails("min(1, 'a')", TypeError, "'<' not supported between instances of 'str' and 'int'")
fails("max(1, 'a')", TypeError, "'>' not supported between instances of 'str' and 'int'")
`, "sum": `
check('sum([1, 2, 3])', 6); check('sum([])', 0); check('sum([], 5)', 5); check('sum((1, 2), 10)', 13); check('sum([2**61, 2**61, 2**61])', 3 * 2**61)
check('sum([2**62 - 1, 1])', 2**62); check('sum([-2**62, -1])', -2**62 - 1); check('sum([2**70, 1])', 2**70 + 1); check('sum([1, 2**70])', 2**70 + 1)
check('sum([0.1] * 10)', 1.0); check('sum([1, 0.5])', 1.5); check('sum([0.5, 1])', 1.5); check('sum([1e100, 1.0, -1e100])', 1.0)
check('sum([[1], [2]], [])', [1, 2]); check('sum([_Ord(1), _Ord(2)]).n', 3); check('sum(iter([1, 2, 3]))', 6); check('sum(range(5))', 10)
check('sum([True, True])', 2); check('sum([], True)', True); check('sum([1], True)', 2); check('sum([], 0.5)', 0.5); check('sum([1, 2], 0.5)', 3.5)
check('sum([3] * 5, start=1)', 16); check('sum({1: 2, 3: 4})', 4)
check('sum([2**63, 1e100, 1.0, -1e100])', 0.0); check('sum([1, 2**62, 2**62, 1e100, 1.0, -1e100])', 0.0); check('sum([True, 1.5, 1e100, 1.0, -1e100], True)', 0.0)
check('sum([2**62, 2**62 - 1, 1e100, 1.0, -1e100])', 1.0); check('sum([1.0, _Ord(1), 1e100, 1.0, -1e100]).n', 0.0); check('sum([1e100, 2**62, 1.0, -1e100])', 1.0)
fails("sum(['a'], '')", TypeError, "sum() can't sum strings [use ''.join(seq) instead]")
fails("sum([b'a'], b'')", TypeError, "sum() can't sum bytes [use b''.join(seq) instead]")
fails("sum([bytearray(b'a')], bytearray())", TypeError, "sum() can't sum bytearray [use b''.join(seq) instead]")
fails("sum([1, 'a'])", TypeError, "unsupported operand type(s) for +: 'int' and 'str'"); fails('sum()', TypeError, 'sum() takes at least 1 positional argument (0 given)')
fails('sum(1)', TypeError, "'int' object is not iterable")
`, "divmod": `
check('divmod(7, 2)', (3, 1)); check('divmod(-7, 2)', (-4, 1)); check('divmod(7, -2)', (-4, -1)); check('divmod(-7, -2)', (3, -1))
check('divmod(6, 3)', (2, 0)); check('divmod(-6, 3)', (-2, 0)); check('divmod(6, -3)', (-2, 0)); check('divmod(0, -5)', (0, 0))
check('divmod(2**62 - 1, 2**62 - 1)', (1, 0)); check('divmod(-2**62, 1)', (-2**62, 0)); check('divmod(-2**62, -1)', (2**62, 0))
check('divmod(-2**62, 2**62 - 1)', (-2, 2**62 - 2)); check('divmod(2**62 - 1, -2**62)', (-1, -1)); check('divmod(10**18, 7)', (142857142857142857, 1))
check('divmod(True, 2)', (0, 1)); check('divmod(2**70, 3)', (2**70 // 3, 2**70 % 3)); check('divmod(7.5, 2)', (3.0, 1.5)); check('divmod(-7.5, 2)', (-4.0, 0.5))
check('divmod(7, 2.0)', (3.0, 1.0)); check("divmod(_Ord(1), 4)", ('divmod', 4)); check('divmod(5, 1)', (5, 0)); check('divmod(1, 2**62 - 1)', (0, 1))
fails('divmod(1, 0)', ZeroDivisionError, 'integer division or modulo by zero'); fails('divmod(1.0, 0)', ZeroDivisionError, 'float divmod()')
fails("divmod('a', 1)", TypeError, "unsupported operand type(s) for divmod(): 'str' and 'int'"); fails('divmod(1)', TypeError, 'divmod expected 2 arguments, got 1')
`, "round": `
check('round(-0.5, -1)', -0.0); check('round(-2.5, -1)', -0.0); check('round(-25.0, -1)', -20.0); check('round(0.5, -1)', 0.0)
fails('round(1.7e308, -308)', OverflowError, 'rounded value too large to represent')
check('round(5)', 5); check('round(True)', 1); check('round(2**70)', 2**70); check('round(-2**62)', -2**62)
check('round(0.5)', 0); check('round(1.5)', 2); check('round(2.5)', 2); check('round(-0.5)', 0); check('round(-1.5)', -2); check('round(-2.5)', -2); check('round(0.51)', 1)
check('round(0.49999999999999994)', 0); check('round(4503599627370497.0)', 4503599627370497); check('round(1e300)', int(1e300)); check('round(-2.0**62)', -2**62)
check('round(2.0**52 + 0.5)', 2**52); check('round(2.0**51 + 0.5)', 2**51); check('round(2.0**51 + 1.5)', 2**51 + 2); check('round(1e-300)', 0); check('round(-0.7)', -1)
check('round(1234, -2)', 1200); check('round(1250, -2)', 1200); check('round(1350, -2)', 1400); check('round(5, 1)', 5); check('round(5, None)', 5)
check('round(15, -1)', 20); check('round(25, -1)', 20); check('round(-25, -1)', -20); check('round(5, -100)', 0)
check('round(2.675, 2)', 2.67); check('round(1.5, None)', 2); check('round(123.456, -1)', 120.0); check('round(_Ord(1))', ('round', None)); check('round(_Ord(1), 2)', ('round', 2))
check('round(1.5, 0)', 2.0); check('round(0.5, 0)', 0.0)
fails("round(float('nan'))", ValueError, 'cannot convert float NaN to integer'); fails("round(float('inf'))", OverflowError, 'cannot convert float infinity to integer')
fails("round('a')", TypeError, "type str doesn't define __round__ method"); fails("round(1.5, 'a')", TypeError, "'str' object cannot be interpreted as an integer")
fails('round()', TypeError, "round() missing required argument 'number' (pos 1)")
`, "pow": `
check('pow(2, 10)', 1024); check('pow(2, 0)', 1); check('pow(0, 0)', 1); check('pow(-2, 3)', -8); check('pow(-2, 2)', 4); check('pow(2, 62)', 2**62); check('pow(-2, 63)', -2**63)
check('pow(2, 63)', 2**63); check('pow(3, 40)', 12157665459056928801); check('pow(10, 18)', 10**18); check('pow(10, 19)', 10**19); check('pow(-3, 41)', -3**41)
check('pow(2, 200)', 2**200); check('pow(1, 2**62)', 1); check('pow(-1, 2**62 + 1)', -1); check('pow(0, 5)', 0); check('pow(True, True)', 1); check('pow(2, -1)', 0.5)
check('pow(2, 0.5)', 2**0.5); check('pow(2.0, 3)', 8.0); check('pow(2, 3, 5)', 3); check('pow(2, 3, None)', 8); check('pow(3, -1, 7)', 5); check('pow(-3, 2, 7)', 2)
check('pow(2, 10**20, 1000)', 376); check('pow(4, 2, -7)', -5); check('pow(-5, 3)', -125); check('pow(7, 22)', 3909821048582988049); check('pow(7, 23)', 27368747340080916343)
check('pow(2**31, 2)', 2**62); check('pow(2**32, 2)', 2**64); check('pow(-2**31, 3)', -2**93); check('pow(base=2, exp=5)', 32); check('pow(2, 5, mod=7)', 4)
fails('pow(2, 3, 0)', ValueError, 'pow() 3rd argument cannot be 0'); fails('pow(2, 3.0, 5)', TypeError, 'pow() 3rd argument not allowed unless all arguments are integers')
fails('pow(0, -1)', ZeroDivisionError, '0.0 cannot be raised to a negative power'); fails('pow(1)', TypeError, "pow() missing required argument 'exp' (pos 2)")
`} {
		if err := r.Exec("<core-numcore>", numCoreChecks+src); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
