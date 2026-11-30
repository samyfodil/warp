def acc(n):
    t = 0
    for i in range(n):
        t += i
    return t


print(acc(5))
s = slice(1, 5, 2)
print(s, s.start, s.stop, s.step, slice(3), slice(None, None, -1), s.indices(10), slice(-3, None).indices(5))
xs = list(range(10))
print(xs[s], xs[slice(3)], "hello"[slice(None, None, -1)], (1, 2, 3)[slice(1, None)], range(10)[slice(2, 8, 3)])
xs[slice(0, 2)] = ["a", "b"]
del xs[slice(-2, None)]
print(xs, s == slice(1, 5, 2), s == slice(1, 5), hash(s) == hash(slice(1, 5, 2)), {s: 1}[slice(1, 5, 2)])


class Grid:
    def __init__(self):
        self.calls = []

    def __getitem__(self, key):
        self.calls.append(key)
        if isinstance(key, slice):
            return ("slice", key.start, key.stop, key.step)
        return ("index", key)

    def __setitem__(self, key, value):
        self.calls.append(("set", key, value))

    def __delitem__(self, key):
        self.calls.append(("del", key))


g = Grid()
print(g[1:5], g[::2], g[3], g[:-1])
g[1:2] = "v"
del g[::3]
print(g.calls)
