# Functions of a module imported at run time run natively (docs/60): they read the module's
# globals, a builtin, a global rebound from outside after the import, and one the module never set.
import sys, os, tempfile, importlib
d = tempfile.mkdtemp()
with open(os.path.join(d, 'unitmod.py'), 'w') as f:
    f.write('''
SCALE = 2
OFFSET = 7


def total(n):
    s = 0
    for i in range(n):
        s = s + i * SCALE
    return s + OFFSET


def lengths(xs):
    t = 0
    for x in xs:
        t = t + len(x)
    return t


def late():
    return LATE


def fib(n):
    if n < 2:
        return n
    return fib(n - 1) + fib(n - 2)
''')
sys.path.insert(0, d)
m = importlib.import_module('unitmod')
for _ in range(3):
    print(m.total(1000), m.lengths(["ab", "cde", ""]), m.fib(15))
m.SCALE = 3
print(m.total(1000))
try:
    m.late()
except NameError as e:
    print("NameError", e)
m.LATE = "bound"
print(m.late())
len_ = len
import builtins
builtins.len = lambda x: 100
print(m.lengths(["ab"]))
builtins.len = len_
print(m.lengths(["ab"]))
# Code compiled by exec, run natively, then dropped with its unit once nothing refers to it.
acc = 0
for k in range(40):
    ns = {}
    exec("def f(n):\n    s = 0\n    for j in range(n):\n        s = s + j * %d\n    return s\n" % k, ns)
    acc = acc + ns["f"](50)
print(acc)
