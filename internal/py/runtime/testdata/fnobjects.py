def mix25(n):
    t = 0
    for i in range(n):
        t += i * 97 % 79
    return t


print(mix25(127))

def make(n):
    class Base:
        def who(self):
            return 'base%d' % n
    class Child(Base):
        def who(self):
            return 'child:' + super().who()
        @classmethod
        def cm(cls):
            return super().__name__ if False else __class__.__name__
    return Child
A, B = make(1), make(2)
print(A().who(), B().who(), A.cm(), A is not B)
def counter(start):
    x = start
    def inc(step=1):
        nonlocal x
        x += step
        return x
    return inc
c1, c2 = counter(10), counter(100)
c1.tag = 'one'
print(c1(), c2(5), c1.tag, hasattr(c2, 'tag'), c1.__closure__[0].cell_contents, c1.__defaults__, c2.__code__ is c2.__code__)
c1.__dict__['more'] = 3
print(c1.more, sorted(c1.__dict__), c2.__dict__)
def deco(f):
    f.marked = True
    return f
@deco
def g(a, b: int = 2) -> str:
    return a
print(g.marked, g.__annotations__, g.__name__, g.__defaults__, g(1), type(g).__name__)
fs = [lambda i=i: i for i in range(3)]
print([f() for f in fs], fs[0] is not fs[1])
class P:
    def __init__(self):
        self.v = 1
class Q(P):
    def __init__(self):
        super().__init__()
        self.w = 2
q = Q()
print(q.v, q.w, Q.__init__.__qualname__)
import gc
gc.collect()
print(c1(), A().who())
