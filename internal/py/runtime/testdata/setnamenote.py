# What a __set_name__ raises while type.__new__ sets names gets a note naming the descriptor, the
# attribute and the class (type_new_set_names' _PyErr_FormatNote); an error adding the note goes up
# instead, the original as its context.
def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


class D:
    def __init__(self, exc):
        self.exc = exc

    def __set_name__(self, owner, name):
        raise self.exc


class Loud(Exception):
    def __setattr__(self, name, value):
        churn(200)
        super().__setattr__(name, value)


class BadNotes(Exception):
    pass


bad = BadNotes("bad notes")
bad.__notes__ = "not a list"

for exc in [ValueError("bad"), Loud("loud"), bad]:
    try:
        class C:
            attr = D(exc)
    except Exception as e:
        print(type(e).__name__, e, getattr(e, "__notes__", None))
        print("  context:", repr(e.__context__))

try:
    class Other:
        x = 1
        y = D(KeyError("k"))
except KeyError as e:
    print(e.__notes__)
