//go:build amd64 || arm64

package runtime

import "testing"

// TestCoreDictCallbacks runs dict.get, pop and setdefault's machine code through each __hash__ and
// __eq__ it cannot decide (coreout.OutCall): the calls in CPython's order (the entries under a hash
// oldest first, the stored key's __eq__), a dict an __eq__ changed searched again, the KeyError
// holding the key, a popped key's death before its argument's, the table grown by a setdefault, and a
// dict whose entries are not a hash table.
func TestCoreDictCallbacks(t *testing.T) {
	r, _ := kernelRuntime(t)
	const src = `
log = []
class K:
    def __init__(self, n, h): self.n = n; self.h = h
    def __hash__(self):
        log.append(('h', self.n))
        return self.h
    def __eq__(self, o):
        log.append(('e', self.n, getattr(o, 'n', o)))
        return isinstance(o, K) and o.n == self.n
d = {K(0, 7): 'a', K(1, 7): 'b', K(2, 7): 'c', 5: 'five'}
log.clear()
assert d.get(K(2, 7)) == 'c'
assert log == [('h', 2), ('e', 0, 2), ('e', 1, 2), ('e', 2, 2)], log
log.clear()
assert d.get(K(3, 7), 'none') == 'none'
assert log == [('h', 3), ('e', 0, 3), ('e', 1, 3), ('e', 2, 3)], log
assert d.get(5) == 'five' and d.get(6) is None
log.clear()
assert d.setdefault(K(1, 7), 'x') == 'b'
assert log == [('h', 1), ('e', 0, 1), ('e', 1, 1)], log
assert d.setdefault(K(4, 7), 'x') == 'x' and len(d) == 5
assert d.pop(K(4, 7)) == 'x' and len(d) == 4
try:
    d.pop(K(9, 7))
    assert False
except KeyError as e:
    assert e.args[0].n == 9, e.args
assert d.pop(K(9, 7), 'dflt') == 'dflt'

class Bad:
    def __hash__(self): raise ValueError('hash')
for f in (d.get, d.pop, d.setdefault):
    try:
        f(Bad())
        assert False
    except ValueError as e:
        assert e.args == ('hash',)
try:
    d.get([])
    assert False
except TypeError as e:
    assert str(e) == "unhashable type: 'list'", e

m = {K(1, 5): 'old'}
class Mut(K):
    __hash__ = K.__hash__
    def __eq__(self, o):
        log.append('mut')
        if 'new' not in m.values():
            m.clear()
            m[K(1, 5)] = 'new'
        return False
log.clear()
assert m.get(Mut(1, 5)) is None and list(m.values()) == ['new']
assert log[:2] == [('h', 1), 'mut'] and log.count('mut') == 2, log
n = {K(1, 5): 'old'}
class Grow(K):
    __hash__ = K.__hash__
    def __eq__(self, o):
        for i in range(20):
            n[i + 100] = i
        return False
assert n.pop(Grow(2, 5), 'gone') == 'gone' and len(n) == 21

grown = dict.fromkeys(range(8))
for i in range(8, 100):
    assert grown.setdefault(i, i) == i
assert len(grown) == 100 and list(grown) == list(range(100))
s = {'a': 1}
for i in range(50):
    assert s.setdefault('k%d' % i, i) == i and s.get('k%d' % i) == i
assert len(s) == 51 and s.pop('k7') == 7 and 'k7' not in s

dl = []
class D:
    def __init__(self, n): self.n = n
    def __del__(self): dl.append(self.n)
    def __hash__(self): return 1
    def __eq__(self, o): return isinstance(o, D) and o.n % 10 == self.n % 10
e = {D(1): D(100)}
v = e.pop(D(11))
assert dl == [1, 11], dl
del v
assert dl == [1, 11, 100], dl

class C: pass
o = C()
o.x = 1
od = o.__dict__
assert od.get('x') == 1 and od.get('y', 3) == 3
assert od.setdefault('y', 5) == 5 and o.y == 5 and od.setdefault('y', 6) == 5
assert od.pop('x') == 1 and not hasattr(o, 'x')
try:
    od.pop('x')
    assert False
except KeyError as e:
    assert e.args == ('x',)
assert od.pop('x', 0) == 0
assert od.get(K(1, 3)) is None and od.setdefault(2, "two") == "two" and od[2] == "two"
`
	if err := r.Exec("<dict>", src); err != nil {
		t.Fatal(err)
	}
}

