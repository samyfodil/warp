import sys


class C:
    pass


def fill(xs, n):
    out = []
    for _ in range(n):
        for x in xs:
            out.append(x)
        out.append(C())
        out.append([1, 2])
        out.append(len(out))
    return out


xs = [1, "s", 2.5, None, True, (3, 4), {"a": 1}, C(), [5], 10**30]
out = fill(xs, 30)
print(len(out), out[:12] == xs + out[10:12], out[-1], out[-2], type(out[-3]).__name__)
print(all(out[i * 13 + k] is xs[k] for i in range(30) for k in range(10)))
del out
acc = []
for i in range(100):
    acc.append(acc)
print(len(acc), acc[0] is acc, sys.getrefcount(acc) > 100)
rows = []
for i in range(50):
    row = []
    for j in range(5):
        row.append(str(i * j))
    rows.append(row)
print(sum(len(r) for r in rows), rows[49])
