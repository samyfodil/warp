# Parenthesized context managers (3.10 grammar): with (a as x, b,): is tried before the parenthesis
# as an expression, which with (a, b) as c: and with (): still are.
import contextlib


@contextlib.contextmanager
def cm(name, log):
    log.append("enter " + str(name))
    yield name
    log.append("exit " + str(name))


log = []
with (cm(1, log) as a, cm(2, log) as b):
    log.append(("body", a, b))
with (cm(3, log), cm(4, log)):
    pass
with (cm(5, log) as c,):
    log.append(c)
with (cm(6, log)) as d:
    log.append(d)
with (cm(7, log), cm(8, log)) if False else cm(9, log) as e:
    log.append(e)
with (
    cm(10, log) as f,
    cm(11, log),
):
    pass


class T:
    def __enter__(self):
        return ("tuple-cm",)

    def __exit__(self, *a):
        return False


with (T()) as (g,):
    log.append(g)
print(log)
for src in ["with (): pass", "with (a, b) as c: pass", "with (a as b, c as d) : pass", "with (a,) as b: pass"]:
    try:
        compile(src, "<s>", "exec")
        print("ok", src)
    except SyntaxError as e:
        print("SyntaxError", src, e.msg)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
