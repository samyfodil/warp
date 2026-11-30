# Errors raised by builtin calls that a native function makes without a frame: the handler of the same
# function, a finally block, a handler two frames up, the traceback's lines, the exception context and
# the locals the handler sees, in loops and generators, with the quick call's operands alive after it.
import sys
import traceback


class Box:
    def __init__(self, n):
        self.n = n

    def __del__(self):
        dead.append(self.n)


dead = []


def local_handler(x, b):
    keep = Box(b)
    try:
        r = len(x)
    except TypeError as e:
        r = "caught " + str(e)[:20]
    return r, keep.n, len(dead)


def finally_flow(x):
    out = []
    try:
        try:
            out.append(len(x))
        finally:
            out.append("fin")
    except TypeError:
        out.append("outer")
    return out


def raiser(x):
    return isinstance(x, 5)


def mid(x):
    y = Box(x)
    return raiser(y)


def far(x):
    try:
        return mid(x)
    except TypeError as e:
        tb = traceback.extract_tb(e.__traceback__)
        return [(f.name, f.lineno - f.line.count("\n") if False else f.line) for f in tb], len(dead)


for i in range(400):
    local_handler(i if i % 2 else [i], i)
    finally_flow(i if i % 3 else "abc")
    far(i)
dead.clear()
print(local_handler(5, 1), local_handler("abc", 2), dead)
print(finally_flow(3), finally_flow([1]))
print(far(1), dead)


def in_loop(items):
    total, errors = 0, []
    for it in items:
        try:
            total += len(it)
        except TypeError as e:
            errors.append(type(it).__name__)
            continue
        finally:
            total += 1000
    return total, errors


for _ in range(300):
    in_loop(["a", [1], 5, None])
print(in_loop(["abc", [1, 2], 5, None, {}, 2.5, b"xy"]))


def genexp(items):
    try:
        return sum(len(i) for i in items)
    except TypeError as e:
        return "gen " + str(e)[:18]


for _ in range(300):
    genexp(["a", "b"])
print(genexp(["a", "bb"]), genexp(["a", 2]))


def ctx(x):
    try:
        1 / 0
    except ZeroDivisionError:
        try:
            return len(x)
        except TypeError as e:
            return type(e.__context__).__name__, e.__context__ is sys.exc_info()[1] or "n/a"


for _ in range(300):
    ctx("ab")
print(ctx(5), ctx("ab"))


def chain(x):
    try:
        len(x)
    except TypeError as e:
        raise ValueError("wrapped") from e


for _ in range(300):
    try:
        chain(1)
    except ValueError:
        pass
try:
    chain(None)
except ValueError as e:
    print(repr(e), repr(e.__cause__)[:40], e.__suppress_context__)


def kw_errors(x):
    out = []
    for f in (lambda: len(x, x), lambda: len(), lambda: len(obj=x), lambda: isinstance(x), lambda: isinstance(x, int, int),
              lambda: getattr(x), lambda: getattr(x, 1), lambda: hasattr(x, None), lambda: type(), lambda: type(x, x), lambda: str(x, 1, 2, 3),
              lambda: callable(), lambda: issubclass(x, x)):
        try:
            out.append(repr(f())[:12])
        except TypeError as e:
            out.append(str(e)[:42])
    return out


for _ in range(100):
    kw_errors(3)
for line in kw_errors(3):
    print(line)

# the locals a handler sees after a builtin failed in the middle of an expression
def mid_expr(a, b):
    left = a * 2
    try:
        value = left + len(b) + (a + 1)
    except TypeError:
        return left, "len failed", sorted(locals())
    return value


for _ in range(300):
    mid_expr(1, "ab")
print(mid_expr(2, "xyz"), mid_expr(3, 3))

# a KeyboardInterrupt-like BaseException and SystemExit raised from __len__ pass through the quick path
class Bomb:
    def __len__(self):
        raise SystemExit(3)


def explode(x):
    try:
        return len(x)
    except Exception:
        return "exception"


for _ in range(300):
    explode([1])
try:
    explode(Bomb())
except SystemExit as e:
    print("SystemExit", e.code)


class Recursive:
    def __len__(self):
        return len(self)


try:
    explode(Recursive())
except RecursionError as e:
    print("RecursionError")
