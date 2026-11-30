import sys

class Plain:
    def __init__(self):
        self.a = 1

class WithGetattr:
    def __getattr__(self, name):
        if name == "dyn":
            return 42
        if name == "other":
            raise ValueError("other " + name)
        raise AttributeError("no " + name)

class Override:
    def __getattribute__(self, name):
        if name == "x":
            return "x!"
        if name == "boom":
            raise KeyError(name)
        raise AttributeError(name)

class Props:
    @property
    def p(self):
        raise AttributeError("from p")
    @property
    def q(self):
        raise ZeroDivisionError("from q")
    @property
    def ok(self):
        return "ok"

class Slotted:
    __slots__ = ("s",)

class Sub(dict):
    pass

class Both(Plain):
    def __getattr__(self, name):
        return "fallback " + name

def show(label, f):
    try:
        r = f()
    except BaseException as e:
        print(label, "raised", type(e).__name__, e)
    else:
        print(label, "->", r)

p, g, o, pr, sl, sd, b = Plain(), WithGetattr(), Override(), Props(), Slotted(), Sub(), Both()
sentinel = object()

show("plain hit", lambda: getattr(p, "a", sentinel))
show("plain miss", lambda: getattr(p, "zz", sentinel) is sentinel)
show("plain miss none", lambda: getattr(p, "zz", None))
show("plain no default", lambda: getattr(p, "zz"))
show("hasattr hit", lambda: hasattr(p, "a"))
show("hasattr miss", lambda: hasattr(p, "zz"))
show("getattr dyn", lambda: getattr(g, "dyn", None))
show("getattr missing", lambda: getattr(g, "nope", "d"))
show("getattr other error", lambda: getattr(g, "other", "d"))
show("hasattr dyn", lambda: hasattr(g, "dyn"))
show("hasattr missing", lambda: hasattr(g, "nope"))
show("hasattr other error", lambda: hasattr(g, "other"))
show("override x", lambda: getattr(o, "x", "d"))
show("override miss", lambda: getattr(o, "y", "d"))
show("override boom", lambda: getattr(o, "boom", "d"))
show("override hasattr", lambda: (hasattr(o, "x"), hasattr(o, "y")))
show("override hasattr boom", lambda: hasattr(o, "boom"))
show("prop attr error", lambda: getattr(pr, "p", "d"))
show("prop other error", lambda: getattr(pr, "q", "d"))
show("prop ok", lambda: getattr(pr, "ok", "d"))
show("prop hasattr p", lambda: hasattr(pr, "p"))
show("prop hasattr q", lambda: hasattr(pr, "q"))
show("slotted unset", lambda: getattr(sl, "s", "d"))
show("slotted other", lambda: getattr(sl, "t", "d"))
show("subclass of dict", lambda: (getattr(sd, "items", None) is not None, getattr(sd, "zz", "d"), hasattr(sd, "keys")))
show("both", lambda: (getattr(b, "a", 0), getattr(b, "q", 0), hasattr(b, "anything")))
show("int attr", lambda: (getattr(1, "real", 0), getattr(1, "zz", "d"), hasattr(1, "bit_length")))
show("class attr", lambda: (getattr(Plain, "zz", "d"), hasattr(Plain, "__init__")))
show("module attr", lambda: (getattr(sys, "zz", "d"), hasattr(sys, "path")))
show("bad name", lambda: getattr(p, 1, "d"))
show("hasattr bad name", lambda: hasattr(p, 1))

def noexc():
    return sys.exc_info()

def attr_chain():
    try:
        try:
            p.missing
        except AttributeError as e:
            print("inner", e.name, e.obj is p, e.__context__)
            raise ValueError("second")
    except ValueError as e2:
        print("outer", type(e2.__context__).__name__, e2.__context__.name, e2.__cause__)
        return e2
e2 = attr_chain()
print(e2.__context__.__traceback__ is not None, e2.__suppress_context__)

def getattr_inside_handler():
    try:
        raise KeyError("k")
    except KeyError as k:
        print("default inside handler", getattr(p, "zz", "d"), hasattr(p, "zz"))
        try:
            p.zz
        except AttributeError as e:
            print("ctx", type(e.__context__).__name__, e.__context__ is k)
        try:
            getattr(g, "other")
        except ValueError as e:
            print("ctx2", type(e.__context__).__name__, e.__context__ is k)
getattr_inside_handler()

def not_swallowed_context():
    try:
        raise KeyError("k")
    except KeyError:
        getattr(p, "zz", None)
        try:
            raise RuntimeError("r")
        except RuntimeError as e:
            print("rt ctx", repr(e.__context__))
not_swallowed_context()

def exc_info_nesting():
    print("none", sys.exc_info())
    try:
        raise ValueError("v")
    except ValueError:
        t1 = sys.exc_info()[1]
        try:
            raise KeyError("k")
        except KeyError:
            t2 = sys.exc_info()[1]
            print("nested", repr(t2), repr(t2.__context__))
        print("after inner", sys.exc_info()[1] is t1)
        getattr(p, "zz", None)
        print("after getattr", sys.exc_info()[1] is t1)
    print("after outer", sys.exc_info())
exc_info_nesting()

def gen():
    try:
        yield 1
    except GeneratorExit:
        print("closing", sys.exc_info()[0].__name__)
        raise
    finally:
        print("gen finally", sys.exc_info()[0])

def gen_handler():
    try:
        raise ValueError("outer")
    except ValueError:
        g = gen()
        next(g)
        print("in handler", sys.exc_info()[0].__name__)
        g.close()
    print("after", sys.exc_info())
gen_handler()

def gen_throw():
    def inner():
        try:
            yield
        except KeyError as e:
            print("caught in gen", repr(e), repr(e.__context__))
            yield sys.exc_info()[0].__name__
    it = inner()
    next(it)
    try:
        raise ValueError("ctx")
    except ValueError:
        print(it.throw(KeyError("thrown")))
gen_throw()

def explicit_cause():
    try:
        try:
            p.missing
        except AttributeError as e:
            raise RuntimeError("wrapped") from e
    except RuntimeError as r:
        print(type(r.__cause__).__name__, r.__cause__ is r.__context__, r.__suppress_context__)
explicit_cause()

def suppress_none():
    try:
        try:
            p.missing
        except AttributeError:
            raise RuntimeError("clean") from None
    except RuntimeError as r:
        print(r.__cause__, r.__context__ is not None, r.__suppress_context__)
suppress_none()

def loop_attrs():
    n = 0
    for i in range(50):
        try:
            p.nothere
        except AttributeError:
            n += 1
        if getattr(p, "nothere", None) is None:
            n += 1
        if not hasattr(p, "nothere"):
            n += 1
    print(n, sys.exc_info())
loop_attrs()

class Chain:
    def __getattr__(self, name):
        try:
            return getattr(self.__dict__["inner"], name)
        except KeyError:
            raise AttributeError(name) from None
c = Chain()
print(getattr(c, "x", "d"), hasattr(c, "x"))
c.__dict__["inner"] = Plain()
print(getattr(c, "a", "d"), hasattr(c, "a"), getattr(c, "b", "d"))

try:
    p.undefined
except AttributeError as e:
    print(e, e.name, e.obj is p, e.args)
try:
    undefined_name
except NameError as e:
    print(e, e.name)
