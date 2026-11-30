//go:build (amd64 || arm64) && coreoracle

package runtime

func init() {
	coreSelves["int"] = []string{"0", "1", "-1", "True", "False", "7", "-100", "2**62-1", "-2**62", "2**62", "-2**62-1", "2**63",
		"-2**63", "2**64-1", "2**64", "2**70", "-2**70", "(1<<200)+12345", "-(1<<200)", "(1<<64)", "255**9", "-(255**9)"}
	coreSelves["float"] = []string{"0.0", "-0.0", "1.0", "1.5", "-2.5", "1e300", "5e-324", "-5e-324", "float('inf')", "-float('inf')",
		"float('nan')", "2.0**52", "2.0**53+2", "2.0**62", "0.1", "-2.0**100", "-1e300", "-2.0**63", "-2.0**62", "4503599627370495.5", "-3.0", "2.0**-1022", "2.0**-1074", "1.7976931348623157e308"}
	coreHolderArgs["int"] = []string{"0", "1", "'a'", "None"}
	coreHolderArgs["float"] = []string{"0", "1", "'a'", "None"}
	coreHolderArgs["builtins"] = append(append([]string{}, coreArgs...), "'é'", "'€'", "'😀'", "'\\ud800'", "'\\udfff'", "'ab€'", "b'a'", "b'ab'", "b''", "b'\\x80'", "b'\\xff'", "b'\\xc3'", "b'\\xe2'", "b'\\xf0'",
		"bytearray(b'a')", "bytearray(b'\\xc3')", "bytearray(b'\\xff')", "bytearray()", "bytearray(b'xy')", "0x10ffff", "0x110000", "0xd7ff", "0xd800", "0xe000", "127", "128", "255", "2047",
		"2048", "65535", "65536", "2**31", "2**31-1", "-2**31", "-2**31-1", "2**32", "-2**70", "(1<<200)+12345", "-(1<<200)", "2**64-1", "2**64", "255**9", "-255", "256", "4095", "4096", "8", "2**24", "2**24-1", "-2**62", "2**62-1", "(1<<23)+1", "(1<<24)+1", "(1<<48)", "(1<<48)-1", "_OracleStrSub('é')", "_OracleStrSub('abc')",
		"_OracleBytesSub(b'a')", "_OracleBytesSub(b'ab')", "_OracleBytearraySub(b'z')", "_OracleBytearraySub()")
	coreSkipPairs[[2]string{"builtins", "pow"}] = []string{"2**70", "2**62", "2**63", "2**64", "2**31", "2**32", "2**24", "<<", "255**9", "e300", "e20", "e308", "-2**62"}
	coreHolderArgs["builtins"] = append(coreHolderArgs["builtins"], "[3, 1, 2]", "(1.5, -0.0, 0.0)", "[1, 2.5, 'a']", "[[1], [0]]",
		"[2**62-1, 1]", "[-2**62, -1]", "['b', 'a']", "iter([3, 1, 2])", "float('nan')", "float('inf')", "-0.0", "0.5", "1.5", "2.5",
		"-2.5", "1e300", "-1e300", "10", "-10", "3", "-3", "62", "63", "64", "[1.5, 2.5]", "[0.1] * 10", "_OracleOrd(1)", "_OracleOrd(2)",
		"[_OracleOrd(3), _OracleOrd(1)]", "[2, _OracleOrd(1)]", "(2**62-1, -2**62)", "[True, False]", "{3: 1, 1: 2}", "range(4)",
		"[1, 2**70]", "[2**70, 1]", "[float('nan'), 1.0]", "[1.0, float('nan')]", "[1, 1.5, 2**62]", "'abc'", "b'ab'",
		"[1e100, 1.0, -1e100]", "[0.1, 0.2, 2**62, 0.3]", "[0.1, 0.7, 2**70, 0.3]", "[1e308, 1e308, 1.0]", "[0.1, True, 0.2, -3]",
		"[-0.0, -0.0]", "[float('inf'), -float('inf')]", "[3, 0.1, 0.2, 'a']", "[1e-16, 1.0, 2**62, -2**62]")
	coreHolderCalls["builtins"] = append(coreHolderCalls["builtins"], "7, 3, 5", "2, 10, 1000", "2, -1, 5", "3, 4, 0", "3, 4, None",
		"2**70, 5, 7", "3, 2.5, 5", "1, 2, 3, 4", "5, 2, 9, 1", "5, 2.5, 9, 1", "3, 1.0, 2", "1.0, 3, 2", "'b', 'a', 'c'",
		"[1], [0]", "[1, 2], [1, 3]", "_OracleOrd(1), _OracleOrd(2), _OracleOrd(0)", "[1, 2, 3], 10", "[1, 2, 3], 1.5", "[0.1] * 10, 0.5",
		"[], 1.5", "[1.5, 1.5], 1", "(1, 2), 2**62-1", "[2**62-1, 1], -5", "[-2**62, -1], -1", "123456, -2", "2.675, 2", "2.5, None",
		"-0.5", "1e20", "1e20, -3", "5, 0", "1e308, 5", "-7, 2", "7, -2", "-7, -2", "-2**62, -1", "2**62-1, -1", "-2**62, 1", "2**62-1, 2**62-1",
		"-2**62, 2**62-1", "0, 5", "5, 7", "1.5, 0.5", "-1.5, 2", "1.5, 0", "5, 1.5", "[1e100, 1.0, -1e100], -0.0",
		"[0.1, 0.2, 2**62], 1e-17", "[1, 2], -0.0")
	coreOraclePreludeExtra += `
class _OracleOrd:
    def __init__(self, n): self.n = n
    def __lt__(self, o): return self.n < getattr(o, 'n', o)
    def __gt__(self, o): return self.n > getattr(o, 'n', o)
    def __abs__(self): return -self.n
    def __round__(self, nd=None): return self.n
    def __divmod__(self, o): return (self.n, o)
    def __add__(self, o): return self.n + getattr(o, 'n', o)
    def __radd__(self, o): return getattr(o, 'n', o) + self.n
    def __index__(self): return self.n
    def __repr__(self): return '_OracleOrd(%d)' % self.n
class _OracleStrSub(str): pass
class _OracleBytesSub(bytes): pass
class _OracleBytearraySub(bytearray): pass
`
}
