import copy
import itertools as it
import operator
import pickle
import warnings


def err(f, *a, **k):
    try:
        r = f(*a, **k)
        return list(r) if hasattr(r, "__next__") else r
    except Exception as e:
        return "%s: %s" % (type(e).__name__, e)


names = ["accumulate", "batched", "chain", "combinations", "combinations_with_replacement", "compress", "count", "cycle",
         "dropwhile", "filterfalse", "groupby", "islice", "pairwise", "permutations", "product", "repeat", "starmap",
         "takewhile", "zip_longest"]
for n in names:
    t = getattr(it, n)
    print(n, type(t).__name__, t.__module__, t.__name__, isinstance(t, type))
print(sorted(k for k in dir(it) if not k.startswith("__")), type(it.tee).__name__)
print(list(it.accumulate([1, 2, 3])), list(it.accumulate([1, 2, 3], operator.mul)), list(it.accumulate([1, 2], initial=10)),
      list(it.accumulate([], initial=5)), err(it.accumulate), err(it.accumulate, [1], func=None, initial=None))
print(list(it.batched("abcdefg", 3)), err(it.batched, "a", 0), err(it.batched, "a"), err(it.batched, "a", "b"), list(it.batched([], 2)))
print(list(it.chain("ab", [1])), list(it.chain.from_iterable(["ab", "c"])), list(it.chain()), err(it.chain, 1))
print(list(it.combinations("abcd", 2)), list(it.combinations(range(3), 0)), list(it.combinations("ab", 3)), err(it.combinations, "a", -1),
      err(it.combinations, "a"), err(it.combinations, "ab", r=1))
