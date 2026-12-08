# A sort whose key or comparison raises leaves the list holding its items (in some order), as
# CPython's list_sort_impl does: enum's _convert_ sorts by (value, name), catches the TypeError and
# sorts again by name.
members = [(1j, 'b'), (2j, 'a')]
try:
    members.sort(key=lambda t: (t[1], t[0]) if False else t[0])
except TypeError as e:
    print("TypeError", e)
print(sorted(members, key=lambda t: t[1]))
members.sort(key=lambda t: t[1])
print(members)

def boom(x):
    if x == 3:
        raise ValueError("key")
    return x
L = [5, 3, 1]
try:
    L.sort(key=boom)
except ValueError as e:
    print("ValueError", e)
print(sorted(L))

L = [(0,), ('foo',)]
try:
    L.sort()
except TypeError as e:
    print("TypeError", e)
print(sorted(L, key=repr))

# The keys die before the list is put back: one whose __del__ refills the list is a modification.
data = list(range(10))
class SortKiller(object):
    def __init__(self, x):
        pass
    def __del__(self):
        del data[:]
        data[:] = range(20)
    def __lt__(self, other):
        return id(self) < id(other)
try:
    data.sort(key=SortKiller)
    print("sorted", len(data))
except ValueError as e:
    print("ValueError", e)
print(len(data))

# A key function that raises: the keys made before it die before the list is put back.
data = list(range(10))
made = 0
def killer_then_raise(x):
    global made
    made += 1
    if made == 5:
        raise RuntimeError("key")
    return SortKiller(x)
try:
    data.sort(key=killer_then_raise)
except RuntimeError as e:
    print("RuntimeError", e)
print(len(data))

# What a key function puts into the list during the sort is let go when the list is put back.
import sys
o = object()
L = [3, 1, 2]
def appender(x):
    L.append(o)
    return x
before = sys.getrefcount(o)
try:
    L.sort(key=appender)
except ValueError as e:
    print("ValueError", e)
print(sys.getrefcount(o) - before, L)
