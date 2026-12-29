# A lambda's co_firstlineno.
f = lambda: 1


def outer():
    x = 1
    return lambda: x


g = (lambda a,
            b: (a
                + b))

for fn in (f, outer(), g):
    print(fn.__code__.co_firstlineno)
try:
    (lambda:
        1 // 0)()
except ZeroDivisionError as e:
    tb = e.__traceback__.tb_next
    print(tb.tb_frame.f_code.co_firstlineno, tb.tb_lineno)
