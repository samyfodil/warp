class MyEG(ExceptionGroup):
    pass
for a in [("m", 5), ("m", [KeyboardInterrupt()]), ('x',), (1,[ValueError()]), ('m',{ValueError()}), ('m',[]), ('m',[1])]:
    try:
        MyEG(*a)
    except Exception as e: print(type(e).__name__, e)
    try:
        ExceptionGroup(*a)
    except Exception as e: print(type(e).__name__, e)
g = MyEG("m", [ValueError(1)])
print(type(g), g.exceptions, g.message, g.exceptions is g.exceptions)
g.args = ("x", [])
print(g.exceptions, g.message, str(g), repr(g))
t = (ValueError(),)
g = ExceptionGroup('m', t); print(g.exceptions is t, g.args[1] is t)
l=[ValueError(1)]
eg=ExceptionGroup("m", l)
l.clear()
print(eg.exceptions, eg.args)
class S(BaseExceptionGroup): pass
print(type(S('m',[KeyboardInterrupt()])), type(S('m',[ValueError()])), type(BaseExceptionGroup('m',[ValueError()])))
class N(ExceptionGroup):
    def __new__(cls, m, e, code):
        o = super().__new__(cls, m, e)
        o.code = code
        return o
    def __init__(self, m, e, code):
        super().__init__(m, e)
n = N("m", [ValueError()], 3)
print(n.code, n.exceptions, n.args)
m, rest = n.split(ValueError)
print(type(m), m, rest)
try:
    raise ExceptionGroup("g", [ValueError(1), TypeError(2)])
except* ValueError as e:
    print("v", repr(e))
except* TypeError as e:
    print("t", repr(e))
import collections
print(ExceptionGroup("m", collections.deque([ValueError()])).exceptions)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
