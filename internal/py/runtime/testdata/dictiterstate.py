def trial(name, fn):
    try:
        print(name, fn())
    except RuntimeError as e:
        print(name, "RuntimeError", e)

def iterpop():
    d = {1: 1, 2: 2, 3: 3, 4: 4}
    out = []
    for k in d:
        out.append(k)
        if k == 2:
            d.popitem()
            d[4] = 4
            break
    return list(d), out

def iterpop2():
    d = {1: 1, 2: 2, 3: 3}
    it = iter(d)
    next(it)
    d.popitem()
    d[5] = 5
    return list(it)

def delins():
    d = {1: 1, 2: 2, 3: 3, 4: 4}
    it = iter(d)
    next(it)
    del d[2]
    d[5] = 5
    return list(it)

def delreinsert():
    d = {1: 1, 2: 2, 3: 3}
    it = iter(d)
    del d[1]
    d[1] = 1
    return list(it)

def popins():
    d = {1: 1, 2: 2, 3: 3}
    it = iter(d)
    next(it)
    d.popitem()
    d[3] = 3
    return list(it)

def changed():
    d = {1: 1, 2: 2}
    for k in d:
        d[k + 10] = 1

def keyschanged():
    d = {1: 1, 2: 2, 3: 3}
    it = iter(d)
    next(it)
    del d[2]
    d[9] = 9
    return list(it)

def rev():
    d = {1: 1, 2: 2, 3: 3, 4: 4}
    d.popitem()
    d[7] = 7
    return list(reversed(d))

def revmut():
    d = {1: 1, 2: 2, 3: 3}
    it = reversed(d)
    next(it)
    del d[2]
    d[8] = 8
    return list(it)

def resize_under():
    d = {i: i for i in range(5)}
    it = iter(d)
    next(it)
    del d[0]
    for i in range(5, 6):
        d[i] = i
    d.pop(5)
    return list(it)

def popitem_holes():
    d = {i: i for i in range(6)}
    del d[5]
    del d[4]
    p = d.popitem()
    d["a"] = 1
    return p, list(d)

for name, fn in list(globals().items()):
    if callable(fn) and name not in ("trial",):
        trial(name, fn)
