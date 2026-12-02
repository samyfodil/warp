def mix(n):
    t = 0
    for i in range(n):
        t += i * 31 % 17
    return t


print(mix(90))
import sys, types, builtins, math
import fgmod
old = fgmod
old.bump(); old.bump()
del sys.modules['fgmod']
import fgmod as new
print(old is new, old.bump(), new.bump(), old.counter, new.counter)
print(old.bump.__globals__ is old.__dict__, new.bump.__globals__ is new.__dict__)
print(old.bump.__module__, old.name(), old.bump.__builtins__ is builtins.__dict__)

def make():
    def f(x=1):
        return x
    return f
a, b = make(), make()
print(a is b, a.__code__ is b.__code__)
a.attr = 5
print(hasattr(b, 'attr'))

g = {'__name__': 'custom', 'counter': 100}
f2 = types.FunctionType(old.bump.__code__, g)
print(f2(), g['counter'], f2.__module__, f2.__name__)
f3 = types.FunctionType(old.bump.__code__, {'counter': 0, '__builtins__': {}}, 'renamed')
print(f3(), f3.__name__)
f4 = types.FunctionType(old.name.__code__, {'__builtins__': {'__name__': 'mine'}})
try:
    f4()
except NameError as e:
    print(e)

builtins.zzz = 5
print(zzz)
def gl():
    return len
old_len = builtins.len
builtins.len = lambda x: 42
print(gl()("abc"))
del builtins.len
try:
    len
except NameError as e:
    print(e)
builtins.len = old_len
del builtins.zzz
print(len("ab"), 'zzz' in dir(builtins))

def gen():
    yield __name__
    yield helper()
def helper():
    return 'h'
print(list(gen()))

try:
    del math.nope
except AttributeError as e:
    print(e)
def fd(x=1):
    "doc"
    return x
del fd.__defaults__
try:
    fd()
except TypeError as e:
    print(e)
fd.__defaults__ = (7,)
print(fd())
for n in ('__name__', '__code__', '__dict__', '__globals__', '__closure__'):
    try:
        delattr(fd, n)
    except (TypeError, AttributeError) as e:
        print(type(e).__name__, e)
del fd.__doc__, fd.__module__, fd.__kwdefaults__, fd.__annotations__
print(fd.__doc__, fd.__module__, fd.__kwdefaults__, fd.__annotations__)
fd.__name__, fd.__qualname__ = 'g', 'Q.g'
print(fd.__name__, fd.__qualname__, fd.__dict__, repr(fd).split(' at ')[0])
def h(y=2):
    return y * 10
fd.__code__ = h.__code__
print(fd(), fd(3), fd.__name__, fd.__code__ is h.__code__)
def outer():
    z = 1
    def inner():
        return z
    return inner
try:
    fd.__code__ = outer().__code__
except ValueError as e:
    # The count after "not" CPython formats from an int with %zd, which is garbage on Windows.
    print(str(e).rpartition(" not ")[0])
inn = outer()
k = types.FunctionType(inn.__code__, {}, 'kk', None, inn.__closure__)
print(k(), k.__name__, outer().__code__ is outer().__code__)
def fr():
    return sys._getframe().f_code, sys._getframe().f_globals
c, fg = fr()
print(c is fr.__code__, fg is globals())
print(new.__name__, new.__package__, math.__name__, math.__doc__ is None or isinstance(math.__doc__, str))
