# A call's **mapping takes any mapping, as _PyDict_MergeEx does: a dict, or a dict subclass that
# iterates as dicts do, gives its items; anything else its keys() and each key's item, held while
# the next key hashes. The errors name the call.
import collections
import gc

log = []


class A:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        log.append('del %d' % self.n)


class Key(str):
    """A key whose hash runs Python that collects."""

    def __hash__(self):
        gc.collect()
        return str.__hash__(self)


class Mapping:
    """A mapping whose items only it made: nothing else holds the one __getitem__ returns."""

    def __init__(self, *names):
        self.names = names

    def keys(self):
        log.append('keys')
        return [Key(n) for n in self.names]

    def __getitem__(self, k):
        log.append('get ' + k)
        return A(len(log))


def kw(**k):
    log.append('called')
    return sorted((name, v.n) for name, v in k.items())


def run(f):
    log.clear()
    try:
        r = f()
    except TypeError as e:
        r = 'TypeError: %s' % e
    print(r, log)


run(lambda: kw(**Mapping('a', 'b')))
run(lambda: kw(x=A(0), **Mapping('a'), **{'y': A(1)}))
run(lambda: dict(**Mapping('a', 'b')) == {'a': 0} or 'dict')
run(lambda: '{a.n}-{b.n}'.format(**Mapping('a', 'b')))


class Sub(dict):
    pass


class OwnIter(dict):
    def keys(self):
        log.append('own keys')
        return ['q']

    def __getitem__(self, k):
        log.append('own get ' + k)
        return A(7)

    def __iter__(self):
        return iter(['q'])


run(lambda: kw(**collections.OrderedDict(a=A(1), b=A(2))))
run(lambda: kw(**Sub(a=A(1))))
run(lambda: kw(**OwnIter(a=A(1))))
run(lambda: kw(q=A(0), **OwnIter()))
run(lambda: kw(**{'q': A(0)}, **OwnIter()))
run(lambda: kw(**Mapping('a', 'a')))


class IntKeys:
    def keys(self):
        return [1, 'b']

    def __getitem__(self, k):
        log.append('get %r' % (k,))
        return A(0)


class NoItems:
    def keys(self):
        return ['a']


class BadKeys:
    def keys(self):
        return 5

    def __getitem__(self, k):
        return 1


run(lambda: kw(**IntKeys()))
run(lambda: kw(**[1]))
run(lambda: kw(**NoItems()))
run(lambda: kw(**BadKeys()))
run(lambda: dict(BadKeys()))
run(lambda: {**BadKeys()})
