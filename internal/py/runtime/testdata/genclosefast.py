# close() and drop of a suspended generator: at a yield that no try, with, except or finally
# surrounds, CPython finishes it without running the frame (no events, and its locals live until it
# dies); anywhere else the frame runs.
import sys, gc, inspect


class D:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        print("    del", self.n)


def tr(f, ev, arg):
    if f.f_code.co_filename != __file__ or not f.f_code.co_name.startswith(("t_", "sub_", "<")):
        return None
    if f.f_code.co_name == "<module>":
        return None
    if ev != "line":
        print("    ", ev, f.f_code.co_name, None if f.f_lineno is None else f.f_lineno - f.f_code.co_firstlineno)
    return tr


class CM:
    def __enter__(self):
        return self

    def __exit__(self, *a):
        print("    exit", a[0].__name__ if a[0] else None)


def t_plain():
    yield 1
    x = 2


def t_after_try():
    try:
        pass
    except ValueError:
        pass
    yield 1


def t_else():
    try:
        pass
    except ValueError:
        pass
    else:
        yield 1


def t_finally_normal():
    try:
        pass
    finally:
        yield 1


def t_after_with():
    with CM():
        pass
    yield 1


def t_loop():
    for i in range(2):
        while True:
            yield i


def t_return_finally():
    try:
        return
    finally:
        yield 1


def t_return_except_finally():
    try:
        try:
            raise ValueError
        except ValueError:
            return
    finally:
        yield 1


def t_return_named_finally():
    try:
        try:
            raise ValueError
        except ValueError as e:
            return
    finally:
        yield 1


def t_break_except_finally():
    for i in range(1):
        try:
            raise ValueError
        except ValueError:
            try:
                break
            finally:
                pass
    yield 1


def t_return_inner_finally():
    try:
        raise ValueError
    except ValueError:
        try:
            return
        finally:
            yield 1


def t_return_with_finally():
    try:
        with CM():
            return
    finally:
        yield 1


def t_try():
    try:
        yield 1
    finally:
        print("    finally ran")


def t_try_except():
    try:
        yield 1
    except ValueError:
        pass


def t_except():
    try:
        raise ValueError
    except ValueError:
        yield 1


def t_except_named():
    try:
        raise ValueError
    except ValueError as e:
        yield 1


def t_except_star():
    try:
        raise ValueError
    except* ValueError:
        yield 1


def t_finally_exc():
    try:
        raise ValueError
    finally:
        yield 1


def t_else_finally():
    try:
        pass
    except ValueError:
        pass
    else:
        yield 1
    finally:
        print("    finally ran")


def t_with():
    with CM():
        yield 1


def t_with_after_suppressed():
    class S(CM):
        def __exit__(self, *a):
            return True

    with S():
        raise ValueError
    with CM():
        yield 1


def t_genexit():
    try:
        yield 1
    except GeneratorExit:
        print("    got GeneratorExit")


def t_ignore():
    try:
        yield 1
    except GeneratorExit:
        yield 2


def t_yf_iter():
    yield from [1, 2]
    x = 1


def sub_plain():
    yield 1


def sub_try():
    try:
        yield 1
    finally:
        print("    sub finally")


def t_yf_plain():
    yield from sub_plain()
    x = 1


def t_yf_try():
    yield from sub_try()
    x = 1


def t_lambda():
    g = (lambda: (yield 1))()
    next(g)
    g.close()
    yield 2


def close(g):
    try:
        g.close()
    except RuntimeError as e:
        print("    RuntimeError", e)


def state(g):
    f = g.gi_frame
    print("  state", inspect.getgeneratorstate(g), None if f is None else f.f_lineno - f.f_code.co_firstlineno,
          g.gi_suspended, g.gi_running, g.gi_yieldfrom is None)


print("close")
for name, fn in list(globals().items()):
    if name.startswith("t_"):
        print(name)
        sys.settrace(tr)
        g = fn()
        next(g)
        if name != "t_ignore":
            close(g)
            del g
        else:
            # Suspended again, so its drop closes it again, at a yield inside the except.
            close(g)
            del g
        sys.settrace(None)

print("drop")
for name, fn in list(globals().items()):
    if name.startswith("t_") and name != "t_ignore":
        print(name)
        sys.settrace(tr)
        g = fn()
        next(g)
        del g
        sys.settrace(None)

print("genexp")
sys.settrace(tr)
g = (x for x in range(3))
next(g)
g.close()
del g
sys.settrace(None)


def locals_():
    d = D("locals")
    yield 1
    print("    not reached")


print("after close")
g = locals_()
next(g)
state(g)
print("  close", g.close())
state(g)
print("  next", next(g, "stop"))
try:
    g.throw(KeyError("k"))
except KeyError as e:
    tb, names = e.__traceback__, []
    while tb:
        names.append(tb.tb_frame.f_code.co_name)
        tb = tb.tb_next
    print("  throw", names)
print("  close again", g.close())
print("  in referents", any(isinstance(x, D) for x in gc.get_referents(g)))
del g
print("  deleted")

print("frame held")
g = locals_()
next(g)
f = g.gi_frame
g.close()
del g
print("  generator deleted", sorted(f.f_locals), f.f_lineno - f.f_code.co_firstlineno, f.f_back)
del f
print("  frame deleted")


def cycle():
    d = D("cycle")
    me = yield 1
    yield me


print("cycle")
g = cycle()
next(g)
g.send(g)
del g
gc.collect()
print("  collected")


class Aw:
    def __await__(self):
        yield 1


async def t_co_plain():
    await Aw()


async def t_co_finally():
    try:
        await Aw()
    finally:
        print("    finally ran")


print("coroutines")
for fn in (t_co_plain, t_co_finally):
    sys.settrace(tr)
    c = fn()
    c.send(None)
    c.close()
    sys.settrace(None)
    try:
        c.send(None)
    except RuntimeError as e:
        print("   ", e)

print("profile")
sys.setprofile(lambda f, ev, arg: print("   ", ev) if f.f_code.co_name == "locals_" else None)
g = locals_()
next(g)
g.close()
sys.setprofile(None)
del g
