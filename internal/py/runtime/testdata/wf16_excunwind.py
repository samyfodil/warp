import sys

class E1(Exception): pass
class E2(Exception): pass

def raiser(n):
    if n == 0:
        raise E1("deep")
    return raiser(n - 1)

def catch_at(k, n):
    def lvl(i):
        if i == k:
            try:
                return raiser(n)
            except E1 as ex:
                return "caught at %d: %s" % (i, ex)
        return lvl(i + 1) + "|"
    return lvl(0)

for k in range(0, 4):
    print(catch_at(k, 3))

log = []
def with_finally(n):
    try:
        if n == 0:
            raise E2("boom")
        return with_finally(n - 1)
    finally:
        log.append(n)

try:
    with_finally(4)
except E2 as ex:
    print("E2", ex, log)

def finally_overrides(n):
    try:
        raiser(n)
    finally:
        return "swallowed %d" % n

print(finally_overrides(3))

def reraise(n):
    try:
        raiser(n)
    except E1 as ex:
        raise E2("wrapped") from ex

def mid(n):
    return reraise(n)

try:
    mid(2)
except E2 as ex:
    print(type(ex.__cause__).__name__, ex.__cause__.args)

def tb_names(ex):
    out = []
    tb = ex.__traceback__
    while tb:
        out.append((tb.tb_frame.f_code.co_name, tb.tb_lineno - tb.tb_frame.f_code.co_firstlineno))
        tb = tb.tb_next
    return out

def l1(n): return l2(n)
def l2(n): return l3(n)
def l3(n): return raiser(n)

try:
    l1(2)
except E1 as ex:
    print(tb_names(ex))

def catcher_returns():
    try:
        l1(1)
    except E1 as ex:
        return tb_names(ex)
print(catcher_returns())

def arg_raises():
    def bad():
        raise E1("arg")
    def take(a, b):
        return a + b
    return take(1, bad())
try:
    arg_raises()
except E1 as ex:
    print(tb_names(ex))

def exc_in_loop():
    out = []
    for i in range(6):
        try:
            if i % 2:
                raiser(i)
            out.append(i)
        except E1:
            out.append(-i)
    return out
print(exc_in_loop())

def nested_try(n):
    try:
        try:
            raiser(n)
        except E2:
            return "wrong"
        finally:
            log.append("inner")
    except E1:
        return "outer"
log.clear()
print(nested_try(3), log)

def exc_info_in_callee():
    try:
        raiser(2)
    except E1:
        return inspect_exc()
def inspect_exc():
    return sys.exc_info()[0].__name__
print(exc_info_in_callee())
print(sys.exc_info())

def gen_raise(n):
    yield 1
    raiser(n)
def drive():
    try:
        for x in gen_raise(3):
            pass
    except E1 as ex:
        return tb_names(ex)
print(drive())

class Ctx:
    def __enter__(self): return self
    def __exit__(self, t, v, tb):
        log.append(("exit", t.__name__ if t else None))
        return True
def with_user():
    with Ctx():
        raiser(2)
    return "after"
log.clear()
print(with_user(), log)

def deep_chain(n):
    if n == 0:
        raise ValueError("bottom")
    try:
        return deep_chain(n - 1)
    except ValueError as ex:
        raise KeyError(n) from None
try:
    deep_chain(3)
except KeyError as ex:
    print(ex.args, ex.__cause__, ex.__suppress_context__)
    print(tb_names(ex))

def ctx_chain(n):
    try:
        raiser(n)
    except E1:
        raiser(0)
try:
    ctx_chain(2)
except E1 as ex:
    print(ex.__context__.args, ex.args)
import traceback
try:
    l1(2)
except E1:
    print(len(traceback.extract_tb(sys.exc_info()[2])))
print([f.name for f in traceback.extract_tb(sys.exc_info()[2])] if sys.exc_info()[2] else None)
