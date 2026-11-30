def mix23(n):
    t = 0
    for i in range(n):
        t += i * 83 % 71
    return t


print(mix23(109))

import csv, io
data = 'name,age,note\r\nAnn,30,"likes ""tea"", cake"\r\nBob,25,"multi\nline"\r\n,,\r\n'
rows = list(csv.reader(io.StringIO(data)))
print(rows)
out = io.StringIO()
w = csv.writer(out)
w.writerow(['a', 'b,c', 'd"e', 'f\ng', '', None, 1.5, 3])
w.writerows([[1, 2], ['x']])
print(repr(out.getvalue()))
out = io.StringIO()
w = csv.writer(out, quoting=csv.QUOTE_NONNUMERIC, lineterminator='\n')
w.writerow(['s', 1, 2.0, True])
print(repr(out.getvalue()), list(csv.reader(io.StringIO('"s",1,2.0\n'), quoting=csv.QUOTE_NONNUMERIC)))
dr = csv.DictReader(io.StringIO('a,b\n1,2\n3,4\n'))
print([dict(r) for r in dr], dr.fieldnames)
out = io.StringIO()
dw = csv.DictWriter(out, fieldnames=['x', 'y'])
dw.writeheader()
dw.writerow({'x': 1, 'y': 'q'})
print(repr(out.getvalue()))
csv.register_dialect('pipes', delimiter='|', quoting=csv.QUOTE_NONE, escapechar='\\')
print(list(csv.reader(['a|b\\|c|d'], 'pipes')), csv.list_dialects()[-1], csv.get_dialect('excel').delimiter)
print(list(csv.reader(['  a, b'], skipinitialspace=True)), list(csv.reader(["a;'b;c'"], delimiter=';', quotechar="'")))
s = csv.Sniffer().sniff('a;b;c\n1;2;3\n')
print(s.delimiter, csv.Sniffer().has_header('name,age\nann,3\nbob,4\n'))
try:
    list(csv.reader(['"a'], strict=True))
except csv.Error as e:
    print('Error', e)
r = csv.reader(['x,y', 'z'])
next(r)
print(r.line_num, r.dialect.delimiter)

d = {"a": 1, "b": 2}
k = d.keys()
print(type(k), k, type(d.items()), d.values())
d["c"] = 3
print(k, len(k), "a" in k, k == {"a", "b", "c"}, sorted(k & {"a", "z"}), sorted(k - {"a"}), d.items() & {("a", 1)}, list(reversed(k)))
print(k.mapping if hasattr(k, "mapping") else None, isinstance(k, type({}.keys())))
import collections.abc as A
print(isinstance(k, A.KeysView), isinstance(d.items(), A.Set), isinstance(d.values(), A.ValuesView))

def make(prefix, n):
    k = 10
    class Point:
        scale = n
        k = 99
        label = prefix + '!'
        def __init__(self, x):
            self.x = x * n
        def show(self):
            return f'{prefix}:{self.x}:{k}'
        @classmethod
        def build(cls):
            return cls(k)
        def __repr__(self):
            return f'Point({self.x})'
    return Point
P = make('pt', 3)
p = P(2)
print(p.show(), P.scale, P.k, P.label, P.build(), P.__qualname__, P.__name__)
def outer():
    x = 'outer'
    class A:
        class B:
            def f(self):
                return x
        y = x
    return A
A = outer()
print(A.B().f(), A.y, A.B.__qualname__)
def counter():
    count = 0
    class C:
        def inc(self):
            nonlocal count
            count += 1
            return count
    return C()
c = counter()
c.inc()
print(c.inc())

def f():
    class X:
        class Y: pass
    return X
X = f()
print(X, X.Y, X.__qualname__, X.__name__, "__qualname__" in X.__dict__, X.Y.__qualname__)
class M:
    class N:
        def g(self): pass
print(M.N, M.N.g.__qualname__, repr(M.N()).split(" at ")[0])
M.__qualname__ = "Q"
print(M, M.__name__)
T = type("T", (), {"__qualname__": "Outer.T"})
print(T, T.__name__)