// TestCoreSetCallbacks runs set.add, discard and remove's machine code through each __hash__ and
// __eq__ it cannot decide: the probe's calls in CPython's order, a set an __eq__ changed probed
// again, the table resized past 3/5 full by a call to Go, the KeyError holding the key, and a removed
// key's death before its argument's.
func TestCoreSetCallbacks(t *testing.T) {
	r, _ := kernelRuntime(t)
	const src = `
log = []
class K:
    def __init__(self, n, h): self.n = n; self.h = h
    def __hash__(self):
        log.append(('h', self.n))
        return self.h
    def __eq__(self, o):
        log.append(('e', self.n, getattr(o, 'n', o)))
        return isinstance(o, K) and o.n == self.n
s = {K(0, 7), K(1, 7), K(2, 7)}
log.clear()
assert s.add(K(2, 7)) is None and len(s) == 3
assert log == [('h', 2), ('e', 0, 2), ('e', 1, 2), ('e', 2, 2)], log
log.clear()
s.add(K(3, 7))
assert len(s) == 4 and log == [('h', 3), ('e', 0, 3), ('e', 1, 3), ('e', 2, 3)], log
s.discard(K(1, 7))
assert sorted(k.n for k in s) == [0, 2, 3]
s.remove(K(0, 7))
try:
    s.remove(K(9, 7))
    assert False
except KeyError as e:
    assert e.args[0].n == 9, e.args
assert s.discard(K(9, 7)) is None and len(s) == 2

class Bad:
    def __hash__(self): raise ValueError('hash')
for f in (s.add, s.discard, s.remove):
    try:
        f(Bad())
        assert False
    except ValueError as e:
        assert e.args == ('hash',)
try:
    s.add([])
    assert False
except TypeError as e:
    assert str(e) == "unhashable type: 'list'", e

m = {K(1, 5)}
class Mut(K):
    __hash__ = K.__hash__
    def __eq__(self, o):
        log.append('mut')
        if log.count('mut') == 1:
            m.clear()
            m.add(K(2, 5))
        return False
log.clear()
m.add(Mut(1, 5))
assert len(m) == 2 and log.count('mut') == 2, log

g = set()
for i in range(500):
    g.add(i)
    assert len(g) == i + 1
for i in range(0, 500, 2):
    g.remove(i)
assert sorted(g) == list(range(1, 500, 2))
for i in range(1000, 1100):
    g.add('s%d' % i)
assert len(g) == 350 and 'i' not in g

dl = []
class D:
    def __init__(self, n): self.n = n
    def __del__(self): dl.append(self.n)
    def __hash__(self): return 1
    def __eq__(self, o): return isinstance(o, D) and o.n % 10 == self.n % 10
e = {D(1)}
e.remove(D(11))
assert dl == [1, 11], dl
`
	if err := r.Exec("<set>", src); err != nil {
		t.Fatal(err)
	}
}

