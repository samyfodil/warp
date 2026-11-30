def mix(n):
    t = 0
    for i in range(n):
        t += i * 29 % 13
    return t


print(mix(90))
import types
a = list[int]
print(a, type(a), a.__origin__, a.__args__, a.__parameters__, a.append is list.append, a.__name__, a == list[int], hash(a) == hash(list[int]))
print(a(), a((1, 2)), a.__mro_entries__((a,)), dict[str, list[int]], tuple[()], tuple[int, ...])
class Foo: pass
print(list[Foo], types.GenericAlias(list, (int,)), types.GenericAlias(dict, (str, int)) == dict[str, int])
try: isinstance([], list[int])
except TypeError as e: print(e)
u = int | str
print(u, type(u), u.__args__, u == (str | int), hash(u) == hash(str | int), int | None, isinstance(3, int | str), issubclass(bool, int | str))
print(*list[int], [*tuple[int, str]], (*tuple[int],)[0].__unpacked__, list[int].__unpacked__)
class G(types.GenericAlias):
    def __repr__(self): return "G!" + super().__repr__()
g = G(list, (int,))
print(g, g.__origin__, g.__args__, isinstance(g, types.GenericAlias), g == list[int], type(g).__name__)
print(dict[str, int].__reduce__(), list[int].__class__)
