# dict.update, dict(), {**d} and dict.copy from a dict: CPython's dict_merge stores each entry under
# the hash it carries (no __hash__ call), walks the source live, and fails when the source gains an
# entry or is cleared while a key's __eq__ runs. No two keys of src share a hash: into an empty
# target CPython may clone the source's keys (no __eq__ between them), which warp does not model.

log = []


class H:
    def __init__(self, n, hv=None, on_eq=None):
        self.n = n
        self.hv = n if hv is None else hv
        self.on_eq = on_eq

    def __hash__(self):
        log.append(("hash", self.n))
        return self.hv

    def __eq__(self, other):
        log.append(("eq", self.n, getattr(other, "n", other)))
        if self.on_eq:
            f, self.on_eq = self.on_eq, None
            f()
        return isinstance(other, H) and self.n == other.n

    def __repr__(self):
        return "H(%d)" % self.n


src = {H(1): "a", H(2): "b", H(3): "c"}
for name, f in (
    ("update empty", lambda: {}.update(src)),
    ("update full", lambda: {"x": 0, H(9, 2): 9, H(8, 3): 8}.update(src)),
    ("dict()", lambda: dict(src)),
    ("unpack", lambda: {**src}),
    ("unpack after", lambda: {"y": 1, **src}),
    ("copy", lambda: src.copy()),
    ("self", lambda: src.update(src)),
):
    log.clear()
    f()
    print(name, log)

# the source gains an entry while a target key's __eq__ runs
s = {H(5, 7): "s5", H(6, 7): "s6"}
t = {H(4, 7, lambda: s.__setitem__(H(8, 99), "late")): "t4"}
log.clear()
try:
    t.update(s)
except RuntimeError as e:
    print("RuntimeError", e)
print(sorted(map(repr, t)), sorted(map(repr, s)), log)

# the source is cleared
s = {H(5, 7): "s5", H(6, 7): "s6"}
t = {H(4, 7, lambda: s.clear()): "t4"}
try:
    t.update(s)
except RuntimeError as e:
    print("RuntimeError", e)
print(sorted(map(repr, t)), len(s))

# the source loses a later entry: no error, the walk skips it
k6 = H(6, 7)
s = {H(5, 7): "s5", k6: "s6", H(10, 7): "s10"}
t = {H(4, 7, lambda: s.pop(k6)): "t4"}
log.clear()
t.update(s)
print(sorted(map(repr, t)), sorted(map(repr, s)))

# the target changes under its own key's __eq__
t = {}
t[H(11, 3, lambda: t.__setitem__("z", 26))] = "t11"
t.update({H(12, 3): "s12", "w": 23})
print(sorted(map(repr, t)))

# a value replaced in place keeps its key object
k1 = H(20)
t = {k1: "old"}
t.update({H(20): "new"})
print([(k is k1, v) for k, v in t.items()])


class Keys(dict):
    def __iter__(self):
        return iter(["q"])

    def keys(self):
        return ["q"]


log.clear()
print({}.update(Keys(q=1, r=2)) or "done", dict(Keys(q=1, r=2)))
