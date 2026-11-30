# The bytes and bytearray methods jitcore implements, on the arguments that take each one's Go paths
# (coercions, room, raises), with results kept alive across collections.
import array


class Ix:
    def __init__(self, v):
        self.v = v

    def __index__(self):
        return self.v


class Bs(bytes):
    pass


def show(label, f):
    try:
        r = f()
    except Exception as e:
        print(label, type(e).__name__, e)
        return None
    print(label, repr(r))
    return r


keep = []
for mk in (bytes, bytearray):
    for raw in (b"", b"a", b"ab", b"Hello World lo", b"  ab c \t\n", b"\xe9\xffAb"):
        s = mk(raw)
        keep.append(show("center", lambda: s.center(len(raw) + 3, Bs(b"*"))))
        keep.append(show("ljust", lambda: s.ljust(9, memoryview(b"*"))))
        keep.append(show("rjust", lambda: s.rjust(9, None)))
        keep.append(show("zfill", lambda: s.zfill(8)))
        keep.append(show("find", lambda: (s.find(Ix(98)), s.rfind(b"l", Ix(1)), s.count(b"", -3))))
        keep.append(show("index", lambda: s.index(2**70, "x")))
        keep.append(show("affix", lambda: (s.startswith((b"x", memoryview(b"H"))), s.endswith(array.array("B", [10])))))
        keep.append(show("strip", lambda: (s.strip(), s.lstrip(b" H"), s.rstrip(memoryview(b"\n")))))
        keep.append(show("case", lambda: (s.upper(), s.lower(), s.swapcase(), s.capitalize(), s.title())))
        keep.append(show("is", lambda: (s.isalpha(), s.isspace(), s.istitle(), s.isascii(), s.islower())))
        keep.append(show("join", lambda: s.join(iter([b"p", memoryview(b"q"), bytearray(b"r")]))))
        keep.append(show("join int", lambda: s.join(5)))
        keep.append(show("replace", lambda: (s.replace(b"", b"-"), s.replace(b"l", b"LL", Ix(1)))))
        keep.append(show("translate", lambda: s.translate(bytes(range(255, -1, -1)), b"l")))
        keep.append(show("affixes", lambda: (s.removeprefix(b"He"), s.removesuffix(memoryview(b"lo")))))
for raw in (b"", b"abc"):
    x = bytearray(raw)
    for v in (65, Ix(66), 256, "a"):
        show("append", lambda: (x.append(v), x))
    for e in (b"de", [70, Ix(71)], (72,), iter([73]), "", "s", 5, [300], memoryview(b"m"), x):
        show("extend", lambda: (x.extend(e), x))
    show("insert", lambda: (x.insert(-100, 74), x.insert(2**70, 75), x))
    show("pop", lambda: (x.pop(), x.pop(0), x))
    show("remove", lambda: (x.remove(Ix(66)), x))
    show("copy", lambda: (x.copy(), x.reverse(), x))
    m = memoryview(x)
    show("exported", lambda: x.append(1))
    m.release()
    show("clear", lambda: (x.clear(), x))
    keep.append(x)
print(len(keep), sum(len(k) for k in keep if hasattr(k, "__len__")))
