def norm(x):
    t = type(x)
    if t is frozenset:
        return (t.__name__, sorted(repr(i) for i in x))
    if t is set:
        before = (sorted(repr(i) for i in x), len(x))
        if not all(type(i) is int or type(i) is float for i in x):
            return (t.__name__, before)
        for v in (7, 8, 9):
            x.add(v)
        order = list(x)
        return (t.__name__, before, order, x.pop(), len(x))
    if t is tuple or t is list:
        return (t.__name__, [norm(i) for i in x])
    if t is dict:
        return ('dict', len(x), [(norm(k), norm(v)) for k, v in x.items()])
    return (t.__name__, repr(x))

def fin(a, b):
    return repr((norm(a), norm(b)))

def pop_tomb():
    d = {'a': 1, 'b': 2, 'c': 3, 'd': 4}
    del d['d']
    del d['c']
    return d
def pop_all():
    d = {'a': 1, 'b': 2}
    del d['a']
    del d['b']
    return d

class Dtor:
    def __del__(self):
        pass

keep = Dtor()
