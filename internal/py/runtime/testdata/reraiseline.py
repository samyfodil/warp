# The line a frame is left at when a cleanup handler re-raises: the one that entered it, not the one
# that first raised the exception.
import sys, asyncio


def rel(f):
    return None if f.f_lineno is None else f.f_lineno - f.f_code.co_firstlineno


def tr(f, ev, arg):
    if not f.f_code.co_name.startswith("t_"):
        return None
    if ev != "line":
        print("   ", ev, rel(f))
    return tr


class CM:
    def __enter__(self):
        pass

    def __exit__(self, *a):
        pass


class ACM:
    async def __aenter__(self):
        await asyncio.sleep(0)

    async def __aexit__(self, *a):
        await asyncio.sleep(0)


def t_named():
    try:
        raise ValueError
    except ValueError as e:
        x = 1
        raise


def t_bare():
    try:
        raise ValueError
    except ValueError:
        x = 1
        raise


def t_nested():
    try:
        raise ValueError
    except ValueError as e:
        try:
            raise TypeError
        except TypeError as f:
            x = 1
            raise


def t_nested_outer():
    try:
        raise ValueError
    except ValueError as e:
        try:
            raise TypeError
        except TypeError as f:
            x = 1
        raise


def t_nomatch():
    try:
        raise ValueError
    except KeyError:
        x = 1
    except (TypeError,
            OSError) as e:
        x = 2


def t_nomatch_in_named():
    try:
        raise ValueError
    except ValueError as e:
        try:
            raise
        except KeyError:
            x = 1


def boom():
    raise KeyError


def t_call():
    try:
        raise ValueError
    except ValueError as e:
        x = 1
        boom()
        x = 2


def t_finally():
    try:
        raise ValueError
    except ValueError as e:
        try:
            raise
        finally:
            x = 1


def t_with_bare():
    try:
        raise ValueError
    except ValueError:
        with CM():
            x = 1
            raise


def t_with_named():
    try:
        raise ValueError
    except ValueError as e:
        with CM():
            x = 1
            raise


def t_with_old():
    try:
        raise ValueError
    except ValueError as e:
        saved = e
    with CM():
        x = 1
        raise saved


def t_two_with():
    try:
        raise ValueError
    except ValueError:
        with CM(), CM():
            raise


def t_except_star_nomatch():
    try:
        raise ValueError
    except* KeyError:
        x = 1


def t_gen():
    try:
        raise ValueError
    except ValueError as e:
        yield 1
        raise


def t_caught_outer():
    try:
        try:
            raise ValueError
        except ValueError as e:
            x = 1
            raise
    except ValueError:
        x = 2


async def t_awith():
    try:
        raise ValueError
    except ValueError:
        async with ACM():
            x = 1
            raise


async def t_awith_named():
    try:
        raise ValueError
    except ValueError as e:
        async with ACM():
            await asyncio.sleep(0)
            raise


async def t_awith_nested():
    try:
        raise ValueError
    except ValueError as e:
        async with ACM(), ACM():
            raise


def left(exc):
    tb = exc.__traceback__
    while tb:
        if tb.tb_frame.f_code.co_name.startswith("t_"):
            print("  left", tb.tb_frame.f_code.co_name, "tb", tb.tb_lineno - tb.tb_frame.f_code.co_firstlineno,
                  "frame", rel(tb.tb_frame))
        tb = tb.tb_next


def drive(c):
    while True:
        c.send(None)


async def amain(fn):
    sys.settrace(tr)
    try:
        await fn()
    except BaseException as e:
        sys.settrace(None)
        left(e)
    finally:
        sys.settrace(None)


for traced in (True, False):
    print("traced", traced)
    for name, fn in list(globals().items()):
        if not name.startswith("t_"):
            continue
        if name == "t_except_star_nomatch" and not traced:
            continue  # untraced, warp still gives this one a line
        print(name)
        if asyncio.iscoroutinefunction(fn):
            if traced:
                asyncio.run(amain(fn))
            else:
                try:
                    asyncio.run(fn())
                except BaseException as e:
                    left(e)
            continue
        sys.settrace(tr if traced else None)
        try:
            if name == "t_gen":
                list(fn())
            else:
                fn()
        except BaseException as e:
            sys.settrace(None)
            left(e)
        finally:
            sys.settrace(None)
