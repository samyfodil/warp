//go:build (amd64 || arm64) && coreoracle

package runtime

func init() {
	coreOraclePreludeExtra += `
class _H:
    def __init__(self, n): self.n = n
    def __hash__(self): return self.n % 3
    def __eq__(self, o): return isinstance(o, _H) and o.n == self.n
    def __repr__(self): return '_H(%d)' % self.n
class _BadHash:
    def __hash__(self): raise ValueError('hash')
class _BadEq:
    def __hash__(self): return 1
    def __eq__(self, o): raise ValueError('eq')
    def __repr__(self): return '_BadEq()'
class _SameHash:
    def __hash__(self): return 1
    def __repr__(self): return '_SameHash()'
`
	coreSelves["dict"] = []string{
		"{}", "{1: 2}",
		"{'a': 1, 'abc': 2, None: 3, (1, 2): 4, 2.5: 5, 2**70: 6, b'x': 7}",
		"{_H(0): 'a', _H(3): 'b', 1: 'c', _H(1): 'd'}",
		"{_BadEq(): 1, 2: 2}",
		"dict.fromkeys(range(8))",
		"dict.fromkeys(range(100))",
		"{float('nan'): 1, 1.0: 2, 'é': 3, 'a' * 40: 4, ('a', (1, 2)): 5}",
		"(lambda o: (setattr(o, 'x', 1), o.__dict__)[1])(type('C', (), {})())",
		"{0.0: 'z', -1.5: 'w', 1e300: 'b', 5e-324: 's', float('inf'): 'i', float('-inf'): 'j', 3.0: 't', 2.0**-1074 * 3: 'm'}",
	}
	coreHolderCalls["dict"] = append(coreHolderCalls["dict"], "_H(3)", "_H(6)", "_H(1), 'dflt'", "_H(4), 'z'",
		"_BadHash()", "_BadEq()", "_BadEq(), 1", "1.0", "1.0, 5", "float('nan')", "'a' * 40", "'é'", "'é', 0",
		"(1, 2)", "(1, (2, 3))", "((1, 2), 3), 4", "[1], 2", "2**70, 'x'", "'a', 1, 2", "'a', 1, 2, 3",
		"type('S', (str,), {})('a')", "True", "None, 7", "('a', (1, 2))", "_SameHash(), 1", "'x', 9",
		"-0.0", "-1.5, 0", "1e300", "5e-324", "float('-inf')", "3", "-3.0", "1e-310")
}
