# An exception __exit__ or __aexit__ raises while handling the body's has that exception as its
# context; a raising __exit__ is called once.
class CM:
    def __init__(self): self.n = 0
    def __enter__(self): return self
    def __exit__(self, *a):
        self.n += 1
        print("exit", self.n, a[0])
        if self.n == 1:
            raise KeyError("from exit")
        return False
c = CM()
try:
    with c:
        pass
except Exception as e:
    print("caught", type(e).__name__, c.n)
c = CM()
def f():
    with c:
        return 5
try:
    print(f())
except Exception as e:
    print("caught", type(e).__name__, c.n)
c = CM()
try:
    for i in range(2):
        with c:
            break
except Exception as e:
    print("caught", type(e).__name__, c.n)
c = CM()
try:
    with c:
        raise ValueError
except Exception as e:
    print("caught", type(e).__name__, c.n, type(e.__context__).__name__)
import asyncio
class ACM:
    async def __aenter__(self): return self
    async def __aexit__(self, *a):
        raise KeyError("aexit")
async def main():
    try:
        async with ACM():
            raise ValueError
    except KeyError as e:
        print("async caught", type(e.__context__).__name__)
asyncio.run(main())
try:
    try:
        raise OSError("outer")
    except OSError:
        c = CM()
        with c:
            raise ValueError
except KeyError as e:
    print("nested", type(e.__context__).__name__, type(e.__context__.__context__).__name__)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
