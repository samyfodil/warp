# Code that looks at frames while hot: _getframe, f_back chains, f_locals, locals(), tracebacks with
# line numbers of calls that fail inside builtins, settrace/setprofile counts, recursion limits,
# generators and coroutines suspended in hot calls, exception chaining through hot sites.
import sys
import traceback


def inner(x):
    f = sys._getframe(1)
    return f.f_code.co_name, f.f_lineno - f.f_code.co_firstlineno, sorted(k for k in f.f_locals if k != "x")


def outer(x):
    a = 1
    b = [x]
    return inner(x)


for i in range(300):
    r = outer(i)
print(r)


def depth():
    n = 0
    f = sys._getframe()
    while f:
        n += 1
        f = f.f_back
    return n


def recurse(n):
    return depth() if n == 0 else recurse(n - 1)


print([recurse(k) - recurse(0) for k in (0, 5, 17)])
for _ in range(200):
    recurse(10)
print(recurse(10) - recurse(0))


def tb_lines(f, *a):
    try:
        f(*a)
    except Exception as e:
        return [(fs.name, fs.lineno - tb_first(fs.name), fs.line) for fs in traceback.extract_tb(e.__traceback__)], type(e).__name__, str(e)


def tb_first(name):
    return globals()[name].__code__.co_firstlineno


def fails_len(x):
    y = 1
    return len(x)


def fails_getattr(x):
    return getattr(x, "nope")


def fails_index(x):
    return x[10]


def fails_call(x):
    return x()


def fails_div(x):
    return 1 // x


def fails_isinstance(x):
    return isinstance(x, 5)


def fails_add(x):
    return x + "s"


for f, a in ((fails_len, 5), (fails_getattr, 1), (fails_index, {}), (fails_index, [1]), (fails_call, 3),
             (fails_div, 0), (fails_isinstance, 1), (fails_add, 2)):
    for _ in range(300):
        try:
            f(a if f is not fails_index or a != {} else {})
        except Exception:
            pass
    print(f.__name__, tb_lines(f, a))

# settrace and setprofile see every call and line of hot functions
events = []


def tracer(frame, event, arg):
    if frame.f_code.co_name in ("hot", "callee"):
        events.append((event, frame.f_code.co_name))
    return tracer


def callee(x):
    return x + 1


def hot(n):
    t = 0
    for i in range(n):
        t = callee(t)
    return t


for _ in range(300):
    hot(3)
sys.settrace(tracer)
hot(3)
sys.settrace(None)
print(len(events), events[:6], events.count(("call", "callee")))
prof = []
sys.setprofile(lambda f, e, a: prof.append((e, getattr(a, "__name__", None) if e.startswith("c_") else f.f_code.co_name)))
hot(2)
len([1])
sys.setprofile(None)
print([p for p in prof if p[1] in ("hot", "callee", "len")])

# locals() and f_locals writes
def writes_locals():
    x = 1
    sys._getframe().f_locals["x"] = 2
    return x


def reads_locals():
    a, b = 1, 2
    return sorted(locals().items())


for _ in range(300):
    writes_locals()
    reads_locals()
print(writes_locals(), reads_locals())

# recursion limit through hot calls
def rec(n):
    return rec(n + 1)


old = sys.getrecursionlimit()
sys.setrecursionlimit(200)
for _ in range(3):
    try:
        rec(0)
    except RecursionError as e:
        print("RecursionError", str(e)[:35])
sys.setrecursionlimit(old)

# generators and coroutines kept alive across hot calls
def gen(n):
    for i in range(n):
        got = yield i
        if got:
            i += got


def drive():
    g = gen(5)
    out = [next(g), g.send(10), next(g)]
    g.close()
    return out


for _ in range(300):
    drive()
print(drive())


async def co(x):
    return x + 1


def run_co(x):
    c = co(x)
    try:
        c.send(None)
    except StopIteration as e:
        return e.value


for _ in range(300):
    run_co(1)
print(run_co(41))

# exception chaining and __context__ through hot sites
def chain(i):
    try:
        try:
            1 // 0
        except ZeroDivisionError:
            raise KeyError(i)
    except KeyError as e:
        return type(e.__context__).__name__, e.args


def reraise(i):
    try:
        len(i)
    except TypeError as e:
        raise ValueError("wrapped") from e


for i in range(300):
    chain(i)
print(chain(3))
for i in range(300):
    try:
        reraise(i)
    except ValueError as e:
        last = e
print(type(last.__cause__).__name__, last.__cause__.args)

# sys.exc_info and the current exception inside finally/with
def exc_flow(i):
    try:
        raise OSError(i)
    except OSError:
        return sys.exc_info()[1].args, len(traceback.extract_tb(sys.exc_info()[2]))
    finally:
        pass


for i in range(300):
    exc_flow(i)
print(exc_flow(5), sys.exc_info())
