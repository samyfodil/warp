import sys
def g():
    try:
        raise KeyError(1)
    except KeyError as e:
        f = sys._getframe()
        yield 1
        print("after yield:", repr(sys.exception()), e.__traceback__.tb_lineno)
        yield 2
    print("out:", sys.exception())
print(list(g()))
def h():
    try:
        {}["x"]
    except KeyError:
        yield sys.exception().__traceback__.tb_frame.f_code.co_name
        tb = sys.exception().__traceback__
        print("tb after resume:", tb.tb_lineno, tb.tb_frame.f_lineno)
print(list(h()))
def k():
    try:
        {}["x"]
    except KeyError as e:
        err = e
    return err
e = k()
print("escaped:", e.__traceback__.tb_frame.f_code.co_name, e.__traceback__.tb_lineno, sorted(e.__traceback__.tb_frame.f_locals))
def m():
    x = 41
    try:
        {}["x"]
    except KeyError as e:
        x += 1
        return e
e = m()
print("locals at exit:", e.__traceback__.tb_frame.f_locals["x"])
def n():
    try:
        try:
            {}["x"]
        except KeyError:
            raise
    except KeyError as e:
        t = e.__traceback__
        return [t.tb_lineno, t.tb_next.tb_lineno if t.tb_next else None]
print("reraise:", n())
def p():
    try:
        {}["x"]
    except KeyError as e:
        import traceback
        return traceback.format_exc().splitlines()[-2:]
print("format_exc:", p())
