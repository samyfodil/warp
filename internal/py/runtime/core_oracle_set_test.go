//go:build (amd64 || arm64) && coreoracle

package runtime

func init() {
	coreSelves["set"] = []string{
		"set()", "{1}", "{1, 'a', None, (1, 2), 2.5, 2**70, b'x'}",
		"{_H(0), _H(3), 1, _H(1)}", "{_BadEq(), 2}",
		"set(range(5))", "set(range(6))", "set(range(100))",
		"(lambda s: (s.discard(1), s.discard(3), s)[2])(set(range(5)))",
		"(lambda s: ([s.add(i) for i in range(5, 40)], [s.discard(i) for i in range(0, 40, 2)], s)[2])(set(range(5)))",
		"{float('nan'), 1.0, 'é', 'a' * 40, ('a', (1, 2))}",
		"{_SameHash(), 1, 2}",
		"{0.0, -1.5, 1e300, 5e-324, float('inf'), float('-inf'), 3.0, 2.0**-1074 * 3}",
	}
	// A set orders objects hashed by address by where they are: two runs differ.
	for _, a := range coreArgs {
		if a != "_OracleIndex()" && a != "_OracleBadIndex()" {
			coreHolderArgs["set"] = append(coreHolderArgs["set"], a)
		}
	}
	coreHolderCalls["set"] = append(coreHolderCalls["set"], "_H(3)", "_H(6)", "_H(1), 'dflt'", "_BadHash()", "_BadEq()",
		"1.0", "float('nan')", "'a' * 40", "'é'", "(1, 2)", "(1, (2, 3))", "[1]", "2**70", "'a', 1", "type('S', (str,), {})('a')",
		"True", "None", "('a', (1, 2))", "_SameHash()", "7", "40", "99",
		"-0.0", "-1.5", "1e300", "5e-324", "float('-inf')", "3", "-3.0", "1e-310")
}
