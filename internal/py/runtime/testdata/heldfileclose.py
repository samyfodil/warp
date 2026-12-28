# FileIO.close keeps the exception its flush raised alive while a finalizing file warns it was
# left open: the warning's repr of the file runs code whose death points must not take the
# exception, which nothing counts until a handler binds it.
import io
import os
import tempfile


def churn(n):
    return [(i, i + 1, i + 2, i + 3, i + 4, i + 5) for i in range(n)]


class F(io.FileIO):
    def flush(self):
        raise OSError(5, "flush failed", "fio")

    def __repr__(self):
        churn(40)
        return "<F>"


d = tempfile.mkdtemp()
path = os.path.join(d, "x")
for i in range(10):
    f = F(path, "w")
    f._finalizing = True
    try:
        f.close()
    except OSError as e:
        print(e.errno, e.strerror, e.filename, e.args, f.closed)
    churn(40)
os.remove(path)
os.rmdir(d)
