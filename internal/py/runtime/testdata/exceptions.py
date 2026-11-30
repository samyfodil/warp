def work(n):
    s = 0
    for i in range(n):
        s += i * 3
    return s


print(work(100))


def safe_div(a, b):
    try:
        return a // b
    except ZeroDivisionError as e:
        print("caught", type(e).__name__, e, repr(e), e.args)
        return None


print(safe_div(7, 2), safe_div(1, 0))

try:
    [1][5]
except (KeyError, IndexError) as e:
    print("lookup", e, isinstance(e, LookupError), isinstance(e, Exception), isinstance(e, KeyError))

try:
    {}["k"]
except LookupError as e:
    print("key", e, repr(e), e.args)

try:
    raise ValueError("bad", 42)
except ValueError as e:
    print(e, repr(e), e.args, str(e))

try:
    raise TypeError
except Exception as e:
    print(repr(e), str(e) == "", type(e) is TypeError)


def order():
    log = []
    try:
        log.append("body")
        raise KeyError("x")
    except ValueError:
        log.append("wrong")
    except KeyError:
        log.append("key")
    else:
        log.append("else")
    finally:
        log.append("finally")
    try:
        log.append("ok")
    except Exception:
        log.append("never")
    else:
        log.append("else2")
    finally:
        log.append("fin2")
    return log


print(order())


def fin_return():
    try:
        return "body"
    finally:
        print("finally runs before return")


print(fin_return())


def fin_override():
    try:
        raise ValueError("lost")
    finally:
        return "finally wins"


print(fin_override())


def loop_fin():
    out = []
    for i in range(5):
        try:
            if i == 1:
                continue
            if i == 3:
                break
            out.append(i)
        finally:
            out.append("f%d" % i if False else "f" + str(i))
    return out


print(loop_fin())


def nested():
    try:
        try:
            raise ValueError("inner")
        except TypeError:
            print("no")
        finally:
            print("inner finally")
    except ValueError as e:
        print("outer got", e)
    try:
        try:
            1 / 0
        except ZeroDivisionError:
            raise KeyError("from handler")
    except KeyError as e:
        print("re-raised as", repr(e))


nested()


def reraise():
    try:
        try:
            int("x") if False else [][0]
        except IndexError:
            print("logging")
            raise
    except IndexError as e:
        print("bare raise kept", repr(e))


reraise()


def deep(n):
    if n == 0:
        raise RuntimeError("bottom")
    return deep(n - 1)


try:
    deep(50)
except RuntimeError as e:
    print("unwound", e)

try:
    raise ValueError("a") from KeyError("b")
except ValueError as e:
    print(repr(e.__cause__), e.__context__)

x = 1
try:
    x = 2
    raise Exception("e")
except Exception as err:
    pass
print(x)
try:
    print(err)
except NameError as e:
    print("deleted:", e)

for exc in (ZeroDivisionError, OverflowError, ArithmeticError):
    print(exc.__name__, issubclass(exc, ArithmeticError), issubclass(exc, (ValueError, Exception)))
print(issubclass(bool, int), isinstance(True, int), isinstance(1, (str, float)), isinstance("s", str))
print(type(1), type("a"), type([]), type(None), int, ValueError, type(ValueError("v")))
print(type(3) is int, type(3.0) == float, int("12") + 1, str(5), bool([]), type(type(1)))

try:
    assert 1 + 1 == 2
    assert 1 == 2, "math is broken"
except AssertionError as e:
    print("assert:", e)
try:
    assert False
except AssertionError as e:
    print("bare assert:", repr(e))


def catch_all():
    count = 0
    for v in [1, 0, "a", None]:
        try:
            count += 10 // v
        except:
            count -= 1
    return count


print(catch_all())

try:
    try:
        raise ValueError("v")
    finally:
        print("cleanup on the way out")
except ValueError:
    print("still propagates")


def stop():
    it = iter([1])
    next(it)
    try:
        next(it)
    except StopIteration:
        return "exhausted"


print(stop())
e = KeyError("k")
print(e, repr(e), KeyError(), repr(KeyError(1, 2)), Exception("a", "b"))
try:
    {1}.remove(5)
except KeyError as k:
    print(k.args)
try:
    raise 5
except TypeError as t:
    print(t)
try:
    try:
        pass
    except 5:
        pass
    print("unused except clauses are not evaluated")
    try:
        raise ValueError
    except 5:
        pass
except TypeError as t:
    print(t)


def idiv(a, b):
    return a // b


total = 0
for i in range(1, 200):
    total += idiv(1000, i)
try:
    idiv(1, 0)
except ZeroDivisionError as z:
    print("native callee raised:", z, total)


def forever(n):
    return forever(n + 1)


try:
    forever(0)
except RecursionError as r:
    print("recursion caught:", r)
print("still running", work(10))
try:
    big = [0] * (10 ** 12)
except MemoryError as m:
    print("memory caught:", repr(m))
