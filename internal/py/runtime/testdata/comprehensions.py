def acc(n):
    t = 0
    for i in range(n):
        t += i
    return t


print(acc(50))
xs = [3, 1, 4, 1, 5, 9, 2, 6]
print([x * 2 for x in xs], [x for x in xs if x > 2], [x for x in xs if x > 1 if x < 6])
print([(i, j) for i in range(3) for j in range(i)], [[y for y in range(x)] for x in range(4)])
print({x % 4 for x in xs}, {x: x * x for x in range(5)}, {k: v for k, v in [("a", 1), ("b", 2)]})
print([c.upper() for c in "abc"], [a + b for a, b in zip([1, 2], [10, 20])], [i for i, _ in enumerate("xyz")])
x = "outer"
print([x for x in range(3)], x)
i = 99
r = [i * i for i in range(4)]
print(r, i)
def scoped(n):
    k = 7
    out = [k * j for j in range(n)]
    j = -1
    return out, k, j
print(scoped(3))
def shadow(items):
    item = "kept"
    got = [item for item in items]
    return got, item
print(shadow([1, 2]))
def uses_outer(n):
    base = 10
    return [base + v for v in range(n) if v != base]
print(uses_outer(4))
m = [[1, 2, 3], [4, 5, 6]]
print([row[i] for row in m for i in range(len(row)) if i != 1], [[row[i] for row in m] for i in range(3)])
print([x for x in []], {x for x in ""}, {k: 1 for k in ()})
print({(a, b) for a in range(3) for b in range(3) if a < b})
total = 0
for v in [y * 3 for y in range(5)]:
    total += v
print(total)
print(sorted({w: len(w) for w in "the quick brown fox".split()}.items()))
nested = [x for x in [y for y in range(10) if y % 2] if x > 3]
print(nested, len([0 for _ in range(1000)]))
def first(n):
    if n > 0:
        res = [z for z in range(n)]
    else:
        res = []
    return res
print(first(3), first(0))
