import sys
gs = sys.getsizeof
# hot loops: each case run 3000 times, the first and the last result printed (machine code after warm-up)
def c_store_int():
    d = {}
    for i in range(7): d[i] = i
    return gs(d)
def c_str_then_int():
    d = {"a": 1}; d[1] = 2; return gs(d)
def c_lit_mix():
    x = 1
    return gs({"a": x, 2: x}), gs({2: x, "a": x}), gs({"a": x, "b": x, "c": x, "d": x, "e": x, 6: x}), gs({"a": x, "b": x, "c": x, "d": x, "e": x, "f": x})
def c_pop_ins():
    d = {1: 1, 2: 2, 3: 3, 4: 4, 5: 5}
    d.popitem(); d.popitem(); d[6] = 6; d[7] = 7; d[8] = 8
    return gs(d), list(d)
def c_pop_setdefault():
    d = {1: 1, 2: 2, 3: 3, 4: 4, 5: 5}
    d.popitem(); d.setdefault(6, 6); d.setdefault(7, 7)
    return gs(d), list(d)
def c_pop_update():
    d = {1: 1, 2: 2, 3: 3, 4: 4, 5: 5}
    d.popitem(); d.popitem(); d.update({7: 7, 8: 8})
    return gs(d), list(d)
def c_pop_copy():
    d = {1: 1, 2: 2, 3: 3, 4: 4, 5: 5}
    d.popitem(); d.popitem(); c = d.copy(); c[9] = 9; c[10] = 10; c[11] = 11
    return gs(d), gs(c), list(c)
def c_del_copy():
    d = {i: i for i in range(10)}
    for i in range(7): del d[i]
    c = d.copy(); e = dict(d); f = {**d}
    return gs(c), gs(e), gs(f)
def c_clear_reuse():
    d = {1: 1, 2: 2}; d.clear(); r = [gs(d)]; d["a"] = 1; r.append(gs(d)); d[1] = 1; r.append(gs(d))
    d.clear(); d[2] = 2; r.append(gs(d)); return r
def c_clear_big():
    d = {i: i for i in range(20)}; d.clear(); r = gs(d); d["s"] = 1; return r, gs(d)
def c_sd_empty():
    d = {}; d.setdefault(1, 1); a = gs(d); e = {}; e.setdefault("a", 1); e.setdefault(2, 2); return a, gs(e)
def c_sd_conv():
    d = {"a": 1, "b": 2}; d.setdefault(3, 3); return gs(d)
def c_update_conv():
    d = {"a": 1, "b": 2}; d.update({1: 1}); e = {"a": 1}; e.update({"b": 1, "c": 2}); return gs(d), gs(e)
def c_update_room():
    d = {1: 1, 2: 2, 3: 3, 4: 4}; d.update({1: 0, 2: 0, 3: 0, 4: 0, 5: 5, 6: 6}); return gs(d), list(d)
def c_kw():
    def f(**k): return k
    return gs(f(a=1, b=2)), gs(f(a=1, b=2, c=3, d=4, e=5, f=6))
def c_popitem_all():
    d = {i: i for i in range(12)}
    while len(d) > 3: d.popitem()
    d[100] = 1
    return gs(d), d.__sizeof__(), list(d)
def c_or():
    a = {1: 1, 2: 2, 3: 3}; del a[2]
    b = a | {"x": 1}; a |= {4: 4}; return gs(b), gs(a)
cases = [c_store_int, c_str_then_int, c_lit_mix, c_pop_ins, c_pop_setdefault, c_pop_update, c_pop_copy,
         c_del_copy, c_clear_reuse, c_clear_big, c_sd_empty, c_sd_conv, c_update_conv, c_update_room, c_kw,
         c_popitem_all, c_or]
for c in cases:
    first = c()
    bad = None
    for i in range(3000):
        r = c()
        if r != first and bad is None: bad = (i, r)
    print(c.__name__, first, bad)
