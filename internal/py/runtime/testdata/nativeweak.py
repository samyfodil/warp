import weakref, collections, itertools, array, gc
objs = {'deque': collections.deque(), 'deque_iter': iter(collections.deque()), 'defaultdict': collections.defaultdict(), 'array': array.array('i'), 'arrayiter': iter(array.array('i')), 'tee': itertools.tee([])[0], 'count': itertools.count()}
for k, o in objs.items():
    try:
        w = weakref.ref(o); print(k, 'yes', w() is o)
    except TypeError as e:
        print(k, e)
class S(array.array):
    __slots__ = ()
class T(collections.deque):
    __slots__ = ()
for o in (S('i'), T()):
    w = weakref.ref(o); print(type(o).__name__, w() is o)
a = array.array('i', [1]); w = weakref.ref(a); p = weakref.proxy(a); print(len(p), p[0], weakref.getweakrefcount(a))
del a; gc.collect(); print(w())
t = itertools.tee([1, 2])[0]; wt = weakref.ref(t); del t; gc.collect(); print(wt())

import collections
def check(iter, cls, args=()):
    done = False
    def wrapper():
        class A(cls):
            def __del__(self):
                nonlocal done
                done = True
                try:
                    next(it)
                except StopIteration:
                    pass
        it = iter(A(*args))
        try:
            next(it)
        except StopIteration:
            pass
    wrapper()
    gc.collect()
    return done
print(check(iter, array.array, ("i",)), check(reversed, array.array, ("i",)), check(iter, collections.deque), check(reversed, collections.deque), check(iter, list), check(reversed, list), check(iter, bytearray))

import pickle
class S:
    def __len__(self): return 2
    def __getitem__(self, i):
        if i >= 2: raise IndexError
        return i
for f in (iter, reversed):
    it = f(S())
    print(type(it).__name__, list(it), type(it).__name__, it.__reduce__()[1:], it.__length_hint__(), list(it))
    it.__setstate__(0); print(list(it))
    it = f(S()); next(it); print(it.__reduce__()[2:], pickle.loads(pickle.dumps(it)).__length_hint__())


def asum(a):
    s = 0
    for i in range(len(a)):
        s += a[i]
    return s


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


import array as _array
print(asum(_array.array("i", range(10))), triangle(10))
