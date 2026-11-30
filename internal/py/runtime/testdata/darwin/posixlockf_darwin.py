# os.lockf on macOS (a lock another process holds is cmd/warp's TestPyLockfAcrossProcesses).
import os
import sys
import tempfile


def t(f):
    try:
        print(repr(f()))
    except Exception as e:
        print(type(e).__name__, e)


events = []
sys.addaudithook(lambda ev, a: events.append((ev, a[1:])) if ev == "os.lockf" else None)
d = tempfile.mkdtemp()
fd = os.open(d + "/f", os.O_RDWR | os.O_CREAT)
os.write(fd, b"hello world")
ro = os.open(d + "/f", os.O_RDONLY)
t(lambda: os.lockf(fd, os.F_LOCK, 0))
t(lambda: os.lockf(fd, os.F_TEST, 0))
t(lambda: os.lockf(fd, os.F_TLOCK, 10))
t(lambda: os.lockf(fd, os.F_ULOCK, 0))
t(lambda: os.lockf(fd, 99, 0))
t(lambda: os.lockf(99, os.F_LOCK, 0))
t(lambda: os.lockf(ro, os.F_LOCK, 0))
t(lambda: os.lockf(fd, os.F_LOCK, -5))
t(lambda: os.lockf(fd, os.F_ULOCK, 2 ** 70))
os.lseek(fd, 0, os.SEEK_SET)
t(lambda: os.lockf(fd, os.F_ULOCK, 0))
for ev, a in events:
    print(ev, a)


def triangle(n):
    s = 0
    for i in range(n):
        s += i
    return s


print(triangle(10))