print(list(it.combinations_with_replacement("ab", 2)), err(it.combinations_with_replacement, "a", -1))
print(list(it.compress("abcdef", [1, 0, 1, 0, 1])), err(it.compress, "a"), err(it.compress, data="ab", selectors=[1, 1]))
c = it.count(); print(next(c), next(c), c, it.count(5), it.count(1.5, 0.5), it.count(1, 2), it.count(start=3, step=-1), it.count(2**70))
cc = it.count(1, 2); print([next(cc) for _ in range(3)], cc, err(it.count, "a"), err(it.count, 1, "b"), it.count(0, 1.0))
x = it.count(1.0, 0.1); print([next(x) for _ in range(4)], x)
print(list(it.islice(it.cycle("ab"), 5)), list(it.cycle([])), err(it.cycle))
print(list(it.dropwhile(lambda v: v < 3, [1, 2, 3, 1])), list(it.takewhile(lambda v: v < 3, [1, 2, 3, 1])))
print(list(it.filterfalse(None, [0, 1, "", "a"])), list(it.filterfalse(lambda v: v % 2, range(5))))
print([(k, list(g)) for k, g in it.groupby("aabbbc")], [(k, list(g)) for k, g in it.groupby([1, 2, 3, 4], key=lambda v: v // 2)])
g = it.groupby("aab"); k1, g1 = next(g); k2, g2 = next(g); print(k1, list(g1), k2, list(g2), type(g1).__name__)
print(list(it.islice("abcdef", 2)), list(it.islice("abcdef", 1, 4)), list(it.islice("abcdef", 0, None, 2)), list(it.islice("abc", None)),
      err(it.islice, "a", -1), err(it.islice, "a", 0, 1, 0), err(it.islice, "a", "x"), err(it.islice, "a"), err(it.islice, "a", 1, 2, 3, 4),
      err(it.islice, "abc", 1, None, None))
print(list(it.pairwise("abcd")), list(it.pairwise("a")), err(it.pairwise))
print(list(it.permutations("abc", 2)), len(list(it.permutations(range(4)))), list(it.permutations("ab", 3)), err(it.permutations, "a", -1),
      err(it.permutations, "a", "b"), list(it.permutations("ab", None)))
print(list(it.product("ab", [1, 2])), list(it.product("ab", repeat=2)), list(it.product()), list(it.product("ab", repeat=0)),
      err(it.product, "a", repeat=-1), err(it.product, "a", rep=1))
print(list(it.repeat(1, 3)), it.repeat("a"), it.repeat("a", 2), it.repeat("a", -1), list(it.repeat(1, -5)), err(it.repeat),
      it.repeat(1, 3).__length_hint__(), err(it.repeat(1).__length_hint__), it.repeat(1, times=2))
print(list(it.starmap(pow, [(2, 3), (3, 2)])), list(it.zip_longest("ab", [1])), list(it.zip_longest("a", "bc", fillvalue="-")),
      list(it.zip_longest()), err(it.zip_longest, "a", fill=1))
t1, t2 = it.tee([1, 2, 3]); print(next(t1), list(t2), list(t1), type(t1).__name__, len(it.tee("a", 3)), it.tee("a", 0), err(it.tee, "a", -1))
t3, = it.tee(iter("xyz"), 1); t4 = copy.copy(t3); print(next(t3), list(t4), list(t3), it.tee(t3)[0].__class__ is t3.__class__)


class Ch(it.chain):
    pass


class Cn(it.count):
    def extra(self):
        return "e"


print(list(Ch("a", "b")), Cn(3), Cn(3).extra(), isinstance(Ch(), it.chain), type(Ch()).__mro__[1].__name__)


class Every2(it.count):
    def __next__(self):
        super().__next__()
        return super().__next__()


print(list(it.islice(Every2(), 4)), repr(it.chain()).startswith("<itertools.chain object at 0x"), repr(it.repeat(None, 0)))
print(err(lambda: it.chain()[0]), err(len, it.count()), list(it.chain.from_iterable(iter([[1], [2]]))))
print(type(Ch.from_iterable(["ab"])).__name__, list(Ch.from_iterable(["ab"])), it.chain.from_iterable.__name__)
warnings.simplefilter("ignore", DeprecationWarning)
r0 = it.repeat(1, 2); next(r0); print(r0, r0.__length_hint__(), it.count(3).__reduce__()[1], it.count(2**63).__reduce__()[1])
print(err(type, "X", (it._grouper,), {}), err(type, "Y", (it._tee,), {}), err(it._grouper), err(it._tee, [1]))
with warnings.catch_warnings(record=True) as w:
    warnings.simplefilter("always")
    for obj in [it.count(2), it.count(1, 3), it.cycle("ab"), it.repeat(1, 2), it.chain("ab", "c"), it.islice("abcd", 1, 3),
                it.accumulate([1, 2]), it.product("ab", "c"), it.combinations("abc", 2), it.permutations("abc", 2),
                it.combinations_with_replacement("ab", 2), it.compress("ab", [1, 1]), it.dropwhile(bool, [1]),
                it.takewhile(bool, [1]), it.filterfalse(None, [0]), it.starmap(pow, [(1, 2)]), it.zip_longest("a", "bc"),
                it.groupby("aab"), it.tee("abc")[0]]:
        next(obj, None)
        clone = pickle.loads(pickle.dumps(obj))
        cp = copy.copy(obj)
        show = lambda x: [(k, list(g)) for k, g in it.islice(x, 6)] if type(x).__name__ == "groupby" else list(it.islice(x, 6))
        print(type(obj).__name__, show(clone), show(cp))
    print(len(w) > 0, {str(x.message) for x in w}, {x.category.__name__ for x in w})
warnings.simplefilter("ignore", DeprecationWarning)
print(it.count().__reduce__()[0] is it.count, err(lambda: it.batched("ab", 1).__reduce__()), err(lambda: it.pairwise("ab").__reduce__()))

import zlib
print(it.tee.__module__, len.__module__, zlib.crc32.__module__, it.chain.__module__, it.chain.from_iterable.__self__ is it.chain)



class Copyable:
    def __init__(self, n=0):
        self.n = n

    def __iter__(self):
        return self

    def __next__(self):
        self.n += 1
        return self.n

    def __copy__(self):
        return Copyable(self.n + 100)


ta, tb = it.tee(Copyable())
print(type(ta).__name__, type(tb).__name__, next(ta), next(tb))


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
