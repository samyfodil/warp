def g():
    try:
        raise KeyError("k")
    except KeyError:
        yield 1
it = g(); next(it)
try:
    it.throw(ValueError("v"))
except ValueError as e:
    print("in-handler", repr(e.__context__))
def h():
    yield 1
try:
    raise TypeError("t")
except TypeError:
    it = h(); next(it)
    try:
        it.throw(ValueError("v2"))
    except ValueError as e:
        print("caller-handler", repr(e.__context__))
def k():
    try:
        yield 1
    except ValueError:
        raise IndexError("i")
it = k(); next(it)
try:
    it.throw(ValueError("v3"))
except IndexError as e:
    print("reraise", repr(e.__context__))
def inner():
    yield 1
def outer():
    try:
        raise KeyError("ok")
    except KeyError:
        yield from inner()
it = outer(); next(it)
try:
    it.throw(ValueError("v4"))
except ValueError as e:
    print("delegate-gen", repr(e.__context__))
class It:
    def __iter__(self): return self
    def __next__(self): return 1
    def throw(self, *a): raise IndexError("from-it")
def outer2():
    try:
        raise KeyError("ok2")
    except KeyError:
        yield from It()
it = outer2(); next(it)
try:
    it.throw(ValueError("v5"))
except IndexError as e:
    print("delegate-iter", repr(e.__context__))
def innerh():
    try:
        raise OSError("in")
    except OSError:
        yield 1
def outer3():
    try:
        raise KeyError("ok3")
    except KeyError:
        yield from innerh()
it = outer3(); next(it)
try:
    it.throw(ValueError("v6"))
except ValueError as e:
    print("delegate-both", repr(e.__context__), repr(e.__context__.__context__))
e0 = ValueError("same")
def g2():
    try:
        raise e0
    except ValueError:
        yield 1
it = g2(); next(it)
try:
    it.throw(e0)
except ValueError as e:
    print("same", repr(e.__context__))
import asyncio
async def ag():
    try:
        raise KeyError("ak")
    except KeyError:
        yield 1
async def main():
    a = ag(); await a.__anext__()
    try:
        await a.athrow(ValueError("av"))
    except ValueError as e:
        print("asyncgen", repr(e.__context__))
asyncio.run(main())
