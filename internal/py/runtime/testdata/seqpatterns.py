# Sequence patterns as compiler_pattern_sequence reads them: MATCH_SEQUENCE's test (the builtin
# sequences, array, collections.abc.Sequence by derivation or registration, not str, bytes or
# bytearray), only wildcards reading no item, a wildcard star subscripting only the items read (a
# billion-item range is not materialized), anything else unpacked; and unpacking that stops one item
# past what it expects.
import array, collections, collections.abc
def m(s):
    match s:
        case []:
            return "empty"
        case [x]:
            return ("one", x)
        case [x, y, *_]:
            return ("2+", x, y)
    return "no"
def m2(s):
    match s:
        case [x, *rest, y]:
            return (x, rest, y)
        case [*_, z]:
            return ("last", z)
    return "no"
for s in [[], [1], (1, 2, 3), range(1 << 30), "ab", b"ab", bytearray(b"ab"), {1: 2}, collections.deque([1, 2, 3]), array.array("i", [4, 5]), memoryview(b"xyz"), {1, 2}, iter([1, 2])]:
    print(type(s).__name__, m(s))
for s in [[1, 2, 3, 4], (1, 2), range(5), collections.deque([7, 8, 9])]:
    print(type(s).__name__, m2(s))
class Seq(collections.abc.Sequence):
    def __init__(self, n): self.n = n; self.got = []
    def __len__(self): return self.n
    def __getitem__(self, i):
        self.got.append(i)
        if i >= self.n: raise IndexError
        return i * 10
s = Seq(5)
print(m(s), s.got)
s = Seq(4)
print(m2(s), sorted(s.got))
class NotSeq:
    def __len__(self): return 2
    def __getitem__(self, i): return i
print(m(NotSeq()))
class Reg:
    def __len__(self): return 1
    def __getitem__(self, i): return "r"
collections.abc.Sequence.register(Reg)
try:
    print(m(Reg()))
except ValueError as e:
    print("Reg", e)
class L(list): pass
print(m(L([9, 8, 7])))
class S(str): pass
print(m(S("ab")))
import itertools
try:
    a, b = itertools.count()
except ValueError as e:
    print("unpack", e)
try:
    a, b = iter([1])
except ValueError as e:
    print("unpack", e)
try:
    a, b = 5
except TypeError as e:
    print("unpack", e)
def m3(s):
    match s:
        case [_, _]:
            return "two wild"
        case [_, *_]:
            return "1+ wild"
    return "no"
class Loud(collections.abc.Sequence):
    def __len__(self): return 3
    def __getitem__(self, i):
        print("getitem", i)
        if i >= 3: raise IndexError
        return i
print(m3(Loud()), m3([1, 2]), m3([]))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
