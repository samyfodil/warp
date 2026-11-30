def mix16(n):
    t = 0
    for i in range(n):
        t += i * 53 % 37
    return t


print(mix16(71))

import types, keyword, reprlib, colorsys, graphlib, getopt, html, atexit, builtins, sys, os, re

def f(self, x):
    return (self, x)
class C:
    def m(self):
        pass
print(types.FunctionType is type(f), types.MethodType(f, 7)(8), isinstance(C().m, types.MethodType))
print(types.GenericAlias, types.UnionType, types.NoneType, types.EllipsisType, types.ModuleType)
mod = types.ModuleType('mymod', 'docs')
mod.x = 3
print(mod, mod.__name__, mod.__doc__, mod.x, sys, os)
ns = types.SimpleNamespace(a=1, b='two')
ns.c = [3]
print(ns, ns == types.SimpleNamespace(a=1, b='two', c=[3]), types.SimpleNamespace(y=1))
try:
    types.SimpleNamespace({})
except TypeError as e:
    print(e)
d = {'a': 1}
d.update({'b': 2}, c=3, a=0)
d.update(z=9)
d.update()
print(d)
print(isinstance(len, types.BuiltinFunctionType), isinstance((x for x in ()), types.GeneratorType))
Meta = types.new_class('Meta', (), {}, lambda ns: ns.update(hello=lambda self: 'hi'))
print(Meta.__name__, Meta().hello(), types.resolve_bases((int,)), types.prepare_class('X')[0])
mp = types.MappingProxyType({'k': 1})
print(mp['k'], len(mp), 'k' in mp)
try:
    mp['k'] = 2
except TypeError as e:
    print(e)

print(keyword.iskeyword('def'), keyword.iskeyword('match'), keyword.issoftkeyword('match'), len(keyword.kwlist), keyword.softkwlist)

print(reprlib.repr(list(range(100))), reprlib.repr('x' * 100), reprlib.repr({i: i for i in range(10)}))
print(reprlib.repr(set(range(20))), reprlib.repr((1,)), reprlib.repr(10 ** 50), reprlib.repr([[[[[[[1]]]]]]]))
r = reprlib.Repr(maxlist=2)
print(r.repr([1, 2, 3]), r.repr(frozenset()), reprlib.repr(frozenset({3, 1, 2})))
class Node:
    def __init__(self):
        self.child = self
    @reprlib.recursive_repr()
    def __repr__(self):
        return f'Node({self.child!r})'
print(Node())

print(colorsys.rgb_to_hsv(0.2, 0.4, 0.4), colorsys.hsv_to_rgb(0.5, 0.5, 0.4))
print(colorsys.rgb_to_hls(1.0, 0.5, 0.0), colorsys.hls_to_rgb(0.1, 0.5, 1.0), colorsys.rgb_to_yiq(0.5, 0.5, 0.5))
print(colorsys.yiq_to_rgb(0.5, 0.1, 0.1))

ts = graphlib.TopologicalSorter({'d': {'b', 'c'}, 'b': {'a'}, 'c': {'a'}})
order = list(ts.static_order())
print(order[0], order[-1], sorted(order[1:3]))
ts = graphlib.TopologicalSorter()
ts.add(3, 2, 1)
ts.add(1, 0)
print(list(ts.static_order()))
try:
    graphlib.TopologicalSorter({1: {2}, 2: {1}}).prepare()
except graphlib.CycleError as e:
    print(type(e).__name__, e.args[0], sorted(e.args[1]))

print(getopt.getopt(['-a', '-bval', '--long=x', 'rest', '-c'], 'ab:c', ['long=']))
print(getopt.gnu_getopt(['file', '-a', '--verbose', 'more'], 'a', ['verbose']))
try:
    getopt.getopt(['-z'], 'a')
except getopt.GetoptError as e:
    print(e, e.opt)
try:
    getopt.getopt(['--ver'], '', ['verbose', 'version'])
except getopt.GetoptError as e:
    print(e)

print(html.escape('<a href="x">&\'</a>'), html.escape('"q"', quote=False))
print(html.unescape('&lt;p&gt; &amp;amp; &#39; &#x27; &copy; &eacute; &notanentity; &amp'))

print(builtins.len('abc'), builtins.int is int, builtins.ValueError is ValueError, getattr(builtins, 'None') is None, 'print' in dir(builtins))

def bye(who):
    print('bye', who)
atexit.register(bye, 'first')
atexit.register(bye, who='second')
@atexit.register
def last():
    print('decorated handler')
atexit.register(print, 'unregistered')
atexit.unregister(print)
print('end of main')
