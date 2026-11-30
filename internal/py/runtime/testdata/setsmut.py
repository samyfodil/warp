class Key:
    def __init__(self, v, victim=None):
        self.v = v
        self.victim = victim

    def __hash__(self):
        return 1

    def __eq__(self, other):
        if self.victim is not None:
            s, self.victim = self.victim, None
            s.clear()
            s.update(range(20))
        return isinstance(other, Key) and self.v == other.v


k2 = Key(2)
s = {Key(1), k2}
k2.victim = s
print(Key(3) in s, len(s), sorted(x for x in s if isinstance(x, int))[:5])
k5 = Key(5)
t = {k5}
k5.victim = t
t.add(Key(9))
print(len(t), sorted(x for x in t if isinstance(x, int))[-3:], any(isinstance(x, Key) for x in t))
u = {5, 3, 1, 4, 2, 100, 33, 64}
print(u, u.pop(), u.pop(), u)
fs = frozenset([8, 1, 16, 2])
print(fs, fs | {3}, fs & {1, 2, 99})
big = set(range(0, 200, 7))
for i in range(0, 200, 14):
    big.discard(i)
print(len(big), list(big)[:6])


def tri(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(tri(1000))
