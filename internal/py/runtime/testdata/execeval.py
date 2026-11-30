def mix(n):
    t = 0
    for i in range(n):
        t += i * 37 % 19
    return t


print(mix(90))
import sys
g = {}
exec('x = 1', g)
print(type(g['__builtins__']).__name__, sorted(g))
print(eval('1+1', {}), eval('  2*3'), eval(b'4'))
def f():
    a = 1
    exec('a = 2; b = 3')
    print(a, 'b' in locals(), locals()['b'])
f()
l = {}
exec('y = 5\ndef h(): return y', {}, l)
try:
    l['h']()
except NameError as e:
    print('NameError', e)
exec('global z\nz = 1', g, l)
print('z' in g, 'z' in l)
def k(q):
    return q
try:
    exec(k.__code__)
except TypeError as e:
    print('TypeError', e)
c = compile('1+2', 'f.py', 'eval')
print(c.co_filename, c.co_name, eval(c))
try:
    compile(c, 'x', 'exec')
except TypeError as e:
    print(e)
exec(compile('5\n', 's', 'single'))
exec(compile('if 1:\n  6\n  None\n  7\n', 's', 'single'))
print(_)
for src, mode in (('1\n2\n', 'single'), ('x =', 'exec'), ('1 +', 'eval')):
    try:
        compile(src, 'name.py', mode)
    except SyntaxError as e:
        print(type(e).__name__, e.filename, e.lineno, repr(e.text))
try:
    compile('x\x00', 's', 'exec')
except SyntaxError as e:
    print(e.msg)
for bad in (([], ()), ('x', 'nomode')):
    try:
        compile('1', 's', bad[1]) if isinstance(bad[0], str) else exec('x=1', {}, 5)
    except (TypeError, ValueError) as e:
        print(type(e).__name__, e)
for l2 in ([], (), 'ab', 5):
    try:
        exec('x=1', {}, l2)
    except Exception as e:
        print(type(e).__name__, e)
class M:
    def __getitem__(s, k):
        raise KeyError(k)
    def __setitem__(s, k, v):
        print('set', k, v)
exec('x=1\nprint(len)', {}, M())
for args in ((5,), ('1', []), ('1', M())):
    try:
        eval(*args)
    except TypeError as e:
        print('TypeError', e)
x = 10
print(eval('x * 2'), eval('x', {'x': 3}), eval('x + y', {'x': 1}, {'y': 2}))
exec('w = 99')
print(w)
ns = {}
exec(compile(b'# -*- coding: latin-1 -*-\ns = "\xe9"\n', 'b', 'exec'), ns)
print(ns['s'], len(ns['s']))
code = compile('def sq(n):\n    return n * n\nr = sq(7)\n', 'mod', 'exec')
d = {}
exec(code, d)
d2 = {'__name__': 'm2'}
exec(code, d2)
print(d['r'], d['sq'].__code__.co_filename, d['sq'].__module__, d2['sq'] is d['sq'], d2['sq'].__module__)
print(eval(compile('[i*i for i in range(4)]', '<x>', 'eval')))
try:
    exec('raise ValueError("boom")')
except ValueError as e:
    print('caught', e)
ns3 = {}
exec('import math\nv = math.sqrt(16)', ns3)
print(ns3['v'])
def mk():
    z = 5
    def inner():
        return z
    return inner
inn = mk()
print(eval(inn.__code__, {}, None) if False else exec(inn.__code__, {}, None, closure=inn.__closure__))
e = SyntaxError('m', ('f.py', 3, 2, 'abc\n', 3, 4))
print(e, e.msg, e.filename, e.lineno, e.offset, repr(e.text), e.end_lineno, e.end_offset)
print(SyntaxError('m', (None, 5, None, None)), SyntaxError('only'), SyntaxError('m', ('/a/b/c.py', None, None, None)))
e.lineno = 9
print(e)
sys.displayhook(None)
sys.displayhook(41)
print(_)
