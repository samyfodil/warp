import inspect, sys, traceback, warnings

# Values, send and return values through a chain of yield from.
def leaf(n):
    got = []
    for i in range(n):
        x = yield i
        got.append(x)
    return got

def mid(depth, n):
    if depth == 0:
        r = yield from leaf(n)
    else:
        r = yield from mid(depth - 1, n)
    return [depth] + r[:1]

g = mid(5, 4)
out = [next(g)]
try:
    while True:
        out.append(g.send(len(out) * 10))
except StopIteration as e:
    print("send chain", out, e.value)

print("list", list(mid(50, 3)))

# The innermost generator sees the parked frames on the stack.
def look():
    yield "start"
    f = sys._getframe(1)
    names = []
    while f is not None and len(names) < 6:
        names.append((f.f_code.co_name, f.f_lineno, sorted(k for k in f.f_locals if k in ("depth", "n", "r"))))
        f = f.f_back
    yield names
    yield [fi.function for fi in inspect.stack()[:5]]
    yield sys._getframe(2).f_locals["depth"]

def outer(depth):
    if depth == 0:
        yield from look()
    else:
        yield from outer(depth - 1)

o = outer(3)
for v in o:
    print("stack", v)

# gi_running and gi_frame of a parked generator, seen from inside the chain.
who = []
def watch():
    yield "ready"
    top, second = who
    yield (top.gi_running, second.gi_running, top.gi_frame.f_lineno - wrap.__code__.co_firstlineno, top.gi_frame.f_code.co_name)
    try:
        next(top)
    except ValueError as e:
        yield str(e)
    yield top.gi_yieldfrom, second.gi_yieldfrom

def wrap(k):
    yield from (wrap(k - 1) if k else watch())

top = wrap(2)
print("running", next(top))
who[:] = [top, top.gi_yieldfrom]
for v in top:
    print("running", v)
print("suspended", top.gi_running, top.gi_frame)

# An exception from the innermost goes up through every level, with each in the traceback.
def boom():
    yield 1
    raise KeyError("deep")

def chain(k):
    if k == 0:
        yield from boom()
    else:
        yield from chain(k - 1)

c = chain(3)
next(c)
try:
    next(c)
except KeyError as e:
    print("raised", repr(e), [fs.name for fs in traceback.extract_tb(e.__traceback__)])

# A level that handles its delegate's exception and goes on.
def catcher():
    try:
        yield from chain(2)
    except KeyError:
        yield "caught"
    yield "after"

print("catch", list(catcher()))

# throw and close through a chain.
def guard(log):
    try:
        yield 1
        yield 2
    except ValueError as e:
        log.append("guard got " + str(e))
        yield "recovered"
    finally:
        log.append("guard finally")

def relay(log, k):
    try:
        if k:
            yield from relay(log, k - 1)
        else:
            yield from guard(log)
    finally:
        log.append("relay finally %d" % k)

log = []
r = relay(log, 2)
print("throw", next(r), r.throw(ValueError("x")), log)
r.close()
print("close", log)

# A delegate that finishes in the middle of the chain hands its value up.
def two():
    a = yield from leaf(2)
    b = yield from leaf(1)
    return a, b

def top():
    v = yield from two()
    yield ("top got", v)

t = top()
print("finish", [t.send(None if i == 0 else i) for i in range(4)])

# The recursion limit counts the parked frames.
def nest(k):
    yield k
    yield from nest(k + 1)

old = sys.getrecursionlimit()
sys.setrecursionlimit(300)
deep = nest(0)
count = 0
try:
    for _ in deep:
        count += 1
except RecursionError as e:
    print("recursion", 250 < count < 300, str(e))
sys.setrecursionlimit(old)

# warnings point at the frame stacklevel names.
def warner():
    yield 0
    warnings.warn("w", stacklevel=2)
    yield 1

def wouter():
    yield from warner()

with warnings.catch_warnings(record=True) as ws:
    warnings.simplefilter("always")
    list(wouter())
    print("warn", [(w.lineno - wouter.__code__.co_firstlineno, w.filename == __file__) for w in ws])
