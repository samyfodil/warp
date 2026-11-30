import copy


class MyErr(ValueError):
    def __init__(self, msg, code):
        super().__init__(msg)
        self.code = code


class OtherErr(ValueError):
    pass


try:
    try:
        raise KeyError("k")
    except KeyError as k:
        raise MyErr("bad", 7) from k
except MyErr as e:
    err = e

print(vars(err), err.__dict__ is err.__dict__, err.code, err.args, type(err.__cause__).__name__)
print(err.__suppress_context__, err.__context__ is err.__cause__, err.__traceback__ is not None)
err.add_note("first")
err.add_note("second")
print(err.__notes__, sorted(vars(err)))
err.extra = [1, 2]
del err.code
print(sorted(vars(err)), hasattr(err, "code"))
err.args = ("x", 2)
print(err.args, str(err))
err.__class__ = OtherErr
print(type(err).__name__, isinstance(err, OtherErr), err.args)
for bad in (("__cause__", 1), ("__context__", "s"), ("__traceback__", 3), ("__suppress_context__", 1)):
    try:
        setattr(err, *bad)
    except TypeError as x:
        print("TypeError", x)
err.__suppress_context__ = False
err.__cause__ = None
print(err.__suppress_context__, err.__cause__)

e2 = Exception("plain")
for i in range(40):
    setattr(e2, "f%d" % i, i)
print(len(vars(e2)), e2.f39, e2.args)
e2.__dict__ = {"only": 1}
print(vars(e2), e2.only, hasattr(e2, "f0"))

e3 = OtherErr("deep", 3)
e3.code = 3
e4 = copy.copy(e3)
e5 = copy.deepcopy(e3)
print(type(e4).__name__, e4.args, e4.code, e5.code, e5.args)

r = ValueError("r")
print(repr(r), r.__context__, r.__cause__, r.__suppress_context__)


def chain():
    try:
        1 / 0
    except ZeroDivisionError:
        raise RuntimeError("wrapped")


try:
    chain()
except RuntimeError as rt:
    print(type(rt.__context__).__name__, rt.__suppress_context__, rt.__cause__)


def tri(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(tri(1000))
