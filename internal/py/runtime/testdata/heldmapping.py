# Merging a mapping that is not a plain dict, as {**m}, dict(m), d.update(m) and f(**m) do, calls its
# keys() and then __getitem__ for each key: the keys list and each value it answers are held while the
# next key hashes, which can collect. f(**m) takes any mapping, a dict subclass's keys() and
# __getitem__ included, and reports a duplicate or a bad mapping as CPython does.
import collections
import gc

log = []


class KeyH:
    def __init__(self, n):
        self.n = n

    def __hash__(self):
        gc.collect()
        return self.n

    def __eq__(self, o):
        return isinstance(o, KeyH) and o.n == self.n

    def __del__(self):
        log.append('delk %d' % self.n)


class SKey(str):
    def __hash__(self):
        gc.collect()
        return str.__hash__(self)


class V:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append('delv %d' % self.n)


class Fresh:
    def __init__(self, make):
        self.make = make

    def keys(self):
        return [self.make(1), self.make(2)]

    def __getitem__(self, k):
        return V(len(k) if isinstance(k, str) else k.n)


def show(name, d):
    items = sorted(((k.n if isinstance(k, KeyH) else k), v.n) for k, v in d.items())
    del d
    print(name, items, log)
    log.clear()


show('display', {**Fresh(KeyH)})
show('dict', dict(Fresh(KeyH)))
d = {}
d.update(Fresh(KeyH))
show('update', d)
del d


def kw(**k):
    return k


show('call', kw(**Fresh(lambda n: SKey('k' * n))))
show('call dict', dict(**Fresh(lambda n: SKey('k' * n))))


class Collide(str):
    """A key whose hash is 'a''s, so that looking it up compares it with 'a': that empties the dict
    it comes from."""

    def __hash__(self):
        return hash('a')

    def __eq__(self, other):
        log.append('eq %s' % other)
        src.clear()
        gc.collect()
        return False

    def __del__(self):
        log.append('delc')


src = {Collide('b'): V(1)}
try:
    kw(a=1, **src)
except RuntimeError as e:
    print('collide', e, log)
    log.clear()
del src


def f(*a, **k):
    return sorted(k.items())


class M:
    def __init__(self, ks, bad=None):
        self.ks, self.bad = ks, bad

    def keys(self):
        if self.bad == 'attr':
            raise AttributeError('inner')
        return self.ks

    def __getitem__(self, k):
        if self.bad == 'key':
            raise KeyError(k)
        return k * 2


class D(dict):
    def keys(self):
        print('D.keys')
        return ['z']

    def __getitem__(self, k):
        print('D.getitem', k)
        return 0


class DI(dict):
    def __iter__(self):
        print('DI.iter')
        return iter(['q'])

    def keys(self):
        print('DI.keys')
        return ['q']

    def __getitem__(self, k):
        print('DI.getitem', k)
        return 7


for name, thunk in [
    ('plain', lambda: f(**M(['a', 'b']))),
    ('dup', lambda: f(a=1, **M(['a']))),
    ('dup2', lambda: f(**M(['a']), **M(['a']))),
    ('nonstr', lambda: f(**M([1]))),
    ('nonstrdup', lambda: f(**{1: 2}, **M([1]))),
    ('notmapping', lambda: f(**1)),
    ('keysattr', lambda: f(**M([], 'attr'))),
    ('getitemkey', lambda: f(**M(['a'], 'key'))),
    ('keysnoniter', lambda: f(**M(5))),
    ('dictsub', lambda: f(**D(x=1))),
    ('dictsubiter', lambda: f(**DI(x=1))),
    ('ordered', lambda: f(**collections.OrderedDict(b=1, a=2))),
    ('defaultdict', lambda: f(**collections.defaultdict(int, c=3))),
    ('gen', lambda: f(**M(iter(['g', 'h'])))),
    ('displaymap', lambda: {**M(['a'])}),
    ('displaynotmap', lambda: {**M}),
    ('nonstrfn', lambda: dict(**M([1]))),
]:
    try:
        print(name, thunk())
    except Exception as e:
        print(name, type(e).__name__, e)
