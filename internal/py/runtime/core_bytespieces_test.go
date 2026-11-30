//go:build amd64 || arm64

package runtime

import "testing"

// TestCoreBytesPieces runs the bytes and bytearray methods that build containers (split, rsplit,
// splitlines, partition, rpartition, expandtabs) on values whose answers are stated here, by position
// and by keyword: the keywords not given reach the machine code as unbound arguments (docs/80 §2.3).
func TestCoreBytesPieces(t *testing.T) {
	r, _ := kernelRuntime(t)
	for name, src := range map[string]string{"split": `
check("b'a b  c'.split()", [b'a', b'b', b'c']); check("b'  a b '.split(None, 1)", [b'a', b'b ']); check("b' a b '.rsplit(None, 1)", [b' a', b'b'])
check("b'a,b,,c'.split(b',')", [b'a', b'b', b'', b'c']); check("b'a,b,,c'.rsplit(b',', 2)", [b'a,b', b'', b'c']); check("b'a,b,c'.split(b',', 1)", [b'a', b'b,c'])
check("b'a,b,c'.split(b',', 0)", [b'a,b,c']); check("b'a,b,c'.split(b',', -1)", [b'a', b'b', b'c']); check("b''.split()", []); check("b''.split(b',')", [b''])
check("b'a b c'.split(maxsplit=1)", [b'a', b'b c']); check("b'a b c'.rsplit(maxsplit=1)", [b'a b', b'c']); check("b'a,b,c'.split(sep=b',')", [b'a', b'b', b'c'])
check("b'a,b,c'.split(sep=b',', maxsplit=1)", [b'a', b'b,c']); check("b'a,b,c'.split(b',', maxsplit=1)", [b'a', b'b,c']); check("b'a b'.split(sep=None)", [b'a', b'b'])
check("bytearray(b'a b c').split()", [bytearray(b'a'), bytearray(b'b'), bytearray(b'c')]); check("bytearray(b'a,b').rsplit(b',')", [bytearray(b'a'), bytearray(b'b')])
check("bytearray(b'a b c').split(maxsplit=1)", [bytearray(b'a'), bytearray(b'b c')]); check("bytearray(b',a,').split(b',')", [bytearray(b''), bytearray(b'a'), bytearray(b'')])
check("b'a--b--c'.split(b'--')", [b'a', b'b', b'c']); check("b'abcabc'.rsplit(b'bc', 1)", [b'abca', b'']); check("b'a b'.split(bytearray(b' '))", [b'a', b'b'])
check("b'a b'.split(memoryview(b' '))", [b'a', b'b']); check("b'a\\x0bb\\x0cc\\x1fd'.split()", [b'a', b'b', b'c\x1fd'])
check("(b'x' * 300 + b' ' + b'y').split()", [b'x' * 300, b'y']); check("len(b' '.join([b'ab'] * 1000).split())", 1000); check("len(bytearray(b' '.join([b'ab'] * 3000)).split())", 3000)
check("set(map(type, bytearray(b' '.join([b'ab'] * 3000)).split()))", {bytearray}); check("set(map(type, bytearray(b' '.join([b'ab'] * 100)).split()))", {bytearray}); check("bytearray(b'a b').split()[0].append(99) is None", True)
check("type(b'a b'.split()[0])", bytes); check("type(bytearray(b'a b').split()[0])", bytearray)
fails("b'a b'.split(b'')", ValueError, 'empty separator'); fails("b'a b'.split('a')", TypeError, "a bytes-like object is required, not 'str'")
fails("b'a b'.split(1)", TypeError, "a bytes-like object is required, not 'int'"); fails("b'a b'.split(None, 'x')", TypeError, "'str' object cannot be interpreted as an integer")
fails("b'a b'.split(None, None)", TypeError, "'NoneType' object cannot be interpreted as an integer"); fails("b'a b'.split(None, 2**70)", OverflowError, 'Python int too large to convert to C ssize_t')
fails("b'a b'.split(b' ', 1, 2)", TypeError, 'split() takes at most 2 arguments (3 given)'); fails("b'a b'.split(x=1)", TypeError, "'x' is an invalid keyword argument for split()")
fails("b'a b'.split(b' ', sep=b' ')", TypeError, "argument for split() given by name ('sep') and position (1)")
`, "lines": `
check("b'a\\nb\\r\\nc\\rd'.splitlines()", [b'a', b'b', b'c', b'd']); check("b'a\\nb\\r\\nc\\rd\\n'.splitlines(True)", [b'a\n', b'b\r\n', b'c\r', b'd\n'])
check("b'a\\nb'.splitlines(keepends=True)", [b'a\n', b'b']); check("b''.splitlines()", []); check("b'\\n\\n'.splitlines()", [b'', b'']); check("b'\\r\\n'.splitlines(1)", [b'\r\n'])
check("b'a\\x0bb\\x0c\\x1c'.splitlines()", [b'a\x0bb\x0c\x1c']); check("b'a\\n'.splitlines(None)", [b'a']); check("b'a\\n'.splitlines([1])", [b'a\n'])
check("b'a\\n'.splitlines(2**70)", [b'a\n']); check("b'a\\n'.splitlines(0.0)", [b'a']); check("b'a\\n'.splitlines('')", [b'a']); check("b'a\\n'.splitlines(2.5)", [b'a\n'])
check("bytearray(b'a\\nb').splitlines()", [bytearray(b'a'), bytearray(b'b')]); check("bytearray(b'a\\nb').splitlines(True)", [bytearray(b'a\n'), bytearray(b'b')])
fails("b'a'.splitlines(1, 2)", TypeError, 'splitlines() takes at most 1 argument (2 given)'); fails("b'a'.splitlines(x=1)", TypeError, "'x' is an invalid keyword argument for splitlines()")
`, "partition": `
check("b'a,b,c'.partition(b',')", (b'a', b',', b'b,c')); check("b'a,b,c'.rpartition(b',')", (b'a,b', b',', b'c')); check("b'abc'.partition(b'x')", (b'abc', b'', b''))
check("b'abc'.rpartition(b'x')", (b'', b'', b'abc')); check("b'abc'.partition(b'abc')", (b'', b'abc', b'')); check("b'abc'.partition(b'a')", (b'', b'a', b'bc'))
check("b'abc'.rpartition(b'c')", (b'ab', b'c', b'')); check("b''.partition(b'x')", (b'', b'', b'')); check("b'abc'.partition(bytearray(b'b'))", (b'a', bytearray(b'b'), b'c'))
check("b'abc'.partition(memoryview(b'b'))[1].tobytes()", b'b'); check("bytearray(b'a,b').partition(b',')", (bytearray(b'a'), bytearray(b','), bytearray(b'b')))
check("bytearray(b'abc').rpartition(b'x')", (bytearray(b''), bytearray(b''), bytearray(b'abc'))); check("bytearray(b'abc').partition(b'x')", (bytearray(b'abc'), bytearray(), bytearray()))
sep = bytes(b'b')
check("b'abc'.partition(sep)[1] is sep", True); check("type(b'abc'.partition(sep)[0])", bytes); a = bytearray(b'abc'); check("a.partition(b'x')[0] is a", False)
class _B(bytes): pass
check("type(_B(b'abc').partition(b'x')[0])", _B); check("_B(b'abc').partition(_B(b'b'))", (b'a', _B(b'b'), b'c')); check("type(b'abc'.partition(_B(b'b'))[1])", _B)
fails("b'abc'.partition(b'')", ValueError, 'empty separator'); fails("b'abc'.partition('a')", TypeError, "a bytes-like object is required, not 'str'")
fails("b'abc'.partition()", TypeError, 'bytes.partition() takes exactly one argument (0 given)'); fails("b'abc'.rpartition(b'a', b'b')", TypeError, 'bytes.rpartition() takes exactly one argument (2 given)')
`, "tabs": `
check("b'a\\tb'.expandtabs()", b'a       b'); check("b'a\\tb'.expandtabs(4)", b'a   b'); check("b'ab\\tc\\td'.expandtabs(2)", b'ab  c d'); check("b'a\\tb'.expandtabs(tabsize=3)", b'a  b')
check("b'a\\n\\tb\\r\\tc'.expandtabs(4)", b'a\n    b\r    c'); check("b'a\\tb'.expandtabs(0)", b'ab'); check("b'a\\tb'.expandtabs(-1)", b'ab'); check("b'\\t'.expandtabs(1)", b' ')
check("b'abc\\t\\td'.expandtabs(4)", b'abc' + b' ' * 5 + b'd'); check("b''.expandtabs()", b''); check("b'abc'.expandtabs()", b'abc'); check("b'\\t\\t'.expandtabs(3)", b'      '); check("bytearray(b'a\\tb').expandtabs(4)", bytearray(b'a   b'))
check("b'12345678\\t1'.expandtabs()", b'12345678        1'); check("b'a\\tb'.expandtabs(True)", b'a b'); check("b'a\\tb'.expandtabs(10**6)[:3] + b'a\\tb'.expandtabs(10**6)[-1:]", b'a  b')
fails("b'a'.expandtabs(2**31)", OverflowError, 'Python int too large to convert to C int'); fails("b'a'.expandtabs(2**70)", OverflowError, 'Python int too large to convert to C int')
fails("b'a'.expandtabs('x')", TypeError, "'str' object cannot be interpreted as an integer"); fails("b'a'.expandtabs(1, 2)", TypeError, 'expandtabs() takes at most 1 argument (2 given)')
fails("b'a'.expandtabs(x=1)", TypeError, "'x' is an invalid keyword argument for expandtabs()")
`, "decode": `
check("b'abc'.decode()", 'abc'); check("b''.decode()", ''); check("b'\\xc3\\xa9\\xe2\\x82\\xac\\xf0\\x9f\\x98\\x80'.decode()", '\u00e9\u20ac\U0001f600')
check("len(b'\\xc3\\xa9\\xe2\\x82\\xac\\xf0\\x9f\\x98\\x80'.decode())", 3); check("b'\\xc3\\xa9'.decode().isascii()", False); check("b'abc'.decode().isascii()", True)
check("b'caf\\xe9'.decode('latin-1')", 'caf\u00e9'); check("len(b'\\xe9\\xff'.decode('latin1'))", 2); check("b'abc'.decode('ascii')", 'abc'); check("bytes(range(256)).decode('latin-1')", ''.join(map(chr, range(256))))
check("b'\\xc3\\xa9'.decode('UTF-8')", '\u00e9'); check("b'\\xc3\\xa9'.decode('utf8')", '\u00e9'); check("b'\\xc3\\xa9'.decode('Utf-8')", '\u00e9'); check("b'\\xc3\\xa9'.decode('U8')", '\u00e9')
check("b'\\x80'.decode('cp1252')", '\u20ac'); check("b'\\xff\\xfea\\x00'.decode('utf-16')", 'a'); check("b'a\\xffb'.decode('utf-8', 'replace')", 'a\ufffdb'); check("b'a\\xffb'.decode('utf-8', 'ignore')", 'ab')
check("b'a\\xffb'.decode(errors='replace')", 'a\ufffdb'); check("b'a\\xe9'.decode(encoding='ascii', errors='ignore')", 'a'); check("b'\\xc3\\xa9'.decode(encoding='latin-1')", '\u00c3\u00a9')
check("b'a\\xffb'.decode('utf-8', errors='surrogateescape')", 'a\udcffb'); check("b'ab'.decode('utf-8', 'strict')", 'ab'); check("b'ab'.decode(errors='strict')", 'ab')
check("bytearray(b'\\xc3\\xa9').decode()", '\u00e9'); check("bytearray(b'ab').decode('ascii')", 'ab'); check("bytes(300).decode()", '\x00' * 300); check("(b'\\xc3\\xa9' * 1000).decode() == '\u00e9' * 1000", True)
check("b'\\xc3\\xa9'.decode('utf-8').encode('utf-8')", b'\xc3\xa9'); check("b'\\xc3\\xa9'.decode('utf-8') == 'e\u0301'", False); check("b'ab'.decode('utf-8') is not None", True)
fails("b'a\\xffb'.decode()", UnicodeDecodeError, "'utf-8' codec can't decode byte 0xff in position 1: invalid start byte")
fails("b'\\xc0\\x80'.decode()", UnicodeDecodeError, "'utf-8' codec can't decode byte 0xc0 in position 0: invalid start byte")
fails("b'\\xed\\xa0\\x80'.decode()", UnicodeDecodeError, "'utf-8' codec can't decode byte 0xed in position 0: invalid continuation byte")
fails("b'abc\\xc3'.decode()", UnicodeDecodeError, "'utf-8' codec can't decode byte 0xc3 in position 3: unexpected end of data")
fails("b'\\xf4\\x90\\x80\\x80'.decode()", UnicodeDecodeError, "'utf-8' codec can't decode byte 0xf4 in position 0: invalid continuation byte")
fails("b'\\xe0\\x80\\x80'.decode()", UnicodeDecodeError, "'utf-8' codec can't decode byte 0xe0 in position 0: invalid continuation byte")
fails("b'\\xc3\\x28'.decode()", UnicodeDecodeError, "'utf-8' codec can't decode byte 0xc3 in position 0: invalid continuation byte")
fails("b'a\\xe9'.decode('ascii')", UnicodeDecodeError, "'ascii' codec can't decode byte 0xe9 in position 1: ordinal not in range(128)")
fails("b'ab'.decode(5)", TypeError, "decode() argument 'encoding' must be str, not int"); fails("b'ab'.decode('utf-8', 5)", TypeError, "decode() argument 'errors' must be str, not int")
fails("b'ab'.decode('bogus')", LookupError, 'unknown encoding: bogus'); fails("b'ab'.decode('utf-8', 'strict', 1)", TypeError, 'decode() takes at most 2 arguments (3 given)')
fails("b'ab'.decode(x=1)", TypeError, "'x' is an invalid keyword argument for decode()")
`} {
		if err := r.Exec("<core-bytespieces>", numCoreChecks+src); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
