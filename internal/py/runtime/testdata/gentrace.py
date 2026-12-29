# Line numbers a traced generator reports: an exception thrown into it is at the yield it stands at.
import sys, asyncio


def tr(f, ev, arg):
    if f.f_code.co_filename != __file__ or f.f_code.co_name in ("<module>", "tbl", "drive", "main"):
        return None
    print(" ", f.f_code.co_name, ev, f.f_lineno - f.f_code.co_firstlineno)
    return tr


def tbl(e):
    out, tb = [], e.__traceback__
    while tb:
        co = tb.tb_frame.f_code
        if co.co_name not in ("<module>", "drive", "main"):
            pos = list(co.co_positions())[tb.tb_lasti // 2]
            out.append((co.co_name, tb.tb_lineno - co.co_firstlineno, pos[0] - co.co_firstlineno, pos[2:]))
        tb = tb.tb_next
    return out


def gf():
    try:
        yield True
        "continued"
    finally:
        "finally"


def dropped():
    x = any(gf())
    for x in range(2):
        y = x


def yf_iter():
    yield from [1,
                2]
    x = 1


def sub():
    yield 1
    x = 1


def yf_gen():
    yield from sub()
    x = 1


def multi():
    x = (
        yield
        1)
    x = 2


def expr_yield():
    v = [(yield 1),
         len("")]
    x = 2


def caught():
    try:
        yield 1
        x = 1
    except ValueError:
        x = 2
    yield 3


def reraise():
    try:
        yield 1
        x = 1
    except BaseException:
        x = 2
        raise


class Aw:
    def __await__(self):
        yield 1
        x = 1


async def co():
    await Aw()
    x = 1


async def agen():
    try:
        yield 1
        x = 1
    finally:
        x = 2


def drive(it, exc):
    sys.settrace(tr)
    try:
        r = it.throw(exc)
        print("  yielded", r)
    except BaseException as e:
        print("  raised", type(e).__name__, tbl(e))
    sys.settrace(None)


print("== dropped")
sys.settrace(tr)
dropped()
sys.settrace(None)

for f in (yf_iter, yf_gen, multi, expr_yield, caught, reraise, co):
    print("==", f.__name__)
    it = f()
    it.send(None)
    drive(it, ValueError("x"))
    print("-- untraced")
    it = f()
    it.send(None)
    try:
        it.throw(ValueError("x"))
    except ValueError as e:
        print("  raised", tbl(e))

print("== genexp throw")
g = (i
     for i in range(3))
next(g)
drive(g, ValueError("x"))


async def main():
    a = agen()
    await a.__anext__()
    sys.settrace(tr)
    try:
        await a.athrow(ValueError)
    except ValueError as e:
        print("  raised", [t for t in tbl(e) if t[0] == "agen"])
    sys.settrace(None)


print("== agen athrow")
asyncio.run(main())
