# Exact counts where an instruction's result dies at once (an expression statement, a name written
# again before any read): each loop runs 100 times, so a template that counts its result one
# reference too many or too few shows as a count 100 off. The baseline tier's templates once leaked
# one reference per GETITEM whose result died at once (and a later collection of the pylink branch
# found a mark bit that started no cell in test_set).
import sys


class O:
    pass


a, b = O(), O()


def rc(*objs):
    return tuple(sys.getrefcount(o) for o in objs)


def getitem_statement(lst, t):
    for _ in range(100):
        lst[0]
        t[1]
    return rc(lst[0], t[1])


def getitem_overwritten(lst):
    for _ in range(100):
        x = lst[0]
        x = lst[1]
    return rc(lst[0], lst[1])


def getitem_chain(d):
    for _ in range(100):
        y = d[0][0]
    return rc(d[0][0])


def move_and_const(o):
    for _ in range(100):
        x = o
        y = x
        x = None
        z = 5
    return rc(o)


def unpack(t):
    for _ in range(100):
        p, q = t
        p, q = q, p
    return rc(*t)


def iterate(lst):
    for _ in range(100):
        for x in lst:
            pass
        for x in reversed(lst):
            x
    return rc(*lst)


def attr(o):
    for _ in range(100):
        o.v
        w = o.v
    return rc(o.v)


def compare(x, y):
    for _ in range(100):
        x is y
        r = x is not y
        x == y
    return rc(x, y)


def append(o):
    out = []
    for _ in range(100):
        out.append(o)
    out.clear()
    return rc(o)


o = O()
o.v = O()
cases = [(getitem_statement, [a, b], (a, b)), (getitem_overwritten, [a, b]), (getitem_chain, [[a]]),
         (move_and_const, o), (unpack, (a, b)), (iterate, [a, b]), (attr, o), (compare, a, b), (append, o)]
prev = None
for i in range(4):
    cur = [f(*args) for f, *args in cases]
    if prev:
        print([tuple(n - m for n, m in zip(c, p)) for c, p in zip(cur, prev)])
    prev = cur
