# The lines of a traced generator expression or comprehension: the loop at its own, each target and
# the element at theirs.
import sys


def tr(f, ev, arg):
    if f.f_code.co_filename != __file__ or f.f_code.co_name == "<module>":
        return None
    print(" ", f.f_code.co_name, ev, f.f_lineno - f.f_code.co_firstlineno)
    return tr


def genexp_lines():
    g = (i
         for i in range(3)
         if i)
    print(g.gi_code.co_firstlineno - genexp_lines.__code__.co_firstlineno)
    next(g)
    list(g)


def genexp_one():
    x = list(i for i in range(2))


def sole_arg():
    x = list(
        i
        for i in range(2))


def paren_genexp():
    x = list((i
              for i in range(2)), )


def listcomp_lines():
    x = [i
         for i in range(2)
         if i >= 0]
    y = 1


def nested_comp():
    x = {(i, j)
         for i in range(2)
         for j in range(2)}
    y = 1


for f in (genexp_lines, genexp_one, sole_arg, paren_genexp, listcomp_lines, nested_comp):
    print("==", f.__name__)
    sys.settrace(tr)
    f()
    sys.settrace(None)
