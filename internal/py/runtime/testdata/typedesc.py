# CPython's descriptor objects for builtin types' dict entries (docs/56 §7.60).
import types, copy

print(type(str.join).__name__, type(object.__init__).__name__, type(object().__str__).__name__)
print(type(dict.__dict__['fromkeys']).__name__, type(len).__name__, type([].append).__name__)
print(str.join, object.__init__, int.__add__, dict.__dict__['fromkeys'])
print(type.__dict__['__name__'], types.FunctionType.__globals__)
print(str.join.__qualname__, str.join.__objclass__, str.join.__text_signature__, str.join.__name__)
print(int.__add__(1, 2), int.__add__(1, 2.0), float.__radd__(1.5, 2), int.__lt__(1, 'a'))
print(object.__new__.__qualname__, object.__new__.__self__, (1).__add__.__self__, 'x'.join.__self__)
print(dict.fromkeys.__self__, dict.fromkeys('ab'), str.maketrans('a', 'b'))

class D(dict):
    pass
print(type(D.fromkeys('xy')).__name__, D.fromkeys('xy', 0))
print(float.fromhex.__self__, type(float.fromhex('0x1p1')), int.from_bytes(b'\x01\x00', 'little'))

class F(float):
    pass
print(type(F.fromhex('0x1p1')).__name__, F.fromhex('0x1p1'))

print(str.join.__get__('-')(['a', 'b']), str.__dict__['join'] is str.join)
print(dict.__dict__['fromkeys'].__get__(None, D) == D.fromkeys)
try:
    str.join(1, [])
except TypeError as e:
    print(e)
try:
    str.__dict__['join'].__get__(1)
except TypeError as e:
    print(e)

print(list(int.__dict__)[:8], 'bit_count' in int.__dict__, '__dict__' in dir(type))
print(int.__doc__.splitlines()[0], str.__doc__ is str.__dict__['__doc__'])
print(sorted(dir(object))[:6])
print(types.FunctionType.__code__.__get__(lambda: 0).co_argcount, types.FunctionType.__code__.__objclass__)

class P:
    __slots__ = ('a',)
    def __init__(self):
        self.a = 1
print(P.__dict__['a'].__get__(P()), copy.copy(P()).a)

def gen():
    yield 1
    yield 2
it = iter([1, 2, 3])
next(it)
print(it.__reduce__()[1:], it.__length_hint__())
it.__setstate__(0)
print(list(it), it.__reduce__()[1:])
r = iter(range(0, 10, 3))
next(r)
print(r.__reduce__()[1:], r.__length_hint__())
s = iter('héllo')
next(s)
next(s)
print(s.__reduce__()[1:], s.__length_hint__())
rv = reversed([1, 2, 3])
next(rv)
print(rv.__reduce__()[1:], rv.__length_hint__())
print(list(zip([1, 2], 'ab', strict=True)))
try:
    list(zip([1], 'ab', strict=True))
except ValueError as e:
    print(e)

l = [1]
it = iter(l)
list(it)
l.append(2)
print(list(it))

class A:
    pass
class B(A):
    pass
class C(A):
    pass
print([c.__name__ for c in A.__subclasses__()], B.mro() == list(B.__mro__))
print(types.CellType(3).cell_contents, types.CellType() < types.CellType(1))
print(type(types.new_class('X', (int,))).__name__, types.new_class('X', (int,)).__module__)

print(object().__reduce_ex__(2)[0].__name__, (3).__getnewargs__(), 2.5.__round__(), (7).__round__(-1))
print(bytes.fromhex('41 42').title(), b'ab cd'.title(), bytearray(b'x').__alloc__() >= 2)
print(b'a\tb'.expandtabs(4), b'1\n2\r\n3'.splitlines(keepends=True), b'-5'.zfill(4), b'ab'.removeprefix(b'a'))
print('{a}-{b}'.format_map({'a': 1, 'b': 2}), slice(1, 2).__reduce__(), range(3).__reduce__())
print(NotImplemented.__reduce__(), Ellipsis.__reduce__(), {1}.__reduce__()[0].__name__)
e = ValueError(1, 2)
e.x = 3
print(e.__reduce__())

class Meta(type):
    def __new__(m, name, bases, ns, **kw):
        print('meta new', name, sorted(kw))
        return super().__new__(m, name, bases, ns)
class Base(metaclass=Meta):
    pass
K = type('K', (Base,), {}, flag=1)
print(type(K).__name__)


def total(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(total(10))
