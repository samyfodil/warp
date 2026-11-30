def square(x):
    return x * x

def build(n):
    xs = []
    for i in range(n):
        xs.append(square(i))
    return xs

xs = build(10)
print(xs, len(xs), xs[0], xs[-1], xs[3] + xs[4])
xs[0] = 'zero'
xs[-1] += 1
print(xs[0], xs[9])
t = (1, 'two', 3.0, None, True)
print(t, len(t), t[1], (7,), ())
a, b, c = 1, [2, 3], 'x'
print(a, b, c)
for k, v in [(1, 'a'), (2, 'b')]:
    print(k, v)
d = {'one': 1, 2: 'two', (3, 4): [5]}
d['four'] = 4
d[2] = 'TWO'
print(d, len(d), d['one'], d[(3, 4)], d.get('nope'), d.get('nope', 0))
print('one' in d, 'zero' in d, 2 not in d, 1 == 1.0, {1: 'a'}[True])
big = {}
for i in range(1000):
    big[i] = i * 2
print(len(big), big[999], big[500], sum(big.values()), sum(big))
print(list(big.keys())[3], sorted({3: 1, 1: 2, 2: 3}), list(d.items())[0])
s = 'héllo wörld'
print(len(s), s[1], s[-1], s.upper(), s.split(), '-'.join(['a', 'b', 'c']))
print(list('abc'), tuple(range(3)), list(range(10, 0, -3)))
print(range(5), range(1, 10, 2), len(range(0, 100, 7)), 49 in range(0, 100, 7), 50 in range(0, 100, 7))
ys = [5, 3, 8, 1]
ys.sort()
ys.reverse()
ys.insert(1, 99)
print(ys, ys.pop(), ys.pop(0), ys, ys.index(5), ys.count(3))
print(min(ys), max(ys), min(4, 2, 9), max('a', 'b'), abs(-7), abs(-2.5), sum([1.5, 2.5]))
print(str([1, 'a', "it's", 'say "hi"']), repr('tab\there'), str(None), [None, True])
print(int('42'), int(-3.9), float('2.5'), float(3), bool([]), bool([0]), str(12) + 'x')
print([1, 2] == [1, 2], (1, 2) < (1, 3), [1, 2] < [1, 2, 0], (1, 'a') == (1, 'a'), [1] != (1,))
r = [1]
r.append(r)
print(r)
n = None
print(n is None, n is not None, xs is xs, [] is [])
words = 'the quick brown the lazy the end'.split()
counts = {}
for w in words:
    counts[w] = counts.get(w, 0) + 1
print(counts)
total = 0
for ch in 'abc':
    total += len(ch)
for key in {'p': 1, 'q': 2}:
    print(key)
print(total)
print('ab' * 3, 3 * [1, 2], (1,) * 2, [1] + [2], (1,) + (2,), 'a' + 'b', 'x' * -1, [0] * 0)
