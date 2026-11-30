# Objects a builtin or a runtime table names without counting them: each must stay alive, or be
# forgotten, before its cell is given to the next object (instances are freed at count zero).
import weakref


class C:
    def __bytes__(self):
        return b"bytes"


# A basic proxy that died is not found again: weakref.proxy makes a new one.
instance = C()
print("__bytes__" in dir(weakref.proxy(instance)))
filler = [C() for _ in range(50)]
print(bytes(weakref.proxy(instance)))
p = weakref.proxy(instance)
print(weakref.getweakrefcount(instance), weakref.getweakrefs(instance)[0] is p)
del p
r = weakref.ref(instance)
del r
print(weakref.ref(instance)() is instance, weakref.getweakrefcount(instance))


# An __eq__ that empties the other operand while symmetric_difference_update walks it.
class Bad:
    def __init__(self, n):
        self.n = n

    def __hash__(self):
        return 7

    def __eq__(self, x):
        if not armed:
            return self is x
        operand.clear()
        filler.extend(Bad(-1) for _ in range(20))
        return False


for kind in ("dict", "set"):
    armed = False
    s = {Bad(i) for i in range(5)}
    operand = {Bad(10 + i): None for i in range(5)}
    if kind == "set":
        operand = set(operand)
    armed = True
    try:
        s.symmetric_difference_update(operand)
    except RuntimeError as e:
        print(kind, "RuntimeError", e)
    armed = False
    print(kind, len(s), sorted(b.n for b in s if isinstance(b, Bad))[:3])


# An object that dies right after growing past its direct entries frees its extension cell; the
# next object born in its cell starts its own (the heap's append-tail memo names the dead one).
class A:
    pass


def fill(o, prefix, n):
    for i in range(n):
        setattr(o, prefix + str(i), i)
    return o


bad = 0
for _ in range(200):
    fill(A(), "a", 12)
    b = fill(A(), "b", 12)
    if len(vars(b)) != 12 or sorted(vars(b)) != sorted(list(vars(b))):
        bad += 1
    class K:
        a0 = a1 = a2 = a3 = a4 = 0
    fill(A(), "c", 12)
    class L:
        a0 = a1 = a2 = a3 = a4 = 0
    if len(list(L.__dict__)) != len(L.__dict__):
        bad += 1
print("bad", bad)


# A weakref subclass instance that holds the only reference to its referent: deleting it deletes
# the referent, and the callback does not run (bpo-3100), though the instance's cell is freed first.
class MyRef(weakref.ref):
    pass


calls = []
for _ in range(3):
    o = C()
    r1 = MyRef(o, calls.append)
    r1.o = o
    del o
    del r1
    o = C()
    r1 = MyRef(o, calls.append)
    r2 = MyRef(o, calls.append)
    r1.o = o
    keep = weakref.ref(o)
    del o
    del r2
    print(weakref.getweakrefcount(r1.o), len(weakref.getweakrefs(r1.o)))
    del r1
print(len(calls), keep())
