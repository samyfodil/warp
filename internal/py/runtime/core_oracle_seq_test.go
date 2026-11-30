//go:build (amd64 || arm64) && coreoracle

package runtime

func init() {
	coreSelves["tuple"] = []string{"()", "(1, 2, 1)", "(None, 'a', 'a', 1.0, True)", "tuple(range(40))", "(2**70, [1], (1, 2))"}
	coreSelves["list"] = append(coreSelves["list"], "[1, 1.0, True, 'a', 'a', 2**70, float('nan')]")
	eq := []string{
		"type('E', (), {'__eq__': lambda s, o: True})()",
		"type('R', (), {'__eq__': lambda s, o: 1 / 0})()",
		"type('T', (), {'__eq__': lambda s, o: [o]})()",
		"type('S', (str,), {})('a')",
		"'a' * 3", "1.0", "float('nan')", "2**70",
	}
	calls := append([]string{}, eq...)
	for _, c := range []string{"1, 0, 2", "1, -2**70, 2**70", "1, None", "1, 0, None", "1, _OracleIndex(), 7",
		"1, 1, -1", "'a', -3, -1", "None, 0, 0", "1, 2, 1", "1, 'x'", "1, 0, 2, 3"} {
		calls = append(calls, c)
	}
	for _, h := range []string{"list", "tuple"} {
		coreHolderCalls[h] = append(coreHolderCalls[h], calls...)
	}
}
