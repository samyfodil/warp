# A directory read opens its path as opendir(3) does (O_DIRECTORY, O_NONBLOCK): os.walk, listdir and
# scandir of a FIFO fail with ENOTDIR at once instead of waiting for a writer.
import os, tempfile
d = tempfile.mkdtemp()
p = os.path.join(d, "pipe")
os.mkfifo(p)
print(list(os.walk(p)))
print(list(os.walk(p, followlinks=True)))
for f in (os.listdir, os.scandir):
    try:
        f(p)
    except OSError as e:
        print(type(e).__name__, e.errno, os.path.basename(e.filename))
os.mkdir(os.path.join(d, "sub"))
print(sorted((os.path.relpath(r, d), sorted(ds), sorted(fs)) for r, ds, fs in os.walk(d)))
print(sorted((os.path.relpath(r, d), sorted(ds), sorted(fs)) for r, ds, fs, fd in os.fwalk(d)))
try:
    next(os.fwalk(p, follow_symlinks=True))
except OSError as e:
    print(type(e).__name__, e.errno)
with open(os.path.join(d, "f"), "w"):
    pass
try:
    os.listdir(os.path.join(d, "f"))
except OSError as e:
    print(type(e).__name__, e.errno)
os.unlink(p)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
