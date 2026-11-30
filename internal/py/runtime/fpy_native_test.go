package runtime

import (
	"testing"
)

// fpyProgram runs each of the fpy kernels in a loop; fpyExpected is what CPython 3.12.3 prints for it.
const fpyProgram = `
import operator
acc = []
def f(i):
    l = [0, i % 3, '', None]
    t = (1, 2, i)
    s = {i % 5, 70 + i % 3}
    r = {7, 8, 70, i % 4}
    d = {'a': i, 'b': i + 1, 'c': [i]}
    r1 = (any(l), all(l), any(t), all(t), any([]), all([]), operator.truth(l), operator.not_(t), operator.truth(''), operator.not_(None))
    r2 = (s.isdisjoint(r), s.issubset(r), r.issuperset(s), frozenset(s).issubset(r), s.isdisjoint({100}))
    k = d.popitem()
    r3 = (k, d)
    r4 = (bytes([i % 256, 255, 0]).hex(), bytearray(b'ab').hex(), (i).to_bytes(4, 'big'), (i).to_bytes(3, 'little'))
    r5 = (operator.getitem(l, -1), operator.getitem(t, i % 3), operator.eq(i, 5), operator.ne(i, 5), operator.lt(i, 5), operator.le(i, 5), operator.gt(i, 5), operator.ge(i, 5))
    c = set(s)
    c.add(99)
    c.clear()
    r6 = (sorted(c), len(c))
    return (r1, r2, r3, r4, r5, r6)
for i in range(400):
    acc.append(f(i))
for i in (0, 5, 7, 399):
    print(acc[i])
print(len(acc), sum(1 for x in acc if x[1][0]), sum(1 for x in acc if x[0][0]))
`

const fpyExpected = `((False, False, True, False, False, True, True, False, False, True), (False, True, True, True, True), (('c', [0]), {'a': 0, 'b': 1}), ('00ff00', '6162', b'\x00\x00\x00\x00', b'\x00\x00\x00'), (None, 1, False, True, True, True, False, False), ([], 0))
((True, False, True, True, False, True, True, False, False, True), (True, False, False, False, True), (('c', [5]), {'a': 5, 'b': 6}), ('05ff00', '6162', b'\x00\x00\x00\x05', b'\x05\x00\x00'), (None, 5, True, False, False, True, False, True), ([], 0))
((True, False, True, True, False, True, True, False, False, True), (True, False, False, False, True), (('c', [7]), {'a': 7, 'b': 8}), ('07ff00', '6162', b'\x00\x00\x00\x07', b'\x07\x00\x00'), (None, 2, False, True, False, False, True, True), ([], 0))
((False, False, True, True, False, True, True, False, False, True), (False, False, False, False, True), (('c', [399]), {'a': 399, 'b': 400}), ('8fff00', '6162', b'\x00\x00\x01\x8f', b'\x8f\x01\x00'), (None, 1, False, True, False, False, True, True), ([], 0))
400 213 266
`

// TestNativeFpyKernels runs the kernels from machine-code call sites (eagerly linked) and in the
// interpreter, checks both print what CPython prints and that every kernel answered calls from
// machine code.
func TestNativeFpyKernels(t *testing.T) {
	got, hits, _ := sameAsInterpreter(t, fpyProgram)
	if got != fpyExpected {
		t.Fatalf("got:\n%s\nwant:\n%s", got, fpyExpected)
	}
	for _, name := range []string{"builtins.any", "builtins.all", "set.isdisjoint", "set.issubset", "set.issuperset", "frozenset.issubset",
		"dict.popitem", "bytes.hex", "bytearray.hex", "int.to_bytes", "set.clear", "_operator.truth", "_operator.not_", "_operator.getitem",
		"_operator.eq", "_operator.ne", "_operator.lt", "_operator.le", "_operator.gt", "_operator.ge"} {
		if hits[name] == 0 {
			t.Errorf("%s: no call answered in machine code (%v)", name, hits)
		}
	}
}
