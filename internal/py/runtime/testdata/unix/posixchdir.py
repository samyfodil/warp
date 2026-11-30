# os.fchdir and os.chdir of a descriptor: the directory it refers to now, even after a rename.
import os
import tempfile


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, e)


d = tempfile.mkdtemp()
os.mkdir(d + "/sub")
fd = os.open(d + "/sub", os.O_RDONLY)
t(lambda: os.fchdir(fd))
print(os.getcwd() == os.path.realpath(d + "/sub"))
os.chdir("/")
t(lambda: os.chdir(fd))
print(os.getcwd() == os.path.realpath(d + "/sub"))
os.rename(d + "/sub", d + "/moved")
os.chdir("/")
t(lambda: os.fchdir(fd))
print(os.getcwd() == os.path.realpath(d + "/moved"))
f = os.open(d + "/file", os.O_CREAT | os.O_WRONLY)
t(lambda: os.fchdir(f))
t(lambda: os.chdir(f))
t(lambda: os.fchdir(99))
t(lambda: os.chdir(99))
t(lambda: os.fchdir("x"))
t(lambda: os.fchdir(fd=fd))


class F:
    def fileno(self):
        return fd


t(lambda: os.fchdir(F()))
t(lambda: os.chdir(F()))
t(lambda: os.chdir(path=fd))
os.chdir("/")
os.close(f)
os.close(fd)
os.unlink(d + "/file")
os.rmdir(d + "/moved")
os.rmdir(d)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
