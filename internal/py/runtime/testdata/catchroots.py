# What the instruction that raised held is let go of where the exception is caught: here the f_locals
# a frame object takes over as its frame is popped, made while the call that raised still runs. The
# traceback keeps it until the except clause ends, and then nothing does.
import sys
import weakref


class C:
    pass


def leaf(box):
    sys._getframe().f_lineno
    c = C()
    box.append(weakref.ref(c))
    raise KeyError


def run():
    box = []
    for i in range(3):
        try:
            leaf(box)
        except KeyError:
            print("in except", i, box[-1]() is not None)
        print("after", i, [w() is not None for w in box])


run()
