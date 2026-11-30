import sys
import traceback

log = []

class Tracked:
    def __init__(self, name):
        self.name = name
    def __del__(self):
        log.append("del " + self.name)

def deep(i):
    if i % 5 == 4:
        raise ValueError("deep %d" % i)
    return i

def mid(i):
    try:
        a = i + 1
        b = a + 1
        c = b + 1
        return deep(i) + c
    except KeyError:
        return -100
    finally:
        log.append(i)

def outer(n):
    t = 0
    lines = []
    for i in range(n):
        try:
            x = i + 1
            y = x + 1
            z = y + 1
            t = t + mid(i) + z
        except ValueError:
            tb = sys.exc_info()[2]
            while tb.tb_next:
                tb = tb.tb_next
            lines.append(tb.tb_lineno)
            t = t - 1
        t = t + 1
    return t, sorted(set(lines)), sys.exc_info()

print(outer(30))
print(len(log))
log.clear()

def tb_text(n):
    out = []
    for i in range(n):
        try:
            a = i + 1
            b = a + 1
            c = b + 1
            if i == n - 1:
                deep(4)
        except ValueError:
            out.append(traceback.format_exc().replace(__file__, "F"))
    return out

for line in tb_text(40)[-1].splitlines():
    print(line)

def gen(n):
    for i in range(n):
        try:
            a = i + 1
            b = a + 1
            c = b + 1
            yield c
        except KeyError as e:
            yield "caught %s" % e
        finally:
            log.append("fin %d" % i)

g = gen(50)
vals = []
for k in range(20):
    vals.append(next(g))
vals.append(g.throw(KeyError("k")))
vals.append(next(g))
g.close()
print(vals, log[-3:], len(log))
log.clear()

def withdel(n):
    t = 0
    for i in range(n):
        try:
            o = Tracked("t%d" % i)
            a = i + 1
            b = a + 1
            if i % 3 == 0:
                raise RuntimeError(i)
            del o
            t = t + b
        except RuntimeError as e:
            log.append("caught %s" % e)
            o = None
        log.append("end %d" % i)
    return t

print(withdel(9))
print(log)
log.clear()

def settrace_mid(n):
    events = []
    def tr(frame, event, arg):
        if frame.f_code.co_name == "settrace_mid" and event == "exception":
            events.append((event, arg[0].__name__, frame.f_lineno))
        return tr
    t = 0
    for i in range(n):
        try:
            a = i + 1
            b = a + 1
            c = b + 1
            if i == n - 3:
                sys.settrace(tr)
                sys._getframe().f_trace = tr
            if i == n - 2:
                raise IndexError(i)
            t = t + c
        except IndexError:
            t = t - 1000
    sys.settrace(None)
    return t, events

print(settrace_mid(60))

class Sup:
    def __enter__(self):
        return self
    def __exit__(self, t, v, tb):
        return t is ZeroDivisionError

def withs(n):
    t = 0
    for i in range(n):
        try:
            with Sup():
                a = i + 1
                b = a + 1
                t = t + 10 // (i % 4)
            t = t + 1
        except ZeroDivisionError:
            t = -999
    return t

print(withs(40))

def cont(n):
    t = 0
    for i in range(n):
        try:
            a = i + 1
            if i % 2:
                continue
            b = a + 1
            t = t + b
        finally:
            t = t + 1
            if i == 7:
                continue
    return t

print(cont(30))

def rec(n):
    try:
        a = n + 1
        b = a + 1
        return rec(n + 1)
    except RecursionError:
        return n > 10

print(rec(0))

def groups(n):
    t = 0
    for i in range(n):
        try:
            a = i + 1
            b = a + 1
            raise ExceptionGroup("g", [ValueError(i), KeyError(i)])
        except* ValueError:
            t = t + 1
        except* KeyError:
            t = t + 2
    return t

print(groups(30))

def it_same(n):
    t = 0
    for i in range(n):
        it = iter((i, i + 1))
        it = iter(it)
        g = (x for x in range(3))
        g = iter(g)
        for x in it:
            t = t + x
        for x in g:
            t = t + x
    return t

print(it_same(50))

def gen_in_try(n):
    t = 0
    for i in range(n):
        g = (x * 2 for x in range(4))
        try:
            g = iter(g)
            for x in g:
                if x == 4 and i % 9 == 8:
                    raise LookupError(i)
                t = t + x
        except LookupError as e:
            t = t + e.args[0]
    return t

print(gen_in_try(60))

async def coro():
    return 1

def iter_coro():
    c = coro()
    try:
        iter(c)
    except TypeError as e:
        print("TypeError", e)
    c.close()

for _ in range(3):
    iter_coro()

def exc_info_after(n):
    r = []
    for i in range(n):
        try:
            a = i + 1
            b = a + 1
            raise KeyError(i)
        except KeyError:
            pass
        r.append(sys.exc_info()[0])
    return r[-1]

print(exc_info_after(30))
