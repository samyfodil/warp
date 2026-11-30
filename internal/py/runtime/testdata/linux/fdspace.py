# os.posix_fallocate, posix_fadvise, copy_file_range, splice and lockf (a lock another process
# holds is cmd/warp's TestPyLockfAcrossProcesses).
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
t(lambda: os.posix_fallocate(fd, 0, 100))
print(os.fstat(fd).st_size)
t(lambda: os.posix_fallocate(fd, 50, 100))
print(os.fstat(fd).st_size)
t(lambda: os.posix_fallocate(fd, -1, 10))
t(lambda: os.posix_fallocate(fd, 0, 0))
t(lambda: os.posix_fallocate(99, 0, 1))
t(lambda: os.posix_fallocate(fd, 0, 2 ** 70))
t(lambda: os.posix_fallocate(fd, "0", 1))
r, w = os.pipe()
t(lambda: os.posix_fallocate(r, 0, 1))
ro = os.open(d + "/f", os.O_RDONLY)
t(lambda: os.posix_fallocate(ro, 0, 1))
t(lambda: os.posix_fadvise(fd, 0, 0, os.POSIX_FADV_SEQUENTIAL))
t(lambda: os.posix_fadvise(fd, 0, 0, 99))
t(lambda: os.posix_fadvise(r, 0, 0, os.POSIX_FADV_NORMAL))
t(lambda: os.posix_fadvise(99, 0, 0, 0))
os.lseek(fd, 0, 0)
os.write(fd, b"hello world")
fd2 = os.open(d + "/g", os.O_RDWR | os.O_CREAT)
t(lambda: os.copy_file_range(fd, fd2, 5, 0, 0))
t(lambda: os.pread(fd2, 20, 0))
t(lambda: os.copy_file_range(fd, fd2, 5, 6))
t(lambda: os.pread(fd2, 20, 0))
t(lambda: os.copy_file_range(fd, fd2, -1))
t(lambda: os.copy_file_range(99, fd2, 1))
t(lambda: os.copy_file_range(fd, fd2, 1, "a"))
t(lambda: os.copy_file_range(src=fd, dst=fd2, count=3, offset_src=0, offset_dst=0))
t(lambda: os.splice(fd, w, 5, 0))
t(lambda: os.read(r, 10))
t(lambda: os.write(w, b"abc"))
t(lambda: os.splice(r, fd2, 3, offset_dst=20))
t(lambda: os.pread(fd2, 30, 0))
t(lambda: os.splice(fd, fd2, 1))
t(lambda: os.splice(fd, w, -1))
t(lambda: os.splice(fd, w, 1, flags=-1))
t(lambda: os.splice(fd, w, 1, flags=os.SPLICE_F_NONBLOCK))
t(lambda: os.read(r, 10))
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
