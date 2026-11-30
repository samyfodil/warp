log = []


class T:
    def __init__(self, name, truth, mode="bool"):
        self.name, self.truth, self.mode = name, truth, mode

    def __bool__(self):
        log.append("bool " + self.name)
        return self.truth

    def __repr__(self):
        return self.name


class L:
    def __init__(self, name, n):
        self.name, self.n = name, n

    def __len__(self):
        log.append("len " + self.name)
        return self.n


class C:
    def __init__(self, name, truth):
        self.name, self.truth = name, truth

    def __lt__(self, o):
        log.append("lt " + self.name)
        return T("cmp" + self.name, self.truth)

    def __eq__(self, o):
        log.append("eq " + self.name)
        return T("eq" + self.name, self.truth)

    __hash__ = None


def flush(tag):
    print(tag, log)
    log.clear()


a, b, c = T("a", True), T("b", False), T("c", True)
la, lb = L("la", 0), L("lb", 3)

for x in (a, b):
    for y in (a, b):
        for z in (a, b, c):
            if x and y and z:
                r = 1
            elif x or y and not z:
                r = 2
            elif not (x or y):
                r = 3
            else:
                r = 4
            flush(("if", x, y, z, r))

            n = 0
            while x and not y and n < 2:
                n += 1
            flush(("while", x, y, n))

            try:
                assert x and y or z, "msg"
                r = "ok"
            except AssertionError as e:
                r = e.args
            flush(("assert", x, y, z, r))
            r = [i for i in range(3) if x or y if not z or i]
            flush(("comp", r))
            r = 1 if x and not y else 2
            flush(("ifexp", r))

if la or lb:
    print("len or")
flush("len")
if not la:
    print("not la")
flush("not len")
if la and lb:
    print("bad")
flush("len and")

for t in (True, False):
    for u in (True, False):
        if C("p", t) < C("q", u) < C("r", True):
            print("chain", t, u)
        flush(("chain", t, u))
        if not (C("p", t) < C("q", u) < C("r", True)):
            print("not chain", t, u)
        flush(("notchain", t, u))
        if C("p", t) == C("q", u) and C("r", t) == 1:
            print("eq and", t, u)
        flush(("eqand", t, u))

x = None
y = 0
for v in (None, 0, 1, "s", [], [1]):
    if v is None or v is not None and not v:
        print("falsy-ish", repr(v))
    if v is not None and v not in (0, "s"):
        print("shown", repr(v))
    if v in (None,) or v not in ([], [1]):
        print("member", repr(v))

if None:
    print("never")
if not None:
    print("always")
if 0 or 1:
    print("lit or")
if 1 and 0:
    print("never")
else:
    print("lit and else")
while 0:
    print("never")
if __debug__:
    print("debug")
if not __debug__:
    print("never")
print(1 if __debug__ else 2)

import sys


def tb(v):
    try:
        if v and v.missing:
            pass
    except AttributeError:
        return sys.exc_info()[2].tb_lineno


def tb2(v):
    try:
        if (v
                and v.missing
                or v):
            pass
    except AttributeError:
        return sys.exc_info()[2].tb_lineno


print(tb(1), tb2(1))


def walrus(v):
    if (w := v) and (z := w + 1):
        return w, z
    return w


print(walrus(0), walrus(3))
if (m := 5) > 3 and m < 10:
    print("walrus", m)
