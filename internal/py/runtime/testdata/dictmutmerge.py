import sys
gs = sys.getsizeof
log = []
class K:
    def __init__(s, n, h, hook=None): s.n = n; s.h = h; s.hook = hook
    def __hash__(s): return s.h
    def __eq__(s, o):
        log.append("eq%s,%s" % (s.n, o.n if isinstance(o, K) else o))
        if s.hook:
            f = s.hook; s.hook = None; f()
        return isinstance(o, K) and s.n == o.n
    def __repr__(s): return "K%s" % s.n
def show(tag, d):
    print(tag, gs(d), d.__sizeof__(), list(d.items()), log[:]); log.clear()
def grow(d, n):
    def f():
        for i in range(n): d[100 + i] = i
    return f
# not found: the lookup's __eq__ resizes the dict
d = {K(1, 5): 1}
for k in d: k.hook = grow(d, 10)
d[K(2, 5)] = 2; show("grow-miss", d)
# found: the lookup's __eq__ resizes the dict, then the key is found again
d = {K(1, 5): 1}
for k in d: k.hook = grow(d, 10)
d[K(1, 5)] = 2; show("grow-hit", d)
# the lookup's __eq__ deletes the stored key
d = {K(1, 5): 1, 2: 2}
def rm():
    for k in list(d):
        if isinstance(k, K): del d[k]
for k in d:
    if isinstance(k, K): k.hook = rm
d[K(1, 5)] = 3; show("del-hit", d)
# update: the target's __eq__ clears the target mid-merge
tgt = {K(1, 5): 0, "x": 0}
src = {K(2, 5): 2, K(3, 6): 3, "y": 4}
for k in tgt:
    if isinstance(k, K): k.hook = tgt.clear
tgt.update(src); show("upd-clear-tgt", tgt)
# update: the target's __eq__ grows the target mid-merge
tgt = {K(1, 5): 0}
src = {K(2, 5): 2, K(3, 6): 3}
for k in tgt: k.hook = grow(tgt, 10)
tgt.update(src); show("upd-grow-tgt", tgt)
# setdefault: hit after the dict resized during the lookup
d = {K(1, 5): 1}
for k in d: k.hook = grow(d, 10)
print("sd-grow-hit", d.setdefault(K(1, 5), 9)); show("sd-grow-hit", d)
# fromkeys over a dict whose keys collide: stored hashes, eq calls between source keys
s = {K(1, 3): 0, K(2, 3): 0, K(3, 4): 0}
show("fk-coll", dict.fromkeys(s))
st = {K(1, 3), K(2, 4)}
show("fk-set-coll", dict.fromkeys(st, 0) and {})