// TestCoreSortCallbacks runs list.sort and sorted's machine code through the keys and comparisons it
// cannot decide: keys made once each in order, a stable sort (also reversed), __lt__ called on the
// right item first, a list emptied meanwhile and "modified during sort" when it grew, the list left
// holding its items after a key or a comparison raised, and the keys dead before the list is back.
func TestCoreSortCallbacks(t *testing.T) {
	r, _ := kernelRuntime(t)
	const src = `
log = []
class P:
    def __init__(self, n, tag): self.n = n; self.tag = tag
    def __lt__(self, o):
        log.append((self.tag, o.tag))
        return self.n < o.n
    def __repr__(self): return '%d%s' % (self.n, self.tag)
xs = [P(2, 'a'), P(1, 'b'), P(2, 'c'), P(1, 'd'), P(0, 'e')]
assert repr(sorted(xs)) == '[0e, 1b, 1d, 2a, 2c]', sorted(xs)
assert repr(sorted(xs, reverse=True)) == '[2a, 2c, 1b, 1d, 0e]'
assert repr(sorted(xs, key=lambda p: p.n)) == '[0e, 1b, 1d, 2a, 2c]'
log.clear()
two = [P(2, 'x'), P(1, 'y')]
two.sort()
assert log == [('y', 'x')] and repr(two) == '[1y, 2x]', log
calls = []
def key(v):
    calls.append(v)
    return -v
ys = [3, 1, 2, 5, 4]
ys.sort(key=key)
assert calls == [3, 1, 2, 5, 4] and ys == [5, 4, 3, 2, 1], calls
pairs = [(1, 'a'), (0, 'b'), (1, 'c'), (0, 'd'), (1, 'e')]
assert sorted(pairs, key=lambda t: t[0]) == [(0, 'b'), (0, 'd'), (1, 'a'), (1, 'c'), (1, 'e')]
assert sorted(pairs, key=lambda t: t[0], reverse=True) == [(1, 'a'), (1, 'c'), (1, 'e'), (0, 'b'), (0, 'd')]
p6 = [(2, 'a'), (0, 'b'), (1, 'c'), (0, 'd'), (2, 'e'), (1, 'f')]
assert sorted(p6, key=lambda t: t[0], reverse=True) == [(2, 'a'), (2, 'e'), (1, 'c'), (1, 'f'), (0, 'b'), (0, 'd')]
assert sorted(p6, key=lambda t: t[0]) == [(0, 'b'), (0, 'd'), (1, 'c'), (1, 'f'), (2, 'a'), (2, 'e')]
assert sorted([2.5, -0.0, 0.0, -1, 3]) == [-1, -0.0, 0.0, 2.5, 3]
assert sorted(['b', 'é', 'a', 'ab', '', 'z']) == ['', 'a', 'ab', 'b', 'z', 'é']
assert sorted(range(200, 0, -1)) == list(range(1, 201))
assert sorted(iter([3, 1, 2]), key=None) == [1, 2, 3]
assert sorted({3: 'a', 1: 'b'}) == [1, 3]

seen = []
grow = [3, 1, 2]
def watch(v):
    seen.append(len(grow))
    grow.append(9)
    return v
try:
    grow.sort(key=watch)
    assert False
except ValueError as e:
    assert str(e) == 'list modified during sort', e
assert seen == [0, 1, 2] or seen == [0, 0, 0], seen
assert grow == [1, 2, 3], grow

bad = [3, 1, 2, 0]
def boom(v):
    if v == 2:
        raise KeyError(v)
    return v
try:
    bad.sort(key=boom)
    assert False
except KeyError as e:
    assert e.args == (2,)
assert sorted(bad) == [0, 1, 2, 3]
mixed = [3, 'a', 1]
try:
    mixed.sort()
    assert False
except TypeError as e:
    assert "'<' not supported between instances of" in str(e), e
assert sorted(map(repr, mixed)) == sorted(map(repr, [3, 'a', 1]))
try:
    sorted([1], foo=1)
    assert False
except TypeError as e:
    assert str(e) == "'foo' is an invalid keyword argument for sort()", e
try:
    [1].sort(1)
    assert False
except TypeError as e:
    assert str(e) == 'sort() takes no positional arguments', e
try:
    sorted()
    assert False
except TypeError as e:
    assert str(e) == 'sorted expected 1 argument, got 0', e

dl = []
class K:
    def __init__(self, n): self.n = n
    def __del__(self): dl.append(self.n)
    def __lt__(self, o): return self.n < o.n
zs = [5, 3, 4]
zs.sort(key=K)
assert zs == [3, 4, 5] and sorted(dl) == [3, 4, 5], dl
`
	if err := r.Exec("<sort>", src); err != nil {
		t.Fatal(err)
	}
}
