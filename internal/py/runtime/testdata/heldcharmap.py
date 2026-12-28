# A charmap encoding stops at the first exception its mapping raises, as CPython's does: asking the
# mapping for the next characters would run code while Go holds the exception, which nothing
# counts until a handler binds it.
import codecs


def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


class M:
    def __init__(self):
        self.asked = []

    def __getitem__(self, c):
        self.asked.append(chr(c))
        churn(40)
        if c == ord("b"):
            raise OSError(5, "no mapping", "map")
        if c == ord("a"):
            return 97
        return None


for i in range(10):
    m = M()
    try:
        codecs.charmap_encode("abcdef", "strict", m)
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args, m.asked)
    m = M()
    try:
        codecs.charmap_encode("xbcdef", "replace", m)
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args, m.asked)
    churn(40)
