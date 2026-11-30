//go:build (amd64 || arm64) && coreoracle

package runtime

func init() {
	coreSelves["bytes"] = []string{"b''", "b'hello world'", "b'  a b  '", "b'abcabcabc'", "bytes(range(256))", "b'+12'",
		"b'\\xe9\\xff Ab'", "b'Hello World'", "b'\\xc3\\xa9 \\xe2\\x82\\xac \\xf0\\x9f\\x98\\x80'", "b'\\xed\\xa0\\x80'", "b'abc\\xc3'"}
	coreSelves["bytearray"] = []string{"bytearray()", "bytearray(b'hello world')", "bytearray(b'  a b  ')",
		"bytearray(b'abcabcabc')", "bytearray(b'-5')", "bytearray(b'x' * 300)"}
	args := []string{"b''", "b'l'", "b'abc'", "bytearray(b'lo')", "memoryview(b'l')", "108", "0", "300", "-1", "True",
		"None", "'s'", "(b'he', b'x')", "(b'x', 5)", "2**70", "_OracleIndex()", "_OracleBadIndex()", "[65, 66]",
		"[1, 'a']", "20", "[b'a', b'b']", "''", "5", "iter([1, 2])", "__import__('array').array('B', [97])"}
	calls := []string{"b'l', 1, 4", "b'l', None, -2", "b'l', 2**70, -2**70", "b'l', _OracleIndex(), 'x'",
		"b'l', 1, 4, 5", "b'a', -100, 100", "(b'ab', b'c'), 2", "(b'c', b'zz'), None, -1", "b'', 5, 3", "b'', 3, 5",
		"0, 65", "-1, 66", "100, 1", "1, 300", "2, _OracleIndex()", "5, b'*'", "5, b'ab'", "2**70, b'*'", "6, bytearray(b'*')",
		"3, memoryview(b'*')", "7, 5", "12, b'-'", "13, b'-'", "2**31 + 5", "-3, 2**70", "b'l', b'l', 1",
		"b'l', b'LL'", "b'l', b'', 2", "b'', b'-'", "b'', b'-', 3", "b'', b'-', -1", "b'lo', b'x', 0", "b'a', b'b', 2**70",
		"b'l', b'-', None", "memoryview(b'l'), b'-'", "b'', b'-', _OracleIndex()",
		"bytes(range(256)), b'l'", "bytes(range(255))", "bytes(256), b'lo'", "b'x' * 256", "None, b'lo'", "None, 'x'",
		"iter([b'x', b'y'])", "[memoryview(b'a')]", "(1, 2, 3)", "[300]", "range(3)", "[]",
		"b'l', 1", "b'l', -1", "None, 1", "None, 0", "None, -1", "None, None", "b'l', 2**70", "b'o', _OracleIndex()", "b'l', 'x'",
		"bytearray(b'l'), 1", "memoryview(b'l'), 1", "b'ab', 5", "b'abc', 1", "b'bc', 1", "b'c'", "b'wor'", "b' '", "b' ', 2",
		"b'lo wo'", "b'', 5", "5, 1", "b'l', 1, 2", "None, 1, 2", "b'x', None", "(1,), 1", "type('_OracleBytes', (bytes,), {})(b'l'), 1",
		"'utf-8'", "'UTF8'", "'latin-1'", "'ascii'", "'utf-8', 'strict'", "'utf-8', 'replace'", "'ascii', 'ignore'", "'cp1252'", "'utf_16'",
		"'bogus'", "'Utf-8'", "'us-ascii'", "'iso-8859-1'", "'utf-8', 5", "'utf-8', 'bogus'", "'latin1', 'strict'", "'utf-8', 'surrogateescape'",
		"4", "21", "5, None", "5, type('_OracleBytes', (bytes,), {})(b'*')", "5, __import__('array').array('B', [42])", "2**70, 'x'"}
	coreHolderArgs["bytes"] = args
	coreHolderArgs["bytearray"] = args
	coreHolderCalls["bytes"] = calls
	coreHolderCalls["bytearray"] = calls
}
