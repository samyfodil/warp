# Appending stores around the boundary where an instance's attributes leave the inline block for an
# extension cell: classes with 3..24 attributes filled by straight-line stores, one appending site that
# meets every layout, reads of every attribute, deletes, finalizers of values in the extension,
# overwrites, and objects that grow while others share their layout.
import gc

log = []


class Tok:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append(self.n)


class P:
    pass

def fill3(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    return o

def fill4(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    return o

def fill5(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    return o

def fill6(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    return o

def fill7(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    return o

def fill8(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    return o

def fill9(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    return o

def fill10(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    o.a9 = 9
    return o

def fill11(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    o.a9 = 9
    o.a10 = 10
    return o

def fill12(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    o.a9 = 9
    o.a10 = 10
    o.a11 = 11
    return o

def fill16(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    o.a9 = 9
    o.a10 = 10
    o.a11 = 11
    o.a12 = 12
    o.a13 = 13
    o.a14 = 14
    o.a15 = 15
    return o

def fill17(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    o.a9 = 9
    o.a10 = 10
    o.a11 = 11
    o.a12 = 12
    o.a13 = 13
    o.a14 = 14
    o.a15 = 15
    o.a16 = 16
    return o

def fill18(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    o.a9 = 9
    o.a10 = 10
    o.a11 = 11
    o.a12 = 12
    o.a13 = 13
    o.a14 = 14
    o.a15 = 15
    o.a16 = 16
    o.a17 = 17
    return o

def fill24(o):
    o.a0 = 0
    o.a1 = 1
    o.a2 = 2
    o.a3 = 3
    o.a4 = 4
    o.a5 = 5
    o.a6 = 6
    o.a7 = 7
    o.a8 = 8
    o.a9 = 9
    o.a10 = 10
    o.a11 = 11
    o.a12 = 12
    o.a13 = 13
    o.a14 = 14
    o.a15 = 15
    o.a16 = 16
    o.a17 = 17
    o.a18 = 18
    o.a19 = 19
    o.a20 = 20
    o.a21 = 21
    o.a22 = 22
    o.a23 = 23
    return o

FILLS = [fill3, fill4, fill5, fill6, fill7, fill8, fill9, fill10, fill11, fill12, fill16, fill17, fill18, fill24]


def tail(o, v):
    o.tail = v
    return o


def tail2(o, v):
    o.tail2 = v
    o.tail3 = v
    return o


def reads(o):
    return sum(getattr(o, n) for n in o.__dict__ if n.startswith("a"))


objs = []
for rep in range(40):
    for f in FILLS:
        o = f(P())
        tail(o, rep)
        objs.append(o)
print(len(objs), sum(len(o.__dict__) for o in objs), sum(reads(o) for o in objs), sum(o.tail for o in objs))
for o in objs:
    tail2(o, 5)
print(sum(len(o.__dict__) for o in objs), list(objs[7].__dict__)[-4:], list(objs[len(FILLS) * 3 + 6].__dict__)[-4:])
print([len(set(map(lambda o: tuple(o.__dict__), objs[i::len(FILLS)]))) for i in range(len(FILLS))])

# the same site overwriting and appending alternately
def upd(o, i):
    o.tail = i
    o.extra = i
    return o


for _ in range(5):
    for o in objs[::3]:
        upd(o, 1)
print(sum(o.tail + o.extra for o in objs[::3]), sum(len(o.__dict__) for o in objs))

# values with finalizers stored into inline and extension slots die at overwrite and delete
def toks(f):
    o = f(P())
    o.t1 = Tok("t1")
    o.t2 = Tok("t2")
    o.t3 = Tok("t3")
    return o


for f in FILLS:
    log.clear()
    o = toks(f)
    o.t1 = None
    o.t2 = 0
    del o.t3
    print(f.__name__, log, end=" | ")
    del o
    print(log)
log.clear()

# objects grow while others of the same shape stay: no sharing of the new attribute
a, b = fill8(P()), fill8(P())
for i in range(300):
    tail(a, i)
print("tail" in b.__dict__, "tail" in a.__dict__, len(a.__dict__), len(b.__dict__))
fill8(b)
tail(b, "b")
print(a.tail, b.tail, list(a.__dict__) == list(b.__dict__))

# a thousand objects that grow past the block together, then are collected
big = [fill6(P()) for _ in range(1000)]
for o in big:
    tail(o, 1)
    tail2(o, 2)
    upd(o, 3)
gc.collect()
del big[::2]
gc.collect()
print(len(big), sum(o.tail + o.tail2 + o.extra for o in big), len(big[10].__dict__))

# attribute names that are not identifiers, numbers as names, and a long name, at the boundary
o = fill6(P())
for name in ("1", "a-b", "", "x" * 300, "é", "__dict__x"):
    setattr(o, name, name)
print(len(o.__dict__), o.__dict__["1"], o.__dict__["x" * 300] == "x" * 300, "é" in o.__dict__)
