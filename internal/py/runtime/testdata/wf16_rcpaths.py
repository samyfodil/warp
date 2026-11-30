# The reference counts a call and a return in machine code keep: a callee's locals let go at its
# return (the last reference of one runs __del__ there), a temporary self that dies with its method's
# frame, a result that replaces a local, a closure's running function, and a method's self moved into
# the callee's frame.
import sys

log = []


class D:
    def __init__(self, name):
        self.name = name

    def __del__(self):
        log.append("del " + self.name)

    def get(self):
        return self.name

    def keep(self, other):
        return other


def local_dies(n):
    d = D("local%d" % n)
    log.append("in " + d.name)
    return n


def returns_fresh(n):
    tmp = D("tmp%d" % n)
    out = D("out%d" % n)
    return out


def same_twice(x):
    y = x
    z = x
    return y


def outer(k):
    def inner(v):
        return v + k
    return inner


for i in range(70):
    log.clear()
    local_dies(i)
    r = returns_fresh(i)
    r2 = D("self%d" % i).get()
    o = D("keep%d" % i)
    o = o.keep(o)
    if i == 69:
        print(log)
        print(r.name, r2, o.name)
    del r, o

x = D("shared")
base = sys.getrefcount(x)
for i in range(100):
    y = same_twice(x)
print(sys.getrefcount(x) - base, y.name)
del y

f = outer(5)
base = sys.getrefcount(f)
t = 0
for i in range(100):
    t += f(i)
print(t, sys.getrefcount(f) - base)

lst = [D("e0"), D("e1"), D("e2")]
for i in range(80):
    v = lst[i % 3].keep(lst[(i + 1) % 3])
print(v.name, sys.getrefcount(lst[0]), sys.getrefcount(lst[1]), sys.getrefcount(lst[2]))
log.clear()
del v, lst
print(sorted(log))


def drop(a, b):
    return a


def pick(a, b, c):
    return b


def run_drop(i):
    z = i
    drop(z, D("arg%d" % i))
    s = z + 1
    s = s + 2
    s = s + 3
    s = s + 4
    w = pick(D("p%d" % i), D("q%d" % i), None)
    s = s + 5
    s = s + 6
    s = s + 7
    s = s + 8
    return w, s


for i in range(70):
    log.clear()
    w, s = run_drop(i)
    log.append("got " + w.name)
    w = None
    if i == 69:
        print(log, s)
