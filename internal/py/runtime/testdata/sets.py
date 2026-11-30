def tally(n):
    s = 0
    for i in range(n):
        s -= i
        s += 2 * i
    return s


print(tally(1000))
print({5, 13, 21}, {3, 1, 2}, {1, 2}, {13, 5}, set(), {(1, 2), (3, 4), (5, 6)}, {-1, -2, -3})
a = 5
print({a, 13, 21}, {a, 13}, set([5, 13, 21]), set((21, 13, 5)), set(range(20)), set("aaa"))
print({None, 1.5, 2.5, (1, 2), True, 0, -1, -2}, {0.5, 0.25, 1e100, -0.0, float("inf")})
s = set()
for i in range(40):
    s.add(i * 8)
print(s, len(s))
s = {1, 9}
s.discard(1)
s.add(17)
print(s)
s = set(range(5))
print(s.pop(), s.pop(), s)
x = {1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
y = {8, 9, 10, 11, 12, 100, 200}
print(x | y, x & y, x - y, x ^ y)
print(y | x, y & x, y - x, y ^ x)
print(x.union([50, 51], (52,)), x.intersection(range(5), [1, 2, 3, 99]), x.difference([1], {2}), x.symmetric_difference(range(8, 15)))
print({1, 2} <= {1, 2, 3}, {1, 2} < {1, 2}, {1, 2, 3} >= {3}, {1} > {1}, {1, 2} == {2, 1}, {1} != {1}, {1, 2} == [1, 2])
print({1, 2}.issubset([1, 2, 3]), {1, 2}.issuperset(range(2)), {1}.isdisjoint([2, 3]), {1}.isdisjoint({1}))
z = {1, 2, 3}
alias = z
z |= {4, 5}
z &= {1, 2, 4, 5, 6}
z -= {1}
z ^= {5, 9}
print(z, alias is z)
z.update([10, 11], {12})
z.difference_update([10])
z.intersection_update(range(12), [2, 4, 9, 11])
z.symmetric_difference_update({2, 3})
print(z)
z.remove(4)
z.clear()
print(z, len(z), bool(z), bool({0}))
c = {1, 2}
d = c.copy()
d.add(3)
print(c, d, 2 in c, 7 in c, 2 not in d)
big = set(range(100))
for i in range(0, 100, 3):
    big.discard(i)
print(big)
w = set()
for i in range(1000):
    w.add(i * 7919 % 1009)
for i in range(0, 1000, 2):
    w.discard(i)
print(sorted(w)[:10], len(w), list(w)[:15])
seen = []
for v in {30, 10, 20}:
    seen.append(v)
print(seen, sorted({3, 1, 2}), list({"only"}), {"one"}, sum({1, 2, 3}), max({4, 9, 2}))
e = {1: "a", 2: "b"}
f = {2: "B", 3: "c"}
print(e | f, f | e)
e |= {9: "z"}
e |= [(10, "y")]
print(e)
print(set({7: 1, 3: 2}), {1, 2} - {}.keys() if False else {1, 2} - set())
