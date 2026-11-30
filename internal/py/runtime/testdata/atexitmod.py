import atexit, sys
print([n for n in dir(atexit) if not n.startswith('__')], atexit.__doc__.splitlines()[0])
def f(*a, **k): print('f', a, k)
atexit.register(f, 1, x=2); atexit.register(f, 3); print(atexit._ncallbacks()); atexit.unregister(f); print(atexit._ncallbacks())
def bad(): raise ValueError('boom')
atexit.register(bad)
atexit.register(lambda: sys.exit(3))
atexit.register(print, 'a', 'b', sep='-')
class E:
    def __eq__(self, o): raise RuntimeError('eq')
    def __call__(self): print('E called')
atexit.register(E())
try: atexit.unregister(f)
except RuntimeError as e: print('unreg', e)
try: atexit.register()
except TypeError as e: print(e)
try: atexit.register(5)
except TypeError as e: print(e)
print(atexit.register(f, 9) is f)
atexit.register(lambda: print('last-registered runs first'))


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
