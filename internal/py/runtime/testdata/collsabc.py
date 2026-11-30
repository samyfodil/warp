def mix7(n):
    t = 0
    for i in range(n):
        t += i * 17 % 6
    return t


print(mix7(60))
import collections
import collections.abc
from collections import ChainMap, UserDict, UserList, Counter, deque
from collections.abc import Iterable, Mapping, MutableMapping, Sequence, Hashable, Callable, Set

print(isinstance([], collections.abc.Sequence), isinstance({}, Mapping), isinstance((), Hashable), isinstance([], Hashable))
print(isinstance(iter([]), collections.abc.Iterator), isinstance(len, Callable), isinstance(5, Iterable), issubclass(dict, MutableMapping))
print(isinstance(frozenset(), Set), isinstance("s", Sequence), isinstance(deque(), Iterable), isinstance(Counter(), Mapping))


class Registry(MutableMapping):
    def __init__(self):
        self._d = {}

    def __getitem__(self, k):
        return self._d[k.lower()]

    def __setitem__(self, k, v):
        self._d[k.lower()] = v

    def __delitem__(self, k):
        del self._d[k.lower()]

    def __iter__(self):
        return iter(self._d)

    def __len__(self):
        return len(self._d)


r = Registry()
r["A"] = 1
r.update(B=2)
print(r["a"], "b" in r, r.get("zz", 0), sorted(r.keys()), r.setdefault("c", 3), r.pop("a"), len(r), isinstance(r, Mapping))


class Tri(Sequence):
    def __getitem__(self, i):
        if i >= 4:
            raise IndexError
        return i * i

    def __len__(self):
        return 4


t = Tri()
print(list(t), 9 in t, t.index(4), t.count(1), list(reversed(t)))
try:
    class Half(Mapping):
        def __getitem__(self, k):
            return 1
    Half()
except TypeError as e:
    print("TypeError:", e)
cm = ChainMap({"a": 1}, {"a": 2, "b": 3})
print(cm["a"], cm["b"], len(cm), sorted(cm), cm.new_child({"z": 0})["z"], cm.parents, "b" in cm, cm.get("q", "-"))
cm["new"] = 5
print(cm.maps[0], repr(cm))
ud = UserDict(a=1)
ud["b"] = 2
print(ud, len(ud), "a" in ud, sorted(ud.items()))
ul = UserList([3, 1, 2])
ul.sort()
print(ul, ul[0], len(ul), ul + [9], isinstance(ul, UserList))
print(collections.abc.__name__, collections.namedtuple("P", "x y")(1, 2))
