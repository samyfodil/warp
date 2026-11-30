import sys
gs = sys.getsizeof
out = []
def store_loop(n, keyf, dels=()):
    d = {}
    for i in range(n):
        d[keyf(i)] = i
        if i in dels:
            del d[keyf(i - 1)]
    return d
for rnd in range(3):
    for n in (5, 6, 11, 12, 21, 22, 43, 44, 86, 87, 100, 171, 172):
        a = store_loop(n, str)
        b = store_loop(n, lambda i: i)
        c = store_loop(n, lambda i: str(i) if i % 3 else i)
        e = store_loop(n, str, dels=set(range(2, n, 3)))
        out.append((n, gs(a), gs(b), gs(c), gs(e), list(e)[:6], len(e)))
    # popitem leaves lost slots; then stores resize
    for n in (5, 10, 20):
        d = {str(i): i for i in range(n)}
        for _ in range(n // 2):
            d.popitem()
        for i in range(n):
            d["x" + str(i)] = i
        out.append(("pop", n, gs(d), list(d)[:4]))
    # setdefault growth, with deletes
    for n in (5, 6, 22, 44, 100):
        d = {}
        for i in range(n):
            d.setdefault(i, [])
            if i % 4 == 3:
                del d[i - 2]
        s = {}
        for i in range(n):
            s.setdefault("k%d" % i, i)
        out.append(("sd", n, gs(d), gs(s), list(d)[-3:]))
    # unicode table meets a non-str key after growth
    d = {}
    for i in range(30):
        d[str(i)] = i
    s1 = gs(d)
    d[1.5] = 0
    out.append(("kind", s1, gs(d)))
    # store during iteration of a growing dict
    d = {i: i for i in range(5)}
    try:
        for k in d:
            d[k + 100] = 0
    except RuntimeError as ex:
        out.append(("iter", str(ex), len(d), gs(d)))
for o in out:
    print(o)
