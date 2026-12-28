# close() keeps the exception flush raised alive while it runs more code: IOBase's store of its
# closed flag through the instance's __setattr__, a buffered or text file's close of what it wraps,
# a pair's close of its reader. That code's death points must not take the exception, which nothing
# counts until a handler binds it, nor the fields it holds, whose cells the code's own tuples would
# take.
import io


def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


class R(io.IOBase):
    def __setattr__(self, name, value):
        churn(40)

    def flush(self):
        if not self.__dict__.get("raised"):
            object.__setattr__(self, "raised", True)
            raise OSError(5, "flush failed", "name")


for _ in range(30):
    f = R()
    try:
        f.close()
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args, type(e).__name__)
    churn(40)


class Raw(io.RawIOBase):
    def readable(self):
        return True

    def writable(self):
        return True

    def close(self):
        churn(40)
        super().close()


class Buf(io.BufferedWriter):
    def flush(self):
        raise OSError(5, "buffered flush failed", "buf")


class Text(io.TextIOWrapper):
    def flush(self):
        raise OSError(5, "text flush failed", "text")


for _ in range(10):
    b = Buf(Raw())
    try:
        b.close()
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args, b.closed)
    t = Text(io.BufferedWriter(Raw()))
    try:
        t.close()
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args, t.closed)
    churn(40)


class FailWriter(io.BufferedWriter):
    fail = True

    def close(self):
        if self.fail:
            raise OSError(5, "writer close failed", "w")
        super().close()


for _ in range(10):
    w = FailWriter(Raw())
    p = io.BufferedRWPair(io.BufferedReader(Raw()), w)
    try:
        p.close()
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args)
    w.fail = False
    w.close()
    print(p.closed)
    churn(40)


# A FileIO closed by its finalizer warns after IOBase's close failed: the warning takes the file's
# repr, Python code that must not take the exception either.
import os
import warnings

warnings.simplefilter("ignore", ResourceWarning)


class FinalFile(io.FileIO):
    def flush(self):
        raise OSError(5, "file flush failed", "file")

    def __repr__(self):
        churn(40)
        return "<FinalFile>"


for _ in range(10):
    f = FinalFile(os.devnull, "w")
    f._finalizing = True
    try:
        f.close()
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args, f.closed)
    churn(40)
