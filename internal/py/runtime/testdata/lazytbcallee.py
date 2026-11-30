import sys
import traceback


def boom(a, b):
    c = a + b
    raise KeyError(c)


def boom2(n):
    local = [n] * 3
    return boom(n, 1)


def lookup(d, k):
    tmp = k * 2
    return d[k]


class Ctx:
    def __getitem__(self, k):
        seen = ("seen", k)
        raise KeyError(k)

    def __getattr__(self, name):
        got = name.upper()
        raise AttributeError(name)


def unread():
    n = 0
    for i in range(50):
        try:
            boom(i, 2)
        except KeyError:
            n += 1
        try:
            lookup({}, i)
        except KeyError:
            n += 1
        try:
            Ctx()[i]
        except KeyError:
            n += 1
        try:
            Ctx().zzz
        except AttributeError:
            n += 1
    return n


print("unread", unread())


def read_tb():
    try:
        boom(3, 4)
    except KeyError as e:
        tb = e.__traceback__
        print("outer", tb.tb_frame.f_code.co_name, tb.tb_lineno)
        print("inner", tb.tb_next.tb_frame.f_code.co_name, tb.tb_next.tb_lineno, tb.tb_next.tb_next)
        print("locals", sorted(tb.tb_next.tb_frame.f_locals.items()))
        print("back", tb.tb_next.tb_frame.f_back is tb.tb_frame)


read_tb()


def reuse_regs():
    try:
        boom(10, 20)
    except KeyError as e:
        err = e
    for i in range(5):
        try:
            boom(i, i)
        except KeyError:
            pass
    return err


e = reuse_regs()
print("late inner locals", sorted(e.__traceback__.tb_next.tb_frame.f_locals.items()))
print("late lineno", e.__traceback__.tb_lineno, e.__traceback__.tb_next.tb_lineno)


def two_deep():
    try:
        boom2(7)
    except KeyError as e:
        tb = e.__traceback__
        names = []
        while tb:
            names.append((tb.tb_frame.f_code.co_name, tb.tb_lineno))
            tb = tb.tb_next
        return names


print("deep", two_deep())


def stored():
    keep = []
    for i in range(4):
        try:
            lookup({}, i)
        except KeyError as e:
            keep.append(e)
    return keep


ks = stored()
for k in ks:
    print("stored", k.args, k.__traceback__.tb_next.tb_frame.f_locals["tmp"], k.__traceback__.tb_next.tb_lineno)


def fmt():
    try:
        Ctx()["q"]
    except KeyError:
        print([(f.name, f.lineno, f.line) for f in traceback.extract_tb(sys.exc_info()[2])])
    try:
        Ctx().w
    except AttributeError as e:
        print([(f.name, f.lineno, f.line) for f in traceback.extract_tb(e.__traceback__)])
        print(traceback.format_exception_only(e))
        print(e.name, type(e.obj).__name__)


fmt()


def exc_info():
    try:
        boom(1, 1)
    except KeyError:
        t, v, tb = sys.exc_info()
        print("exc_info", t.__name__, v.args, tb.tb_next.tb_frame.f_locals["c"])


exc_info()


def gen_callee():
    yield 1
    raise ValueError("g")


def use_gen():
    try:
        list(gen_callee())
    except ValueError as e:
        print("gen", [(t.tb_frame.f_code.co_name, t.tb_lineno) for t in walk(e.__traceback__)])


def walk(tb):
    while tb:
        yield tb
        tb = tb.tb_next


use_gen()


def reraise_chain():
    try:
        try:
            boom(5, 5)
        except KeyError:
            raise
    except KeyError as e:
        return [(t.tb_frame.f_code.co_name, t.tb_lineno) for t in walk(e.__traceback__)]


print("reraise", reraise_chain())


def context_chain():
    try:
        boom(2, 2)
    except KeyError:
        try:
            lookup({}, 9)
        except KeyError as e2:
            return e2.__context__.args, [t.tb_frame.f_code.co_name for t in walk(e2.__context__.__traceback__)]


print("ctx", context_chain())


def recursive(n):
    if n == 0:
        raise KeyError("deep")
    return recursive(n - 1)


def catch_rec():
    try:
        recursive(1)
    except KeyError as e:
        return [(t.tb_frame.f_code.co_name, t.tb_frame.f_locals.get("n")) for t in walk(e.__traceback__)]


print("rec", catch_rec())


saved = []
probe = []


def watched(a, b):
    c = a + b
    for p in probe:
        p()
    raise KeyError(c)


def reuse_while_lazy():
    try:
        watched(1, 2)
    except KeyError as e:
        saved.append(e)
    probe.append(lambda: print("during", sorted(saved[0].__traceback__.tb_next.tb_frame.f_locals.items())))
    try:
        watched(10, 20)
    except KeyError:
        pass
    print("after", sorted(saved[0].__traceback__.tb_next.tb_frame.f_locals.items()))


reuse_while_lazy()
