import contextvars as cv, _contextvars, threading
print([n for n in dir(_contextvars) if not n.startswith('__')])
for c in (cv.Context, cv.ContextVar, cv.Token):
    print(c, c.__module__, sorted(n for n in c.__dict__ if n in ('get', 'set', 'reset', 'run', 'copy', 'keys', 'items', 'values', 'name', 'var', 'old_value', 'MISSING')))
T = type(cv.Token.MISSING); print(T.__name__, T.__module__, T)
def t(f):
    try: print(repr(f()))
    except Exception as e: print(type(e).__name__ + ':', e)
v = cv.ContextVar('x', default=1); w = cv.ContextVar('w')
print(repr(v)[:30], repr(w)[:20], v.name, v.get(), w.get(7))
try: w.get()
except LookupError as e: print('LookupError', str(e).split(' at ')[0])
t(lambda: cv.ContextVar(1)); t(lambda: cv.ContextVar()); t(lambda: cv.Token()); t(lambda: cv.Context(1))
for c in (cv.Context, cv.ContextVar, cv.Token):
    try:
        class X(c): pass
    except TypeError as e: print(e)
tok = v.set(5); print(repr(tok)[:24], tok.var is v, tok.old_value is cv.Token.MISSING, repr(cv.Token.MISSING), v.get())
v.reset(tok); print(v.get())
for f in (lambda: v.reset(tok), lambda: w.reset(tok), lambda: v.reset(1)):
    try: f()
    except Exception as e: print(type(e).__name__, str(e).split(' at ')[0])
ctx = cv.copy_context(); print(type(ctx), v in ctx)
t2 = w.set(3); ctx2 = cv.copy_context(); print(ctx2[w], ctx2.get(w), list(ctx2.keys())[-1] is w, w in ctx2, type(ctx2.keys()).__name__, list(ctx2.items())[-1][1])
t(lambda: ctx2[1]); t(lambda: ctx2.get(1))
try: ctx2[v]
except KeyError as e: print('KeyError', str(e).split(' at ')[0])
print(ctx2.run(lambda: w.set(9) and w.get()), w.get(), ctx2[w])
try: ctx2.run(lambda: ctx2.run(lambda: 1))
except RuntimeError as e: print(str(e).split(' at ')[0])
t(lambda: ctx2.run())
print(cv.ContextVar[int], cv.Token[int], hash(v) == hash(v))
t(lambda: hash(ctx2))
print(ctx2 == ctx2.copy(), ctx2 == cv.Context(), len(cv.Context()))
res = []
th = threading.Thread(target=lambda: res.append((w.get(None), len(cv.copy_context())))); th.start(); th.join(); print(res)
t(lambda: v.set())
c3 = cv.Context()
def inner():
    w.set(42)
    return w.get()
print(c3.run(inner), c3[w], w.get())
it = iter(ctx2); w.set(100); print(len(list(it)) == len(ctx2))


# A numeric function, so the stress modes have native code to run.
def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
